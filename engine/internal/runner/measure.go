package runner

import (
        "context"
        "errors"
        "fmt"
        "math"
        "strconv"
        "strings"
        "time"

        "benchplatform/internal/dut"
        "benchplatform/internal/energy"
        "benchplatform/internal/loadresult"
        "benchplatform/internal/model"
        "benchplatform/internal/platform"
        "benchplatform/internal/probe"
        "benchplatform/internal/spec"
        "benchplatform/internal/stats"
        "benchplatform/internal/sysmetrics"
        "benchplatform/internal/zrk"
)

const (
        srcZrk     = "Zrk v" + platform.RequiredZrkVersion + " (nanosecond pacing, native HdrHistogram JSON summary)"
        srcCgroup  = "SUT container cgroup v2 counters, sampled on the DUT outside the load generator"
        srcAdapter = "runtime counters read from the platform-injected stats port (:9100)"

        // Energy metric sources. They say exactly what the number is, because the difference between
        // "the CPU packages used this much" and "this implementation used this much" is the whole point.
        srcPackage = "DUT CPU package energy: RAPL package-N hardware counters of the measured machine. " +
                "Covers the framework, the kernel's network and interrupt processing and any colocated dependency on those packages. NOT per-process energy"
        srcDynamic = "DUT CPU package energy minus the paired before/after idle baseline, measured with the service up and warm"
        srcIdle    = "paired idle windows measured immediately before and after the workload, service running, no offered load"
        srcAttr    = "DEPRECATED ESTIMATE, not a meter: dynamic package energy times the CPU-time share of the implementation " +
                "(plus PostgreSQL for ORMs) in the DUT's busy CPU time. Equal CPU time is not equal energy; kept only for continuity with pre-v3 results"
        srcWall = "independent external AC power meter"

        probeReserve = 20000 // scratch ids reserved for integrity probes (DELETE)
        warmupSec    = 5
)

// energyKeys are every metric governed by the energy methodology.
var energyKeys = []string{
        model.MPackageJ, model.MPackageW, model.MPower, model.MEnergyJ, model.MEnergyWh, model.MEnergyPerReq,
	model.MIdlePowerBeforeW, model.MIdlePowerAfterW, model.MIdlePowerW, model.MIdleEnergyJ,
        model.MDynPackageJ, model.MDynPackageW, model.MEnergyPerSuccess, model.MEnergyPer1M,
        model.MWallEnergyJ, model.MWallPowerW,
        model.MAttrPower, model.MAttrEnergyPerReq,
}

// qualityRank orders the measurement qualities so the worst one of a set can be taken.
func qualityRank(q energy.Quality) int {
        switch q {
        case energy.QualityIsolatedDUT:
                return 2
        case energy.QualitySharedHost:
                return 1
        default:
                return 0
        }
}

// worstQuality is the quality a set of rounds may collectively claim.
func worstQuality(a, b energy.Quality) energy.Quality {
        if qualityRank(a) <= qualityRank(b) {
                return a
        }
        return b
}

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
        threads    int  // Zrk OS threads, to recognise a load-generator bottleneck
        withDB     bool // the implementation is database-backed: PostgreSQL's CPU time counts as its own

        // energy measurement context
        info         dut.HostInfo    // the machine that was measured
        isolated     bool            // the load generator ran on a different machine
        loadgenHost  string          // identity of the machine that generated load
        meterName    string          // external AC meter, "" when none is attached
        baseline     energy.Baseline // paired idle windows around THIS workload
        maxErrorRate float64
        idleW        float64 // audit-time preflight idle power, used only by the legacy estimate
        haveIdle     bool
}

// AttributeEnergy is the DEPRECATED pre-v3 CPU-time-share estimate. It is exported so the self-test
// (`benchd energycheck`) exercises the same code the legacy metric uses, not a copy of it.
//
// It is NOT the platform's energy measurement any more. See package energy: the measurement is the
// DUT's CPU package energy, and `dynamic_package_energy_j` is what per-request figures divide.
func AttributeEnergy(windowJ, idleW, dur, cpuSeconds, hostBusySeconds float64) (powerW, attributedJ float64, ok bool) {
        return attributeEnergy(windowJ, idleW, dur, cpuSeconds, hostBusySeconds)
}

// attributeEnergy is the legacy estimate, retained unchanged so old results stay reproducible:
//
//      dynamic = window energy - idle power x duration
//      share   = CPU seconds of the system under test / busy CPU seconds of the whole host
//      attributed = dynamic x share
//
// Why it is only an estimate: CPU time is not energy (instructions per cycle, frequency, vector unit
// use and memory traffic all differ between the processes sharing a package), and on a shared host
// the denominator contains the load generator, so the result depends on how busy the load generator
// happened to be. ok is false when the inputs cannot support a figure.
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
                LoadgenWorkloadShare: res.WorkloadShare, LatencyHistogram: res.LatencyHistogram,
                LatencyHistogramFormat: res.LatencyHistogramFormat, LatencySamples: res.LatencySamples}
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
                model.MLatP95: res.P95, model.MLatP99: res.P99, model.MLatP999: res.P999,
        }
        latencyReason := ""
        if !res.Corrected {
                latencyReason = "Zrk --closed reports uncorrected round-trip latency; only scheduled rate-ramp runs provide CO-corrected latency"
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

        loadgenDetail := "the load generator was not the bottleneck"
        if rr.LoadgenBound {
                loadgenDetail = fmt.Sprintf("the load generator limited this round (%.2f of %d worker cores busy, workload share %.0f%%, "+
                        "rate ratio %.2f): its own work is inside the package energy and the throughput is only a lower bound",
                        rr.LoadgenCores, in.threads, 100*in.res.WorkloadShare, in.res.RateRatio)
        }
        rr.Energy = buildEnergy(in, w0, w1, dur, success, rr.LoadgenBound, loadgenDetail)
        applyEnergyMetrics(m, rr.Energy)

        m[model.MAttrEnergyPerOp] = model.Unavailable(model.MAttrEnergyPerOp, "framework suite has no database operations")
        m[model.MDBCalls] = model.Unavailable(model.MDBCalls, "framework suite has no database")
        return rr, w0, w1
}

// cgroupDiagnostics summarises where the DUT's CPU time went during the window. It is reported next
// to the hardware energy, never as a substitute for it.
func cgroupDiagnostics(in roundInput, w0, w1 time.Time, dur float64) *model.CgroupDiagnostics {
        d := &model.CgroupDiagnostics{}
        smp := in.smp
        c0, ok0 := smp.cpu.at(w0)
        c1, ok1 := smp.cpu.at(w1)
        // Host busy CPU time must come from real DUT samples enclosing the complete workload.
        // Interpolating a cumulative counter or treating a failed read as zero is not acceptable.
        if !ok0 || !ok1 || c1 < c0 || len(smp.cpu) < 2 {
                d.Reason = "no usable SUT cgroup samples (cgroup v2 unreadable or the container restarted)"
                return d
        }
        d.Available, d.SUTCPUSeconds = true, c1-c0
        if dur > 0 {
                d.SUTCores = d.SUTCPUSeconds / dur
        }
	if user, system, ok := smp.cpuTimeDelta(w0, w1); ok {
		d.SUTUserSeconds, d.SUTSysSeconds = user, system
	}
        d.SUTProcs = smp.procsPeak()
        for _, b := range smp.mem.within(w0, w1) {
                d.SUTMemPeakMB = max(d.SUTMemPeakMB, b/(1<<20))
        }
        if busy, span, ok := smp.hostBusyDelta(w0, w1); ok {
                d.HostBusyAvailable = true
                d.HostBusySeconds = busy
                d.HostBusyCores = busy / span
        }
        if in.withDB && len(smp.dbcpu) >= 2 {
                db0, _ := smp.dbcpu.at(w0)
                db1, _ := smp.dbcpu.at(w1)
                if db1 >= db0 {
                        d.DBCPUSeconds = db1 - db0
                        if dur > 0 {
                                d.DBCores = d.DBCPUSeconds / dur
                        }
                }
        }
        if periods, seconds, ok := smp.throttleDelta(w0, w1); ok {
                d.ThrottledPeriods, d.ThrottledSeconds = periods, seconds
        }
        if d.HostBusySeconds > 0 {
                d.UnexplainedCPUShare = max(0, 1-(d.SUTCPUSeconds+d.DBCPUSeconds)/d.HostBusySeconds)
        }
        return d
}

// buildEnergy produces the complete energy record of one round: the raw DUT package counters, the
// paired idle baseline, everything derived from them, the cgroup diagnostics, the validity checks
// and the resulting measurement quality.
func buildEnergy(in roundInput, w0, w1 time.Time, dur float64, success int64, loadgenBound bool, loadgenDetail string) *model.EnergyMeasurement {
        quality := energy.QualitySharedHost
        if in.isolated {
                quality = energy.QualityIsolatedDUT
        }
        if !in.rapl {
                return model.Unmeasured(in.raplReason, energy.QualityUnavailable)
        }
        a, b, ok := in.smp.energyWindow(w0, w1)
        if !ok {
                reason := "no pair of DUT energy readings encloses the measured window"
                // Readings exist but stop inside (or start after) the window: say how much of the window they
                // actually covered. The coverage skew is exactly what the window-alignment validity check
                // rejects, so the reason names it in the same words.
                if first, last, span := in.smp.energySpan(); span {
                        covered := float64(last.MonoNS-first.MonoNS) / 1e9
                        skew := 1.0
                        if dur > 0 {
                                skew = math.Abs(covered-dur) / dur
                        }
                        reason = fmt.Sprintf("energy samples cover %.3f s of the %.3f s measured window (%.1f%% skew, limit 5.0%%): no pair of readings encloses the measured window",
                                covered, dur, 100*skew)
                }
                if len(in.smp.errors) > 0 {
                        reason += ": " + in.smp.errors[0]
                }
                return model.Unmeasured(reason, energy.QualityUnavailable)
        }
        delta, err := dut.EnergyDelta(in.info, a, b)
        if err != nil {
                return model.Unmeasured("DUT energy counters could not be differenced: "+err.Error(), energy.QualityUnavailable)
        }

        em := &model.EnergyMeasurement{
                Methodology: energy.Name, Scope: model.ScopeDUTPackage, Source: model.EnergySourceRAPL,
                DUTHost: in.info.Host, DUTCPUModel: in.info.CPUModel, DUTLogicalCPUs: in.info.LogicalCPUs,
                CPUPackages: delta.Packages, LoadgenHost: in.loadgenHost,
                PerDomainJ: delta.PerDomainJ, WrappedDomains: delta.Wrapped,
        }
        for _, d := range in.info.Domains {
                em.RAPLDomains = append(em.RAPLDomains, d.Key)
        }

        win := energy.Window{Seconds: delta.Seconds, PackageJ: delta.PackageJ, PerDomainJ: delta.PerDomainJ,
                Packages: delta.Packages, Successes: success}
        metrics := energy.Compute(win, in.baseline)
        em.PackageEnergyJ, em.PackagePowerW = metrics.PackageEnergyJ, metrics.PackagePowerW
        em.DurationSec, em.Successes = metrics.DurationSec, metrics.Successes
        em.IdlePowerBeforeW, em.IdlePowerAfterW, em.IdlePowerW = metrics.IdlePowerBeforeW, metrics.IdlePowerAfterW, metrics.IdlePowerW
        em.IdleEnergyJ, em.DynamicPackageJ, em.DynamicPackagePowerW = metrics.IdleEnergyJ, metrics.DynamicPackageJ, metrics.DynamicPackagePowerW
        em.EnergyPerSuccessJ, em.EnergyPer1MSuccessJ = metrics.EnergyPerSuccessJ, metrics.EnergyPer1MSuccessJ
        bl := in.baseline
        em.Baseline = &bl

        cg := cgroupDiagnostics(in, w0, w1, dur)
        em.Cgroup = cg

        nativeOK, nativeWhy := in.info.NativeLinux, in.info.NativeLinuxWhy
        v, q := energy.Validate(energy.Inputs{
                NativeLinux: nativeOK, NativeLinuxWhy: nativeWhy,
                RAPLAvailable: true, CgroupV2: in.info.CgroupV2, CgroupV2Reason: in.info.CgroupV2Reason,
                Isolated: in.isolated, LoadgenHost: in.loadgenHost, DUTHost: in.info.Host,
                WindowSeconds: dur, ReportedSeconds: dur, SampleSeconds: delta.Seconds,
                Successes: success, Requests: in.res.Requests, Errors: in.res.Errors(), Timeouts: in.res.Timeout,
                MaxErrorRate: in.maxErrorRate, Baseline: in.baseline,
                CgroupSamplesValid:    func() bool { _, _, ok := in.smp.throttleDelta(w0, w1); return ok }(),
                CgroupSamplesReason:   "SUT and/or PostgreSQL cgroup samples do not enclose the complete measured window",
                HostBusySamplesValid:  cg.HostBusyAvailable,
                HostBusySamplesReason: "DUT host CPU-busy samples are missing or do not enclose the complete measured window",
                HostBusyCores:         cg.HostBusyCores, SUTCPUCores: cg.SUTCores, DBCPUCores: cg.DBCores,
                ThrottledUsec: uint64(cg.ThrottledSeconds * 1e6), ThrottledEvents: cg.ThrottledPeriods,
                LoadgenBound: loadgenBound, LoadgenDetail: loadgenDetail,
        })
        em.Validity = &v
        em.Quality = worstQuality(quality, q)
        if em.Quality == energy.QualityUnavailable {
                em.Unavailable = v.FirstProblem()
        } else if !metrics.Available {
                em.Unavailable = metrics.Reason
        }

        // Legacy CPU-time-share estimate, retained and explicitly deprecated.
        em.Legacy = legacyAttribution(in, cg, delta, dur, success)

        // Whole-server energy, only when an independent meter actually supplied readings.
        we := dut.WallEnergyOf(a, b, delta.Seconds, in.meterName)
        em.Wall = &model.WallEnergy{Available: we.Available, Source: we.Source, EnergyJ: we.EnergyJ,
                PowerW: we.PowerW, Method: we.Method, Reason: we.Reason}
        return em
}

// legacyAttribution reproduces the pre-v3 estimate so historical comparisons remain possible.
func legacyAttribution(in roundInput, cg *model.CgroupDiagnostics, delta sysmetrics.Delta, dur float64, success int64) *model.LegacyAttribution {
        l := &model.LegacyAttribution{Deprecated: true,
                Method: "dynamic package energy x (SUT cgroup CPU time / DUT busy CPU time)"}
        idle, haveIdle := in.idleW, in.haveIdle
        if in.baseline.Stable {
                idle, haveIdle = in.baseline.PowerW, true // the paired baseline is strictly better than the preflight one
        }
        switch {
        case !haveIdle:
                l.Reason = "no idle power baseline"
                return l
        case cg == nil || !cg.Available || cg.HostBusySeconds <= 0:
                l.Reason = "SUT or DUT CPU time is missing for the window"
                return l
        case in.withDB && cg.DBCPUSeconds <= 0:
                l.Reason = "the PostgreSQL container's CPU time could not be read"
                return l
        }
        cpu := cg.SUTCPUSeconds + cg.DBCPUSeconds
        power, joules, ok := attributeEnergy(delta.PackageJ, idle, delta.Seconds, cpu, cg.HostBusySeconds)
        if !ok {
                l.Reason = "the window used no more energy than the idle baseline: the load was too light to attribute"
                return l
        }
        l.Available, l.CPUShare, l.PowerW, l.EnergyJ = true, math.Min(cpu/cg.HostBusySeconds, 1), power, joules
        if success > 0 {
                l.PerRequestJ = joules / float64(success)
        }
        _ = dur
        return l
}

// applyEnergyMetrics turns the energy record into the per-round metric map.
//
// Raw counter values are facts and are published whenever the hardware produced them, carrying the
// quality they were taken under. Figures that would be RANKED as an implementation's efficiency
// (`energy_per_success_j`, `energy_per_1m_success_j`, the legacy `attributed_*`) are withheld when
// the measurement did not pass its validity checks, so a load-generator-limited or throttled run
// can never be presented as an efficiency result.
func applyEnergyMetrics(m map[string]model.Metric, em *model.EnergyMeasurement) {
        if em == nil || em.Source == model.EnergySourceNone {
                reason := "energy was not measured"
                if em != nil && em.Unavailable != "" {
                        reason = em.Unavailable
                }
                markUnavailable(m, energyKeys, reason)
                return
        }
        q := em.Quality
        set := func(key string, v float64, src string) {
                m[key] = model.MeasuredAt(key, v, src, q)
        }
	// A counter that did not advance produced no measurement. Publishing its zero as a value would
	// present "the CPU used nothing" as a hardware fact, so every energy key stays unavailable.
	if em.PackageEnergyJ <= 0 {
		reason := em.Unavailable
		if reason == "" {
			reason = "the RAPL package counters did not advance during the measured window"
		}
		markUnavailable(m, energyKeys, reason)
		applyLegacyMetrics(m, em)
		applyWallMetrics(m, em)
		return
	}
        // raw hardware counters
        set(model.MPackageJ, em.PackageEnergyJ, srcPackage)
        set(model.MPackageW, em.PackagePowerW, srcPackage)
        set(model.MEnergyJ, em.PackageEnergyJ, srcPackage)
        set(model.MPower, em.PackagePowerW, srcPackage)
        set(model.MEnergyWh, em.PackageEnergyJ/3600, srcPackage)
        if em.Successes > 0 {
                set(model.MEnergyPerReq, em.PackageEnergyJ/float64(em.Successes), srcPackage+" divided by successful requests (includes idle draw)")
        } else {
                m[model.MEnergyPerReq] = model.Unavailable(model.MEnergyPerReq, "no successful requests")
        }

        // derived from the paired baseline
        derivedReason := em.Unavailable
        if derivedReason == "" && em.DynamicPackageJ <= 0 {
                derivedReason = "the window used no more energy than the idle baseline"
        }
        if em.Baseline != nil && em.Baseline.Stable {
                set(model.MIdlePowerBeforeW, em.IdlePowerBeforeW, srcIdle)
                set(model.MIdlePowerAfterW, em.IdlePowerAfterW, srcIdle)
		set(model.MIdlePowerW, em.IdlePowerW, srcIdle+" (the mean of both sides: the figure every dynamic energy value subtracts)")
                set(model.MIdleEnergyJ, em.IdleEnergyJ, srcIdle)
        } else {
                reason := "no stable paired idle baseline"
                if em.Baseline != nil && em.Baseline.Reason != "" {
                        reason = em.Baseline.Reason
                }
		markUnavailable(m, []string{model.MIdlePowerBeforeW, model.MIdlePowerAfterW, model.MIdlePowerW, model.MIdleEnergyJ,
                        model.MDynPackageJ, model.MDynPackageW, model.MEnergyPerSuccess, model.MEnergyPer1M}, reason)
                applyLegacyMetrics(m, em)
                applyWallMetrics(m, em)
                return
        }
        if em.DynamicPackageJ > 0 {
                set(model.MDynPackageJ, em.DynamicPackageJ, srcDynamic)
                set(model.MDynPackageW, em.DynamicPackagePowerW, srcDynamic)
        } else {
                markUnavailable(m, []string{model.MDynPackageJ, model.MDynPackageW}, derivedReason)
        }

        // efficiency figures: only when the measurement is valid enough to be compared
        switch {
        case em.Quality == energy.QualityUnavailable:
                markUnavailable(m, []string{model.MEnergyPerSuccess, model.MEnergyPer1M},
                        "energy measurement quality is 'unavailable': "+em.Unavailable)
        case em.EnergyPerSuccessJ <= 0:
                markUnavailable(m, []string{model.MEnergyPerSuccess, model.MEnergyPer1M}, derivedReason)
        default:
                set(model.MEnergyPerSuccess, em.EnergyPerSuccessJ, srcDynamic+" divided by successful requests")
                set(model.MEnergyPer1M, em.EnergyPer1MSuccessJ, srcDynamic+" divided by successful requests, per million requests")
        }
        applyLegacyMetrics(m, em)
        applyWallMetrics(m, em)
}

func applyLegacyMetrics(m map[string]model.Metric, em *model.EnergyMeasurement) {
        keys := []string{model.MAttrPower, model.MAttrEnergyPerReq}
        switch {
        case em.Legacy == nil || !em.Legacy.Available:
                reason := "the deprecated CPU-share estimate could not be computed"
                if em.Legacy != nil && em.Legacy.Reason != "" {
                        reason = em.Legacy.Reason
                }
                markUnavailable(m, keys, reason)
        case em.Quality == energy.QualityUnavailable:
                markUnavailable(m, keys, "energy measurement quality is 'unavailable': "+em.Unavailable)
        default:
                m[model.MAttrPower] = model.MeasuredAt(model.MAttrPower, em.Legacy.PowerW, srcAttr, em.Quality)
                if em.Legacy.PerRequestJ > 0 {
                        m[model.MAttrEnergyPerReq] = model.MeasuredAt(model.MAttrEnergyPerReq, em.Legacy.PerRequestJ, srcAttr, em.Quality)
                } else {
                        m[model.MAttrEnergyPerReq] = model.Unavailable(model.MAttrEnergyPerReq, "no successful requests")
                }
        }
}

func applyWallMetrics(m map[string]model.Metric, em *model.EnergyMeasurement) {
        if em.Wall == nil || !em.Wall.Available {
                reason := "no external AC power meter is attached; whole-server energy is never derived from CPU counters"
                if em.Wall != nil && em.Wall.Reason != "" {
                        reason = em.Wall.Reason
                }
                markUnavailable(m, []string{model.MWallEnergyJ, model.MWallPowerW}, reason)
                return
        }
        src := srcWall
        if em.Wall.Source != "" {
                src = em.Wall.Source
        }
        m[model.MWallEnergyJ] = model.MeasuredAt(model.MWallEnergyJ, em.Wall.EnergyJ, src+" ("+em.Wall.Method+")", em.Quality)
        m[model.MWallPowerW] = model.MeasuredAt(model.MWallPowerW, em.Wall.PowerW, src+" ("+em.Wall.Method+")", em.Quality)
}

// roundInput assembles the measurement context of one round: the load result, the sampler readings
// and everything the energy methodology needs to describe and judge the number it produces.
func (r *Runner) roundInput(s *session, res loadresult.Result, t0, t1 time.Time, smp *sampler,
        idleBefore, idleAfter []energy.IdleWindow, extra func(*roundInput)) roundInput {
        in := roundInput{res: res, t0: t0, t1: t1, smp: smp,
                rapl: r.energyAvailable(), raplReason: r.energyReason(),
                withDB: s.suite == model.SuiteORM, info: r.DUTInfo, isolated: r.isolated(),
                loadgenHost: r.LoadgenHost, meterName: r.MeterName, maxErrorRate: s.run.Config.MaxErrorRate,
                baseline: energy.EstimateBaseline(idleBefore, idleAfter, s.run.Config.BaselinePolicy()),
        }
        if a := s.ir.Audit; a != nil && a.IdlePower.Available && a.IdlePower.Value != nil {
                in.idleW, in.haveIdle = *a.IdlePower.Value, true
        }
        if extra != nil {
                extra(&in)
        }
        return in
}

// invoke runs one round. Zrk failures are surfaced directly; malformed or missing machine-readable
// artifacts fail the round rather than being parsed from human-readable output.
func (r *Runner) invoke(ctx context.Context, s *session, ep spec.Endpoint, conns, rateStart, rateEnd int) (model.RoundResult, error) {
        if s.suite == model.SuiteORM {
                return r.invokeDirectORM(ctx, s, ep, conns, rateStart, rateEnd)
        }
        return r.invokeOnce(ctx, s, ep, conns, rateStart, rateEnd)
}

// invokeOnce performs an unsampled 5-second warm-up, then measures one Zrk run with integrity probes and
// independent sampling running only during the recorded measurement window.
func (r *Runner) invokeOnce(ctx context.Context, s *session, ep spec.Endpoint, conns, rateStart, rateEnd int) (model.RoundResult, error) {
        cfg := s.run.Config
        s.n++
        nonce := s.run.ID + "-" + strconv.Itoa(s.n)
        closed := rateStart <= 0
        // Measured rate-ramp rounds use the energy window when hardware energy is available.
        durationSec := r.measuredSeconds(cfg, rateStart)

        // A closed-loop ORM DELETE has no requested rate. Size its scratch range against the
        // conservative ORM capacity envelope and include warm-up, measured time and headroom.
        deletePer, deleteBase := 0, 0
        resetScratch := 0
        if s.suite == model.SuiteORM && ep.ID == "orm_delete" {
                budgetRate := rateEnd
                if budgetRate <= 0 {
                        budgetRate = 50_000
                }
                rows := min(max(budgetRate*(durationSec+warmupSec+15), 100_000), 3_000_000)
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
                Threads: cfg.Threads, Connections: conns, DurationSec: warmupSec, Rate: rateStart, RateEnd: rateEnd, TimeoutSec: 5,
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

        // Paired idle baseline, first half: the SUT and PostgreSQL are up and warm, warm-up has finished
        // and any post-warm-up reset is done, but no load is offered yet. Measured here, immediately
        // before the workload, so thermal state and background activity match the measured window.
        idleBefore := r.measureIdleWindows(ctx, s, "before")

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
                Threads: cfg.Threads, Connections: conns, DurationSec: durationSec, Rate: rateStart, RateEnd: rateEnd, TimeoutSec: 5,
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

        // Paired idle baseline, second half: measured immediately after the load stops, with the
        // service still running. The two sides together bracket the workload in time.
        idleAfter := r.measureIdleWindows(ctx, s, "after")

        rr, w0, w1 := buildRound(r.roundInput(s, res, t0, t1, smp, idleBefore, idleAfter,
                func(in *roundInput) {
                        in.probes, in.probeTimes, in.threads = ps, times, cfg.Threads
                }))
        rr.RawFile = r.saveRaw(s, ep, conns, rateStart, rateEnd, res.Raw, smp)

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
func (r *Runner) saveRaw(s *session, ep spec.Endpoint, conns, rateStart, rateEnd int, raw string, smp *sampler) string {
        rel := fmt.Sprintf("%s/%s/%s_c%d_rate%d-%d_%d", s.impl.Kind, s.impl.ID, ep.ID, conns, rateStart, rateEnd, s.n)
        name, err := r.St.WriteText(s.run.ID, rel, []byte(raw+"\n"+fmt.Sprintf("# samples: dut=%d cpu=%d mem=%d alloc=%d db=%d; dut errors: %s\n",
                len(smp.raw), len(smp.cpu), len(smp.mem), len(smp.allocs), len(smp.db), strings.Join(smp.errors, " | "))))
        if err != nil {
                r.Log.Error("saving raw driver output", "err", err)
                return ""
        }
        return name
}

// levelOf aggregates the rounds of one load level.
//
// Energy aggregation has one extra rule: a level may only claim the quality of its WORST round. A
// level that mixes an isolated-DUT round with a round whose baseline drifted is not an
// isolated-DUT result, and rounds measured under different qualities are never pooled.
func levelOf(kind string, fraction, target float64, rounds []model.RoundResult) *model.LevelResult {
        l := &model.LevelResult{Kind: kind, Fraction: fraction, TargetRPS: target, Rounds: rounds, Aggregate: map[string]model.Aggregated{}}
        l.EnergyCategory = model.EnergyCategoryMatched
        if kind == "capacity" {
                l.EnergyCategory = model.EnergyCategoryCapacity
        }
        l.EnergyQuality = energy.QualityIsolatedDUT
        sameEnergyQuality := len(rounds) > 0
        var firstEnergyQuality energy.Quality
        for i, rd := range rounds {
                l.LoadgenBound = l.LoadgenBound || rd.LoadgenBound
                q := energy.QualityUnavailable
                if rd.Energy != nil {
                        q = rd.Energy.Quality
                }
                if i == 0 {
                        firstEnergyQuality = q
                } else if q != firstEnergyQuality {
                        sameEnergyQuality = false
                }
                l.EnergyQuality = worstQuality(l.EnergyQuality, q)
        }
        if len(rounds) == 0 {
                l.EnergyQuality = energy.QualityUnavailable
        }
	// Rounds measured under different qualities answer different questions (one may include the
	// load generator in the package counters, the other not). Averaging them would produce a number
	// that is neither, so the whole energy aggregate is withheld and the reason names both qualities.
	mixedQualityReason := ""
	if !sameEnergyQuality {
		var labels []string
		for _, rd := range rounds {
			q := energy.QualityUnavailable
			if rd.Energy != nil {
				q = rd.Energy.Quality
			}
			label := q.Label()
			if !contains(labels, label) {
				labels = append(labels, label)
			}
		}
		mixedQualityReason = fmt.Sprintf("rounds were measured with different measurement qualities (%s): "+
			"energy results from different measurement topologies are never pooled", strings.Join(labels, ", "))
	}
        for _, key := range model.MetricOrder {
                var vals []float64
                var source, reason string
                quality := energy.QualityIsolatedDUT
                isEnergy := model.IsEnergyMetric(key)
                if isEnergy {
                        quality = energy.Quality(l.EnergyQuality)
                }
                // Rounds measured under different measurement qualities (for example an isolated-DUT
                // round next to a shared-host round) must never be pooled into one figure: the pooled
                // number would describe neither condition. Every energy aggregate of such a level is
                // withheld with this reason; the level still reports the worst of those qualities.
                if isEnergy && mixedQualityReason != "" {
                        l.Aggregate[key] = model.Aggregated{Unit: model.Units[key], Kind: model.KindOf(key), Quality: string(quality),
                                Reason: mixedQualityReason}
                        continue
                }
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
                ag := model.Aggregated{Unit: model.Units[key], Rounds: len(vals), Kind: model.KindOf(key)}
                for _, rd := range rounds {
                        if mt, ok := rd.Metrics[key]; ok && mt.Unit != "" {
                                ag.Unit = mt.Unit
                                break
                        }
                }
                if len(vals) > 0 {
                        sm := stats.Summarize(vals)
                        ag.Available, ag.Source, ag.Summary = true, source, &sm
                        if isEnergy {
                                ag.Quality = string(quality)
                        }
                } else {
                        if reason == "" {
                                reason = "not measured"
                        }
                        ag.Reason = reason
                }
                l.Aggregate[key] = ag
        }
        if kind == "ramp" {
                // RateRatio is the delivery check for the scheduled ramp. Do not infer this from
                // successful throughput: application errors reduce successful RPS without proving
                // that the load generator missed its schedule. For direct ORM runs there is no
                // separate external load-generator CPU budget, so a shortfall is Saturated rather
                // than LoadgenBound; its latency must still be withheld.
                underDelivered := false
                for _, rd := range rounds {
                        if rd.LoadgenRateRatio > 0 && rd.LoadgenRateRatio < 0.97 {
                                underDelivered = true
                        }
                }
                l.Saturated = underDelivered && !l.LoadgenBound
                var pooled map[string]float64
                var samples int64
                var pooledErr error
                if !l.LoadgenBound && !underDelivered {
                        pooled, samples, pooledErr = pooledLatency(rounds)
                }
                for _, key := range pooledLatencyKeys {
                        ag := l.Aggregate[key]
                        ag.PooledRequired = true
                        switch {
                        case l.LoadgenBound:
                                ag.PooledReason = "one or more rounds were limited by the framework load generator; pooled latency is not comparable"
                        case underDelivered:
                                ag.PooledReason = "the direct workload driver did not deliver the complete offered rate schedule; pooled latency is not comparable"
                        case pooledErr != nil:
                                ag.PooledReason = pooledErr.Error()
                        default:
                                value, ok := pooled[key]
                                if !ok || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
                                        ag.PooledReason = "merged latency histogram has no valid percentile"
                                } else {
                                        ag.PooledValue, ag.PooledSamples = &value, samples
                                }
                        }
                        l.Aggregate[key] = ag
                }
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
                if l.Kind != "ramp" {
                        continue
                }
                for _, rd := range l.Rounds {
                        if ag, ok := rd.Metrics[model.MErrorRate]; ok && ag.Value != nil && *ag.Value > cfg.MaxErrorRate {
                                fail("error rate %.2f%% during the configured ramp (%.0f average ops/s) exceeds the %.2f%% limit", 100**ag.Value, l.TargetRPS, 100*cfg.MaxErrorRate)
                                return
                        }
                }
        }
        if len(er.Levels) == 0 || len(er.Levels[0].Rounds) == 0 {
                fail("no measurements")
        }
}

var errNoCapacity = errors.New("no capacity measured")
