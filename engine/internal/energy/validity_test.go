package energy

import (
	"strings"
	"testing"
)

// goodInputs is a measurement that should pass everything: isolated DUT, steady baseline, quiet
// machine, no errors, no throttling, the sampled window matching the load generator's.
func goodInputs() Inputs {
	return Inputs{
		NativeLinux: true, RAPLAvailable: true, CgroupV2: true,
		CgroupSamplesValid: true, HostBusySamplesValid: true,
		Isolated: true, LoadgenHost: "loadgen-01", DUTHost: "dut-01",
		WindowSeconds: 30, ReportedSeconds: 30, SampleSeconds: 30.2,
		Successes: 900000, Requests: 900000, Errors: 0, MaxErrorRate: 0.01,
		Baseline:      EstimateBaseline(windows(2, 20, "before"), windows(2, 20, "after"), DefaultPolicy()),
		HostBusyCores: 6, SUTCPUCores: 5.4, DBCPUCores: 0,
	}
}

func check(t *testing.T, v Validity, name string) Check {
	t.Helper()
	for _, c := range v.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("check %q was not run; checks: %+v", name, v.Checks)
	return Check{}
}

func TestAnIsolatedDUTWithCleanInputsIsAHardwareMeasurement(t *testing.T) {
	v, q := Validate(goodInputs())
	if q != QualityIsolatedDUT {
		t.Fatalf("quality %q, want %q (problems: %v)", q, QualityIsolatedDUT, v.Problems())
	}
	if !v.OK() {
		t.Fatalf("every check should pass: %v", v.Problems())
	}
}

func TestASharedHostIsNeverMoreThanAnEstimate(t *testing.T) {
	in := goodInputs()
	in.Isolated = false
	v, q := Validate(in)
	if q != QualitySharedHost {
		t.Fatalf("quality %q, want %q", q, QualitySharedHost)
	}
	c := check(t, v, "isolated_load_generator")
	if c.OK {
		t.Fatal("sharing the packages with the load generator is not isolation")
	}
	if !strings.Contains(c.Detail, "estimate") {
		t.Fatalf("the detail must say the figure is an estimate: %q", c.Detail)
	}
}

// Perfect-looking numbers on a shared host are still only an estimate: quality is decided by
// topology, not by how good the numbers look.
func TestQualityIsDecidedByTopologyNotByTheNumbers(t *testing.T) {
	in := goodInputs()
	in.Isolated = false
	in.Errors, in.ThrottledUsec, in.LoadgenBound = 0, 0, false
	if _, q := Validate(in); q != QualitySharedHost {
		t.Fatalf("flawless numbers on a shared host are still an estimate, got %q", q)
	}
}

func TestMissingHardwareMakesTheResultUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch func(*Inputs)
		check string
	}{
		{"no RAPL", func(i *Inputs) { i.RAPLAvailable = false; i.RAPLReason = "no powercap" }, "rapl_counters"},
		{"not native Linux", func(i *Inputs) { i.NativeLinux = false; i.NativeLinuxWhy = "WSL" }, "native_linux"},
		{"no successes", func(i *Inputs) { i.Successes = 0 }, "successful_requests"},
		{"no window", func(i *Inputs) { i.WindowSeconds = 0 }, "window_alignment"},
		{"no cgroup window samples", func(i *Inputs) { i.CgroupSamplesValid = false; i.CgroupSamplesReason = "cgroup samples missing" }, "cgroup_window_samples"},
		{"no host busy window samples", func(i *Inputs) { i.HostBusySamplesValid = false; i.HostBusySamplesReason = "host busy samples missing" }, "dut_busy_samples"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := goodInputs()
			tc.patch(&in)
			v, q := Validate(in)
			if q != QualityUnavailable {
				t.Fatalf("quality %q, want %q", q, QualityUnavailable)
			}
			if c := check(t, v, tc.check); c.OK {
				t.Fatalf("check %q should have failed", tc.check)
			}
		})
	}
}

func TestAnUnstableBaselineMakesTheResultUnavailable(t *testing.T) {
	in := goodInputs()
	in.Baseline = EstimateBaseline(windows(2, 20, "before"), windows(2, 40, "after"), DefaultPolicy())
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("quality %q, want %q", q, QualityUnavailable)
	}
	if c := check(t, v, "baseline_stability"); c.OK {
		t.Fatal("a drifting baseline must fail the stability check")
	}
}

func TestASaturatedLoadGeneratorInvalidatesAnIsolatedResult(t *testing.T) {
	in := goodInputs()
	in.LoadgenBound, in.LoadgenDetail = true, "Zrk used 95 % of its thread budget"
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("a load-generator-limited window measures the load generator, not the SUT: quality %q", q)
	}
	if c := check(t, v, "loadgen_not_saturated"); c.OK {
		t.Fatal("the saturation check must fail")
	}
}

func TestAThrottledSUTInvalidatesTheEnergyResult(t *testing.T) {
	in := goodInputs()
	in.ThrottledUsec, in.ThrottledEvents = 250_000, 12
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("a throttled SUT measures the quota, not the implementation: quality %q", q)
	}
	c := check(t, v, "sut_not_throttled")
	if c.OK || !strings.Contains(c.Detail, "throttled") {
		t.Fatalf("throttling must be reported: %+v", c)
	}
}

func TestWindowSkewBeyondTheToleranceIsRejected(t *testing.T) {
	in := goodInputs()
	in.SampleSeconds = 40 // the energy samples cover a third more than the measured window
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("misaligned windows must not produce a trusted figure: %q", q)
	}
	c := check(t, v, "window_alignment")
	if c.OK || !strings.Contains(c.Detail, "skew") {
		t.Fatalf("the skew must be quantified: %+v", c)
	}
}

func TestSmallWindowSkewIsAccepted(t *testing.T) {
	in := goodInputs()
	in.SampleSeconds = 30.4 // one extra sampling interval on a 30 s window
	if _, q := Validate(in); q != QualityIsolatedDUT {
		t.Fatalf("a sub-percent skew must not invalidate the measurement, got %q", q)
	}
}

func TestBackgroundActivityOnAnIsolatedDUTIsFlagged(t *testing.T) {
	in := goodInputs()
	in.HostBusyCores, in.SUTCPUCores = 8, 2 // 75 % of the busy time is something else
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("an isolated DUT that is busy with something else cannot be trusted: %q", q)
	}
	c := check(t, v, "dut_background_activity")
	if c.OK {
		t.Fatalf("background activity must fail the check: %+v", c)
	}
}

// On a shared host the "background" is the load generator by design, so the check must not fire -
// the shared-host quality already says the number is an estimate.
func TestBackgroundActivityIsExpectedOnASharedHost(t *testing.T) {
	in := goodInputs()
	in.Isolated = false
	in.HostBusyCores, in.SUTCPUCores = 8, 2
	v, q := Validate(in)
	if q != QualitySharedHost {
		t.Fatalf("quality %q, want %q", q, QualitySharedHost)
	}
	if c := check(t, v, "dut_background_activity"); !c.OK {
		t.Fatalf("on a shared host the load generator's CPU time is expected: %+v", c)
	}
}

func TestErrorRateAboveTheLimitInvalidatesTheEnergyResult(t *testing.T) {
	in := goodInputs()
	in.Errors = in.Requests / 10
	v, q := Validate(in)
	if q != QualityUnavailable {
		t.Fatalf("10 %% errors means the window did not do the work it claims: %q", q)
	}
	if c := check(t, v, "error_rate"); c.OK {
		t.Fatal("the error-rate check must fail")
	}
}

func TestEveryRequiredCheckIsRun(t *testing.T) {
	v, _ := Validate(goodInputs())
	for _, name := range []string{"native_linux", "rapl_counters", "cgroup_v2", "cgroup_window_samples",
		"dut_busy_samples", "isolated_load_generator", "baseline_stability", "successful_requests",
		"error_rate", "loadgen_not_saturated", "sut_not_throttled", "window_alignment", "dut_background_activity"} {
		check(t, v, name)
	}
	if len(v.Checks) != 13 {
		t.Fatalf("expected 13 checks, got %d: %+v", len(v.Checks), v.Checks)
	}
}

func TestFirstProblemAndProblemsReportFailures(t *testing.T) {
	in := goodInputs()
	in.CgroupV2, in.CgroupV2Reason = false, "cgroup v1 only"
	v, _ := Validate(in)
	if v.OK() {
		t.Fatal("a failed check must make the set not OK")
	}
	if v.FirstProblem() != "cgroup v1 only" {
		t.Fatalf("first problem %q", v.FirstProblem())
	}
	if len(v.Problems()) != 1 {
		t.Fatalf("problems: %v", v.Problems())
	}
}

// A socket error is a failed attempt, not a missing one: the denominator of the error rate must
// include it, exactly like Zrk's own error_rate. Otherwise a run with connection errors would be
// rejected even when its real failure fraction is below the limit.
func TestErrorRateCountsSocketErrorsInTheDenominator(t *testing.T) {
	in := goodInputs()
	in.Requests, in.SocketErrors, in.Errors = 1000, 100, 100
	in.MaxErrorRate = 0.095 // 100/1100 = 9.09% passes; 100/1000 = 10% would not
	v, q := Validate(in)
	if q == QualityUnavailable {
		t.Fatalf("a 9.09%% error rate is below the 9.5%% limit; problems: %v", v.Problems())
	}
	if c := check(t, v, "error_rate"); !c.OK {
		t.Fatalf("the error-rate check must count socket errors in the denominator: %+v", c)
	}
}
