package stats

import (
	"math"
	"testing"
)

func TestPercentileNearestRank(t *testing.T) {
	xs := make([]uint32, 100)
	for i := range xs {
		xs[i] = uint32(i + 1)
	}
	for p, want := range map[float64]float64{50: 50, 95: 95, 99: 99, 100: 100, 0: 1} {
		if got := Percentile(xs, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("empty slice should yield 0")
	}
}

func TestSummarize(t *testing.T) {
	s := Summarize([]float64{1, 2, 3, 4, 5})
	if s.N != 5 || s.Mean != 3 || s.Median != 3 || s.Min != 1 || s.Max != 5 {
		t.Fatalf("unexpected summary %+v", s)
	}
	if math.Abs(s.StdDev-1.5811) > 0.001 {
		t.Errorf("stddev = %v", s.StdDev)
	}
	// half-width = t(4)=2.776 * 1.5811 / sqrt(5) = 1.963
	if math.Abs((s.CI95High-s.CI95Low)/2-1.963) > 0.01 {
		t.Errorf("CI half-width = %v", (s.CI95High-s.CI95Low)/2)
	}
}

func TestSummarizeEvenAndSingle(t *testing.T) {
	if got := Summarize([]float64{1, 2, 3, 10}).Median; got != 2.5 {
		t.Errorf("median = %v", got)
	}
	one := Summarize([]float64{7})
	if one.StdDev != 0 || one.CI95Low != 7 || one.CI95High != 7 {
		t.Errorf("single sample: %+v", one)
	}
}
