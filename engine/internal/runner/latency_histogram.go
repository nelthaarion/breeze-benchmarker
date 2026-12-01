package runner

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"benchplatform/internal/model"
)

const (
	zrkHistogramFormat  = "hdr-v2-base64"
	ormHistogramFormat  = "orm-geometric-1pct-v1"
	ormHistogramBuckets = 2048
)

var pooledLatencyKeys = []string{model.MLatAvg, model.MLatP50, model.MLatP90, model.MLatP95, model.MLatP99, model.MLatP999}

// pooledLatency combines the complete distributions from every measured round. It deliberately
// does not average round percentiles: quantiles are nonlinear, so the median of two p99 values is
// not the p99 of the combined requests.
func pooledLatency(rounds []model.RoundResult) (map[string]float64, int64, error) {
	if len(rounds) == 0 {
		return nil, 0, errors.New("no measured rounds")
	}
	format := rounds[0].LatencyHistogramFormat
	if format == zrkHistogramFormat {
		var merged *hdrhistogram.Histogram
		for i, round := range rounds {
			if round.LatencyHistogramFormat != format || round.LatencyHistogram == "" {
				return nil, 0, fmt.Errorf("round %d has a missing or incompatible ZRK histogram", round.Round)
			}
			h, err := hdrhistogram.Decode([]byte(round.LatencyHistogram))
			if err != nil {
				return nil, 0, fmt.Errorf("decode ZRK HdrHistogram round %d: %w", round.Round, err)
			}
			if h.TotalCount() <= 0 {
				return nil, 0, fmt.Errorf("ZRK HdrHistogram round %d is empty", round.Round)
			}
			if round.LatencySamples > 0 && h.TotalCount() != round.LatencySamples {
				return nil, 0, fmt.Errorf("ZRK HdrHistogram round %d contains %d samples; summary reports %d requests", round.Round, h.TotalCount(), round.LatencySamples)
			}
			if i == 0 {
				merged = h
				continue
			}
			if dropped := merged.Merge(h); dropped != 0 {
				return nil, 0, fmt.Errorf("ZRK HdrHistogram merge dropped %d samples", dropped)
			}
		}
		count := merged.TotalCount()
		if count <= 0 {
			return nil, 0, errors.New("merged ZRK HdrHistogram is empty")
		}
		return map[string]float64{
			model.MLatAvg:  merged.Mean() / 1000,
			model.MLatP50:  float64(merged.ValueAtQuantile(50)) / 1000,
			model.MLatP90:  float64(merged.ValueAtQuantile(90)) / 1000,
			model.MLatP95:  float64(merged.ValueAtQuantile(95)) / 1000,
			model.MLatP99:  float64(merged.ValueAtQuantile(99)) / 1000,
			model.MLatP999: float64(merged.ValueAtQuantile(99.9)) / 1000,
		}, count, nil
	}

	if format != ormHistogramFormat {
		return nil, 0, fmt.Errorf("unsupported latency histogram format %q", format)
	}
	var bins [ormHistogramBuckets]uint64
	var count uint64
	var weightedMeanUS float64
	for _, round := range rounds {
		if round.LatencyHistogramFormat != format || round.LatencyHistogram == "" {
			return nil, 0, fmt.Errorf("round %d has a missing or incompatible ORM histogram", round.Round)
		}
		encoded, err := base64.StdEncoding.DecodeString(round.LatencyHistogram)
		if err != nil {
			return nil, 0, fmt.Errorf("decode ORM histogram round %d: %w", round.Round, err)
		}
		if len(encoded) != ormHistogramBuckets*8 {
			return nil, 0, fmt.Errorf("ORM histogram round %d has %d bytes; want %d", round.Round, len(encoded), ormHistogramBuckets*8)
		}
		roundCount := uint64(0)
		for i := 0; i < ormHistogramBuckets; i++ {
			v := binary.LittleEndian.Uint64(encoded[i*8 : (i+1)*8])
			if math.MaxUint64-bins[i] < v || math.MaxUint64-roundCount < v {
				return nil, 0, errors.New("ORM histogram count overflow")
			}
			bins[i] += v
			roundCount += v
		}
		expected := round.LatencySamples
		if expected < 0 || uint64(expected) != roundCount {
			return nil, 0, fmt.Errorf("ORM histogram round %d contains %d samples; timed operations=%d", round.Round, roundCount, expected)
		}
		if math.MaxUint64-count < roundCount {
			return nil, 0, errors.New("ORM histogram total count overflow")
		}
		count += roundCount
		if roundCount > 0 {
			if metric, ok := round.Metrics[model.MLatAvg]; ok && metric.Value != nil && metric.Available {
				weightedMeanUS += *metric.Value * 1000 * float64(roundCount)
			} else {
				return nil, 0, fmt.Errorf("ORM round %d has no mean latency for weighting", round.Round)
			}
		}
	}
	if count == 0 {
		return nil, 0, errors.New("merged ORM histogram is empty")
	}
	percentile := func(p float64) float64 {
		// rank = round(p*count), at least 1: the definition of HdrHistogram, which produces the framework
		// suite's percentiles. The ORM drivers use the same rule, so a pooled ORM p90 and a pooled
		// framework p90 are the same statistic.
		rank := uint64(math.Floor(p*float64(count) + 0.5))
		if rank < 1 {
			rank = 1
		}
		var seen uint64
		for i, n := range bins {
			seen += n
			if seen >= rank {
				return math.Pow(1.01, float64(i)) / 1000
			}
		}
		return 0
	}
	return map[string]float64{
		model.MLatAvg:  weightedMeanUS / float64(count) / 1000,
		model.MLatP50:  percentile(.50),
		model.MLatP90:  percentile(.90),
		model.MLatP95:  percentile(.95),
		model.MLatP99:  percentile(.99),
		model.MLatP999: percentile(.999),
	}, int64(count), nil
}
