package runner

import (
	"encoding/base64"
	"math"
	"testing"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"benchplatform/internal/model"
)

func encodedZRKHistogram(t *testing.T, values ...int64) string {
	t.Helper()
	h := hdrhistogram.New(1, 60_000_000, 3)
	for _, value := range values {
		if err := h.RecordValue(value); err != nil {
			t.Fatalf("RecordValue(%d): %v", value, err)
		}
	}
	encoded, err := h.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	return string(encoded)
}

func TestPooledLatencyMergesZRKHistogramsBeforeComputingPercentiles(t *testing.T) {
	firstValues := []int64{1_000, 2_000, 3_000, 4_000}
	secondValues := []int64{50_000, 60_000, 70_000, 80_000}
	rounds := []model.RoundResult{
		{Round: 1, LatencyHistogram: encodedZRKHistogram(t, firstValues...), LatencyHistogramFormat: zrkHistogramFormat, LatencySamples: int64(len(firstValues))},
		{Round: 2, LatencyHistogram: encodedZRKHistogram(t, secondValues...), LatencyHistogramFormat: zrkHistogramFormat, LatencySamples: int64(len(secondValues))},
	}

	got, samples, err := pooledLatency(rounds)
	if err != nil {
		t.Fatalf("pooledLatency: %v", err)
	}
	if samples != 8 {
		t.Fatalf("pooled sample count = %d, want 8", samples)
	}

	wantHistogram := hdrhistogram.New(1, 60_000_000, 3)
	for _, value := range append(append([]int64(nil), firstValues...), secondValues...) {
		if err := wantHistogram.RecordValue(value); err != nil {
			t.Fatalf("record expected value: %v", err)
		}
	}
	for key, quantile := range map[string]float64{
		model.MLatP50:  50,
		model.MLatP90:  90,
		model.MLatP95:  95,
		model.MLatP99:  99,
		model.MLatP999: 99.9,
	} {
		want := float64(wantHistogram.ValueAtQuantile(quantile)) / 1000
		if math.Abs(got[key]-want) > 1e-9 {
			t.Errorf("%s = %.6f ms, want merged-HDR %.6f ms", key, got[key], want)
		}
	}
	wantMean := wantHistogram.Mean() / 1000
	if math.Abs(got[model.MLatAvg]-wantMean) > 1e-9 {
		t.Errorf("mean = %.6f ms, want merged-HDR %.6f ms", got[model.MLatAvg], wantMean)
	}

	// The pooled median is computed from all eight values. It must not be the
	// arithmetic mean of the two independently reported round medians.
	first := hdrhistogram.New(1, 60_000_000, 3)
	second := hdrhistogram.New(1, 60_000_000, 3)
	for _, value := range firstValues {
		_ = first.RecordValue(value)
	}
	for _, value := range secondValues {
		_ = second.RecordValue(value)
	}
	meanOfRoundP50s := (float64(first.ValueAtQuantile(50)) + float64(second.ValueAtQuantile(50))) / 2 / 1000
	if got[model.MLatP50] == meanOfRoundP50s {
		t.Fatalf("pooled P50 was incorrectly calculated as the mean of round P50s: %.3f ms", got[model.MLatP50])
	}
}

func TestPooledLatencyRejectsZRKHistogramSampleCountMismatch(t *testing.T) {
	_, _, err := pooledLatency([]model.RoundResult{{
		Round: 1, LatencyHistogram: encodedZRKHistogram(t, 1000, 2000, 3000),
		LatencyHistogramFormat: zrkHistogramFormat, LatencySamples: 4,
	}})
	if err == nil {
		t.Fatal("expected histogram/request count mismatch to be rejected")
	}
}

func TestPooledLatencyIsUnavailableWhenDirectORMMissesOfferedRamp(t *testing.T) {
	first := model.RoundResult{Round: 1, LatencyHistogram: base64.StdEncoding.EncodeToString(make([]byte, ormHistogramBuckets*8)), LatencyHistogramFormat: ormHistogramFormat, LatencySamples: 0, LoadgenRateRatio: .95}
	second := model.RoundResult{Round: 2, LatencyHistogram: first.LatencyHistogram, LatencyHistogramFormat: ormHistogramFormat, LatencySamples: 0, LoadgenRateRatio: .96}
	level := levelOf("ramp", 0, 2550, []model.RoundResult{first, second})
	if !level.Saturated {
		t.Fatal("direct ORM under-delivery must mark the ramp saturated")
	}
	if level.LoadgenBound {
		t.Fatal("direct ORM must not claim an independent external load-generator CPU bound")
	}
	if got := level.Aggregate[model.MLatP50]; got.PooledValue != nil || got.PooledReason == "" {
		t.Fatalf("latency must be unavailable when the direct schedule was missed: %+v", got)
	}
}
