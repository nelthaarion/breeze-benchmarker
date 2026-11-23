package runner

import (
	"context"
	"sort"
	"time"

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

// sampler is the independent witness: it reads the SUT's cgroup, the host's energy counters, the
// runtime's allocation counters and PostgreSQL's statement statistics while Zrk runs, entirely
// outside the load generator. Readings are interpolated to Zrk's measured window afterwards.
type sampler struct {
	cpu, mem, energy, allocs, allocBytes series
	busy                                 series // cumulative CPU seconds the whole host spent working (/proc/stat)
	dbcpu                                series // cumulative CPU seconds of the PostgreSQL container (ORM runs)
	db                                   []dbSnap
}

// dbContainer finds PostgreSQL's container once; the energy of a database-backed implementation includes it.
func (r *Runner) dbContainer(ctx context.Context) string {
	if r.dbCont == "" && r.D != nil {
		r.dbCont = r.D.FindContainer(ctx, "postgres")
	}
	return r.dbCont
}

// startSampler returns a stop function that ends sampling and hands back the readings. It takes the moment the
// load ended (Zrk's exit), which is what the last database reading is labelled with.
func (r *Runner) startSampler(ctx context.Context, cname, statsAddr string, withDB bool) func(end time.Time) *sampler {
	sctx, cancel := context.WithCancel(ctx)
	s := &sampler{}
	dbName := ""
	if withDB {
		dbName = r.dbContainer(ctx)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var prev []uint64
		var joules float64
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-sctx.Done():
				return
			case <-tick.C:
			}
			now := time.Now()
			if st, err := r.D.Stat(sctx, cname); err == nil {
				s.cpu.add(now, float64(st.CPUNanos)/1e9)
				s.mem.add(now, float64(st.MemBytes))
			}
			if b, err := sysmetrics.HostBusySeconds(); err == nil {
				s.busy.add(now, b)
			}
			if dbName != "" {
				if st, err := r.D.Stat(sctx, dbName); err == nil {
					s.dbcpu.add(now, float64(st.CPUNanos)/1e9)
				}
			}
			if r.RAPL != nil {
				if e, err := r.RAPL.Read(); err == nil {
					if prev != nil {
						joules += r.RAPL.Joules(prev, e) // cumulative, wrap-safe
					}
					prev = e
					s.energy.add(now, joules)
				}
			}
			if n%4 == 0 { // once per second
				if a, err := fetchAlloc(sctx, statsAddr); err == nil {
					s.allocs.add(now, float64(a.Allocs))
					s.allocBytes.add(now, float64(a.Bytes))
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
