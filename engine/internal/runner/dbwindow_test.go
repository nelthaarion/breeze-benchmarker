package runner

import (
	"math"
	"testing"
	"time"

	"benchplatform/internal/sqlaudit"
)

func TestReadTimePrefersTheServersClockWhenPlausible(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	end := start.Add(400 * time.Millisecond)
	server := start.Add(300 * time.Millisecond)
	if got := readTime(server, start, end); !got.Equal(server) {
		t.Fatalf("a stamp inside the call is used as it is, got %v", got)
	}
	mid := start.Add(200 * time.Millisecond)
	if got := readTime(time.Time{}, start, end); !got.Equal(mid) {
		t.Fatalf("no stamp: the middle of the call, got %v", got)
	}
	if got := readTime(start.Add(-5*time.Second), start, end); !got.Equal(mid) {
		t.Fatalf("a stamp from a skewed clock is not trusted, got %v", got)
	}
	if got := readTime(end.Add(5*time.Second), start, end); !got.Equal(mid) {
		t.Fatalf("a stamp from a skewed clock is not trusted, got %v", got)
	}
}

// A steady 3000 statements/s for 30 s, Zrk measurement window being the last 20 s after a separate warm-up. The database is read once per
// second. With every reading labelled with the moment it was read (the server's clock) and the last one with the
// end of the load, the window holds exactly what was executed. With the labelling the sampler used before, the
// ticks were stamped 0.45 s before the server read them and the last reading was stamped when its call returned.
func TestDatabaseWindowIsExactWhenReadingsCarryTheirTrueTime(t *testing.T) {
	const rate = 3000.0
	t0 := time.Unix(1_700_000_000, 0)
	loadEnd := t0.Add(30 * time.Second)
	w0, w1 := t0.Add(10*time.Second), loadEnd
	callsAt := func(at time.Time) int64 {
		return int64(rate * math.Min(at.Sub(t0).Seconds(), loadEnd.Sub(t0).Seconds()))
	}
	snap := func(label, read time.Time) dbSnap {
		return dbSnap{label, []sqlaudit.Stmt{{QueryID: "q", Query: "SELECT 1", Calls: callsAt(read)}}}
	}
	count := func(snaps []dbSnap) float64 {
		var n int64
		for _, d := range windowDeltas(snaps, w0, w1) {
			n += d.Calls
		}
		return float64(n)
	}
	want := rate * w1.Sub(w0).Seconds()
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

	var good, old []dbSnap
	for s := 0.3; s < 30; s++ {
		good = append(good, snap(at(s), at(s)))
		old = append(old, snap(at(s-0.45), at(s)))
	}
	good = append(good, snap(loadEnd, loadEnd.Add(700*time.Millisecond)))                         // read after the end, labelled with it
	old = append(old, snap(loadEnd.Add(900*time.Millisecond), loadEnd.Add(700*time.Millisecond))) // labelled when the call returned

	if got := count(good); math.Abs(got-want) > 5 {
		t.Fatalf("true timestamps: window holds %.0f statements, executed %.0f", got, want)
	}
	lost := (want - count(old)) / want
	if lost < 0.01 {
		t.Fatalf("the old labelling should lose >= 1 %% of the window (that is the shortfall that failed the audit), lost %.2f %%", 100*lost)
	}
	t.Logf("old labelling lost %.2f %% of the window; true timestamps lose none", 100*lost)
}
