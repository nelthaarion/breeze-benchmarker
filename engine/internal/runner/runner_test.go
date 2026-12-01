package runner

import (
        "math"
        "testing"
        "time"

        "benchplatform/internal/dut"
        "benchplatform/internal/energy"
        "benchplatform/internal/model"
        "benchplatform/internal/sysmetrics"
        "benchplatform/internal/zrk"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// onePackage is a DUT with a single physical CPU package and a dram sub-domain. The sub-domain is
// present precisely so tests notice if it is ever added into the package total.
func onePackage() dut.HostInfo {
        return dut.HostInfo{
                APIVersion: dut.APIVersion, Methodology: energy.Name, Host: "dut-01", CPUModel: "Test CPU",
                LogicalCPUs: 16, NativeLinux: true, NativeLinuxWhy: "native Linux kernel on bare metal",
                RAPLAvailable: true, Packages: 1, CgroupV2: true,
                Domains: []sysmetrics.Domain{
                        {ID: "intel-rapl:0", Name: "package-0", Key: "package-0", Role: sysmetrics.RolePackage, Package: 0, MaxUJ: 262143328850, Counted: true},
                        {ID: "intel-rapl:0:1", Name: "dram", Key: "package-0/dram", Role: sysmetrics.RoleSubdomain, Parent: "intel-rapl:0", Package: 0, MaxUJ: 262143328850},
                },
        }
}

// syntheticSampler fabricates DUT readings of a machine that draws `watts`, whose SUT cgroup burns
// `sutCores` and whose CPUs are `hostCores` busy in total.
func syntheticSampler(base time.Time, steps int, watts, sutCores, hostCores float64) *sampler {
        smp := &sampler{info: onePackage()}
        for i := 0; i <= steps; i++ {
                secs := float64(i) * 0.25
                at := base.Add(time.Duration(i) * 250 * time.Millisecond)
                uj := uint64(watts * secs * 1e6)
                smp.record(dut.Sample{
                        Wall: at, MonoNS: int64(time.Duration(secs * float64(time.Second))),
                        Energy: &sysmetrics.Reading{Wall: at, Mono: time.Duration(secs * float64(time.Second)),
                                UJ: []uint64{uj, uj / 4}}, // the dram sub-domain also advances and must never be summed in
                        HostBusySeconds: secs * hostCores,
                        SUT: &sysmetrics.CgroupSample{
				CPU:        sysmetrics.CPUStat{UsageUsec: uint64(secs * sutCores * 1e6), UserUsec: uint64(secs * sutCores * 1e6)},
                                MemCurrent: 100 << 20, Procs: 7},
                })
                smp.allocs.add(at, secs*10000) // 10 000 allocs/s
                smp.allocBytes.add(at, secs*2_000_000)
        }
        return smp
}

// steadyBaseline is a paired idle baseline of `watts`, stable by construction.
func steadyBaseline(watts float64) energy.Baseline {
        w := func(when string) energy.IdleWindow {
                return energy.IdleWindow{Seconds: 8, PackageJ: watts * 8, HostBusy: 0.4, When: when}
        }
        return energy.EstimateBaseline(
                []energy.IdleWindow{w("before"), w("before")},
                []energy.IdleWindow{w("after"), w("after")},
                energy.DefaultPolicy())
}

// A synthetic 20 s Zrk measurement. The preceding warm-up is outside the sampled measurement window.
func synthetic() roundInput {
        t0 := time.Unix(5000, 0)
        return roundInput{
                res: zrk.Result{Requests: 40000, NonOK: 0, DurationUS: 20_000_000, RateRatio: 1, MeanUS: 1200, P50: 1000, P90: 2000, P95: 2500, P99: 4000, Corrected: true},
                t0:  t0.Add(10 * time.Second), t1: t0.Add(30 * time.Second),
                smp: syntheticSampler(t0, 120, 40, 1.5, 1.8), rapl: true,
                info: onePackage(), isolated: true, loadgenHost: "loadgen-01",
                baseline: steadyBaseline(10), maxErrorRate: 0.01,
        }
}

func TestBuildRoundCutsExternalReadingsToZrkMeasurementWindow(t *testing.T) {
        rr, w0, w1 := buildRound(synthetic())
        if w1.Sub(w0) != 20*time.Second {
                t.Fatalf("window %v", w1.Sub(w0))
        }
        m := func(k string) float64 {
                v := rr.Metrics[k]
                if !v.Available || v.Value == nil {
                        t.Fatalf("%s unavailable: %s", k, v.Reason)
                }
                return *v.Value
        }
        if !near(m(model.MThroughput), 2000, 0.01) || !near(m(model.MLatP99), 4, 1e-9) || !near(m(model.MLatAvg), 1.2, 1e-9) {
                t.Fatalf("throughput/latency wrong: %+v", rr.Metrics)
        }
        if !near(m(model.MCPUCores), 1.5, 1e-6) || !near(m(model.MCPUPercent), 150, 1e-4) {
                t.Fatal("cpu")
        }
        // 1.5 cores / 2000 req/s = 750 µs per request
        if !near(m(model.MCPUPerReq), 750, 0.1) || !near(m(model.MMemPeak), 100, 1e-9) {
                t.Fatalf("cpu/req %v", m(model.MCPUPerReq))
        }
        if !near(m(model.MPower), 40, 1e-6) || !near(m(model.MEnergyJ), 800, 1e-6) || !near(m(model.MEnergyPerReq), 0.02, 1e-6) {
                t.Fatalf("energy: %v %v %v", m(model.MPower), m(model.MEnergyJ), m(model.MEnergyPerReq))
        }
        if !near(m(model.MAllocs), 5, 1e-6) || !near(m(model.MAllocBytes), 1000, 1e-3) {
                t.Fatalf("allocs: %v %v", m(model.MAllocs), m(model.MAllocBytes))
        }
        if rr.Metrics[model.MDBCalls].Available {
                t.Fatal("framework suite has no database metric")
        }
}

func TestMissingSourcesAreUnavailableNeverZero(t *testing.T) {
        in := synthetic()
        in.rapl, in.raplReason = false, "no RAPL here"
        in.smp.allocs, in.smp.allocBytes = nil, nil
        in.smp.cpu = nil
        rr, _, _ := buildRound(in)
        for _, k := range []string{model.MPower, model.MEnergyJ, model.MEnergyPerReq, model.MAllocs, model.MCPUCores, model.MCPUPerReq} {
                if mt := rr.Metrics[k]; mt.Available || mt.Value != nil || mt.Reason == "" {
                        t.Errorf("%s must be unavailable with a reason: %+v", k, mt)
                }
        }
        if rr.Metrics[model.MPower].Reason != "no RAPL here" {
                t.Error("reason must be passed through")
        }
}

func TestProbesInsideWindowCountAsServedRequests(t *testing.T) {
        in := synthetic()
        // 60 probes before the measured window (warm-up), 40 inside it.
        for i := 0; i < 60; i++ {
                in.probeTimes = append(in.probeTimes, in.t0.Add(-10*time.Second+time.Duration(i)*100*time.Millisecond))
        }
        for i := 0; i < 40; i++ {
                in.probeTimes = append(in.probeTimes, in.t0.Add(5*time.Second+time.Duration(i)*100*time.Millisecond))
        }
        rr, _, _ := buildRound(in)
        // served = 40000 + 40 → cpu per request = 30 CPU-s... window CPU = 1.5*20 = 30 s / 40040
        want := 30.0 / 40040 * 1e6
        if got := *rr.Metrics[model.MCPUPerReq].Value; !near(got, want, 0.01) {
                t.Fatalf("cpu/request %v, want %v", got, want)
        }
}

func lvl(thr float64, p99 float64) []model.RoundResult {
        mk := func(v float64) model.RoundResult {
                return model.RoundResult{Metrics: map[string]model.Metric{
                        model.MThroughput: model.Measured(model.MThroughput, v, "x"), model.MLatP99: model.Measured(model.MLatP99, p99, "x"),
                        model.MErrorRate: model.Measured(model.MErrorRate, 0, "x")}}
        }
        return []model.RoundResult{mk(thr), mk(thr * 1.02), mk(thr * 0.98)}
}

func TestLevelAggregationAndSaturation(t *testing.T) {
        l := levelOf("ramp", 0.9, 1000, lvl(1000, 3))
        if l.Saturated || !near(median(l, model.MThroughput), 1000, 1e-9) || l.Aggregate[model.MLatP99].Summary.N != 3 {
                t.Fatalf("%+v", l)
        }
        // Successful throughput alone does not prove that the SUT was saturated; delivery of the
        // offered schedule is the independent check.
        if levelOf("ramp", 0, 1000, lvl(800, 3)).Saturated {
                t.Fatal("a throughput shortfall alone must not be labelled SUT saturation")
        }
        // Under-delivery is judged from Zrk's own rate ratio (how much of the offered schedule the
        // load generator actually sent), not from successful throughput.
        under := lvl(800, 3)
        for i := range under {
                under[i].LoadgenRateRatio = 0.8
        }
        if !levelOf("ramp", 0.9, 1000, under).Saturated {
                t.Fatal("achieving only 80% of the offered rate means saturated")
        }
        if ag := l.Aggregate[model.MPower]; ag.Available || ag.Reason == "" {
                t.Fatalf("unmeasured metric must be unavailable: %+v", ag)
        }
}

func TestReferenceIsTheSlowestValidImplementation(t *testing.T) {
        mk := func(id string, valid bool, cap float64) *model.IntegrationResult {
                er := &model.EndpointResult{Endpoint: "json", Connections: 64, Valid: valid,
                        Levels: []*model.LevelResult{levelOf("capacity", 0, 1e6, lvl(cap, 1))}}
                return &model.IntegrationResult{ID: id, Endpoints: []*model.EndpointResult{er}}
        }
        refs := references([]*model.IntegrationResult{mk("fast", true, 90000), mk("slow", true, 30000), mk("cheater", false, 1000)})
        if got := refs["json|64"]; !near(got, 30000, 1) {
                t.Fatalf("reference must ignore invalid results and use the slowest valid one, got %v", got)
        }
}

func TestJudgeInvalidatesCheatsAndErrors(t *testing.T) {
        cfg := model.RunConfig{MaxErrorRate: 0.01}
        fresh := func() *model.EndpointResult {
                return &model.EndpointResult{Valid: true, Levels: []*model.LevelResult{levelOf("capacity", 0, 1e6, lvl(1000, 1))}}
        }
        ok := fresh()
        judge(ok, cfg, nil, true)
        if !ok.Valid {
                t.Fatalf("clean result invalidated: %s", ok.InvalidReason)
        }
        bad := fresh()
        bad.Levels[0].Rounds[0].Probes = model.ProbeStats{Total: 50, Failed: 2, Examples: []string{"GET /route/5: id 6, want 5"}}
        judge(bad, cfg, nil, true)
        if bad.Valid || bad.InvalidReason == "" {
                t.Fatal("wrong answers under load must invalidate")
        }
        sql := fresh()
        judge(sql, cfg, []string{"user: executed 10 times for 100 requests"}, true)
        if sql.Valid {
                t.Fatal("SQL audit problems must invalidate in enforce mode")
        }
        report := fresh()
        judge(report, cfg, []string{"x"}, false)
        if !report.Valid {
                t.Fatal("report mode must not invalidate")
        }
        errs := fresh()
        ramped := levelOf("ramp", 0.5, 500, lvl(500, 1))
        ramped.Rounds[0].Metrics[model.MErrorRate] = model.Measured(model.MErrorRate, 0.05, "x")
        errs.Levels = append(errs.Levels, ramped)
        judge(errs, cfg, nil, true)
        if errs.Valid {
                t.Fatal("error rate above the limit must invalidate")
        }
}

func TestOneZrkResultStoresAllPercentilesTogether(t *testing.T) {
        rr, _, _ := buildRound(synthetic())
        for key, want := range map[string]float64{model.MLatP50: 1, model.MLatP90: 2, model.MLatP95: 2.5, model.MLatP99: 4} {
                m := rr.Metrics[key]
                if !m.Available || m.Value == nil || !near(*m.Value, want, 1e-9) || m.Unit != "ms" {
                        t.Fatalf("%s: %+v, want %g ms", key, m, want)
                }
        }
        level := levelOf("fixed", .5, 2000, []model.RoundResult{rr})
        for _, key := range []string{model.MLatP50, model.MLatP90, model.MLatP99} {
                a := level.Aggregate[key]
                if !a.Available || a.Summary == nil || a.Rounds != 1 {
                        t.Fatalf("%s aggregate missing: %+v", key, a)
                }
        }
}

func TestClosedRoundDoesNotMislabelAnyPercentileAsCorrected(t *testing.T) {
        in := synthetic()
        in.res.Corrected = false
        rr, _, _ := buildRound(in)
        for _, key := range []string{model.MLatP50, model.MLatP90, model.MLatP99} {
                m := rr.Metrics[key]
                if m.Available || m.Value != nil || m.Reason == "" {
                        t.Fatalf("%s must be unavailable: %+v", key, m)
                }
        }
}

func TestMissingP90IsNotInventedFromOtherPercentiles(t *testing.T) {
        in := synthetic()
        in.res.P90 = 0
        rr, _, _ := buildRound(in)
        if m := rr.Metrics[model.MLatP90]; m.Available || m.Value != nil {
                t.Fatalf("invented p90: %+v", m)
        }
        for _, key := range []string{model.MLatP50, model.MLatP99} {
                if !rr.Metrics[key].Available {
                        t.Fatalf("%s should remain available", key)
                }
        }
}
