package energy

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

func windows(n int, watts float64, when string) []IdleWindow {
	out := make([]IdleWindow, n)
	for i := range out {
		out[i] = IdleWindow{Seconds: 8, PackageJ: watts * 8, HostBusy: 0.4 * 8, When: when}
	}
	return out
}

func TestPairedBaselineAveragesBothSides(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 21, "after"), DefaultPolicy())
	if !b.Stable {
		t.Fatalf("a 5%% difference is within the drift limit: %s", b.Reason)
	}
	if !near(b.PowerBeforeW, 20) || !near(b.PowerAfterW, 21) || !near(b.PowerW, 20.5) {
		t.Fatalf("before %v, after %v, used %v; want 20 / 21 / 20.5", b.PowerBeforeW, b.PowerAfterW, b.PowerW)
	}
}

func TestBaselineNeedsWindowsOnBothSides(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), nil, DefaultPolicy())
	if b.Stable {
		t.Fatal("a baseline measured only before the workload cannot track drift and must be refused")
	}
	if !strings.Contains(b.Reason, "before and after") {
		t.Fatalf("unhelpful reason: %q", b.Reason)
	}
	if b.PowerW != 0 {
		t.Fatalf("an unusable baseline must not report a power to subtract, got %v", b.PowerW)
	}
}

func TestUnsteadyBaselineIsRejectedWithAReason(t *testing.T) {
	before := windows(2, 20, "before")
	before[1].PackageJ = 30 * 8 // one window 50 % higher
	b := EstimateBaseline(before, windows(2, 20, "after"), DefaultPolicy())
	if b.Stable {
		t.Fatal("a 50 % spread between idle windows is not a usable baseline")
	}
	if !strings.Contains(b.Reason, "not steady") {
		t.Fatalf("unhelpful reason: %q", b.Reason)
	}
}

func TestDriftingBaselineIsRejected(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 26, "after"), DefaultPolicy())
	if b.Stable {
		t.Fatal("26 W after versus 20 W before is drift: the machine had not settled")
	}
	if !strings.Contains(b.Reason, "drifted") && !strings.Contains(b.Reason, "not steady") {
		t.Fatalf("unhelpful reason: %q", b.Reason)
	}
}

func TestBusyMachineIsNotAnIdleBaseline(t *testing.T) {
	before, after := windows(2, 20, "before"), windows(2, 20, "after")
	for i := range before {
		before[i].HostBusy = 4 * 8 // 4 busy cores while supposedly idle
		after[i].HostBusy = 4 * 8
	}
	b := EstimateBaseline(before, after, DefaultPolicy())
	if b.Stable {
		t.Fatal("4 busy cores is not idle; the baseline would absorb that work")
	}
	if !strings.Contains(b.Reason, "not idle") {
		t.Fatalf("unhelpful reason: %q", b.Reason)
	}
}

func TestComputeDerivesDynamicEnergyAndPerRequestCost(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 20, "after"), DefaultPolicy())
	m := Compute(Window{Seconds: 20, PackageJ: 1000, Packages: 1, Successes: 40000}, b)
	if !m.Available {
		t.Fatalf("unavailable: %s", m.Reason)
	}
	// 20 W x 20 s = 400 J idle, so 600 J are dynamic.
	if !near(m.IdleEnergyJ, 400) || !near(m.DynamicPackageJ, 600) || !near(m.DynamicPackagePowerW, 30) {
		t.Fatalf("idle %v, dynamic %v J / %v W; want 400, 600, 30", m.IdleEnergyJ, m.DynamicPackageJ, m.DynamicPackagePowerW)
	}
	if !near(m.PackagePowerW, 50) {
		t.Fatalf("package power %v, want 50", m.PackagePowerW)
	}
	if !near(m.EnergyPerSuccessJ, 0.015) || !near(m.EnergyPer1MSuccessJ, 15000) {
		t.Fatalf("per request %v J, per 1M %v J; want 0.015 and 15000", m.EnergyPerSuccessJ, m.EnergyPer1MSuccessJ)
	}
	// The raw counter reading must survive untouched next to the derived values.
	if !near(m.PackageEnergyJ, 1000) {
		t.Fatalf("raw package energy was modified: %v", m.PackageEnergyJ)
	}
}

func TestComputeRefusesAnUnstableBaselineRatherThanAssumingZero(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), nil, DefaultPolicy())
	m := Compute(Window{Seconds: 20, PackageJ: 1000, Successes: 40000}, b)
	if m.Available {
		t.Fatal("without a usable baseline there is no dynamic energy")
	}
	if m.DynamicPackageJ != 0 || m.EnergyPerSuccessJ != 0 {
		t.Fatalf("a missing baseline must not silently become 0 W: %+v", m)
	}
	if !strings.Contains(m.Reason, "idle baseline") {
		t.Fatalf("unhelpful reason: %q", m.Reason)
	}
	// The raw hardware reading is still a fact and must be kept.
	if !near(m.PackageEnergyJ, 1000) || !near(m.PackagePowerW, 50) {
		t.Fatalf("the raw counters must survive an unusable baseline: %+v", m)
	}
}

func TestComputeRefusesAWindowBelowTheBaseline(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 20, "after"), DefaultPolicy())
	m := Compute(Window{Seconds: 20, PackageJ: 300, Successes: 100}, b)
	if m.Available {
		t.Fatal("a window that used less than the idle baseline cannot yield dynamic energy")
	}
	if m.EnergyPerSuccessJ != 0 {
		t.Fatalf("no per-request figure may be produced: %+v", m)
	}
	if !strings.Contains(m.Reason, "too light") {
		t.Fatalf("unhelpful reason: %q", m.Reason)
	}
}

func TestComputeWithZeroSuccessfulRequests(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 20, "after"), DefaultPolicy())
	m := Compute(Window{Seconds: 20, PackageJ: 1000, Successes: 0}, b)
	if m.Available {
		t.Fatal("energy per request is undefined without successful requests")
	}
	if m.EnergyPerSuccessJ != 0 || math.IsInf(m.EnergyPerSuccessJ, 0) || math.IsNaN(m.EnergyPerSuccessJ) {
		t.Fatalf("division by zero leaked into the result: %+v", m)
	}
	// Dynamic energy itself is still well defined: the machine really used it.
	if !near(m.DynamicPackageJ, 600) {
		t.Fatalf("dynamic energy %v, want 600", m.DynamicPackageJ)
	}
	if !strings.Contains(m.Reason, "no successful requests") {
		t.Fatalf("unhelpful reason: %q", m.Reason)
	}
}

func TestComputeRefusesAZeroLengthOrZeroEnergyWindow(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 20, "after"), DefaultPolicy())
	if m := Compute(Window{Seconds: 0, PackageJ: 100, Successes: 10}, b); m.Available {
		t.Fatal("a window with no duration is not a measurement")
	}
	m := Compute(Window{Seconds: 20, PackageJ: 0, Successes: 10}, b)
	if m.Available || !strings.Contains(m.Reason, "did not advance") {
		t.Fatalf("a counter that did not advance must be reported as such: %+v", m)
	}
}

func TestQualityComparability(t *testing.T) {
	if Comparable(QualityIsolatedDUT, QualitySharedHost) {
		t.Fatal("a hardware measurement and a shared-host estimate are not comparable")
	}
	if Comparable(QualityUnavailable, QualityUnavailable) {
		t.Fatal("two unavailable results are not a comparison")
	}
	if !Comparable(QualityIsolatedDUT, QualityIsolatedDUT) {
		t.Fatal("two isolated-DUT measurements are comparable")
	}
	if !QualityIsolatedDUT.Trusted() || QualitySharedHost.Trusted() || QualityUnavailable.Trusted() {
		t.Fatal("only an isolated DUT measurement is trusted")
	}
	if !strings.Contains(QualitySharedHost.Label(), "estimate") {
		t.Fatalf("the shared-host label must say it is an estimate, got %q", QualitySharedHost.Label())
	}
}

func TestMethodologyNameIsVersioned(t *testing.T) {
	if MethodologyVersion < 3 {
		t.Fatalf("the redesign is methodology 3 or later, got %d", MethodologyVersion)
	}
	if Name != "breeze-energy/3" {
		t.Fatalf("methodology name %q", Name)
	}
}

// The whole record must survive a JSON round trip: it is stored in the snapshot and published.
func TestMetricsAndBaselineSerialiseWithStableKeys(t *testing.T) {
	b := EstimateBaseline(windows(2, 20, "before"), windows(2, 21, "after"), DefaultPolicy())
	m := Compute(Window{Seconds: 20, PackageJ: 1000, Packages: 2,
		PerDomainJ: map[string]float64{"package-0": 600, "package-1": 400, "package-0/dram": 90}, Successes: 40000}, b)
	data, err := json.Marshal(struct {
		Metrics  Metrics  `json:"metrics"`
		Baseline Baseline `json:"baseline"`
	}{m, b})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"package_energy_j", "idle_power_before_w", "idle_power_after_w", "idle_energy_j",
		"dynamic_package_energy_j", "energy_per_success_j", "energy_per_1m_success_j", "per_domain_j",
		"successful_requests", "measurement_duration_seconds", "spread_ratio", "drift_ratio"} {
		if !strings.Contains(string(data), `"`+key+`"`) {
			t.Fatalf("the serialised record is missing %q: %s", key, data)
		}
	}
	var back struct {
		Metrics  Metrics  `json:"metrics"`
		Baseline Baseline `json:"baseline"`
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !near(back.Metrics.DynamicPackageJ, m.DynamicPackageJ) || !near(back.Baseline.PowerW, b.PowerW) {
		t.Fatalf("values changed across the round trip: %+v / %+v", back.Metrics, back.Baseline)
	}
	if len(back.Metrics.PerDomainJ) != 3 {
		t.Fatalf("individual domain readings must survive: %+v", back.Metrics.PerDomainJ)
	}
}
