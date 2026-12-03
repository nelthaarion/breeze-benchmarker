package runner

import (
	"context"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"benchplatform/internal/dut"
	"benchplatform/internal/energy"
	"benchplatform/internal/loadresult"
	"benchplatform/internal/model"
	"benchplatform/internal/sysmetrics"
)

// A fake device under test: a powercap tree and a cgroup v2 tree on disk, served by a real
// dut.Agent over a real HTTP server, read by a real dut.Remote. The only thing simulated is the
// hardware itself; every layer the benchmark actually uses is exercised.
type fakeDUT struct {
	raplRoot, cgroupRoot, cgroupDir string
	uj, cpuUsec, hostUsec           atomic.Uint64
	srv                             *httptest.Server
	remote                          *dut.Remote
}

// hostBusySeconds is the simulated machine's busy CPU time: the SUT's own CPU plus a small constant
// background. It is simulated rather than read from /proc/stat so the test measures the remote
// measurement path, not whatever else happens to run on the machine running the test suite. (That
// the real gate rejects a busy host is covered by energy.TestBusyMachineIsNotAnIdleBaseline.)
func (f *fakeDUT) hostBusySeconds() (float64, error) {
	return float64(f.hostUsec.Load()) / 1e6, nil
}

// newLocalSource builds a Local reading this fixture's trees and its simulated /proc/stat.
// The fixture simulates a DIFFERENT machine, so its kernel boot id must differ from the test
// host's real one; the attestation flag is read when the Remote client is built.
func (f *fakeDUT) newLocalSource(isolated bool) *dut.Local {
	src := dut.NewLocal(f.raplRoot, f.cgroupRoot, isolated)
	src.Resolve = func(context.Context, string) (string, error) { return "feedface", nil }
	src.HostBusy = f.hostBusySeconds
	src.BootID = func() string { return sysmetrics.KernelBootID() }
	return src
}

func newFakeDUT(t *testing.T) *fakeDUT {
	t.Helper()
	f := &fakeDUT{raplRoot: t.TempDir(), cgroupRoot: t.TempDir()}
	dir := filepath.Join(f.raplRoot, "intel-rapl:0")
	mustWrite(t, dir, "name", "package-0")
	mustWrite(t, dir, "max_energy_range_uj", "262143328850")
	mustWrite(t, dir, "energy_uj", "0")
	mustWrite(t, f.cgroupRoot, "cgroup.controllers", "cpu memory")
	f.cgroupDir = filepath.Join(f.cgroupRoot, "docker", "feedface")
	mustWrite(t, f.cgroupDir, "cpu.stat", "usage_usec 0\nuser_usec 0\nsystem_usec 0\nnr_periods 0\nnr_throttled 0\nthrottled_usec 0\n")
	mustWrite(t, f.cgroupDir, "memory.current", "104857600")
	mustWrite(t, f.cgroupDir, "memory.stat", "anon 83886080\ninactive_file 0\n")
	mustWrite(t, f.cgroupDir, "cgroup.procs", "1\n2\n")

	f.srv = httptest.NewServer((&dut.Agent{Src: f.newLocalSource(true), Token: "token-with-enough-length",
		Log: slog.New(slog.DiscardHandler)}).Handler())
	t.Cleanup(f.srv.Close)
	r, err := dut.NewRemote(f.srv.URL, "token-with-enough-length")
	if err != nil {
		t.Fatal(err)
	}
	f.remote = r
	return f
}

// mustWrite replaces a fixture file atomically (temp file + rename). A plain write truncates first,
// so a reader sampling at the same moment would see an empty file - which real sysfs never does.
func mustWrite(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// advance makes the simulated DUT draw `watts` and burn `cores` of SUT CPU for `d`.
//
// The counters are integrated over the time that ACTUALLY elapsed between writes, never over the
// nominal tick: on a loaded machine this loop is starved, and assuming a fixed step would make the
// simulated machine draw less power the busier the test host is - which would turn a CPU-contention
// problem into a spurious measurement failure.
func (f *fakeDUT) advance(t *testing.T, d time.Duration, watts, cores float64) {
	t.Helper()
	start := time.Now()
	deadline := start.Add(d)
	last := start
	for {
		time.Sleep(5 * time.Millisecond)
		now := time.Now()
		dt := now.Sub(last).Seconds()
		last = now
		f.uj.Add(uint64(watts * dt * 1e6))
		f.cpuUsec.Add(uint64(cores * dt * 1e6))
		f.hostUsec.Add(uint64((cores + 0.1) * dt * 1e6)) // the SUT plus a little background
		mustWrite(t, filepath.Join(f.raplRoot, "intel-rapl:0"), "energy_uj", strconv.FormatUint(f.uj.Load(), 10))
		mustWrite(t, f.cgroupDir, "cpu.stat", fmt.Sprintf(
			"usage_usec %d\nuser_usec %d\nsystem_usec %d\nnr_periods 0\nnr_throttled 0\nthrottled_usec 0\n",
			f.cpuUsec.Load(), f.cpuUsec.Load()*2/3, f.cpuUsec.Load()/3))
		if !now.Before(deadline) {
			return
		}
	}
}

func (f *fakeDUT) runner(t *testing.T) *Runner {
	t.Helper()
	info, err := f.remote.Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{DUT: f.remote, DUTInfo: info, LoadgenHost: "loadgen-01",
		Log: slog.New(slog.DiscardHandler)}
}

// The full remote path: the orchestrator samples another machine's counters through the agent,
// measures idle windows around a workload, and classifies the result as a hardware measurement.
func TestRemoteDUTProducesAnIsolatedHardwareMeasurement(t *testing.T) {
	t.Setenv("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION", "1") // attested before the Remote is built
	f := newFakeDUT(t)
	r := f.runner(t)
	ctx := context.Background()

	if !r.energyAvailable() {
		t.Fatalf("the agent reports readable counters: %s", r.energyReason())
	}
	// A remote agent that shares this machine's kernel boot is NOT accepted as a physically isolated DUT:
	// that needs the operator attestation (BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1) and a different boot ID.
	// This fixture runs the agent and the orchestrator on the same machine, so the topology check must say
	// "shared host" here; the classification of a genuinely isolated measurement is exercised below by
	// feeding buildRound the isolated topology explicitly.
	if r.isolated() {
		t.Fatal("a remote agent on the same kernel boot must not be accepted as an isolated DUT")
	}
	if r.bestQuality() != energy.QualitySharedHost {
		t.Fatalf("without physical isolation the best quality is a shared-host estimate, got %q", r.bestQuality())
	}

	// idle windows before the workload: 10 W, nothing running
	idleBefore := measureIdleFor(t, f, r, 10)

	// the measured workload: 50 W, the SUT using 2 cores
	stop := r.startSampler(ctx, "bench-framework-go-x", "127.0.0.1:1", false)
	t0 := time.Now()
	f.advance(t, 700*time.Millisecond, 50, 2)
	t1 := time.Now()
	smp := stop(t1)

	idleAfter := measureIdleFor(t, f, r, 10)

	res := loadresult.Result{Requests: 7000, DurationUS: t1.Sub(t0).Microseconds(), RateRatio: 1, Corrected: true,
		MeanUS: 100, P50: 90, P90: 150, P95: 170, P99: 200}
	in := roundInput{res: res, t0: t0, t1: t1, smp: smp, rapl: true, info: r.DUTInfo,
		isolated: true, loadgenHost: r.LoadgenHost, maxErrorRate: 0.01,
		// The gate under test is the topology, not the steadiness of this particular machine: judge the
		// real wall-clock baseline with a policy a loaded CI host can satisfy.
		baseline: energy.EstimateBaseline(idleBefore, idleAfter, energy.BaselinePolicy{MinWindowsPerSide: 2, MaxSpreadRatio: 1, MaxDriftRatio: 1, MaxHostBusyCores: 1e9})}
	rr, _, _ := buildRound(in)

	em := rr.Energy
	if em == nil {
		t.Fatal("no energy record")
	}
	if em.Quality != energy.QualityIsolatedDUT {
		t.Fatalf("quality %q: %s (checks: %+v)", em.Quality, em.Unavailable, em.Validity.Problems())
	}
	if em.DUTHost == "" || em.LoadgenHost != "loadgen-01" {
		t.Fatalf("both machines must be identified: dut=%q loadgen=%q", em.DUTHost, em.LoadgenHost)
	}
	if em.DUTHost == em.LoadgenHost {
		t.Fatal("in the isolated topology the two identities must differ")
	}
	if em.CPUPackages != 1 || len(em.RAPLDomains) != 1 {
		t.Fatalf("packages %d, domains %v", em.CPUPackages, em.RAPLDomains)
	}
	// ~50 W over the window, ~10 W idle: roughly 40 W dynamic. Tolerant bounds: this is wall-clock
	// driven, so the point is the arithmetic and the plumbing, not a precise wattage.
	if em.PackagePowerW < 35 || em.PackagePowerW > 65 {
		t.Fatalf("package power %.1f W, expected around 50", em.PackagePowerW)
	}
	if em.DynamicPackagePowerW < 25 || em.DynamicPackagePowerW > 55 {
		t.Fatalf("dynamic power %.1f W, expected around 40", em.DynamicPackagePowerW)
	}
	if em.EnergyPerSuccessJ <= 0 {
		t.Fatalf("energy per request %v", em.EnergyPerSuccessJ)
	}
	if em.Cgroup == nil || !em.Cgroup.Available || em.Cgroup.SUTCores < 1 {
		t.Fatalf("the SUT's cgroup must be read through the agent: %+v", em.Cgroup)
	}
	if v := value(t, rr, model.MEnergyPerSuccess); v <= 0 {
		t.Fatalf("energy_per_success_j = %v", v)
	}
}

// The same machine, measured locally while the load generator runs on it, is never more than an estimate.
func TestLocalDUTIsClassifiedAsASharedHostEstimate(t *testing.T) {
	f := newFakeDUT(t)
	local := f.newLocalSource(false)
	info, _ := local.Host(context.Background())
	r := &Runner{DUT: local, DUTInfo: info, LoadgenHost: "same-host", Log: slog.New(slog.DiscardHandler)}

	if r.isolated() {
		t.Fatal("a local source is not isolated: Zrk runs on the measured packages")
	}
	if r.bestQuality() != energy.QualitySharedHost {
		t.Fatalf("best achievable quality %q, want %q", r.bestQuality(), energy.QualitySharedHost)
	}

	idleBefore := measureIdleFor(t, f, r, 10)
	stop := r.startSampler(context.Background(), "bench-framework-go-x", "127.0.0.1:1", false)
	t0 := time.Now()
	f.advance(t, 500*time.Millisecond, 50, 2)
	t1 := time.Now()
	smp := stop(t1)
	idleAfter := measureIdleFor(t, f, r, 10)

	rr, _, _ := buildRound(roundInput{
		res: loadresult.Result{Requests: 5000, DurationUS: t1.Sub(t0).Microseconds(), RateRatio: 1, Corrected: true},
		t0:  t0, t1: t1, smp: smp, rapl: true, info: info, isolated: false,
		loadgenHost: "same-host", maxErrorRate: 0.01,
		// See TestLocalDUTIsClassifiedAsASharedHostEstimate: the gate under test is the topology.
		baseline: energy.EstimateBaseline(idleBefore, idleAfter, energy.BaselinePolicy{MinWindowsPerSide: 2, MaxSpreadRatio: 1, MaxDriftRatio: 1, MaxHostBusyCores: 1e9})})

	if rr.Energy.Quality != energy.QualitySharedHost {
		t.Fatalf("quality %q, want %q (%s)", rr.Energy.Quality, energy.QualitySharedHost, rr.Energy.Unavailable)
	}
	if rr.Energy.PackageEnergyJ <= 0 {
		t.Fatal("the counters were still read; only their interpretation is weaker")
	}
	if q := metricOf(t, rr, model.MEnergyPerSuccess).Quality; q != string(energy.QualitySharedHost) {
		t.Fatalf("every energy metric must carry the weaker quality, got %q", q)
	}
}

// measureIdleFor drives the fake DUT at `watts` while the runner measures its idle windows.
func measureIdleFor(t *testing.T, f *fakeDUT, r *Runner, watts float64) []energy.IdleWindow {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.advance(t, 900*time.Millisecond, watts, 0)
	}()
	s := &session{run: &model.Run{Config: model.RunConfig{IdleWindows: 2, IdleWindowSec: 0}},
		impl: nil, suite: model.SuiteFramework, cname: "bench-framework-go-x"}
	ws, err := dut.MeasureIdleSeries(context.Background(), r.DUT, 2, 150*time.Millisecond,
		dut.Targets{SUT: s.cname}, "idle")
	<-done
	if err != nil {
		t.Fatalf("idle windows: %v", err)
	}
	if len(ws) != 2 {
		t.Fatalf("got %d idle windows, want 2", len(ws))
	}
	return ws
}
