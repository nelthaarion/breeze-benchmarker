package runner

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"benchplatform/internal/loadresult"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/probe"
	"benchplatform/internal/spec"
	"benchplatform/internal/stats"
	"benchplatform/internal/zrk"
)

const (
	srcZrk     = "Zrk v" + platform.RequiredZrkVersion + " (nanosecond pacing, native HdrHistogram JSON summary)"
	srcCgroup  = "SUT container cgroup counters via the Docker API, sampled outside the load generator"
	srcAdapter = "runtime counters read from the platform-injected stats port (:9100)"
	srcRAPL    = "RAPL package energy counters: whole host, includes load generator, database, kernel and idle draw; NOT attributable to the SUT alone"
	srcAttr    = "MODEL, not a per-process meter: RAPL package energy minus the idle baseline, times the CPU-time share of the implementation (plus PostgreSQL for ORMs) in the host's busy CPU time"

	probeReserve = 20000 // scratch ids reserved for integrity probes (DELETE)
	warmupSec    = 5
)

type allocStats struct {
	Allocs uint64 `json:"allocs_total"`
	Bytes  uint64 `json:"alloc_bytes_total"`
}

func fetchAlloc(ctx context.Context, addr string) (*allocStats, error) {
	var a allocStats
	if _, err := getJSON(ctx, "http://"+addr+"/stats", &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func markUnavailable(m map[string]model.Metric, keys []string, reason string) {
	for _, k := range keys {
		m[k] = model.Unavailable(k, reason)
	}
}

type roundInput struct {
	res        loadresult.Result
	t0, t1     time.Time // measured Zrk process wall-clock span
	smp        *sampler
	probes     model.ProbeStats
	probeTimes []time.Time
	rapl       bool
	raplReason string
	threads    int     // Zrk OS threads, to recognise a load-generator bottleneck
	withDB     bool    // the implementation is database-backed: PostgreSQL's CPU time counts as its own
	idleW      float64 // idle power baseline of this implementation (W), if known
	haveIdle   bool
}

// AttributeEnergy is the platform's energy attribution (see attributeEnergy). It is exported so that the
// self-test `benchd energycheck` exercises exactly the code the benchmark runs, not a copy of it.
func AttributeEnergy(windowJ, idleW, dur, cpuSeconds, hostBusySeconds float64) (powerW, attributedJ float64, ok bool) {
	return attributeEnergy(windowJ, idleW, dur, cpuSeconds, hostBusySeconds)
}

// attributeEnergy splits the package energy of a window into the part that belongs to the system under test:
//
//	dynamic = window energy - idle power x duration
//	share   = CPU seconds of the system under test / busy CPU seconds of the whole host
//	attributed = dynamic x share
//
// It is a model (CPU time is the usual proxy, as in Scaphandre or Kepler), not a per-process measurement, and
// the metric source says so. ok is false when the inputs cannot support a figure, e.g. when the window used
// less energy than the idle baseline.
func attributeEnergy(windowJ, idleW, dur, cpuSeconds, hostBusySeconds float64) (powerW float64, attributedJ float64, ok bool) {
	if windowJ <= 0 || dur <= 0 || hostBusySeconds <= 0 || cpuSeconds < 0 {
		return 0, 0, false
	}
	dynamic := windowJ - idleW*dur
	if dynamic <= 0 {
		return 0, 0, false
	}
	share := math.Min(cpuSeconds/hostBusySeconds, 1)
	attributedJ = dynamic * share
	return attributedJ / dur, attributedJ, true
}

// loadgenBound reports whether Zrk used (nearly) all of the CPU its threads could: then the load generator,
// not the implementation, limited the throughput and the capacity number is a floor.
func loadgenBound(cpuSeconds, wallSeconds float64, threads int) bool {
	return threads > 0 && wallSeconds > 0 && cpuSeconds/wallSeconds >= 0.9*float64(threads)
}

// buildRound turns one measured Zrk run plus independent sampler readings into metrics. Zrk is
// preceded by a separate, unsampled warm-up, so the process span is the measurement window.
func buildRound(in roundInput) (model.RoundResult, time.Time, time.Time) {
	res := in.res
	dur := float64(res.DurationUS) / 1e6
	if span := in.t1.Sub(in.t0).Seconds(); dur <= 0 || dur > span {
		dur = span
	}
	w1 := in.t1
	w0 := w1.Add(-time.Duration(dur * float64(time.Second)))
	success := res.Requests - res.NonOK
	if success < 0 {
		success = 0
	}
	rr := model.RoundResult{DurationSec: dur, Requests: res.Requests, Errors: res.Errors(), Timeouts: res.Timeout,
		BytesRead: res.Bytes, Probes: in.probes, Metrics: map[string]model.Metric{},
		LoadgenRateRatio: res.RateRatio, LoadgenMaxScheduleLagUS: res.MaxScheduleLagUS,
		LoadgenWorkloadShare: res.WorkloadShare}
	m := rr.Metrics
	clientRateLimited := res.Corrected && res.RateRatio < 0.97
	if span := in.t1.Sub(in.t0).Seconds(); span > 0 && in.res.CPUSeconds > 0 {
		rr.LoadgenCores = in.res.CPUSeconds / span
		rr.LoadgenBound = loadgenBound(in.res.CPUSeconds, span, in.threads) || in.res.WorkloadShare >= 0.9 || clientRateLimited
	} else if clientRateLimited {
		rr.LoadgenBound = true
	}

	tput := 0.0
	if dur > 0 {
		tput = float64(success) / dur
	}
	m[model.MThroughput] = model.Measured(model.MThroughput, tput, srcZrk)
	if res.HasErrorRate {
		m[model.MErrorRate] = model.Measured(model.MErrorRate, res.ErrorRate, srcZrk)
	} else if total := res.Requests + res.SocketErrors(); total > 0 {
		m[model.MErrorRate] = model.Measured(model.MErrorRate, float64(res.Errors())/float64(total), srcZrk)
	} else {
		m[model.MErrorRate] = model.Unavailable(model.MErrorRate, "Zrk did not report an error rate")
	}
	// All percentiles belong to this one Zrk result, not to separate invocations.
	// In particular p90 was already parsed from JSON but previously discarded here.
	latencyUS := map[string]float64{
		model.MLatAvg: res.MeanUS, model.MLatP50: res.P50, model.MLatP90: res.P90,
		model.MLatP95: res.P95, model.MLatP99: res.P99,
	}
	latencyReason := ""
	if !res.Corrected {
		latencyReason = "Zrk --closed reports uncorrected round-trip latency; only fixed-rate runs provide CO-corrected latency"
	} else if clientRateLimited {
		latencyReason = fmt.Sprintf("Zrk delivered only %.1f%% of the fixed offered rate; latency is affected by client backpressure and is not comparable", res.RateRatio*100)
	}
	for key, us := range latencyUS {
		switch {
		case latencyReason != "":
			m[key] = model.Unavailable(key, latencyReason)
		case us > 0 && !math.IsNaN(us) && !math.IsInf(us, 0):
			m[key] = model.Measured(key, us/1000, srcZrk)
		default:
			m[key] = model.Unavailable(key, "not present in Zrk's machine-readable histogram output")
		}
	}

	// requests the SUT served inside the window = Zrk's completed requests + integrity probes
	served := float64(res.Requests)
	for _, t := range in.probeTimes {
		if !t.Before(w0) && !t.After(w1) {
			served++
		}
	}

	cpuKeys := []string{model.MCPUPercent, model.MCPUCores, model.MCPUPerReq}
	c0, ok0 := in.smp.cpu.at(w0)
	c1, ok1 := in.smp.cpu.at(w1)
	switch {
	case len(in.smp.cpu) < 2 || !ok0 || !ok1 || c1 < c0 || dur <= 0:
		markUnavailable(m, cpuKeys, "no usable container CPU samples (Docker stats unreadable or container restarted)")
	default:
		cores := (c1 - c0) / dur
		m[model.MCPUCores] = model.Measured(model.MCPUCores, cores, srcCgroup)
		m[model.MCPUPercent] = model.Measured(model.MCPUPercent, cores*100, srcCgroup)
		if tput > 0 {
			m[model.MCPUPerReq] = model.Measured(model.MCPUPerReq, (c1-c0)/served*1e6, srcCgroup)
		} else {
			m[model.MCPUPerReq] = model.Unavailable(model.MCPUPerReq, "no successful requests")
		}
	}

	if mem := in.smp.mem.within(w0, w1); len(mem) > 0 {
		var sum, peak float64
		for _, b := range mem {
			mb := b / (1 << 20)
			sum += mb
			peak = max(peak, mb)
		}
		m[model.MMemAvg] = model.Measured(model.MMemAvg, sum/float64(len(mem)), srcCgroup+", every 250 ms")
		m[model.MMemPeak] = model.Measured(model.MMemPeak, peak, srcCgroup+", every 250 ms")
	} else {
		markUnavailable(m, []string{model.MMemAvg, model.MMemPeak}, "no memory samples inside the measured window")
	}

	allocKeys := []string{model.MAllocs, model.MAllocBytes}
	if len(in.smp.allocs) >= 2 && served > 0 {
		a0, _ := in.smp.allocs.at(w0)
		a1, _ := in.smp.allocs.at(w1)
		b0, _ := in.smp.allocBytes.at(w0)
		b1, _ := in.smp.allocBytes.at(w1)
		if a1 >= a0 && b1 >= b0 {
			m[model.MAllocs] = model.Measured(model.MAllocs, (a1-a0)/served, srcAdapter)
			m[model.MAllocBytes] = model.Measured(model.MAllocBytes, (b1-b0)/served, srcAdapter)
		} else {
			markUnavailable(m, allocKeys, "allocation counters went backwards (process restarted?)")
		}
	} else {
		markUnavailable(m, allocKeys, "this runtime exposes no allocation counters")
	}

	energyKeys := []string{model.MPower, model.MEnergyJ, model.MEnergyWh, model.MEnergyPerReq}
	switch {
	case !in.rapl:
		markUnavailable(m, energyKeys, in.raplReason)
	case len(in.smp.energy) < 2:
		markUnavailable(m, energyKeys, "no RAPL samples")
	default:
		e0, _ := in.smp.energy.at(w0)
		e1, _ := in.smp.energy.at(w1)
		if j := e1 - e0; j <= 0 || dur <= 0 {
			markUnavailable(m, energyKeys, "RAPL counter did not advance during the window")
		} else {
			m[model.MPower] = model.Measured(model.MPower, j/dur, srcRAPL)
			m[model.MEnergyJ] = model.Measured(model.MEnergyJ, j, srcRAPL)
			m[model.MEnergyWh] = model.Measured(model.MEnergyWh, j/3600, srcRAPL)
			if success > 0 {
				m[model.MEnergyPerReq] = model.Measured(model.MEnergyPerReq, j/float64(success), srcRAPL)
			} else {
				m[model.MEnergyPerReq] = model.Unavailable(model.MEnergyPerReq, "no successful requests")
			}
		}
	}

	attrKeys := []string{model.MAttrPower, model.MAttrEnergyPerReq}
	b0, okb0 := in.smp.busy.at(w0)
	b1, okb1 := in.smp.busy.at(w1)
	d0, _ := in.smp.dbcpu.at(w0)
	d1, _ := in.smp.dbcpu.at(w1)
	switch {
	case !in.rapl:
		markUnavailable(m, attrKeys, in.raplReason)
	case !in.haveIdle:
		markUnavailable(m, attrKeys, "no idle power baseline for this implementation")
	case len(in.smp.energy) < 2 || len(in.smp.busy) < 2 || !okb0 || !okb1 || !ok0 || !ok1 || c1 < c0:
		markUnavailable(m, attrKeys, "RAPL, host CPU or container CPU readings are missing for the window")
	case in.withDB && len(in.smp.dbcpu) < 2:
		markUnavailable(m, attrKeys, "the PostgreSQL container's CPU time could not be read")
	default:
		ea, _ := in.smp.energy.at(w0)
		eb, _ := in.smp.energy.at(w1)
		cpu := c1 - c0
		if in.withDB {
			cpu += d1 - d0
		}
		power, joules, ok := attributeEnergy(eb-ea, in.idleW, dur, cpu, b1-b0)
		switch {
		case !ok:
			markUnavailable(m, attrKeys, "the window used no more energy than the idle baseline: the load was too light to attribute")
		default:
			m[model.MAttrPower] = model.Measured(model.MAttrPower, power, srcAttr)
			if success > 0 {
				m[model.MAttrEnergyPerReq] = model.Measured(model.MAttrEnergyPerReq, joules/float64(success), srcAttr)
			} else {
				m[model.MAttrEnergyPerReq] = model.Unavailable(model.MAttrEnergyPerReq, "no successful requests")
			}
		}
	}
	m[model.MAttrEnergyPerOp] = model.Unavailable(model.MAttrEnergyPerOp, "framework suite has no database operations")
	m[model.MDBCalls] = model.Unavailable(model.MDBCalls, "framework suite has no database")
	return rr, w0, w1
}

// invoke runs one round. Zrk failures are surfaced directly; malformed or missing machine-readable
// artifacts fail the round rather than being parsed from human-readable output.
func (r *Runner) invoke(ctx context.Context, s *session, ep spec.Endpoint, conns, rate int) (model.RoundResult, error) {
	if s.suite == model.SuiteORM {
		return r.invokeDirectORM(ctx, s, ep, conns, rate)
	}
	return r.invokeOnce(ctx, s, ep, conns, rate)
}

// invokeOnce performs an unsampled 5-second warm-up, then measures one Zrk run with integrity probes and
// independent sampling running only during the recorded measurement window.
func (r *Runner) invokeOnce(ctx context.Context, s *session, ep spec.Endpoint, conns, rate int) (model.RoundResult, error) {
	cfg := s.run.Config
	s.n++
	nonce := s.run.ID + "-" + strconv.Itoa(s.n)
	closed := rate <= 0

	// A closed-loop ORM DELETE has no requested rate. Size its scratch range against the
	// conservative ORM capacity envelope and include warm-up, measured time and headroom.
	deletePer, deleteBase := 0, 0
	resetScratch := 0
	if s.suite == model.SuiteORM && ep.ID == "orm_delete" {
		budgetRate := rate
		if budgetRate <= 0 {
			budgetRate = 50_000
		}
		rows := min(max(budgetRate*(cfg.DurationSec+warmupSec+15), 100_000), 3_000_000)
		deletePer = rows / cfg.Threads
		deleteBase = deletePer * cfg.Threads
		resetScratch = deleteBase + probeReserve
	}

	// Restore dirty ORM state before warm-up. Mutating endpoints are reset again after warm-up,
	// so warm-up writes never leak into the measured interval.
	if s.suite == model.SuiteORM && (ep.Mutating || s.dirty) {
		if err := r.resetDB(ctx, resetScratch); err != nil {
			return model.RoundResult{}, err
		}
		s.dirty = false
	}

	baseScript := zrk.ScriptParams{Endpoint: ep, Seed: cfg.Seed + int64(s.n)*104729,
		PayloadValues: cfg.PayloadValues, DeletePer: deletePer}
	warmupScript := baseScript
	warmupScript.Nonce = nonce + "-warmup"
	_, _, _, err := zrk.Run(ctx, zrk.Spec{Bin: r.P.ZrkBin, Cpuset: r.P.LoadgenCPUSet, URL: "http://" + s.addr,
		Threads: cfg.Threads, Connections: conns, DurationSec: warmupSec, Rate: rate, TimeoutSec: 5,
		Closed: closed, Script: warmupScript})
	if err != nil {
		return model.RoundResult{}, fmt.Errorf("Zrk warm-up failed: %w", err)
	}
	if s.suite == model.SuiteORM && ep.Mutating {
		if err := r.resetDB(ctx, resetScratch); err != nil {
			return model.RoundResult{}, fmt.Errorf("reset ORM state after Zrk warm-up: %w", err)
		}
		s.dirty = false
	}

	gen := spec.NewGen(cfg.Seed+int64(s.n)*7919, spec.Params{PayloadValues: cfg.PayloadValues}, "p"+nonce)
	if ep.ID == "orm_delete" {
		next := 0
		gen.DeleteID = func() int { next++; return deleteBase + 1 + (next-1)%probeReserve }
	}
	pctx, stopProbes := context.WithCancel(ctx)
	var ps model.ProbeStats
	var times []time.Time
	pdone := make(chan struct{})
	go func() {
		defer close(pdone)
		ps, times = probe.RunLoop(pctx, s.addr, ep, gen, *cfg.ProbeRate)
	}()
	stop := r.startSampler(ctx, s.cname, s.stats, s.suite == model.SuiteORM && s.sqlMode != "off")

	measureScript := baseScript
	measureScript.Nonce = nonce
	res, t0, t1, err := zrk.Run(ctx, zrk.Spec{Bin: r.P.ZrkBin, Cpuset: r.P.LoadgenCPUSet, URL: "http://" + s.addr,
		Threads: cfg.Threads, Connections: conns, DurationSec: cfg.DurationSec, Rate: rate, TimeoutSec: 5,
		Closed: closed, Script: measureScript})
	stopProbes()
	<-pdone
	smp := stop(t1)
	if ep.Mutating {
		s.dirty = true
	}
	if err != nil {
		return model.RoundResult{}, err
	}

	idleW, haveIdle := 0.0, false
	if a := s.ir.Audit; a != nil && a.IdlePower.Available && a.IdlePower.Value != nil {
		idleW, haveIdle = *a.IdlePower.Value, true
	}
	rr, w0, w1 := buildRound(roundInput{res: res, t0: t0, t1: t1, smp: smp, probes: ps, probeTimes: times,
		rapl: r.RAPL != nil, raplReason: r.RAPLReason, threads: cfg.Threads, withDB: s.suite == model.SuiteORM,
		idleW: idleW, haveIdle: haveIdle})
	rr.RawFile = r.saveRaw(s, ep, conns, rate, res.Raw, smp)

	// Database-side check of the measured window.
	if s.suite == model.SuiteORM && s.sqlMode != "off" {
		canon := s.canon[ep.ID]
		if len(smp.db) < 2 || len(canon) == 0 {
			rr.Metrics[model.MDBCalls] = model.Unavailable(model.MDBCalls, "no pg_stat_statements samples")
		} else {
			served := float64(res.Requests)
			for _, t := range times {
				if !t.Before(w0) && !t.After(w1) {
					served++
				}
			}
			r.DB.Refresh(ctx, canon)
			a, per := r.DB.Check(ctx, canon, windowDeltas(smp.db, w0, w1), served, float64(2*conns+50))
			rr.Metrics[model.MDBCalls] = model.Measured(model.MDBCalls, per, "pg_stat_statements (bench_app role), measured window")
			if pr := rr.Metrics[model.MAttrEnergyPerReq]; pr.Available && pr.Value != nil && per > 0 {
				rr.Metrics[model.MAttrEnergyPerOp] = model.Measured(model.MAttrEnergyPerOp, *pr.Value/per, srcAttr)
			} else {
				rr.Metrics[model.MAttrEnergyPerOp] = model.Unavailable(model.MAttrEnergyPerOp, "energy per request or statements per request unavailable")
			}
			if !a.OK {
				s.sqlProblems[ep.ID] = append(s.sqlProblems[ep.ID], a.Problems...)
			}
		}
	}
	return rr, nil
}

// saveRaw keeps the native driver summary (and framework Zrk series/histogram/console output).
func (r *Runner) saveRaw(s *session, ep spec.Endpoint, conns, rate int, raw string, smp *sampler) string {
	rel := fmt.Sprintf("%s/%s/%s_c%d_r%d_%d", s.impl.Kind, s.impl.ID, ep.ID, conns, rate, s.n)
	name, err := r.St.WriteText(s.run.ID, rel, []byte(raw+"\n"+fmt.Sprintf("# samples: cpu=%d mem=%d energy=%d alloc=%d db=%d\n",
		len(smp.cpu), len(smp.mem), len(smp.energy), len(smp.allocs), len(smp.db))))
	if err != nil {
		r.Log.Error("saving raw driver output", "err", err)
		return ""
	}
	return name
}

// levelOf aggregates the rounds of one load level.
func levelOf(kind string, fraction, target float64, rounds []model.RoundResult) *model.LevelResult {
	l := &model.LevelResult{Kind: kind, Fraction: fraction, TargetRPS: target, Rounds: rounds, Aggregate: map[string]model.Aggregated{}}
	for _, rd := range rounds {
		l.LoadgenBound = l.LoadgenBound || rd.LoadgenBound
	}
	for _, key := range model.MetricOrder {
		var vals []float64
		var source, reason string
		for _, rd := range rounds {
			mt, ok := rd.Metrics[key]
			switch {
			case !ok:
			case mt.Available && mt.Value != nil:
				vals = append(vals, *mt.Value)
				source = mt.Source
			case reason == "":
				reason = mt.Reason
			}
		}
		ag := model.Aggregated{Unit: model.Units[key], Rounds: len(vals)}
		for _, rd := range rounds {
			if mt, ok := rd.Metrics[key]; ok && mt.Unit != "" {
				ag.Unit = mt.Unit
				break
			}
		}
		if len(vals) > 0 {
			sm := stats.Summarize(vals)
			ag.Available, ag.Source, ag.Summary = true, source, &sm
		} else {
			if reason == "" {
				reason = "not measured"
			}
			ag.Reason = reason
		}
		l.Aggregate[key] = ag
	}
	if ag := l.Aggregate[model.MThroughput]; ag.Summary != nil && target > 0 && !l.LoadgenBound {
		l.Saturated = ag.Summary.Median < 0.97*target
	}
	return l
}

// median returns the median of one aggregated metric (0 if unavailable).
func median(l *model.LevelResult, key string) float64 {
	if l == nil {
		return 0
	}
	if ag := l.Aggregate[key]; ag.Summary != nil {
		return ag.Summary.Median
	}
	return 0
}

// judge decides whether an endpoint result may be ranked.
func judge(er *model.EndpointResult, cfg model.RunConfig, sqlProblems []string, enforce bool) {
	if !er.Valid {
		return
	}
	fail := func(f string, a ...any) { er.Valid, er.InvalidReason = false, fmt.Sprintf(f, a...) }
	var probeFail int64
	for _, l := range er.Levels {
		for _, rd := range l.Rounds {
			probeFail += rd.Probes.Failed
		}
	}
	switch {
	case probeFail > 0:
		var ex string
		for _, l := range er.Levels {
			for _, rd := range l.Rounds {
				if len(rd.Probes.Examples) > 0 && ex == "" {
					ex = rd.Probes.Examples[0]
				}
			}
		}
		fail("%d probe request(s) were answered incorrectly while under load (%s)", probeFail, ex)
		return
	case len(sqlProblems) > 0 && enforce:
		fail("SQL audit under load: %s", sqlProblems[0])
		return
	}
	for _, l := range er.Levels {
		if l.Kind != "fixed" {
			continue
		}
		for _, rd := range l.Rounds {
			if ag, ok := rd.Metrics[model.MErrorRate]; ok && ag.Value != nil && *ag.Value > cfg.MaxErrorRate {
				fail("error rate %.2f%% at %.0f req/s exceeds the %.2f%% limit", 100**ag.Value, l.TargetRPS, 100*cfg.MaxErrorRate)
				return
			}
		}
	}
	if len(er.Levels) == 0 || len(er.Levels[0].Rounds) == 0 {
		fail("no measurements")
	}
}

var errNoCapacity = errors.New("no capacity measured")
