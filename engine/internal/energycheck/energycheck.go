// Package energycheck is the self-test of the energy measurement (`benchd energycheck`).
//
// It needs a native Linux host with readable RAPL counters and nothing else running. It burns a known amount of CPU
// and checks two different things, because the platform now has two different measurement topologies.
//
// # D - isolated DUT (the topology the platform recommends)
//
// Nothing but the workload runs on the measured packages. The checks are about the HARDWARE path and the
// paired idle baseline, not about any attribution model:
//
//	D1  the idle baseline is steady and the host is quiet at idle
//	D2  dynamic package energy (window minus idle) rises monotonically with the number of busy threads
//	D3  dynamic package power per busy thread is consistent, i.e. the counters scale with real work
//	D4  a zero-load window yields (almost) no dynamic energy
//
// # S - shared host (the fallback, where a load generator would share the packages)
//
// A second, independent consumer runs next to the first - which is exactly what Zrk is when it runs on the
// SUT's machine. The checks show what that does to the legacy CPU-time-share estimate:
//
//	S1  the shares of the two consumers add up to at most 1 and explain the busy time
//	S2  what is billed to both never exceeds the dynamic energy
//	S3  what the first consumer is billed barely moves when a neighbour appears - and the check REPORTS the
//	    error this introduces, because on a shared host that error is attributed to the implementation
//
// The verdict logic (Evaluate) is pure and unit-tested; Run measures. Synthetic CPU burners can show that the
// plumbing is consistent; they CANNOT establish absolute energy accuracy. For that, compare the package energy
// of an idle and a loaded window against an external wall-socket meter (see README, "Calibration").
package energycheck

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"benchplatform/internal/sysmetrics"
)

// Attribute is the attribution under test (runner.AttributeEnergy).
type Attribute func(windowJ, idleW, dur, cpuSeconds, hostBusySeconds float64) (powerW, attributedJ float64, ok bool)

// Phase is one measured window.
type Phase struct {
	Kind     string // "idle", "zero", "alone" or "shared"
	Threads  int    // busy threads in this process
	Children int    // busy child processes: a second consumer on the host
	Seconds  float64
	WindowJ  float64 // RAPL package energy in the window
	HostBusy float64 // CPU seconds all host CPUs spent working in the window (/proc/stat)
	Own      float64 // CPU seconds of this process
	Other    float64 // CPU seconds of the child processes
}

// Row is a phase with everything derived from it.
type Row struct {
	Phase
	TotalW, DynW                   float64
	ShareOwn, ShareOther, Residual float64
	Attributed                     bool
	AttrW, AttrOtherW              float64
}

// Finding is one verdict.
type Finding struct {
	OK   bool
	Text string
}

// Report is the outcome of Evaluate.
type Report struct {
	BaselineW float64
	Rows      []Row
	Findings  []Finding
}

// Pass is true when there is at least one finding and every finding is OK.
func (r Report) Pass() bool {
	for _, f := range r.Findings {
		if !f.OK {
			return false
		}
	}
	return len(r.Findings) > 0
}

func (r *Report) add(ok bool, format string, a ...any) {
	r.Findings = append(r.Findings, Finding{OK: ok, Text: fmt.Sprintf(format, a...)})
}

// Evaluate derives the table and the verdicts from measured phases.
func Evaluate(phases []Phase, attr Attribute) Report {
	var rep Report
	var idle []float64
	var idleBusy float64
	for _, p := range phases {
		if p.Kind == "idle" && p.Seconds > 0 {
			idle = append(idle, p.WindowJ/p.Seconds)
			idleBusy += p.HostBusy / p.Seconds
		}
	}
	if len(idle) == 0 {
		rep.add(false, "no idle window was measured, so there is no baseline")
		return rep
	}
	lo, hi, sum := idle[0], idle[0], 0.0
	for _, w := range idle {
		lo, hi, sum = math.Min(lo, w), math.Max(hi, w), sum+w
	}
	rep.BaselineW = sum / float64(len(idle))

	for _, p := range phases {
		if p.Seconds <= 0 {
			continue
		}
		r := Row{Phase: p, TotalW: p.WindowJ / p.Seconds}
		r.DynW = r.TotalW - rep.BaselineW
		if p.HostBusy > 0 {
			r.ShareOwn, r.ShareOther = p.Own/p.HostBusy, p.Other/p.HostBusy
			r.Residual = 1 - r.ShareOwn - r.ShareOther
		}
		if _, j, ok := attr(p.WindowJ, rep.BaselineW, p.Seconds, p.Own, p.HostBusy); ok {
			r.Attributed, r.AttrW = true, j/p.Seconds
		}
		if p.Children > 0 {
			if _, j, ok := attr(p.WindowJ, rep.BaselineW, p.Seconds, p.Other, p.HostBusy); ok {
				r.AttrOtherW = j / p.Seconds
			}
		}
		rep.Rows = append(rep.Rows, r)
	}

	// D1: the baseline everything is subtracted from
	if len(idle) >= 2 {
		spread := (hi - lo) / rep.BaselineW
		rep.add(spread <= 0.10, "D1 idle power is steady: %.1f W, spread %.1f %% over %d windows (limit 10 %%)", rep.BaselineW, 100*spread, len(idle))
	}
	busy := idleBusy / float64(len(idle))
	rep.add(busy <= 0.3, "D1 the host is quiet at idle: %.2f busy CPUs (limit 0.3); anything running now ends up in the baseline", busy)

	var alone []Row
	for _, r := range rep.Rows {
		switch r.Kind {
		case "zero": // D4
			rep.add(r.DynW <= math.Max(1, 0.05*rep.BaselineW),
				"D4 isolated DUT: a zero-load window has (almost) no dynamic energy: %.2f W dynamic, total %.1f W vs baseline %.1f W", r.DynW, r.TotalW, rep.BaselineW)
			rep.add(!r.Attributed || r.AttrW <= math.Max(0.5, 0.05*rep.BaselineW),
				"S0 shared host: a zero-load window is billed (almost) nothing by the legacy estimate: %.2f W", r.AttrW)
		case "alone":
			alone = append(alone, r)
		}
	}
	sort.Slice(alone, func(i, j int) bool { return alone[i].Threads < alone[j].Threads })
	for i, r := range alone {
		// D2/D3 test the hardware path: dynamic package energy itself, with no attribution model at all.
		rep.add(r.DynW > 0, "D2 isolated DUT, %d busy thread(s): the package counters show dynamic energy above idle (%.1f W)", r.Threads, r.DynW)
		if i > 0 {
			prev := alone[i-1]
			rep.add(r.DynW >= 0.95*prev.DynW, "D2 isolated DUT: dynamic package power grows with the load: %d thread(s) %.1f W, %d thread(s) %.1f W",
				prev.Threads, prev.DynW, r.Threads, r.DynW)
			perThreadPrev, perThread := prev.DynW/float64(prev.Threads), r.DynW/float64(r.Threads)
			if perThreadPrev > 0 {
				ratio := perThread / perThreadPrev
				rep.add(ratio >= 0.5 && ratio <= 1.6, "D3 isolated DUT: dynamic power per busy thread is consistent: %.1f W at %d thread(s) vs %.1f W at %d (ratio %.2f, expected 0.5..1.6)",
					perThread, r.Threads, perThreadPrev, prev.Threads, ratio)
			}
		}
		// The legacy estimate is still exercised, and still only an estimate.
		rep.add(r.Attributed, "S  shared host, %d busy thread(s): the legacy CPU-share estimate can be computed", r.Threads)
		rep.add(r.ShareOwn >= 0.85, "S  shared host, %d busy thread(s): CPU share %.0f %% (>= 85 %% expected when nothing else runs)", r.Threads, 100*r.ShareOwn)
	}
	for _, r := range rep.Rows { // S: a second consumer, i.e. what a colocated load generator does
		if r.Kind != "shared" {
			continue
		}
		rep.add(r.ShareOwn+r.ShareOther <= 1.02, "S1 shared host: shares add up to at most 1: %.0f %% + %.0f %% = %.0f %%", 100*r.ShareOwn, 100*r.ShareOther, 100*(r.ShareOwn+r.ShareOther))
		rep.add(r.Residual <= 0.15, "S1 shared host: the two consumers explain the busy time: %.0f %% is unaccounted for (limit 15 %%)", 100*r.Residual)
		rep.add(r.AttrW+r.AttrOtherW <= math.Max(r.DynW, 0)*1.001+0.01, "S2 shared host: billed to both (%.1f + %.1f W) does not exceed the dynamic power (%.1f W)", r.AttrW, r.AttrOtherW, r.DynW)
		for _, a := range alone {
			if a.Threads == r.Threads && a.AttrW > 0 {
				ratio := r.AttrW / a.AttrW
				rep.add(ratio >= 0.75 && ratio <= 1.25,
					"S3 shared host: a neighbouring consumer (what Zrk is, colocated) shifts the estimate for %d thread(s) from %.1f W to %.1f W: %+.0f %% error, which is why shared-host energy is an estimate only",
					r.Threads, a.AttrW, r.AttrW, 100*(ratio-1))
			}
		}
	}
	return rep
}

// Print writes the table and the verdicts.
func (r Report) Print(w io.Writer) {
	fmt.Fprintf(w, "\nidle baseline %.1f W\n\n", r.BaselineW)
	fmt.Fprintf(w, "%-7s %7s %8s %8s %8s %7s %7s %7s %9s\n", "phase", "threads", "children", "total W", "dyn W", "own %", "other %", "rest %", "billed W")
	for _, x := range r.Rows {
		billed := "n/a"
		if x.Attributed {
			billed = fmt.Sprintf("%.1f", x.AttrW)
		}
		if x.Kind == "idle" || x.Kind == "zero" { // nobody of ours is running: the shares say nothing
			fmt.Fprintf(w, "%-7s %7d %8d %8.1f %8.1f %7s %7s %7s %9s\n", x.Kind, x.Threads, x.Children, x.TotalW, x.DynW, "-", "-", "-", billed)
			continue
		}
		fmt.Fprintf(w, "%-7s %7d %8d %8.1f %8.1f %7.0f %7.0f %7.0f %9s\n", x.Kind, x.Threads, x.Children, x.TotalW, x.DynW, 100*x.ShareOwn, 100*x.ShareOther, 100*x.Residual, billed)
	}
	fmt.Fprintln(w)
	for _, f := range r.Findings {
		tag := "PASS"
		if !f.OK {
			tag = "WARN"
		}
		fmt.Fprintf(w, "%s  %s\n", tag, f.Text)
	}
	if r.Pass() {
		fmt.Fprintln(w, "\nall checks passed")
	} else {
		fmt.Fprintln(w, "\nsome checks did not pass: read the WARN lines before trusting energy figures from this machine")
	}
	fmt.Fprintln(w, "\nD* checks cover the isolated-DUT hardware path (package counters + paired idle baseline).")
	fmt.Fprintln(w, "S* checks cover the shared-host estimate, where a colocated load generator shares the packages.")
	fmt.Fprintln(w, "Neither establishes ABSOLUTE accuracy: synthetic CPU load cannot calibrate a counter.")
	fmt.Fprintln(w, "For absolute accuracy, compare package energy against an external AC meter (README, \"Calibration\").")
}

// ------------------------------------------------------------------ measuring

// Options of Run.
type Options struct {
	Seconds    time.Duration // length of every measured window (default 8 s)
	Warmup     time.Duration // settling time before each window (default 2 s)
	MaxThreads int           // most busy threads; 0 = half of the logical CPUs
	Out        io.Writer     // progress
}

var sink uint64 // keeps the burners' work from being optimised away

// burn starts n goroutines, each on its own OS thread, that spin until stop is called.
func burn(n int) (stop func()) {
	var quit atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread()
			x := uint64(88172645463325252)
			for !quit.Load() {
				for j := 0; j < 1<<20; j++ {
					x ^= x << 13
					x ^= x >> 7
					x ^= x << 17
				}
				atomic.AddUint64(&sink, x)
			}
		}()
	}
	return func() { quit.Store(true); wg.Wait() }
}

// burnChildren starts n shell processes that spin: a second consumer, outside this process.
func burnChildren(ctx context.Context, n int) (pids []int, stop func(), err error) {
	var cmds []*exec.Cmd
	stop = func() {
		for _, c := range cmds {
			_ = c.Process.Kill()
			_, _ = c.Process.Wait()
		}
	}
	for i := 0; i < n; i++ {
		c := exec.CommandContext(ctx, "sh", "-c", "while :; do :; done")
		if err := c.Start(); err != nil {
			stop()
			return nil, func() {}, fmt.Errorf("cannot start a child burner (needs sh): %w", err)
		}
		cmds = append(cmds, c)
		pids = append(pids, c.Process.Pid)
	}
	return pids, stop, nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

type reading struct {
	j          sysmetrics.Reading
	busy       float64
	own, other float64
}

func read(rapl *sysmetrics.RAPL, pids []int) (reading, error) {
	var r reading
	var err error
	if r.j, err = rapl.Read(); err != nil {
		return r, err
	}
	if r.busy, err = sysmetrics.HostBusySeconds(); err != nil {
		return r, err
	}
	if r.own, err = sysmetrics.ProcCPUSeconds(os.Getpid()); err != nil {
		return r, err
	}
	for _, p := range pids {
		c, err := sysmetrics.ProcCPUSeconds(p)
		if err != nil {
			return r, fmt.Errorf("child burner %d: %w", p, err)
		}
		r.other += c
	}
	return r, nil
}

func window(ctx context.Context, rapl *sysmetrics.RAPL, o Options, kind string, threads int, pids []int) (Phase, error) {
	sleep(ctx, o.Warmup)
	a, err := read(rapl, pids)
	if err != nil {
		return Phase{}, err
	}
	t0 := time.Now()
	sleep(ctx, o.Seconds)
	b, err := read(rapl, pids)
	if err != nil {
		return Phase{}, err
	}
	if ctx.Err() != nil {
		return Phase{}, ctx.Err()
	}
	delta, err := rapl.Delta(a.j, b.j)
	if err != nil {
		return Phase{}, err
	}
	seconds := delta.Seconds
	if seconds <= 0 {
		seconds = time.Since(t0).Seconds()
	}
	return Phase{Kind: kind, Threads: threads, Children: len(pids), Seconds: seconds, WindowJ: delta.PackageJ,
		HostBusy: b.busy - a.busy, Own: b.own - a.own, Other: b.other - a.other}, nil
}

// Run measures the phases and returns the evaluated report.
func Run(ctx context.Context, rapl *sysmetrics.RAPL, attr Attribute, o Options) (Report, error) {
	if o.Seconds <= 0 {
		o.Seconds = 8 * time.Second
	}
	if o.Warmup <= 0 {
		o.Warmup = 2 * time.Second
	}
	if o.MaxThreads <= 0 {
		o.MaxThreads = max(runtime.NumCPU()/2, 1)
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	say := func(f string, a ...any) { fmt.Fprintf(o.Out, f+"\n", a...) }

	var phases []Phase
	do := func(kind string, threads, children int) error {
		say("measuring: %s, %d busy thread(s), %d child process(es) ...", kind, threads, children)
		stopThreads := func() {}
		if threads > 0 {
			stopThreads = burn(threads)
		}
		defer stopThreads()
		var pids []int
		if children > 0 {
			p, stop, err := burnChildren(ctx, children)
			if err != nil {
				return err
			}
			defer stop()
			pids = p
		}
		p, err := window(ctx, rapl, o, kind, threads, pids)
		if err != nil {
			return err
		}
		phases = append(phases, p)
		return nil
	}

	for i := 0; i < 3; i++ {
		if err := do("idle", 0, 0); err != nil {
			return Report{}, err
		}
	}
	if err := do("zero", 0, 0); err != nil {
		return Report{}, err
	}
	if o.MaxThreads > runtime.NumCPU() {
		o.MaxThreads = runtime.NumCPU()
	}
	loads := map[int]bool{}
	for k := 1; k <= o.MaxThreads; k *= 2 {
		loads[k] = true
	}
	loads[o.MaxThreads] = true
	shared := max(o.MaxThreads/2, 1)
	loads[shared] = true
	var ks []int
	for k := range loads {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	for _, k := range ks {
		if err := do("alone", k, 0); err != nil {
			return Report{}, err
		}
	}
	if 2*shared <= runtime.NumCPU() {
		if err := do("shared", shared, shared); err != nil {
			return Report{}, err
		}
	} else {
		// two consumers can only be told apart when there is a spare CPU for each; on fewer CPUs they would
		// slow each other down and the "unchanged by a neighbour" check would blame the attribution for it
		say("skipping the shared phase: it needs %d logical CPUs, this host has %d", 2*shared, runtime.NumCPU())
	}
	return Evaluate(phases, attr), nil
}
