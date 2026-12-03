package energy

import (
	"fmt"
	"math"
	"strings"
)

// Validity is the set of checks a measured window must pass before its energy figures may be used
// or ranked. Every check that fails records why, in words the operator can act on.
//
// The checks are deliberately split from the arithmetic in Compute: a number can be perfectly well
// formed and still be meaningless (a load-generator-limited capacity run, a throttled SUT, a host
// that was busy with something else). Those cases must be refused, not rounded.
type Validity struct {
	Checks []Check `json:"checks"`
}

// Check is one named verdict.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

func (v *Validity) add(name string, ok bool, format string, a ...any) {
	c := Check{Name: name, OK: ok}
	if format != "" {
		c.Detail = fmt.Sprintf(format, a...)
	}
	v.Checks = append(v.Checks, c)
}

// OK reports whether every check passed.
func (v Validity) OK() bool {
	for _, c := range v.Checks {
		if !c.OK {
			return false
		}
	}
	return len(v.Checks) > 0
}

// FirstProblem returns the detail of the first failed check ("" when all passed).
func (v Validity) FirstProblem() string {
	for _, c := range v.Checks {
		if !c.OK {
			if c.Detail != "" {
				return c.Detail
			}
			return c.Name + " failed"
		}
	}
	return ""
}

// Problems lists every failed check.
func (v Validity) Problems() []string {
	var out []string
	for _, c := range v.Checks {
		if !c.OK {
			d := c.Detail
			if d == "" {
				d = c.Name + " failed"
			}
			out = append(out, d)
		}
	}
	return out
}

// Inputs are everything the validity checks need about one measured window.
type Inputs struct {
	// platform
	NativeLinux           bool
	NativeLinuxWhy        string
	RAPLAvailable         bool
	RAPLReason            string
	CgroupV2              bool
	CgroupV2Reason        string
	CgroupSamplesValid    bool
	CgroupSamplesReason   string
	HostBusySamplesValid  bool
	HostBusySamplesReason string

	// topology
	Isolated    bool   // the load generator ran on another physical machine
	LoadgenHost string // identity of the machine that generated load
	DUTHost     string // identity of the machine that was measured

	// the window itself
	WindowSeconds   float64
	ReportedSeconds float64 // the length the load generator reported for the same window
	SampleSeconds   float64 // the span the energy samples actually cover
	Successes       int64
	Requests        int64
	// SocketErrors are attempts that never produced a response. They are part of the denominator
	// of the error rate (exactly like Zrk's error_rate): a socket error is a failed attempt, not a
	// missing one. Without it a run with connection errors would be rejected too aggressively.
	SocketErrors int64
	Errors       int64
	Timeouts     int64
	MaxErrorRate float64

	// behaviour during the window
	Baseline        Baseline
	HostBusyCores   float64 // DUT CPU cores busy during the measured window
	SUTCPUCores     float64 // cores the SUT's own cgroup used
	DBCPUCores      float64 // cores PostgreSQL used (0 when there is no database)
	ThrottledUsec   uint64  // SUT cgroup throttled time inside the window
	ThrottledEvents uint64
	LoadgenBound    bool
	LoadgenDetail   string

	// how far the energy sampling may deviate from the load generator's own window
	MaxWindowSkew float64
	// how much of the DUT's busy CPU time may be unexplained by the SUT (and the database)
	MaxUnexplainedShare float64
}

// DefaultInputs fills the tolerances a run does not override.
func (in Inputs) withDefaults() Inputs {
	if in.MaxWindowSkew <= 0 {
		in.MaxWindowSkew = 0.05
	}
	if in.MaxErrorRate <= 0 {
		in.MaxErrorRate = 0.01
	}
	if in.MaxUnexplainedShare <= 0 {
		in.MaxUnexplainedShare = 0.35
	}
	return in
}

// Validate runs every check and classifies the result.
//
// The quality it returns is decided by the topology and the hardware, not by how good the numbers
// look: a flawless-looking number measured while the load generator shared the CPU packages is
// still only `shared_host_estimate`.
func Validate(in Inputs) (Validity, Quality) {
	in = in.withDefaults()
	var v Validity

	v.add("native_linux", in.NativeLinux, "%s", orDefault(in.NativeLinuxWhy,
		"the DUT runs a native Linux kernel with hardware energy counters"))
	v.add("rapl_counters", in.RAPLAvailable, "%s", orDefault(in.RAPLReason,
		"physical RAPL package counters are readable on the DUT"))
	v.add("cgroup_v2", in.CgroupV2, "%s", orDefault(in.CgroupV2Reason,
		"cgroup v2 is available for SUT and database CPU/throttling diagnostics"))
	v.add("cgroup_window_samples", in.CgroupSamplesValid, "%s", orDefault(in.CgroupSamplesReason,
		"SUT and database cgroup counters bracket the complete workload window, including throttle counters"))
	v.add("dut_busy_samples", in.HostBusySamplesValid, "%s", orDefault(in.HostBusySamplesReason,
		"DUT host CPU-busy counters bracket the complete workload window"))

	isolationDetail := fmt.Sprintf("load generator on %s, DUT on %s", orDefault(in.LoadgenHost, "an unknown host"), orDefault(in.DUTHost, "an unknown host"))
	if !in.Isolated {
		isolationDetail = "the load generator shares the measured CPU packages with the system under test: " +
			"the package counters include the load generator, so per-implementation energy is an estimate, not a measurement"
	}
	v.add("isolated_load_generator", in.Isolated, "%s", isolationDetail)

	v.add("baseline_stability", in.Baseline.Stable, "%s", orDefault(in.Baseline.Reason,
		fmt.Sprintf("paired idle baseline is steady: %.1f W before, %.1f W after (%.1f%% spread)",
			in.Baseline.PowerBeforeW, in.Baseline.PowerAfterW, 100*in.Baseline.SpreadRatio)))

	v.add("successful_requests", in.Successes > 0, "%d successful request(s) in the window", in.Successes)

	errRate := 0.0
	if attempts := in.Requests + in.SocketErrors; attempts > 0 {
		errRate = float64(in.Errors) / float64(attempts)
	}
	v.add("error_rate", errRate <= in.MaxErrorRate,
		"error rate %.3f%% (limit %.3f%%), %d timeout(s)", 100*errRate, 100*in.MaxErrorRate, in.Timeouts)

	v.add("loadgen_not_saturated", !in.LoadgenBound, "%s", orDefault(in.LoadgenDetail,
		"the load generator was not the bottleneck"))

	v.add("sut_not_throttled", in.ThrottledUsec == 0,
		"SUT cgroup was throttled %d time(s) for %.1f ms inside the window", in.ThrottledEvents, float64(in.ThrottledUsec)/1000)

	skew := 1.0
	if in.WindowSeconds > 0 && in.ReportedSeconds > 0 {
		skew = math.Abs(in.SampleSeconds-in.WindowSeconds) / in.WindowSeconds
	}
	v.add("window_alignment", in.WindowSeconds > 0 && skew <= in.MaxWindowSkew,
		"energy samples cover %.3f s of the %.3f s measured window (%.1f%% skew, limit %.1f%%)",
		in.SampleSeconds, in.WindowSeconds, 100*skew, 100*in.MaxWindowSkew)

	// How much of the DUT's busy CPU time is NOT the SUT (and its database)? On an isolated DUT this
	// should be small; a large residual means something else was running and is inside the package energy.
	unexplained := 0.0
	if in.HostBusyCores > 0 {
		unexplained = 1 - (in.SUTCPUCores+in.DBCPUCores)/in.HostBusyCores
	}
	if unexplained < 0 {
		unexplained = 0
	}
	if in.Isolated {
		v.add("dut_background_activity", unexplained <= in.MaxUnexplainedShare,
			"%.0f%% of the DUT's %.2f busy core(s) is neither the SUT nor its database (limit %.0f%%)",
			100*unexplained, in.HostBusyCores, 100*in.MaxUnexplainedShare)
	} else {
		v.add("dut_background_activity", true,
			"not applicable on a shared host: %.0f%% of %.2f busy core(s) is the load generator and other work",
			100*unexplained, in.HostBusyCores)
	}

	switch {
	case !in.RAPLAvailable || !in.NativeLinux || in.Successes <= 0 || !in.Baseline.Stable || in.WindowSeconds <= 0:
		return v, QualityUnavailable
	case !in.Isolated:
		return v, QualitySharedHost
	case !v.OK():
		return v, QualityUnavailable
	default:
		return v, QualityIsolatedDUT
	}
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
