// Package stats holds the small amount of statistics the platform needs.
package stats

import (
	"math"
	"sort"
)

// Summary aggregates one metric over independent benchmark rounds.
type Summary struct {
	N        int     `json:"n"`
	Mean     float64 `json:"mean"`
	Median   float64 `json:"median"`
	StdDev   float64 `json:"stddev"`
	Min      float64 `json:"min"`
	Max      float64 `json:"max"`
	CI95Low  float64 `json:"ci95_low"`
	CI95High float64 `json:"ci95_high"`
	CV       float64 `json:"cv"` // coefficient of variation (stddev/mean); high values mean a noisy result
}

// Two-sided 95% Student-t critical values for df = 1..30.
var tCrit = [...]float64{12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228,
	2.201, 2.179, 2.160, 2.145, 2.131, 2.120, 2.110, 2.101, 2.093, 2.086,
	2.080, 2.074, 2.069, 2.064, 2.060, 2.056, 2.052, 2.048, 2.045, 2.042}

func tValue(df int) float64 {
	if df < 1 {
		return 0
	}
	if df > len(tCrit) {
		return 1.96
	}
	return tCrit[df-1]
}

// Summarize computes descriptive statistics. With a single sample the CI collapses to the value.
func Summarize(xs []float64) Summary {
	n := len(xs)
	if n == 0 {
		return Summary{}
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	var sum float64
	for _, x := range s {
		sum += x
	}
	mean := sum / float64(n)
	med := s[n/2]
	if n%2 == 0 {
		med = (s[n/2-1] + s[n/2]) / 2
	}
	var sd float64
	if n > 1 {
		var ss float64
		for _, x := range s {
			ss += (x - mean) * (x - mean)
		}
		sd = math.Sqrt(ss / float64(n-1))
	}
	half := 0.0
	if n > 1 {
		half = tValue(n-1) * sd / math.Sqrt(float64(n))
	}
	cv := 0.0
	if mean != 0 {
		cv = sd / math.Abs(mean)
	}
	return Summary{N: n, Mean: mean, Median: med, StdDev: sd, Min: s[0], Max: s[n-1],
		CI95Low: mean - half, CI95High: mean + half, CV: cv}
}

// Percentile returns the nearest-rank percentile of an ascending-sorted slice.
func Percentile(sorted []uint32, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	rank := int(math.Ceil(p / 100 * float64(n)))
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return float64(sorted[rank-1])
}
