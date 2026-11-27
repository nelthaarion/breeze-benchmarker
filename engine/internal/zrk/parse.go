package zrk

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Result is the machine-readable summary emitted by Zrk. Latencies are in microseconds.
// They are coordinated-omission corrected for scheduled (-R) runs; --closed is deliberately
// marked uncorrected because that mode has no offered schedule to correct against.
type Result struct {
	Raw                                  string
	Requests                             int64
	NonOK                                int64
	Bytes                                int64
	Connect                              int64
	Read                                 int64
	Write                                int64
	Timeout                              int64
	Deadline                             int64
	DurationUS                           int64
	RPS                                  float64
	RateRatio                            float64
	ErrorRate                            float64
	HasErrorRate                         bool
	MaxScheduleLagUS                     float64
	WorkloadShare                        float64
	MinUS                                float64
	MaxUS                                float64
	MeanUS                               float64
	StdevUS                              float64
	P50, P75, P90, P95, P99, P999, P9999 float64
	Corrected                            bool
	CPUSeconds                           float64
}

func (r Result) SocketErrors() int64 { return r.Connect + r.Read + r.Write + r.Timeout + r.Deadline }
func (r Result) Errors() int64       { return r.NonOK + r.SocketErrors() }

type summary struct {
	ZrkVersion       string           `json:"zrk_version"`
	DurationS        float64          `json:"duration_s"`
	Requests         int64            `json:"requests"`
	Bytes            int64            `json:"bytes"`
	AchievedRate     float64          `json:"achieved_rate"`
	RateRatio        float64          `json:"rate_ratio"`
	ErrorRate        *float64         `json:"error_rate"`
	MaxScheduleLagUS float64          `json:"max_schedule_lag_us"`
	LatencyUS        latencySummary   `json:"latency_us"`
	StatusCodes      map[string]int64 `json:"status_codes"`
	Errors           errorSummary     `json:"errors"`
	Workload         *workloadSummary `json:"workload,omitempty"`
}

type latencySummary struct {
	Min   float64 `json:"min"`
	Mean  float64 `json:"mean"`
	Stdev float64 `json:"stdev"`
	Max   float64 `json:"max"`
	P50   float64 `json:"p50"`
	P75   float64 `json:"p75"`
	P90   float64 `json:"p90"`
	P99   float64 `json:"p99"`
	P999  float64 `json:"p99_9"`
	P9999 float64 `json:"p99_99"`
}

type errorSummary struct {
	Connect   int64 `json:"connect"`
	Read      int64 `json:"read"`
	Write     int64 `json:"write"`
	Timeout   int64 `json:"timeout"`
	Deadline  int64 `json:"deadline"`
	Non2xx3xx int64 `json:"non_2xx_3xx"`
}

type workloadSummary struct {
	ThreadShare float64 `json:"thread_share"`
}

// ParseSummary parses Zrk's documented --format json output. It intentionally does not parse
// human-readable output: the JSON contract is the source of truth for benchmark data.
func ParseSummary(data []byte, corrected bool) (Result, error) {
	var doc summary
	if err := json.Unmarshal(data, &doc); err != nil {
		return Result{}, fmt.Errorf("decode zrk JSON summary: %w", err)
	}
	res := Result{
		Requests: doc.Requests, Bytes: doc.Bytes, DurationUS: int64(math.Round(doc.DurationS * 1e6)),
		RPS: doc.AchievedRate, RateRatio: doc.RateRatio, MaxScheduleLagUS: doc.MaxScheduleLagUS,
		Corrected: corrected,
		Connect:   doc.Errors.Connect, Read: doc.Errors.Read, Write: doc.Errors.Write,
		Timeout: doc.Errors.Timeout, Deadline: doc.Errors.Deadline, NonOK: doc.Errors.Non2xx3xx,
		MinUS: doc.LatencyUS.Min, MaxUS: doc.LatencyUS.Max, MeanUS: doc.LatencyUS.Mean,
		StdevUS: doc.LatencyUS.Stdev, P50: doc.LatencyUS.P50, P75: doc.LatencyUS.P75,
		P90: doc.LatencyUS.P90, P99: doc.LatencyUS.P99, P999: doc.LatencyUS.P999, P9999: doc.LatencyUS.P9999,
	}
	if doc.ErrorRate != nil {
		res.ErrorRate, res.HasErrorRate = *doc.ErrorRate, true
	}
	if doc.Workload != nil {
		res.WorkloadShare = doc.Workload.ThreadShare
	}
	if res.NonOK == 0 && len(doc.StatusCodes) > 0 {
		for code, count := range doc.StatusCodes {
			if code != "2xx" && code != "3xx" {
				res.NonOK += count
			}
		}
	}
	if res.RPS == 0 && res.DurationUS > 0 {
		res.RPS = float64(res.Requests) / (float64(res.DurationUS) / 1e6)
	}
	if res.Requests <= 0 {
		return res, fmt.Errorf("zrk completed no HTTP responses (duration=%.3fs, errors=%d)", doc.DurationS, res.Errors())
	}
	if res.DurationUS <= 0 {
		return res, fmt.Errorf("zrk summary has no positive duration_s")
	}
	if res.RPS <= 0 {
		return res, fmt.Errorf("zrk summary has no positive achieved_rate")
	}
	if corrected && res.P50 <= 0 {
		return res, fmt.Errorf("zrk JSON summary has no corrected latency distribution")
	}
	if res.P50 <= 0 {
		return res, fmt.Errorf("zrk JSON summary has no latency distribution")
	}
	return res, nil
}

// ParseHDRP95 extracts p95 from Zrk's --hdr file. Zrk documents this file as the classic
// HdrHistogram percentile distribution, with values expressed in milliseconds.
func ParseHDRP95(data []byte) float64 {
	bestPct, p95 := math.Inf(1), 0.0
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		valueMS, e1 := strconv.ParseFloat(strings.TrimSuffix(f[0], ","), 64)
		pct, e2 := strconv.ParseFloat(strings.TrimSuffix(f[1], ","), 64)
		if e1 == nil && e2 == nil && valueMS >= 0 && !math.IsInf(valueMS, 0) && pct >= 0.95 && pct <= 1 && pct < bestPct {
			bestPct, p95 = pct, valueMS*1000
		}
	}
	return p95
}
