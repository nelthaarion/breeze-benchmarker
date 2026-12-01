package energycheck

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"benchplatform/internal/runner"
	"benchplatform/internal/sysmetrics"
)

// sim is a synthetic host: 20 W when idle, 4 W for every busy CPU (a linear machine), hidden extra CPUs of other
// processes, 8 s windows. Nothing here is measured: it only drives the verdict logic.
func sim(kind string, threads, children int, hidden float64) Phase {
	const secs = 8.0
	busy := float64(threads+children) + hidden
	return Phase{Kind: kind, Threads: threads, Children: children, Seconds: secs,
		WindowJ: (20 + 4*busy) * secs, HostBusy: busy * secs, Own: float64(threads) * secs, Other: float64(children) * secs}
}

func linear() []Phase {
	return []Phase{
		sim("idle", 0, 0, 0.05), sim("idle", 0, 0, 0.04), sim("idle", 0, 0, 0.06),
		sim("zero", 0, 0, 0.05),
		sim("alone", 1, 0, 0.05), sim("alone", 2, 0, 0.05), sim("alone", 4, 0, 0.05),
		sim("shared", 2, 2, 0.05),
	}
}

func failed(r Report) []string {
	var out []string
	for _, f := range r.Findings {
		if !f.OK {
			out = append(out, f.Text)
		}
	}
	return out
}

func TestALinearQuietHostPassesEveryCheck(t *testing.T) {
	r := Evaluate(linear(), runner.AttributeEnergy)
	if !r.Pass() {
		t.Fatalf("a linear, quiet host must pass: %v", failed(r))
	}
	if len(r.Findings) < 12 {
		t.Fatalf("expected the idle, D and S checks, got %d findings", len(r.Findings))
	}
}

// The report must separate the two topologies, because they are two different claims about a number.
func TestReportSeparatesIsolatedDUTFromSharedHostCases(t *testing.T) {
	r := Evaluate(linear(), runner.AttributeEnergy)
	var isolated, shared int
	for _, f := range r.Findings {
		switch {
		case strings.HasPrefix(f.Text, "D"):
			isolated++
		case strings.HasPrefix(f.Text, "S"):
			shared++
		}
	}
	if isolated < 4 {
		t.Fatalf("expected several isolated-DUT (D*) checks of the hardware path, got %d: %+v", isolated, r.Findings)
	}
	if shared < 4 {
		t.Fatalf("expected several shared-host (S*) checks of the estimate, got %d: %+v", shared, r.Findings)
	}
}

// D2/D3 must notice when the package counters do not respond to real work at all, even if the
// legacy attribution happens to produce a plausible-looking number.
func TestFlatPackageCountersAreFlaggedForTheIsolatedDUT(t *testing.T) {
	ph := linear()
	for i := range ph {
		if ph[i].Kind == "alone" {
			ph[i].WindowJ = 20 * ph[i].Seconds // the counter never moves above idle
		}
	}
	bad := strings.Join(failed(Evaluate(ph, runner.AttributeEnergy)), " | ")
	if !strings.Contains(bad, "dynamic energy above idle") {
		t.Fatalf("counters that ignore the load must be flagged for the isolated DUT: %q", bad)
	}
}

func TestANoisyHostIsFlagged(t *testing.T) {
	ph := linear()
	for i := range ph {
		if ph[i].Kind == "alone" || ph[i].Kind == "shared" {
			ph[i] = sim(ph[i].Kind, ph[i].Threads, ph[i].Children, 3) // 3 CPUs of unknown processes
		}
	}
	r := Evaluate(ph, runner.AttributeEnergy)
	bad := strings.Join(failed(r), " | ")
	if r.Pass() || !strings.Contains(bad, "CPU share") || !strings.Contains(bad, "unaccounted") {
		t.Fatalf("other processes eating CPU must show up as a low share and unaccounted time: %q", bad)
	}
}

func TestADriftingIdleBaselineIsFlagged(t *testing.T) {
	ph := linear()
	ph[1].WindowJ *= 1.5 // one idle window at 30 W instead of 20 W
	if bad := strings.Join(failed(Evaluate(ph, runner.AttributeEnergy)), "|"); !strings.Contains(bad, "idle power is steady") {
		t.Fatalf("a drifting baseline must be flagged: %q", bad)
	}
}

func TestZeroLoadMustNotBeBilled(t *testing.T) {
	ph := linear()
	// a broken attribution that bills phantom energy to whoever asks, whatever its CPU time
	broken := func(windowJ, idleW, dur, cpu, busy float64) (float64, float64, bool) {
		j := windowJ - idleW*dur + 50 // 50 J of phantom energy even at zero load
		return j / dur, j, true
	}
	if bad := strings.Join(failed(Evaluate(ph, broken)), "|"); !strings.Contains(bad, "zero-load window is billed") {
		t.Fatalf("billing at zero load must be flagged: %q", bad)
	}
}

func TestDoubleCountingIsFlagged(t *testing.T) {
	// an attribution that ignores the share bills BOTH consumers the full dynamic energy
	noShare := func(windowJ, idleW, dur, cpu, busy float64) (float64, float64, bool) {
		j := windowJ - idleW*dur
		return j / dur, j, j > 0
	}
	if bad := strings.Join(failed(Evaluate(linear(), noShare)), "|"); !strings.Contains(bad, "does not exceed the dynamic power") {
		t.Fatalf("two consumers billed the full dynamic energy each must be flagged: %q", bad)
	}
}

func TestNoIdleWindowNoVerdict(t *testing.T) {
	r := Evaluate([]Phase{sim("alone", 1, 0, 0)}, runner.AttributeEnergy)
	if r.Pass() || len(r.Findings) != 1 {
		t.Fatalf("without a baseline nothing can pass: %+v", r.Findings)
	}
}

// fakePowercap serves a powercap directory whose counter follows the host's real busy CPU time on an invented
// linear machine (20 W idle, 4 W per busy CPU). The plumbing under test (/proc readers, burners, child processes,
// windows) is real; only the joules are simulated.
func fakePowercap(t *testing.T) (root string, stop func()) {
	t.Helper()
	root = t.TempDir()
	dom := filepath.Join(root, "intel-rapl:0")
	if err := os.MkdirAll(dom, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, v uint64) {
		tmp := filepath.Join(dom, name+".tmp")
		_ = os.WriteFile(tmp, []byte(strconv.FormatUint(v, 10)+"\n"), 0o644)
		_ = os.Rename(tmp, filepath.Join(dom, name))
	}
	// A real powercap domain always names itself; the discovery code identifies physical packages by it.
	if err := os.WriteFile(filepath.Join(dom, "name"), []byte("package-0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write("max_energy_range_uj", 1<<40)
	write("energy_uj", 0)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var uj float64
		last, lastBusy := time.Now(), 0.0
		lastBusy, _ = sysmetrics.HostBusySeconds()
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
			now := time.Now()
			busy, err := sysmetrics.HostBusySeconds()
			if err != nil {
				continue
			}
			dt := now.Sub(last).Seconds()
			uj += (20*dt + 4*(busy-lastBusy)) * 1e6
			last, lastBusy = now, busy
			write("energy_uj", uint64(uj))
		}
	}()
	return root, func() { close(done); wg.Wait() }
}

func TestRunMeasuresRealProcessesAgainstAFakePowercap(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("needs Linux /proc")
	}
	root, stop := fakePowercap(t)
	defer stop()
	rapl, why := sysmetrics.OpenRAPL(root)
	if rapl == nil {
		t.Fatalf("the fake powercap must open: %s", why)
	}
	rep, err := Run(context.Background(), rapl, runner.AttributeEnergy, Options{Seconds: 700 * time.Millisecond, Warmup: 200 * time.Millisecond, MaxThreads: 1})
	if err != nil {
		t.Fatal(err)
	}
	var idle, alone int
	// The baseline windows may run on a machine that is not actually idle (a loaded CI host is normal).
	// Remember how busy the host was while the baseline was taken, so the loaded window can be judged
	// against the simulated machine's physics (20 W + 4 W per busy CPU) instead of against a quiet-host
	// assumption the environment cannot guarantee.
	idleBusy, idleWindows := 0.0, 0.0
	for _, r := range rep.Rows {
		if r.Kind == "idle" && r.Seconds > 0 {
			idleBusy += r.HostBusy / r.Seconds
			idleWindows++
		}
	}
	if idleWindows > 0 {
		idleBusy /= idleWindows
	}
	for _, r := range rep.Rows {
		if r.Seconds < 0.5 {
			t.Fatalf("a window of %.2f s was requested as 0.7 s: %+v", r.Seconds, r.Phase)
		}
		switch r.Kind {
		case "idle":
			idle++
		case "alone":
			alone++
			// the burner thread must have been billed some CPU time (a loaded CI machine may starve it, so only
			// "some"), and the host must have seen at least that much
			if r.Own <= 0 || r.HostBusy < 0.9*r.Own {
				t.Fatalf("the burner's CPU time did not reach /proc: own %.2f s, host busy %.2f s in %.2f s", r.Own, r.HostBusy, r.Seconds)
			}
			// The simulated machine draws 4 W per busy CPU. Whatever the host was doing while the
			// baseline was taken, the window must show exactly the extra busy CPUs the burner added.
			want := 4 * (r.HostBusy/r.Seconds - idleBusy)
			if got := r.TotalW - rep.BaselineW; math.Abs(got-want) > math.Max(0.6, 0.3*math.Abs(want)) {
				t.Fatalf("dynamic power must follow the simulated 4 W per busy CPU: got %.2f W, want %.2f W "+
						"(total %.1f W, baseline %.1f W, host busy %.2f CPUs vs %.2f idle)",
						got, want, r.TotalW, rep.BaselineW, r.HostBusy/r.Seconds, idleBusy)
			}
		}
	}
	if idle != 3 || alone != 1 {
		t.Fatalf("expected 3 idle and 1 alone window, got %d and %d", idle, alone)
	}
}

func TestChildBurnersAreSeenThroughProc(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("needs Linux /proc")
	}
	ctx := context.Background()
	pids, stop, err := burnChildren(ctx, 1)
	if err != nil {
		t.Skipf("no sh to spawn: %v", err)
	}
	a, _ := sysmetrics.ProcCPUSeconds(pids[0])
	time.Sleep(800 * time.Millisecond)
	b, err := sysmetrics.ProcCPUSeconds(pids[0])
	if err != nil || b-a < 0.02 {
		t.Fatalf("a spinning child must show CPU time: %.2f -> %.2f (%v)", a, b, err)
	}
	stop()
	if _, err := sysmetrics.ProcCPUSeconds(pids[0]); err == nil {
		t.Fatal("stop must end the child processes")
	}
}
