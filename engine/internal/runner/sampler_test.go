package runner

import (
	"math"
	"testing"
	"time"

	"benchplatform/internal/sqlaudit"
)

func TestSeriesInterpolation(t *testing.T) {
	t0 := time.Unix(1000, 0)
	var s series
	for i := 0; i <= 10; i++ { // cumulative CPU seconds growing 2 per second
		s.add(t0.Add(time.Duration(i)*time.Second), float64(2*i))
	}
	if v, _ := s.at(t0.Add(2500 * time.Millisecond)); math.Abs(v-5) > 1e-9 {
		t.Fatalf("interpolated %v, want 5", v)
	}
	if v, _ := s.at(t0.Add(-time.Hour)); v != 0 {
		t.Fatal("clamp before start")
	}
	if v, _ := s.at(t0.Add(time.Hour)); v != 20 {
		t.Fatal("clamp after end")
	}
	if _, ok := (series{}).at(t0); ok {
		t.Fatal("empty series has no value")
	}
	if got := s.within(t0.Add(2*time.Second), t0.Add(4*time.Second)); len(got) != 3 {
		t.Fatalf("within = %v", got)
	}
}

func TestWindowDeltasIgnoreCalibrationTraffic(t *testing.T) {
	t0 := time.Unix(2000, 0)
	snap := func(sec int, calls int64) dbSnap {
		return dbSnap{t0.Add(time.Duration(sec) * time.Second), []sqlaudit.Stmt{{QueryID: "q", Query: "SELECT 1", Calls: calls, Rows: calls}}}
	}
	// 1000 calls/s, the measured load window spans seconds 10..20 after the separate warm-up
	var snaps []dbSnap
	for s := 0; s <= 20; s++ {
		snaps = append(snaps, snap(s, int64(1000*s)))
	}
	d := windowDeltas(snaps, t0.Add(10*time.Second), t0.Add(20*time.Second))
	if len(d) != 1 || d[0].Calls != 10000 {
		t.Fatalf("%+v", d)
	}
	d = windowDeltas(snaps, t0.Add(10500*time.Millisecond), t0.Add(20*time.Second))
	if len(d) != 1 || d[0].Calls != 9500 {
		t.Fatalf("interpolated start: %+v", d)
	}
}
