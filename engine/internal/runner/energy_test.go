package runner

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"benchplatform/internal/dut"
	"benchplatform/internal/energy"
	"benchplatform/internal/model"
)

// ---------------------------------------------------------------- hardware measurement

func metricOf(t *testing.T, rr model.RoundResult, key string) model.Metric {
	t.Helper()
	m, ok := rr.Metrics[key]
	if !ok {
		t.Fatalf("metric %q was not produced at all", key)
	}
	return m
}

func value(t *testing.T, rr model.RoundResult, key string) float64 {
	t.Helper()
	m := metricOf(t, rr, key)
	if !m.Available || m.Value == nil {
		t.Fatalf("%s unavailable: %s", key, m.Reason)
	}
	return *m.Value
}

func TestPackageEnergyIsMeasuredAndDynamicEnergySubtractsThePairedBaseline(t *testing.T) {
	rr, _, _ := buildRound(synthetic()) // 40 W over a 20 s window, 10 W paired idle baseline
	em := rr.Energy
	if em == nil {
		t.Fatal("every round must carry an energy record")
	}
	if em.Source != model.EnergySourceRAPL || em.Scope != model.ScopeDUTPackage {
		t.Fatalf("source %q scope %q", em.Source, em.Scope)
	}
	if em.Quality != energy.QualityIsolatedDUT {
		t.Fatalf("an isolated DUT with clean inputs is a hardware measurement, got %q (%s)", em.Quality, em.Unavailable)
	}
	if !near(em.PackageEnergyJ, 800, 1e-6) || !near(em.PackagePowerW, 40, 1e-6) {
		t.Fatalf("package energy %v J / %v W, want 800 / 40", em.PackageEnergyJ, em.PackagePowerW)
	}
	// 10 W x 20 s = 200 J idle, so 600 J are dynamic.
	if !near(em.IdleEnergyJ, 200, 1e-6) || !near(em.DynamicPackageJ, 600, 1e-6) {
		t.Fatalf("idle %v J, dynamic %v J; want 200 and 600", em.IdleEnergyJ, em.DynamicPackageJ)
	}
	if !near(em.EnergyPerSuccessJ, 600.0/40000, 1e-12) {
		t.Fatalf("energy per success %v", em.EnergyPerSuccessJ)
	}
	if !near(em.EnergyPer1MSuccessJ, 600.0/40000*1e6, 1e-6) {
		t.Fatalf("energy per 1M successes %v", em.EnergyPer1MSuccessJ)
	}
	// The same numbers must reach the metric map under the documented keys.
	for key, want := range map[string]float64{
		model.MPackageJ: 800, model.MPackageW: 40, model.MIdlePowerBeforeW: 10, model.MIdlePowerAfterW: 10,
		model.MIdleEnergyJ: 200, model.MDynPackageJ: 600, model.MDynPackageW: 30,
		model.MEnergyPerSuccess: 600.0 / 40000, model.MEnergyPer1M: 600.0 / 40000 * 1e6,
	} {
		if got := value(t, rr, key); !near(got, want, math.Max(1e-9, math.Abs(want)*1e-9)) {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
}

// The package counter covers everything on the package; it must never be multiplied by a CPU share.
func TestPackageEnergyIsNotScaledByCPUShare(t *testing.T) {
	in := synthetic()
	in.smp = syntheticSampler(time.Unix(5000, 0), 120, 40, 0.2, 1.8) // the SUT uses only 0.2 of 1.8 busy cores
	rr, _, _ := buildRound(in)
	if !near(rr.Energy.PackageEnergyJ, 800, 1e-6) {
		t.Fatalf("package energy must not depend on the SUT's CPU share: %v", rr.Energy.PackageEnergyJ)
	}
	if !near(rr.Energy.DynamicPackageJ, 600, 1e-6) {
		t.Fatalf("dynamic energy must not depend on the SUT's CPU share: %v", rr.Energy.DynamicPackageJ)
	}
	// The legacy estimate, and only it, scales with the share.
	if l := rr.Energy.Legacy; l == nil || !l.Available || !near(l.CPUShare, 0.2/1.8, 1e-6) {
		t.Fatalf("the legacy estimate should still scale by CPU share: %+v", l)
	}
}

func TestEnergyMetricsAreLabelledMeasurementDerivedOrEstimate(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	for key, want := range map[string]string{
		model.MPackageJ:         model.KindMeasurement,
		model.MPackageW:         model.KindMeasurement,
		model.MDynPackageJ:      model.KindDerived,
		model.MEnergyPerSuccess: model.KindDerived,
		model.MAttrEnergyPerReq: model.KindEstimate,
		model.MAttrPower:        model.KindEstimate,
	} {
		if got := metricOf(t, rr, key).Kind; got != want {
			t.Errorf("%s has kind %q, want %q", key, got, want)
		}
	}
	if q := metricOf(t, rr, model.MEnergyPerSuccess).Quality; q != string(energy.QualityIsolatedDUT) {
		t.Errorf("energy metrics must carry their measurement quality, got %q", q)
	}
	src := metricOf(t, rr, model.MAttrEnergyPerReq).Source
	if !strings.Contains(src, "DEPRECATED") || !strings.Contains(src, "ESTIMATE") {
		t.Errorf("the legacy attribution must announce itself as a deprecated estimate: %q", src)
	}
	if strings.Contains(metricOf(t, rr, model.MPackageJ).Source, "per-process") &&
		!strings.Contains(metricOf(t, rr, model.MPackageJ).Source, "NOT per-process") {
		t.Error("package energy must never be described as per-process energy")
	}
}

// ---------------------------------------------------------------- quality classification

func TestSharedHostIsClassifiedAsAnEstimateEvenWithPerfectInputs(t *testing.T) {
	in := synthetic()
	in.isolated = false
	rr, _, _ := buildRound(in)
	if rr.Energy.Quality != energy.QualitySharedHost {
		t.Fatalf("quality %q, want %q", rr.Energy.Quality, energy.QualitySharedHost)
	}
	// The hardware numbers are still real and still published - labelled with the weaker quality.
	if !near(value(t, rr, model.MPackageJ), 800, 1e-6) {
		t.Fatal("the package counters were still read on a shared host")
	}
	if q := metricOf(t, rr, model.MEnergyPerSuccess).Quality; q != string(energy.QualitySharedHost) {
		t.Fatalf("metric quality %q", q)
	}
}

func TestRemoteAndSharedHostResultsAreNotTheSameQuality(t *testing.T) {
	isolated, _, _ := buildRound(synthetic())
	shared := synthetic()
	shared.isolated = false
	sharedRR, _, _ := buildRound(shared)
	if isolated.Energy.Quality == sharedRR.Energy.Quality {
		t.Fatal("an isolated DUT measurement and a shared-host estimate must not share a quality")
	}
	if energy.Comparable(isolated.Energy.Quality, sharedRR.Energy.Quality) {
		t.Fatal("the two must never be reported as comparable")
	}
}

func TestWithoutCountersEnergyIsUnavailableWithTheReason(t *testing.T) {
	in := synthetic()
	in.rapl, in.raplReason = false, "no powercap on this host"
	rr, _, _ := buildRound(in)
	if rr.Energy.Quality != energy.QualityUnavailable || rr.Energy.Unavailable != "no powercap on this host" {
		t.Fatalf("energy record %+v", rr.Energy)
	}
	for _, key := range energyKeys {
		m := metricOf(t, rr, key)
		if m.Available || m.Value != nil {
			t.Errorf("%s must not have a value: %+v", key, m)
		}
		if m.Reason == "" {
			t.Errorf("%s must carry a reason", key)
		}
	}
	// Performance metrics are unaffected: energy problems never cost us a benchmark.
	if !near(value(t, rr, model.MThroughput), 2000, 0.01) {
		t.Fatal("throughput must still be measured without energy counters")
	}
}

func TestAnUnstableBaselineWithholdsDerivedEnergyButKeepsTheCounters(t *testing.T) {
	in := synthetic()
	in.baseline = energy.EstimateBaseline(nil, nil, energy.DefaultPolicy())
	rr, _, _ := buildRound(in)
	if !near(value(t, rr, model.MPackageJ), 800, 1e-6) {
		t.Fatal("the raw counters are a fact and must survive a bad baseline")
	}
	for _, key := range []string{model.MIdleEnergyJ, model.MDynPackageJ, model.MEnergyPerSuccess, model.MEnergyPer1M} {
		m := metricOf(t, rr, key)
		if m.Available || m.Value != nil {
			t.Errorf("%s cannot be computed without a baseline: %+v", key, m)
		}
	}
	if rr.Energy.DynamicPackageJ != 0 {
		t.Fatalf("an unusable baseline must not be silently replaced by zero: %+v", rr.Energy)
	}
}

func TestZeroSuccessfulRequestsYieldsNoPerRequestEnergy(t *testing.T) {
	in := synthetic()
	in.res.NonOK = in.res.Requests // everything failed
	rr, _, _ := buildRound(in)
	for _, key := range []string{model.MEnergyPerSuccess, model.MEnergyPer1M, model.MEnergyPerReq} {
		m := metricOf(t, rr, key)
		if m.Available || m.Value != nil {
			t.Errorf("%s must be unavailable without successful requests: %+v", key, m)
		}
	}
	if !near(value(t, rr, model.MPackageJ), 800, 1e-6) {
		t.Fatal("the machine still used energy; only the per-request figure is undefined")
	}
}

func TestALoadGeneratorLimitedRoundIsNotAnEfficiencyResult(t *testing.T) {
	in := synthetic()
	in.threads = 4
	in.res.CPUSeconds = 19 * 4 // Zrk burned nearly all its worker threads
	rr, _, _ := buildRound(in)
	if !rr.LoadgenBound {
		t.Fatal("the round must be flagged as load-generator bound")
	}
	if rr.Energy.Quality != energy.QualityUnavailable {
		t.Fatalf("a load-generator-limited round cannot be an energy-efficiency result: %q", rr.Energy.Quality)
	}
	for _, key := range []string{model.MEnergyPerSuccess, model.MEnergyPer1M, model.MAttrEnergyPerReq} {
		if m := metricOf(t, rr, key); m.Available {
			t.Errorf("%s must be withheld: it would measure the load generator", key)
		}
	}
	// The absolute hardware readings remain, because the packages really did use that energy.
	if !near(value(t, rr, model.MPackageJ), 800, 1e-6) {
		t.Fatal("package energy stays available")
	}
}

func TestALoadGeneratorBoundLevelWithholdsEfficiencyAggregates(t *testing.T) {
	in := synthetic()
	in.threads = 4
	in.res.CPUSeconds = 19 * 4
	bound, _, _ := buildRound(in)
	l := levelOf("capacity", 0, 0, []model.RoundResult{bound})
	if l.EnergyCategory != model.EnergyCategoryCapacity {
		t.Fatalf("a capacity run is its own energy category, got %q", l.EnergyCategory)
	}
	ag := l.Aggregate[model.MEnergyPerSuccess]
	if ag.Available || ag.Summary != nil {
		t.Fatalf("a load-generator-bound level must not publish an efficiency aggregate: %+v", ag)
	}
	if !strings.Contains(ag.Reason, "load generator") {
		t.Fatalf("the reason must name the cause: %q", ag.Reason)
	}
}

func TestLevelTakesTheWorstQualityOfItsRounds(t *testing.T) {
	good, _, _ := buildRound(synthetic())
	sharedIn := synthetic()
	sharedIn.isolated = false
	shared, _, _ := buildRound(sharedIn)

	if l := levelOf("fixed", 0.9, 2000, []model.RoundResult{good, good}); l.EnergyQuality != energy.QualityIsolatedDUT {
		t.Fatalf("two isolated rounds make an isolated level, got %q", l.EnergyQuality)
	}
	l := levelOf("fixed", 0.9, 2000, []model.RoundResult{good, shared})
	if l.EnergyQuality != energy.QualitySharedHost {
		t.Fatalf("a level is only as good as its worst round, got %q", l.EnergyQuality)
	}
	ag := l.Aggregate[model.MEnergyPerSuccess]
	if q := ag.Quality; q != string(energy.QualitySharedHost) {
		t.Fatalf("the aggregate must carry the worst quality, got %q", q)
	}
	if ag.Available || ag.Summary != nil {
		t.Fatalf("mixed isolated/shared-host rounds must not be pooled: %+v", ag)
	}
	if !strings.Contains(ag.Reason, "different measurement qualities") {
		t.Fatalf("mixed-quality rejection reason missing: %q", ag.Reason)
	}
	if l.EnergyCategory != model.EnergyCategoryMatched {
		t.Fatalf("a fixed-rate level is the matched energy category, got %q", l.EnergyCategory)
	}
}

// ---------------------------------------------------------------- window timing

func TestEnergyWindowUsesRealReadingsAndReportsItsOwnDuration(t *testing.T) {
	in := synthetic()
	rr, w0, w1 := buildRound(in)
	if w1.Sub(w0) != 20*time.Second {
		t.Fatalf("the load generator's window is 20 s, got %v", w1.Sub(w0))
	}
	// The energy duration comes from the DUT's monotonic clock between two readings that exist.
	if !near(rr.Energy.DurationSec, 20, 0.26) {
		t.Fatalf("energy window duration %v s must match the measured window within one sampling interval", rr.Energy.DurationSec)
	}
	if v := rr.Energy.Validity; v == nil || !v.OK() {
		t.Fatalf("validity: %+v", v)
	}
}

func TestMisalignedEnergyWindowIsRejected(t *testing.T) {
	in := synthetic()
	// The sampler only covers the first 5 s of a 20 s window: readings stop early.
	in.smp = syntheticSampler(time.Unix(5000, 0), 60, 40, 1.5, 1.8)
	rr, _, _ := buildRound(in)
	if rr.Energy.Quality != energy.QualityUnavailable {
		t.Fatalf("energy samples that do not cover the window must not be trusted: %q (%.3f s)",
			rr.Energy.Quality, rr.Energy.DurationSec)
	}
	if !strings.Contains(rr.Energy.Unavailable, "skew") {
		t.Fatalf("the reason must name the window skew: %q", rr.Energy.Unavailable)
	}
}

func TestNoEnergyReadingsAtAllIsReportedNotGuessed(t *testing.T) {
	in := synthetic()
	in.smp = &sampler{info: onePackage()}
	rr, _, _ := buildRound(in)
	if rr.Energy.Quality != energy.QualityUnavailable || rr.Energy.PackageEnergyJ != 0 {
		t.Fatalf("without readings nothing may be reported: %+v", rr.Energy)
	}
	if !strings.Contains(rr.Energy.Unavailable, "encloses the measured window") {
		t.Fatalf("unhelpful reason: %q", rr.Energy.Unavailable)
	}
}

// ---------------------------------------------------------------- cgroup diagnostics

func TestCgroupDiagnosticsExplainWhereTheCPUTimeWent(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	cg := rr.Energy.Cgroup
	if cg == nil || !cg.Available {
		t.Fatalf("cgroup diagnostics missing: %+v", cg)
	}
	if !near(cg.SUTCPUSeconds, 30, 1e-6) || !near(cg.SUTCores, 1.5, 1e-6) {
		t.Fatalf("SUT CPU %v s / %v cores, want 30 / 1.5", cg.SUTCPUSeconds, cg.SUTCores)
	}
	if !near(cg.HostBusySeconds, 36, 1e-6) || !near(cg.HostBusyCores, 1.8, 1e-6) {
		t.Fatalf("host busy %v s / %v cores, want 36 / 1.8", cg.HostBusySeconds, cg.HostBusyCores)
	}
	// 1.5 of 1.8 busy cores is the SUT; the rest is unexplained.
	if !near(cg.UnexplainedCPUShare, 1-30.0/36.0, 1e-6) {
		t.Fatalf("unexplained share %v", cg.UnexplainedCPUShare)
	}
	if cg.SUTProcs != 7 {
		t.Fatalf("the cgroup sub-tree process count must be preserved, got %d", cg.SUTProcs)
	}
}

func TestThrottlingIsDetectedAndInvalidatesTheEnergyResult(t *testing.T) {
	in := synthetic()
	for i := range in.smp.raw {
		if in.smp.raw[i].SUT != nil && i > 60 {
			in.smp.raw[i].SUT.CPU.NrThrottled = 9
			in.smp.raw[i].SUT.CPU.ThrottledUsec = 400_000
		}
	}
	rr, _, _ := buildRound(in)
	cg := rr.Energy.Cgroup
	if cg.ThrottledPeriods != 9 || !near(cg.ThrottledSeconds, 0.4, 1e-9) {
		t.Fatalf("throttling not accounted: %+v", cg)
	}
	if rr.Energy.Quality != energy.QualityUnavailable {
		t.Fatalf("a throttled SUT measures its quota, not the implementation: %q", rr.Energy.Quality)
	}
}

// ---------------------------------------------------------------- serialisation

func TestEnergyRecordSerialisesWithEveryRequiredField(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	data, err := json.Marshal(rr)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		`"energy"`, `"methodology"`, `"quality"`, `"scope"`, `"source"`,
		`"dut_host"`, `"dut_cpu_model"`, `"cpu_packages"`, `"rapl_domains"`, `"loadgen_host"`,
		`"package_energy_j"`, `"per_domain_j"`, `"measurement_duration_seconds"`, `"successful_requests"`,
		`"idle_power_before_w"`, `"idle_power_after_w"`, `"idle_energy_j"`,
		`"dynamic_package_energy_j"`, `"energy_per_success_j"`, `"energy_per_1m_success_j"`,
		`"idle_baseline"`, `"validity"`, `"cgroup"`, `"wall_energy"`, `"legacy_cpu_share_estimate"`,
	} {
		if !strings.Contains(string(data), key) {
			t.Errorf("the serialised round is missing %s", key)
		}
	}
	var back model.RoundResult
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Energy == nil || !near(back.Energy.DynamicPackageJ, rr.Energy.DynamicPackageJ, 1e-9) {
		t.Fatalf("the energy record did not survive the round trip: %+v", back.Energy)
	}
	if back.Energy.Quality != energy.QualityIsolatedDUT {
		t.Fatalf("quality lost in serialisation: %q", back.Energy.Quality)
	}
	if len(back.Energy.RAPLDomains) != 2 {
		t.Fatalf("RAPL domains lost: %v", back.Energy.RAPLDomains)
	}
	if back.Energy.PerDomainJ["package-0/dram"] == 0 {
		t.Fatalf("individual domain readings must be preserved: %v", back.Energy.PerDomainJ)
	}
}

func TestPerDomainReadingsArePreservedWithoutBeingSummed(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	em := rr.Energy
	// The fixture advances dram at a quarter of the package rate; it must not be in the total.
	if !near(em.PerDomainJ["package-0"], 800, 1e-6) {
		t.Fatalf("package-0 reading %v", em.PerDomainJ["package-0"])
	}
	if !near(em.PerDomainJ["package-0/dram"], 200, 1e-6) {
		t.Fatalf("dram reading %v, want 200 preserved separately", em.PerDomainJ["package-0/dram"])
	}
	if !near(em.PackageEnergyJ, 800, 1e-6) {
		t.Fatalf("the dram sub-domain must not be added to its parent package: %v", em.PackageEnergyJ)
	}
	if em.CPUPackages != 1 {
		t.Fatalf("packages = %d, want 1", em.CPUPackages)
	}
}

func TestWallEnergyIsAbsentWithoutAMeter(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	if rr.Energy.Wall == nil || rr.Energy.Wall.Available {
		t.Fatalf("whole-server energy must not be fabricated: %+v", rr.Energy.Wall)
	}
	for _, key := range []string{model.MWallEnergyJ, model.MWallPowerW} {
		if m := metricOf(t, rr, key); m.Available {
			t.Errorf("%s must be unavailable without a meter", key)
		}
	}
}

func TestWallEnergyAppearsWhenAMeterReports(t *testing.T) {
	in := synthetic()
	in.meterName = "lab PDU outlet 3"
	for i := range in.smp.raw {
		w, j := 150.0, float64(i)*0.25*150
		in.smp.raw[i].WallPowerW, in.smp.raw[i].WallEnergyJ = &w, &j
	}
	rr, _, _ := buildRound(in)
	if rr.Energy.Wall == nil || !rr.Energy.Wall.Available {
		t.Fatalf("the meter readings must be used: %+v", rr.Energy.Wall)
	}
	if !near(rr.Energy.Wall.EnergyJ, 150*20, 1e-6) {
		t.Fatalf("wall energy %v J, want 3000", rr.Energy.Wall.EnergyJ)
	}
	if got := value(t, rr, model.MWallEnergyJ); !near(got, 3000, 1e-6) {
		t.Fatalf("wall_energy_j = %v", got)
	}
	if src := metricOf(t, rr, model.MWallEnergyJ).Source; !strings.Contains(src, "lab PDU") {
		t.Fatalf("the meter must be named in the source: %q", src)
	}
}

// ---------------------------------------------------------------- legacy compatibility

func TestLegacyCPUShareEstimateIsRetainedAndMarkedDeprecated(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	l := rr.Energy.Legacy
	if l == nil || !l.Available || !l.Deprecated {
		t.Fatalf("the legacy estimate must be retained and flagged deprecated: %+v", l)
	}
	// dynamic 600 J x (30 SUT CPU-s / 36 busy CPU-s) = 500 J over 20 s = 25 W
	if !near(l.EnergyJ, 500, 1e-6) || !near(l.PowerW, 25, 1e-6) {
		t.Fatalf("legacy estimate %v J / %v W, want 500 / 25", l.EnergyJ, l.PowerW)
	}
	if !near(l.PerRequestJ, 500.0/40000, 1e-12) {
		t.Fatalf("legacy per-request %v", l.PerRequestJ)
	}
	if got := value(t, rr, model.MAttrEnergyPerReq); !near(got, 500.0/40000, 1e-12) {
		t.Fatalf("the legacy metric key must keep working for existing consumers: %v", got)
	}
}

func TestLegacyEstimateUsesThePairedBaselineWhenAvailable(t *testing.T) {
	in := synthetic()
	in.idleW, in.haveIdle = 35, true // a stale preflight reading, far from the paired baseline of 10 W
	rr, _, _ := buildRound(in)
	// With the paired baseline (10 W) the dynamic energy is 600 J, not 800 - 35*20 = 100 J.
	if !near(rr.Energy.Legacy.EnergyJ, 500, 1e-6) {
		t.Fatalf("the legacy estimate must prefer the paired baseline, got %v J", rr.Energy.Legacy.EnergyJ)
	}
}

func TestAttributeEnergyIsDynamicEnergyTimesCPUShare(t *testing.T) {
	// 20 s window used 1000 J; the machine idles at 20 W (400 J), so 600 J are dynamic.
	// The system under test used 8 of the 12 busy CPU seconds: it gets two thirds, 400 J = 20 W.
	power, joules, ok := attributeEnergy(1000, 20, 20, 8, 12)
	if !ok || math.Abs(joules-400) > 1e-9 || math.Abs(power-20) > 1e-9 {
		t.Fatalf("got %v W, %v J, ok=%v; want 20 W, 400 J", power, joules, ok)
	}
	if _, j, _ := attributeEnergy(1000, 20, 20, 30, 12); math.Abs(j-600) > 1e-9 {
		t.Fatalf("a share above 100%% is capped at the dynamic energy, got %v", j)
	}
	if _, _, ok := attributeEnergy(300, 20, 20, 8, 12); ok {
		t.Fatal("a window that used less than the idle baseline cannot be attributed")
	}
	if _, _, ok := attributeEnergy(1000, 20, 20, 8, 0); ok {
		t.Fatal("no host CPU activity, no attribution")
	}
	if _, _, ok := attributeEnergy(0, 20, 20, 8, 12); ok {
		t.Fatal("a RAPL counter that did not advance gives nothing")
	}
}

func TestLoadgenBoundNeedsNearlyAllThreadsBusy(t *testing.T) {
	if !loadgenBound(36, 10, 4) { // 3.6 cores busy of 4 threads
		t.Fatal("Zrk using 90% of its OS threads is the bottleneck")
	}
	if loadgenBound(20, 10, 4) { // 2 cores of 4: waiting for the server
		t.Fatal("a mostly idle load generator is not the bottleneck")
	}
	if loadgenBound(10, 0, 4) || loadgenBound(10, 10, 0) {
		t.Fatal("no wall time or no threads: no verdict")
	}
}

func TestLoadgenBoundUsesZrkProcessCPU(t *testing.T) {
	if !loadgenBound(36, 10, 4) {
		t.Fatal("3.6 busy cores of 4 is a load-generator bound")
	}
	if loadgenBound(20, 10, 4) {
		t.Fatal("2 busy cores of 4 is not a load-generator bound")
	}
}

func TestLevelRemembersALoadGeneratorBottleneck(t *testing.T) {
	rounds := []model.RoundResult{{Round: 1}, {Round: 2, LoadgenBound: true}}
	if !levelOf("capacity", 0, 1e6, rounds).LoadgenBound {
		t.Fatal("one bound round makes the capacity a floor")
	}
	if levelOf("capacity", 0, 1e6, rounds[:1]).LoadgenBound {
		t.Fatal("no bound round, no flag")
	}
}

func TestFixedRateClientBackpressureInvalidatesLatency(t *testing.T) {
	in := synthetic()
	in.threads = 4
	in.res.RateRatio = 0.91
	rr, _, _ := buildRound(in)
	if !rr.LoadgenBound {
		t.Fatal("a fixed-rate client that delivered less than 97% of its schedule must be flagged")
	}
	for _, key := range []string{model.MLatAvg, model.MLatP50, model.MLatP90, model.MLatP95, model.MLatP99} {
		if metric := rr.Metrics[key]; metric.Available || metric.Value != nil || metric.Reason == "" {
			t.Errorf("%s must be unavailable when Zrk misses the offered rate: %+v", key, metric)
		}
	}
	if metric := rr.Metrics[model.MThroughput]; !metric.Available || metric.Value == nil {
		t.Fatal("achieved throughput remains a useful lower bound")
	}
}

func TestClientLimitedFixedLevelIsNotMislabelledSUTSaturated(t *testing.T) {
	rounds := []model.RoundResult{{Round: 1, LoadgenBound: true}}
	if level := levelOf("fixed", 0.9, 1000, rounds); level.Saturated {
		t.Fatal("a client-limited run must not be labelled as SUT saturation")
	}
}

// ---------------------------------------------------------------- benchmark methodology

// Matched fixed-rate levels carry the energy comparison, so they use the energy window length and
// repetition count. Capacity runs are a separate category and keep the normal duration.
func TestEnergyRunsUseTheirOwnDurationAndRepetitions(t *testing.T) {
	cfg := model.RunConfig{DurationSec: 10, Rounds: 2}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	withEnergy := &Runner{DUT: stubSource{isolated: true, rapl: true}, DUTInfo: dut.HostInfo{RAPLAvailable: true}}
	noEnergy := &Runner{}

	if got := withEnergy.measuredSeconds(cfg, 5000); got != cfg.EnergyDuration() {
		t.Fatalf("a fixed-rate energy run uses the energy window: got %d, want %d", got, cfg.EnergyDuration())
	}
	if got := withEnergy.measuredSeconds(cfg, 0); got != cfg.DurationSec {
		t.Fatalf("a capacity run keeps the normal duration: got %d, want %d", got, cfg.DurationSec)
	}
	if got := noEnergy.measuredSeconds(cfg, 5000); got != cfg.DurationSec {
		t.Fatalf("without energy nothing changes: got %d, want %d", got, cfg.DurationSec)
	}
	if got := withEnergy.rampRounds(cfg); got != 2 || got != cfg.EnergyRoundCount() {
		t.Fatalf("energy and ordinary ramps must both default to two rounds: got %d, energy_rounds=%d", got, cfg.EnergyRoundCount())
	}
	if got := noEnergy.rampRounds(cfg); got != cfg.Rounds {
		t.Fatalf("non-energy levels must preserve configured rounds: got %d, want %d", got, cfg.Rounds)
	}
}

func TestCapacityAndFixedRateAreSeparateEnergyCategories(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	if c := levelOf("capacity", 0, 0, []model.RoundResult{rr}).EnergyCategory; c != model.EnergyCategoryCapacity {
		t.Fatalf("capacity category %q", c)
	}
	if c := levelOf("fixed", 0.9, 2000, []model.RoundResult{rr}).EnergyCategory; c != model.EnergyCategoryMatched {
		t.Fatalf("fixed-rate category %q", c)
	}
}

// stubSource is a dut.Source that only answers the questions the methodology selection asks.
type stubSource struct {
	isolated bool
	rapl     bool
}

func (s stubSource) Host(context.Context) (dut.HostInfo, error) {
	return dut.HostInfo{RAPLAvailable: s.rapl}, nil
}
func (s stubSource) Sample(context.Context, dut.Targets) (dut.Sample, error) {
	return dut.Sample{}, nil
}
func (s stubSource) Isolated() bool   { return s.isolated }
func (s stubSource) Describe() string { return "stub" }
func (s stubSource) Close() error     { return nil }

// The figure every dynamic energy value subtracts is itself a published attribute: without it a reader
// cannot reproduce dynamic_package_energy_j from the data.
func TestIdlePowerBaselineIsPublished(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	m := metricOf(t, rr, model.MIdlePowerW)
	if !m.Available || m.Value == nil || !near(*m.Value, 10, 1e-9) {
		t.Fatalf("idle_power_w must carry the paired baseline: %+v", m)
	}
	if m.Kind != model.KindMeasurement || m.Quality != string(energy.QualityIsolatedDUT) {
		t.Fatalf("idle_power_w must be labelled as a hardware measurement with its quality: %+v", m)
	}
	if got := value(t, rr, model.MIdleEnergyJ); !near(got, *m.Value*rr.Energy.DurationSec, 1e-6) {
		t.Fatalf("idle energy must be the published idle power times the window: %v vs %v x %v", got, *m.Value, rr.Energy.DurationSec)
	}
}

// A counter that did not advance produced no measurement. Publishing its zero would present "the CPU
// used nothing" as a hardware fact, and it would rank as the most efficient implementation.
func TestACounterThatDidNotAdvanceIsUnavailableNotZero(t *testing.T) {
	in := synthetic()
	for i := range in.smp.raw {
		if in.smp.raw[i].Energy != nil {
			in.smp.raw[i].Energy.UJ = []uint64{1000, 500}
		}
	}
	rr, _, _ := buildRound(in)
	for _, key := range []string{model.MPackageJ, model.MPackageW, model.MPower, model.MEnergyJ, model.MEnergyWh,
		model.MEnergyPerReq, model.MEnergyPerSuccess, model.MEnergyPer1M, model.MDynPackageJ, model.MIdleEnergyJ} {
		m := metricOf(t, rr, key)
		if m.Available || m.Value != nil {
			t.Errorf("%s must not publish a zero counter as a measurement: %+v", key, m)
		}
		if m.Reason == "" {
			t.Errorf("%s must explain why it is unavailable", key)
		}
	}
}

// Readings that stop before the window ends must be reported as the misalignment they are, with the
// covered fraction, so the operator can see that the sampler stopped early.
func TestASamplerThatStopsEarlyReportsTheSkew(t *testing.T) {
	in := synthetic()
	in.smp = syntheticSampler(time.Unix(5000, 0), 60, 40, 1.5, 1.8) // covers 5010..5015 of the 5010..5030 window
	rr, _, _ := buildRound(in)
	if rr.Energy.Quality != energy.QualityUnavailable {
		t.Fatalf("a misaligned window must not be trusted: %q", rr.Energy.Quality)
	}
	if !strings.Contains(rr.Energy.Unavailable, "skew") || !strings.Contains(rr.Energy.Unavailable, "5.000 s of the 20.000 s") {
		t.Fatalf("the reason must name the covered span and the skew: %q", rr.Energy.Unavailable)
	}
}

// The cgroup record declares user and system CPU time; they must actually be filled, because "the same
// total CPU time" can be mostly user or mostly kernel work.
func TestCgroupDiagnosticsCarryUserAndSystemCPUTime(t *testing.T) {
	rr, _, _ := buildRound(synthetic())
	cg := rr.Energy.Cgroup
	if cg == nil || !cg.Available {
		t.Fatalf("cgroup diagnostics missing: %+v", cg)
	}
	// The synthetic SUT burns 1.5 cores for 20 s = 30 CPU seconds, all of it user time.
	if !near(cg.SUTUserSeconds, 30, 1e-6) {
		t.Fatalf("user CPU seconds %v, want 30", cg.SUTUserSeconds)
	}
	if !near(cg.SUTSysSeconds, 0, 1e-9) {
		t.Fatalf("system CPU seconds %v, want 0", cg.SUTSysSeconds)
	}
	if !near(cg.SUTUserSeconds+cg.SUTSysSeconds, cg.SUTCPUSeconds, 1e-9) {
		t.Fatalf("user + system must add up to the cgroup total: %v + %v vs %v", cg.SUTUserSeconds, cg.SUTSysSeconds, cg.SUTCPUSeconds)
	}
}
