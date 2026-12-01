package dut

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"benchplatform/internal/energy"
	"benchplatform/internal/sysmetrics"
)

const testToken = "a-token-of-at-least-16-chars"

// fixture builds a powercap tree with two packages and a cgroup v2 tree for one container.
type fixture struct {
	raplRoot, cgroupRoot, cgroupDir string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{raplRoot: t.TempDir(), cgroupRoot: t.TempDir()}
	for i, name := range []string{"package-0", "package-1"} {
		dir := filepath.Join(f.raplRoot, fmt.Sprintf("intel-rapl:%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, dir, "name", name)
		write(t, dir, "energy_uj", "0")
		write(t, dir, "max_energy_range_uj", "1000000000000")
	}
	write(t, f.cgroupRoot, "cgroup.controllers", "cpu memory")
	f.cgroupDir = filepath.Join(f.cgroupRoot, "system.slice", "docker-abc123.scope")
	if err := os.MkdirAll(f.cgroupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.setCgroup(t, 0, 0, 0)
	write(t, f.cgroupDir, "memory.current", "104857600")
	write(t, f.cgroupDir, "memory.stat", "anon 83886080\ninactive_file 4194304\n")
	write(t, f.cgroupDir, "cgroup.procs", "11\n12\n13\n")
	return f
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) setEnergy(t *testing.T, uj0, uj1 uint64) {
	t.Helper()
	write(t, filepath.Join(f.raplRoot, "intel-rapl:0"), "energy_uj", strconv.FormatUint(uj0, 10))
	write(t, filepath.Join(f.raplRoot, "intel-rapl:1"), "energy_uj", strconv.FormatUint(uj1, 10))
}

func (f *fixture) setCgroup(t *testing.T, usageUsec, throttled, throttledUsec uint64) {
	t.Helper()
	write(t, f.cgroupDir, "cpu.stat", fmt.Sprintf(
		"usage_usec %d\nuser_usec %d\nsystem_usec %d\nnr_periods 1000\nnr_throttled %d\nthrottled_usec %d\n",
		usageUsec, usageUsec*2/3, usageUsec/3, throttled, throttledUsec))
}

func (f *fixture) local(isolated bool) *Local {
	l := NewLocal(f.raplRoot, f.cgroupRoot, isolated)
	l.Resolve = func(context.Context, string) (string, error) { return "abc123", nil }
	// The fixture simulates a DIFFERENT physical machine: its kernel boot id must differ from the
	// test host's real one, or the Remote correctly rejects it as the same machine.
	l.BootID = func() string { return "fixture-dut-boot-id-not-this-host" }
	return l
}

func TestLocalDescribesTheMachineItMeasures(t *testing.T) {
	f := newFixture(t)
	info, err := f.local(false).Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.RAPLAvailable || info.Packages != 2 {
		t.Fatalf("expected two readable packages, got %+v", info)
	}
	if !info.CgroupV2 {
		t.Fatalf("the fixture is a cgroup v2 tree: %s", info.CgroupV2Reason)
	}
	if info.Methodology != energy.Name || info.APIVersion != APIVersion {
		t.Fatalf("the agent protocol and methodology must be stated: %+v", info)
	}
	if len(info.Domains) != 2 {
		t.Fatalf("domains: %+v", info.Domains)
	}
}

func TestLocalSampleReadsEnergyAndCgroupTogether(t *testing.T) {
	f := newFixture(t)
	l := f.local(true)
	ctx := context.Background()
	f.setEnergy(t, 1_000_000, 2_000_000)
	f.setCgroup(t, 5_000_000, 0, 0)
	a, err := l.Sample(ctx, Targets{SUT: "bench-framework-go-x"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Energy == nil {
		t.Fatalf("no energy reading: %s", a.EnergyErr)
	}
	if a.SUT == nil {
		t.Fatalf("no cgroup reading: %s", a.SUTErr)
	}
	if a.SUT.CPUSeconds() != 5 {
		t.Fatalf("cgroup CPU seconds = %v, want 5", a.SUT.CPUSeconds())
	}
	if ws := a.SUT.WorkingSetBytes(); ws != 104857600-4194304 {
		t.Fatalf("working set %d: inactive file cache must be excluded", ws)
	}
	if a.SUT.Procs != 3 {
		t.Fatalf("procs = %d, want 3 (the whole sub-tree)", a.SUT.Procs)
	}

	f.setEnergy(t, 4_000_000, 5_000_000)
	f.setCgroup(t, 9_000_000, 4, 250_000)
	b, err := l.Sample(ctx, Targets{SUT: "bench-framework-go-x"})
	if err != nil {
		t.Fatal(err)
	}
	info, _ := l.Host(ctx)
	d, err := EnergyDelta(info, a, b)
	if err != nil {
		t.Fatal(err)
	}
	// 3 J on package-0 plus 3 J on package-1.
	if math.Abs(d.PackageJ-6) > 1e-9 || d.Packages != 2 {
		t.Fatalf("package energy %v J over %d packages, want 6 over 2", d.PackageJ, d.Packages)
	}
	if b.SUT.CPU.NrThrottled != 4 || b.SUT.CPU.ThrottledUsec != 250_000 {
		t.Fatalf("throttling must be reported: %+v", b.SUT.CPU)
	}
}

func TestLocalWithoutCountersExplainsWhy(t *testing.T) {
	l := NewLocal(t.TempDir(), t.TempDir(), false)
	info, err := l.Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.RAPLAvailable {
		t.Fatal("an empty powercap tree has no counters")
	}
	if info.RAPLReason == "" {
		t.Fatal("the reason must be reported so the operator can act on it")
	}
	s, err := l.Sample(context.Background(), Targets{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Energy != nil || s.EnergyErr == "" {
		t.Fatalf("a sample without counters must carry the reason, not a zero reading: %+v", s)
	}
}

// ---------------------------------------------------------------- agent <-> remote

func agentServer(t *testing.T, f *fixture) (*httptest.Server, *Remote) {
	t.Helper()
	src := f.local(true)
	a := &Agent{Src: src, Token: testToken, Log: slog.New(slog.DiscardHandler)}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	r, err := NewRemote(srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	return srv, r
}

func TestAgentAndRemoteCarryTheMeasurementAcrossTheNetwork(t *testing.T) {
	f := newFixture(t)
	// A remote agent is only accepted as a physically isolated DUT when the operator attests it
	// (BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1) AND the DUT's kernel boot id differs from this host's.
	// The flag is read when the client is built, so it must be set before agentServer constructs it.
	t.Setenv("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION", "1")
	_, r := agentServer(t, f)
	ctx := context.Background()
	if r.Isolated() {
		t.Fatal("without a host description nothing may be claimed yet")
	}

	info, err := r.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.RAPLAvailable || info.Packages != 2 || len(info.Domains) != 2 {
		t.Fatalf("the remote host description lost information: %+v", info)
	}
	// This test agent runs on the same kernel as the client; a remote URL alone is not isolation.
	if r.Isolated() {
		t.Fatal("a remote agent on the same kernel boot must not be classified as an isolated DUT")
	}
	local := sysmetrics.KernelBootID()
	if local == "" {
		t.Skip("this host does not expose /proc/sys/kernel/random/boot_id")
	}
	attested := &Remote{BaseURL: r.BaseURL, Token: r.Token, HC: r.HC,
		confirmPhysicalIsolation: true, info: HostInfo{KernelBootID: local + "-other-machine"}}
	if !attested.Isolated() {
		t.Fatal("an attested remote DUT with a different kernel boot ID must be the isolated topology")
	}

	f.setEnergy(t, 1_000_000, 1_000_000)
	a, err := r.Sample(ctx, Targets{SUT: "bench-framework-go-x"})
	if err != nil {
		t.Fatal(err)
	}
	f.setEnergy(t, 3_500_000, 2_500_000)
	b, err := r.Sample(ctx, Targets{SUT: "bench-framework-go-x"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := EnergyDelta(info, a, b)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-4) > 1e-9 { // 2.5 J + 1.5 J
		t.Fatalf("package energy across the network = %v J, want 4", d.PackageJ)
	}
	if a.SUT == nil || b.SUT == nil {
		t.Fatal("cgroup readings must survive the transfer")
	}
	// The DUT's own monotonic clock must drive the duration, not the orchestrator's.
	if d.Seconds <= 0 {
		t.Fatalf("duration %v must come from the DUT's monotonic clock", d.Seconds)
	}
}

func TestAgentRefusesUnauthenticatedCallers(t *testing.T) {
	f := newFixture(t)
	srv, _ := agentServer(t, f)
	resp, err := http.Get(srv.URL + "/v1/sample")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401: the agent exposes host telemetry", resp.StatusCode)
	}
	// /health must stay open so a container orchestrator can probe it.
	h, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Body.Close()
	if h.StatusCode != http.StatusOK {
		t.Fatalf("health status %d", h.StatusCode)
	}
}

func TestRemoteRefusesAMismatchedAgent(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/host", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(HostInfo{APIVersion: APIVersion + 99, Methodology: energy.Name})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r, err := NewRemote(srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Host(context.Background()); err == nil || !strings.Contains(err.Error(), "protocol") {
		t.Fatalf("a protocol mismatch must be refused, got %v", err)
	}
}

func TestRemoteRefusesAnAgentOnAnotherMethodology(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/host", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(HostInfo{APIVersion: APIVersion, Methodology: "breeze-energy/1"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r, _ := NewRemote(srv.URL, testToken)
	if _, err := r.Host(context.Background()); err == nil || !strings.Contains(err.Error(), "methodology") {
		t.Fatalf("results of different methodologies are not comparable; got %v", err)
	}
}

func TestNewRemoteValidatesItsConfiguration(t *testing.T) {
	if _, err := NewRemote("not a url", testToken); err == nil {
		t.Fatal("a malformed agent URL must be refused")
	}
	if _, err := NewRemote("http://dut:8100", ""); err == nil {
		t.Fatal("the agent must not be used without a token")
	}
}

// ---------------------------------------------------------------- idle windows

func TestMeasureIdleProducesAUsableWindow(t *testing.T) {
	f := newFixture(t)
	l := f.local(true)
	f.setEnergy(t, 0, 0)
	go func() {
		time.Sleep(60 * time.Millisecond)
		f.setEnergy(t, 1_000_000, 1_000_000)
	}()
	w, err := MeasureIdle(context.Background(), l, 150*time.Millisecond, Targets{}, "before")
	if err != nil {
		t.Fatal(err)
	}
	if w.When != "before" || w.Seconds <= 0 || w.PackageJ <= 0 {
		t.Fatalf("idle window %+v", w)
	}
	if w.PowerW() <= 0 {
		t.Fatalf("idle power %v", w.PowerW())
	}
}

func TestMeasureIdleFailsLoudlyWhenTheCounterDoesNotMove(t *testing.T) {
	f := newFixture(t)
	_, err := MeasureIdle(context.Background(), f.local(true), 60*time.Millisecond, Targets{}, "before")
	if err == nil {
		t.Fatal("a counter that never advances is not an idle measurement of 0 W, it is a broken counter")
	}
	if !strings.Contains(err.Error(), "did not advance") {
		t.Fatalf("unhelpful error: %v", err)
	}
}

func TestMeasureIdleSeriesReturnsEveryWindow(t *testing.T) {
	f := newFixture(t)
	l := f.local(true)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		var uj uint64
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				uj += 200_000
				f.setEnergy(t, uj, uj)
			}
		}
	}()
	ws, err := MeasureIdleSeries(context.Background(), l, 3, 80*time.Millisecond, Targets{}, "after")
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 3 {
		t.Fatalf("got %d windows, want 3: none may be discarded, the stability gate needs them all", len(ws))
	}
	for _, w := range ws {
		if w.When != "after" || w.PackageJ <= 0 {
			t.Fatalf("window %+v", w)
		}
	}
}

// ---------------------------------------------------------------- external meter

func TestWallEnergyNeedsARealMeter(t *testing.T) {
	we := WallEnergyOf(Sample{}, Sample{}, 20, "")
	if we.Available {
		t.Fatal("whole-server energy must never be produced without a meter")
	}
	if !strings.Contains(we.Reason, "never derived from CPU counters") {
		t.Fatalf("the reason must say why: %q", we.Reason)
	}
}

func TestWallEnergyPrefersTheMetersOwnCounter(t *testing.T) {
	w0, w1 := 100.0, 120.0
	j0, j1 := 5000.0, 7200.0
	we := WallEnergyOf(Sample{WallPowerW: &w0, WallEnergyJ: &j0}, Sample{WallPowerW: &w1, WallEnergyJ: &j1}, 20, "test meter")
	if !we.Available || we.Method != "counter" {
		t.Fatalf("a cumulative counter must be preferred: %+v", we)
	}
	if math.Abs(we.EnergyJ-2200) > 1e-9 || math.Abs(we.PowerW-110) > 1e-9 {
		t.Fatalf("energy %v J / %v W, want 2200 / 110", we.EnergyJ, we.PowerW)
	}
}

func TestWallEnergyFallsBackToMeanPowerAndSaysSo(t *testing.T) {
	w0, w1 := 100.0, 120.0
	we := WallEnergyOf(Sample{WallPowerW: &w0}, Sample{WallPowerW: &w1}, 20, "test meter")
	if !we.Available || we.Method != "mean_power" {
		t.Fatalf("without a counter the mean power is used and labelled: %+v", we)
	}
	if math.Abs(we.EnergyJ-2200) > 1e-9 {
		t.Fatalf("energy %v J, want 2200", we.EnergyJ)
	}
}

func TestHTTPMeterRejectsImplausibleReadings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"power_w": 0}`))
	}))
	defer srv.Close()
	m := NewHTTPMeter(srv.URL, "", "")
	if _, _, err := m.Read(context.Background()); err == nil {
		t.Fatal("a running server does not draw 0 W; the meter reading must be refused")
	}
	if NewHTTPMeter("", "", "") != nil {
		t.Fatal("no URL means no meter")
	}
}

func TestHTTPMeterReadsWattsAndWattHours(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"power_w": 142.5, "energy_wh": 2.0}`))
	}))
	defer srv.Close()
	watts, joules, err := NewHTTPMeter(srv.URL, "", "lab PDU").Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(watts-142.5) > 1e-9 || math.Abs(joules-7200) > 1e-9 {
		t.Fatalf("got %v W / %v J, want 142.5 W and 7200 J (2 Wh)", watts, joules)
	}
}

func TestLocalSampleIncludesTheMeterWhenOneIsAttached(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"power_w": 150, "energy_j": 1000}`))
	}))
	defer srv.Close()
	l := f.local(true)
	l.Meter = NewHTTPMeter(srv.URL, "", "lab meter")
	s, err := l.Sample(context.Background(), Targets{})
	if err != nil {
		t.Fatal(err)
	}
	if s.WallPowerW == nil || *s.WallPowerW != 150 {
		t.Fatalf("the meter reading must travel with the sample: %+v", s.WallPowerW)
	}
}

func TestEnergyDeltaNeedsTwoReadings(t *testing.T) {
	if _, err := EnergyDelta(HostInfo{}, Sample{}, Sample{}); err == nil {
		t.Fatal("a sample without a RAPL reading cannot produce energy")
	}
}

var _ = sysmetrics.DefaultCgroupRoot


// TestRemoteDUTWithSharedKernelIsRejected: an attested agent that turns out to share this
// machine's kernel must never be treated as an isolated DUT.
func TestRemoteDUTWithSharedKernelIsRejected(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer((&Agent{Src: func() *Local {
		l := f.local(true)
		l.BootID = sysmetrics.KernelBootID // the agent runs on THIS machine's kernel
		return l
	}(), Token: testToken, Log: slog.New(slog.DiscardHandler)}).Handler())
	t.Cleanup(srv.Close)
	t.Setenv("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION", "1")
	r, err := NewRemote(srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Host(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sysmetrics.KernelBootID() == "" {
		t.Skip("this host exposes no kernel boot id to compare against")
	}
	if r.Isolated() {
		t.Fatal("a shared kernel boot id must be rejected even when the operator attested isolation")
	}
}

// TestRemoteDUTWithoutAttestationIsShared: the attestation flag is what upgrades a remote DUT
// from an unproven claim to an isolated measurement.
func TestRemoteDUTWithoutAttestationIsShared(t *testing.T) {
	f := newFixture(t)
	_, r := agentServer(t, f)
	t.Setenv("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION", "0")
	if _, err := r.Host(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.Isolated() {
		t.Fatal("an unattested remote DUT must not be ranked as isolated_dut_hardware")
	}
}
