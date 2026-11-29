package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"benchplatform/internal/loadresult"
	"benchplatform/internal/model"
	"benchplatform/internal/spec"
	"benchplatform/internal/sqlaudit"
)

const srcORM = "orm-direct-v3: shared in-process Store harness; linear rate ramp; scheduled-send-to-completion latency (coordinated-omission corrected); geometric histogram <=1% bucket error; no per-operation HTTP/JSON"

type ormCommand struct {
	Endpoint    string `json:"endpoint"`
	DurationMS  int    `json:"duration_ms"`
	Concurrency int    `json:"concurrency"`
	Rate        int    `json:"rate"`
	RateEnd     int    `json:"rate_end"`
	Seed        uint32 `json:"seed"`
	Nonce       string `json:"nonce"`
	ScratchRows int    `json:"scratch_rows"`
}

type ormSummary struct {
	Driver                 string  `json:"driver"`
	StartNS                int64   `json:"start_ns"`
	EndNS                  int64   `json:"end_ns"`
	DurationUS             int64   `json:"duration_us"`
	Operations             int64   `json:"operations"`
	Errors                 int64   `json:"errors"`
	MeanUS                 float64 `json:"mean_us"`
	P50                    float64 `json:"p50_us"`
	P90                    float64 `json:"p90_us"`
	P95                    float64 `json:"p95_us"`
	P99                    float64 `json:"p99_us"`
	P999                   float64 `json:"p99_9_us"`
	LatencySamples         int64   `json:"latency_samples"`
	LatencyHistogram       string  `json:"latency_histogram"`
	LatencyHistogramFormat string  `json:"latency_histogram_format"`
	RateRatio              float64 `json:"rate_ratio"`
	MaxLagUS               float64 `json:"max_lag_us"`
	FirstError             string  `json:"first_error"`
}

func requestORM(ctx context.Context, addr string, c ormCommand) (ormSummary, []byte, error) {
	var result ormSummary
	body, err := json.Marshal(c)
	if err != nil {
		return result, nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(c.DurationMS)*time.Millisecond+30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "POST", "http://"+addr+"/_bench/run", bytes.NewReader(body))
	if err != nil {
		return result, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := oneShot.Do(req)
	if err != nil {
		return result, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return result, data, err
	}
	if resp.StatusCode != 200 {
		return result, data, fmt.Errorf("ORM control response %d: %s", resp.StatusCode, data)
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return result, data, err
	}
	if err = validateORMSummary(result, c); err != nil {
		return result, data, err
	}
	return result, data, nil
}

func validateORMSummary(s ormSummary, c ormCommand) error {
	if s.Driver != "orm-direct-v3" || s.StartNS <= 0 || s.EndNS <= s.StartNS || s.DurationUS <= 0 || s.Operations <= 0 || s.Errors < 0 || s.Errors > s.Operations || s.LatencySamples <= 0 || s.LatencySamples > s.Operations {
		return fmt.Errorf("invalid direct ORM result: %+v", s)
	}
	if span := float64(s.EndNS-s.StartNS) / 1000; span < float64(s.DurationUS)*.99 || span > float64(s.DurationUS)*1.01 {
		return fmt.Errorf("ORM summary duration disagrees with measurement window")
	}
	if s.LatencySamples > 0 && (s.P50 <= 0 || s.P90 < s.P50 || s.P95 < s.P90 || s.P99 < s.P95 || s.P999 < s.P99) {
		return fmt.Errorf("invalid ORM percentile distribution")
	}
	if s.LatencyHistogram == "" || s.LatencyHistogramFormat != ormHistogramFormat {
		return fmt.Errorf("ORM driver did not return the required pooled-latency histogram format")
	}
	return nil
}

// invokeDirectORM does not execute Zrk. HTTP carries just the start command and final
// aggregate, outside the in-process operation loop. The command waits for in-flight work
// to drain before returning; exact SQL snapshots bracket that entire measured invocation.
func (r *Runner) invokeDirectORM(ctx context.Context, s *session, ep spec.Endpoint, concurrency, rateStart, rateEnd int) (model.RoundResult, error) {
	cfg := s.run.Config
	s.n++
	durationSec := r.measuredSeconds(cfg, rateStart)
	c := ormCommand{Endpoint: ep.ID, Concurrency: concurrency, Rate: rateStart, RateEnd: rateEnd, Seed: uint32(cfg.Seed), Nonce: fmt.Sprintf("%s-%d", s.run.ID, s.n)}
	if ep.ID == "orm_delete" {
		budget := rateEnd
		if budget <= 0 {
			budget = 50000
		}
		c.ScratchRows = min(max(budget*(durationSec+warmupSec+15), 100000), 3000000)
	}
	if ep.Mutating || s.dirty {
		if err := r.resetDB(ctx, c.ScratchRows); err != nil {
			return model.RoundResult{}, err
		}
		s.dirty = false
	}
	if ep.Mutating {
		s.dirty = true
	} // even a failed warm-up can have committed mutations
	warm := c
	warm.DurationMS = warmupSec * 1000
	warm.Nonce += "-warmup"
	if w, _, err := requestORM(ctx, s.addr, warm); err != nil {
		return model.RoundResult{}, fmt.Errorf("direct ORM warm-up: %w", err)
	} else if w.Errors > 0 {
		return model.RoundResult{}, fmt.Errorf("direct ORM warm-up: %s", w.FirstError)
	}
	if ep.Mutating {
		s.dirty = true
		if err := r.resetDB(ctx, c.ScratchRows); err != nil {
			return model.RoundResult{}, err
		}
		s.dirty = false
	}
	// Paired idle baseline, first half. The ORM container and PostgreSQL are up and warm and the
	// post-warm-up reset is done; the controller is idle. Measuring here keeps the intended scope:
	// the baseline contains the same running services as the workload window, so subtracting it
	// removes their idle draw and leaves the ORM's and PostgreSQL's actual work.
	idleBefore := r.measureIdleWindows(ctx, s, "before")

	var before []sqlaudit.Stmt
	audit := s.sqlMode != "off"
	if audit {
		if r.DB == nil {
			return model.RoundResult{}, fmt.Errorf("direct ORM SQL audit unavailable")
		}
		var err error
		before, err = r.DB.Snapshot(ctx)
		if err != nil {
			return model.RoundResult{}, err
		}
	}
	stop := r.startSampler(ctx, s.cname, s.stats, audit)
	c.DurationMS = durationSec * 1000
	result, raw, err := requestORM(ctx, s.addr, c)
	end := time.Now()
	if err == nil {
		end = time.Unix(0, result.EndNS)
	}
	smp := stop(end)
	if ep.Mutating {
		s.dirty = true
	}
	if err != nil {
		return model.RoundResult{}, err
	}
	// Paired idle baseline, second half: measured right after the operations drained.
	idleAfter := r.measureIdleWindows(ctx, s, "after")

	start := time.Unix(0, result.StartNS)
	// Reuse resource-metric conversion, not the Zrk executable or HTTP workload path.
	native := loadresult.Result{Requests: result.Operations, NonOK: result.Errors, DurationUS: result.DurationUS,
		MeanUS: result.MeanUS, P50: result.P50, P90: result.P90, P95: result.P95, P99: result.P99, P999: result.P999,
		RateRatio: result.RateRatio, MaxScheduleLagUS: result.MaxLagUS, Corrected: rateStart > 0,
		LatencyHistogram: result.LatencyHistogram, LatencyHistogramFormat: result.LatencyHistogramFormat, LatencySamples: result.LatencySamples}
	rr, _, _ := buildRound(r.roundInput(s, native, start, end, smp, idleBefore, idleAfter, nil))
	rr.RawFile = r.saveRaw(s, ep, concurrency, rateStart, rateEnd, string(raw), smp)
	for key, m := range rr.Metrics {
		m.Unit = strings.ReplaceAll(m.Unit, "request", "operation")
		if key == model.MThroughput {
			m.Unit = "ops/s"
		}
		if m.Source == srcZrk {
			m.Source = srcORM
		}
		m.Reason = strings.ReplaceAll(m.Reason, "Zrk", "direct ORM driver")
		if rateStart <= 0 && (key == model.MLatAvg || key == model.MLatP50 || key == model.MLatP90 || key == model.MLatP95 || key == model.MLatP99 || key == model.MLatP999) {
			m.Reason = "closed-loop direct operation latency is not schedule-corrected; use the scheduled ORM rate ramp"
		}
		rr.Metrics[key] = m
	}
	// The direct ORM driver is part of the measured process; it has no separate external
	// load-generator CPU budget that can be used to distinguish client saturation from SUT
	// saturation. Under-delivery is therefore reported as a saturated rate-ramp level, while
	// each completed operation's schedule-to-completion latency remains in its histogram.
	rr.LoadgenBound = false
	if result.Errors > 0 {
		rr.Probes = model.ProbeStats{Total: result.Operations, Failed: result.Errors, Examples: []string{result.FirstError}}
	}
	if audit {
		after, err := r.DB.Snapshot(ctx)
		if err != nil {
			return model.RoundResult{}, fmt.Errorf("direct ORM final SQL snapshot: %w", err)
		}
		canon := s.canon[ep.ID]
		if len(canon) == 0 {
			return model.RoundResult{}, fmt.Errorf("missing ORM canonical SQL for %s", ep.ID)
		}
		r.DB.Refresh(ctx, canon)
		// No concurrent HTTP probes: the difference consists solely of completed direct calls.
		a, per := r.DB.Check(ctx, canon, sqlaudit.Diff(before, after), float64(result.Operations), 0)
		rr.Metrics[model.MDBCalls] = model.Measured(model.MDBCalls, per, "pg_stat_statements: exact snapshots bracketing drained direct ORM operations")
		if !a.OK {
			s.sqlProblems[ep.ID] = append(s.sqlProblems[ep.ID], a.Problems...)
		}
		if p := rr.Metrics[model.MAttrEnergyPerReq]; p.Available && p.Value != nil && per > 0 {
			rr.Metrics[model.MAttrEnergyPerOp] = model.Measured(model.MAttrEnergyPerOp, *p.Value/per, srcAttr)
		}
	}
	return rr, nil
}
