package runner

import (
	"context"
	"sort"
	"time"

	"benchplatform/internal/dut"
	"benchplatform/internal/sqlaudit"
	"benchplatform/internal/sysmetrics"
)

type point struct {
	t time.Time
	v float64
}

// series is a time-ordered list of cumulative (or instantaneous) readings.
type series []point

func (s *series) add(t time.Time, v float64) { *s = append(*s, point{t, v}) }

// at returns the value at t by linear interpolation (clamped to the first/last reading).
func (s series) at(t time.Time) (float64, bool) {
	n := len(s)
	if n == 0 {
		return 0, false
	}
	if !t.After(s[0].t) {
		return s[0].v, true
	}
	if !t.Before(s[n-1].t) {
		return s[n-1].v, true
	}
	i := sort.Search(n, func(i int) bool { return !s[i].t.Before(t) }) // first reading at/after t
	a, b := s[i-1], s[i]
	span := b.t.Sub(a.t).Seconds()
	if span <= 0 {
		return b.v, true
	}
	return a.v + (b.v-a.v)*t.Sub(a.t).Seconds()/span, true
}

// within returns the readings whose timestamp lies in [t0, t1].
func (s series) within(t0, t1 time.Time) []float64 {
	var out []float64
	for _, p := range s {
		if !p.t.Before(t0) && !p.t.After(t1) {
			out = append(out, p.v)
		}
	}
	return out
}

type dbSnap struct {
	t     time.Time
	stmts []sqlaudit.Stmt
}

// sampler is the independent witness: while the load runs it reads the device under test - the
// SUT's cgroup, PostgreSQL's cgroup, the DUT's CPU activity and its hardware energy counters -
// entirely outside the load generator, through dut.Source.
//
// Energy is handled differently from everything else. CPU and memory series are interpolated to the
// load generator's window, which is fine for a rate. Energy is a COUNTER, and interpolating a
// counter invents joules that were never measured. So the raw readings are kept and the energy of a
// window is the difference between two readings that actually happened, over the duration that
// actually separated them (from the DUT's own monotonic clock).
type sampler struct {
	cpu, mem, allocs, allocBytes series
	dbcpu                        series // cumulative CPU seconds of the PostgreSQL container (ORM runs)
	db                           []dbSnap

	raw     []dut.Sample // every DUT reading, in order, including the bracketing ones
	info    dut.HostInfo
	errors  []string
	targets dut.Targets
	dbRequired bool // ORM measurement: PostgreSQL must be present and sampled on both sides
}

// energyWindow returns the two readings that enclose [w0, w1]: the last one at or before w0 and the
// first one at or after w1. Using enclosing (rather than interpolated) readings means the reported
// energy was physically measured; the window is at most one sampling interval longer than the load
// generator's, which the window-alignment check quantifies.
func (s *sampler) energyWindow(w0, w1 time.Time) (dut.Sample, dut.Sample, bool) {
	var before, after dut.Sample
	haveBefore, haveAfter := false, false
	for _, x := range s.raw {
		if x.Energy == nil || x.ClockUncertaintyNS > int64(dut.MaxClockUncertainty) {
			continue
		}
		if !x.Wall.After(w0) {
			before, haveBefore = x, true // last measured sample at or before the start
		}
		if !haveAfter && !x.Wall.Before(w1) {
			after, haveAfter = x, true // first measured sample at or after the end
		}
	}
	// Never fall back to an unbracketed first/last sample. Doing so silently changes the measured
	// interval, and a plausible-looking joule value can then be assigned to the wrong workload.
	if !haveBefore || !haveAfter || !after.Wall.After(before.Wall) || after.MonoNS <= before.MonoNS {
		return dut.Sample{}, dut.Sample{}, false
	}
	return before, after, true
}

// energySpan returns the first and last usable energy readings the sampler took, regardless of where
// the measured window lies. When the readings exist but do not bracket the window, their span says
// how much of the window was actually covered, which is the number the failure reason must report.
func (s *sampler) energySpan() (dut.Sample, dut.Sample, bool) {
        var first, last dut.Sample
        have := false
        for _, x := range s.raw {
                if x.Energy == nil || x.ClockUncertaintyNS > int64(dut.MaxClockUncertainty) {
                        continue
                }
                if !have {
                        first = x
                        have = true
                }
                last = x
        }
        return first, last, have && last.MonoNS > first.MonoNS
}

// throttleDelta is the SUT cgroup throttling that happened between two readings enclosing the window.
func (s *sampler) throttleDelta(w0, w1 time.Time) (periods uint64, seconds float64, ok bool) {
	var before, after *dut.Sample
	for i := range s.raw {
		x := &s.raw[i]
		if !x.Wall.After(w0) {
			before = x // last sample at or before workload start
		}
		if after == nil && !x.Wall.Before(w1) {
			after = x // first sample at or after workload end
		}
	}
	if before == nil || after == nil || before.SUT == nil || after.SUT == nil {
		return 0, 0, false
	}
	add := func(a, b sysmetrics.CPUStat) (uint64, uint64, bool) {
		if b.NrThrottled < a.NrThrottled || b.ThrottledUsec < a.ThrottledUsec {
			return 0, 0, false
		}
		return b.NrThrottled - a.NrThrottled, b.ThrottledUsec - a.ThrottledUsec, true
	}
	p, u, ok := add(before.SUT.CPU, after.SUT.CPU)
	if !ok {
		return 0, 0, false
	}
	// ORM requests include PostgreSQL in the measured workload. Its cgroup must therefore be
	// bracketed too; missing DB throttle counters are not interpreted as zero.
	if s.dbRequired {
		if s.targets.DB == "" || before.DB == nil || after.DB == nil {
			return 0, 0, false
		}
		dp, du, ok := add(before.DB.CPU, after.DB.CPU)
		if !ok {
			return 0, 0, false
		}
		p += dp
		u += du
	}
	return p, float64(u) / 1e6, true
}

// hostBusyDelta returns the DUT's busy-CPU counter delta over samples that strictly enclose the
// workload. It uses the DUT monotonic clock for the sample span and never treats a failed /proc/stat
// read as a valid zero.
func (s *sampler) hostBusyDelta(w0, w1 time.Time) (delta, seconds float64, ok bool) {
	var before, after *dut.Sample
	for i := range s.raw {
		x := &s.raw[i]
		if x.HostBusyErr != "" || x.MonoNS <= 0 {
			continue
		}
		if !x.Wall.After(w0) {
			before = x
		}
		if after == nil && !x.Wall.Before(w1) {
			after = x
		}
	}
	if before == nil || after == nil || after.HostBusySeconds < before.HostBusySeconds || after.MonoNS <= before.MonoNS {
		return 0, 0, false
	}
	seconds = float64(after.MonoNS-before.MonoNS) / 1e9
	if seconds <= 0 {
		return 0, 0, false
	}
	return after.HostBusySeconds - before.HostBusySeconds, seconds, true
}



// cpuTimeDelta returns the SUT cgroup's user and system CPU seconds between readings that enclose
// the measured window. These are diagnostics alongside total CPU time, not energy estimates.
func (s *sampler) cpuTimeDelta(w0, w1 time.Time) (user, system float64, ok bool) {
	var before, after *dut.Sample
	for i := range s.raw {
		x := &s.raw[i]
		if !x.Wall.After(w0) {
			before = x
		}
		if after == nil && !x.Wall.Before(w1) {
			after = x
		}
	}
	if before == nil || after == nil || before.SUT == nil || after.SUT == nil {
		return 0, 0, false
	}
	a, b := before.SUT.CPU, after.SUT.CPU
	if b.UserUsec < a.UserUsec || b.SystemUsec < a.SystemUsec {
		return 0, 0, false
	}
	return float64(b.UserUsec-a.UserUsec) / 1e6, float64(b.SystemUsec-a.SystemUsec) / 1e6, true
}

// procsPeak is the largest process count observed in the SUT's cgroup sub-tree.
func (s *sampler) procsPeak() int {
	n := 0
	for _, x := range s.raw {
		if x.SUT != nil && x.SUT.Procs > n {
			n = x.SUT.Procs
		}
	}
	return n
}

// dbContainer finds PostgreSQL's container once; for ORM runs its CPU time is part of the diagnostics.
func (r *Runner) dbContainer(ctx context.Context) string {
	if r.dbCont == "" && r.D != nil {
		r.dbCont = r.D.FindContainer(ctx, "postgres")
	}
	return r.dbCont
}

// record folds one DUT reading into the series.
func (s *sampler) record(x dut.Sample) {
	s.raw = append(s.raw, x)
	if x.SUT != nil {
		s.cpu.add(x.Wall, x.SUT.CPUSeconds())
		s.mem.add(x.Wall, float64(x.SUT.WorkingSetBytes()))
	}
	if x.DB != nil {
		s.dbcpu.add(x.Wall, x.DB.CPUSeconds())
	}
}

// startSampler begins sampling the DUT and returns a stop function that ends it and hands back the
// readings. It takes one reading immediately, so the measured window is bracketed by readings that
// exist rather than by an extrapolation, and the stop function takes a final one for the same reason.
func (r *Runner) startSampler(ctx context.Context, cname, statsAddr string, withDB bool) func(end time.Time) *sampler {
	sctx, cancel := context.WithCancel(ctx)
	s := &sampler{}
	dbName := ""
	if withDB {
		dbName = r.dbContainer(ctx)
	}
	s.targets = dut.Targets{SUT: cname, DB: dbName}
	s.dbRequired = withDB
	if r.DUT != nil {
		s.info, _ = r.DUT.Host(ctx)
		if x, err := r.DUT.Sample(sctx, s.targets); err == nil {
			s.record(x)
		} else {
			s.errors = append(s.errors, err.Error())
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-sctx.Done():
				return
			case <-tick.C:
			}
			if r.DUT != nil {
				if x, err := r.DUT.Sample(sctx, s.targets); err == nil {
					s.record(x)
				} else if sctx.Err() == nil && len(s.errors) < 8 {
					s.errors = append(s.errors, err.Error())
				}
			}
			if n%4 == 0 { // once per second
				if a, err := fetchAlloc(sctx, statsAddr); err == nil {
					s.allocs.add(time.Now(), float64(a.Allocs))
					s.allocBytes.add(time.Now(), float64(a.Bytes))
				}
				if withDB && r.DB != nil {
					c0 := time.Now()
					if st, at, err := r.DB.SnapshotAt(sctx); err == nil {
						s.db = append(s.db, dbSnap{readTime(at, c0, time.Now()), st})
					}
				}
			}
		}
	}()
	return func(end time.Time) *sampler {
		cancel()
		<-done
		// One final reading after the load has stopped, so the measured window is enclosed by real
		// readings on both sides. It must not be taken through the cancelled context.
		if r.DUT != nil {
			fctx, fcancel := context.WithTimeout(context.Background(), 10*time.Second)
			if x, err := r.DUT.Sample(fctx, s.targets); err == nil {
				s.record(x)
			}
			fcancel()
		}
		// The database counters are read once per second, so the last reading can be up to a second older than
		// the end of the recorded window and the window would miss that much traffic (a ~5% shortfall that looked
		// like "queries skipped"). One more reading right after the run covers the end of the window. Statements
		// stop being executed when the load ends, so those counters ARE the counters of that moment: the reading
		// is labelled with it, not with the time the call happened to finish. Readings after it carry nothing new
		// and are dropped, which also keeps the series in order. (Labelling with the end of the call put the
		// window's end up to a second late and, interpolated against the last reading, lost another ~1-2 %.)
		if withDB && r.DB != nil {
			if end.IsZero() {
				end = time.Now()
			}
			fctx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
			if st, _, err := r.DB.SnapshotAt(fctx); err == nil {
				kept := s.db[:0]
				for _, x := range s.db {
					if x.t.Before(end) {
						kept = append(kept, x)
					}
				}
				s.db = append(kept, dbSnap{end, st})
			}
			fcancel()
		}
		return s
	}
}

// readTime is the moment a database reading happened: the database server's own clock when it is plausible (it
// must fall inside the call, give or take a second), otherwise the middle of the call. The runner and the
// database share one machine and one clock; a client that stamps a reading with the start of its tick is early
// by everything the tick did before the server answered (0.2-0.5 s under Docker Desktop).
func readTime(server, start, end time.Time) time.Time {
	mid := start.Add(end.Sub(start) / 2)
	if server.IsZero() || server.Before(start.Add(-time.Second)) || server.After(end.Add(time.Second)) {
		return mid
	}
	return server
}

// dbAt interpolates the cumulative per-statement counters at time t.
func dbAt(snaps []dbSnap, t time.Time) map[string]sqlaudit.Stmt {
	out := map[string]sqlaudit.Stmt{}
	n := len(snaps)
	if n == 0 {
		return out
	}
	if !t.After(snaps[0].t) {
		for _, s := range snaps[0].stmts {
			out[s.QueryID] = s
		}
		return out
	}
	if !t.Before(snaps[n-1].t) {
		for _, s := range snaps[n-1].stmts {
			out[s.QueryID] = s
		}
		return out
	}
	i := sort.Search(n, func(i int) bool { return !snaps[i].t.Before(t) })
	a, b := snaps[i-1], snaps[i]
	frac := t.Sub(a.t).Seconds() / b.t.Sub(a.t).Seconds()
	prev := map[string]sqlaudit.Stmt{}
	for _, s := range a.stmts {
		prev[s.QueryID] = s
	}
	for _, s := range b.stmts {
		p := prev[s.QueryID]
		out[s.QueryID] = sqlaudit.Stmt{QueryID: s.QueryID, Query: s.Query,
			Calls: p.Calls + int64(float64(s.Calls-p.Calls)*frac+0.5),
			Rows:  p.Rows + int64(float64(s.Rows-p.Rows)*frac+0.5)}
	}
	return out
}

// windowDeltas returns the statement activity between t0 and t1.
func windowDeltas(snaps []dbSnap, t0, t1 time.Time) []sqlaudit.Delta {
	a, b := dbAt(snaps, t0), dbAt(snaps, t1)
	var out []sqlaudit.Delta
	for id, s := range b {
		if d := s.Calls - a[id].Calls; d > 0 {
			out = append(out, sqlaudit.Delta{Query: s.Query, Calls: d, Rows: s.Rows - a[id].Rows})
		}
	}
	return out
}
