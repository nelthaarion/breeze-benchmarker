// Package model defines the data structures shared by the engine, storage and API.
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"runtime"
	"time"

	"benchplatform/internal/energy"
	"benchplatform/internal/stats"
)

const (
	SuiteFramework = "framework"
	SuiteORM       = "orm"
)

// Metric keys.
//
// Energy keys fall into three groups, and the distinction is load-bearing:
//
//	raw        read straight off the hardware counters of the device under test. `package_energy_j`
//	           and friends are the energy of entire CPU packages over the window: the framework, the
//	           kernel, and anything else colocated on those packages. Never a per-process figure.
//	derived    computed from a raw value and the paired idle baseline (`dynamic_package_energy_j`,
//	           `energy_per_success_j`). Still hardware-based, but model-dependent through the baseline.
//	estimate   the legacy CPU-time-share attribution (`attributed_*`). Retained for continuity and
//	           always labelled an estimate; it is not a measurement of an implementation's energy.
const (
	// legacy CPU-time-share attribution: an ESTIMATE, kept for continuity (see EnergyMeasurement.Legacy)
	MAttrPower        = "attributed_power_w"
	MAttrEnergyPerReq = "attributed_energy_per_request_j"
	MAttrEnergyPerOp  = "attributed_energy_per_operation_j"

	MThroughput = "throughput_rps"
	MLatAvg     = "latency_avg_ms"
	MLatP50     = "latency_p50_ms"
	MLatP90     = "latency_p90_ms"
	MLatP95     = "latency_p95_ms"
	MLatP99     = "latency_p99_ms"
	MLatP999    = "latency_p99_9_ms"
	MCPUPercent = "cpu_percent"
	MCPUCores   = "cpu_cores"
	MCPUPerReq  = "cpu_time_per_request_us"
	MMemAvg     = "memory_avg_mb"
	MMemPeak    = "memory_peak_mb"
	MAllocs     = "allocs_per_request"
	MAllocBytes = "alloc_bytes_per_request"

	// raw hardware counters of the DUT's CPU packages
	MPower        = "avg_power_w"     // = package power, kept under its historical key
	MEnergyJ      = "total_energy_j"  // = package energy, kept under its historical key
	MEnergyWh     = "total_energy_wh" //
	MEnergyPerReq = "energy_per_request_j"
	MPackageJ     = "package_energy_j"
	MPackageW     = "package_power_w"

	// derived from the raw counters and the paired idle baseline
	MIdlePowerBeforeW = "idle_power_before_w"
	MIdlePowerAfterW  = "idle_power_after_w"
	MIdlePowerW       = "idle_power_w" // the figure actually subtracted: mean of both sides
	MIdleEnergyJ      = "idle_energy_j"
	MDynPackageJ      = "dynamic_package_energy_j"
	MDynPackageW      = "dynamic_package_power_w"
	MEnergyPerSuccess = "energy_per_success_j"
	MEnergyPer1M      = "energy_per_1m_success_j"

	// independent whole-server measurement: only ever present with a real external meter
	MWallEnergyJ = "wall_energy_j"
	MWallPowerW  = "wall_power_w"

	MDBCalls   = "db_statements_per_request"
	MErrorRate = "error_rate"
)

var MetricOrder = []string{MThroughput, MLatAvg, MLatP50, MLatP90, MLatP95, MLatP99, MLatP999, MCPUPercent, MCPUCores,
	MCPUPerReq, MMemAvg, MMemPeak, MAllocs, MAllocBytes,
	MPackageJ, MPackageW, MPower, MEnergyJ, MEnergyWh, MEnergyPerReq,
	MIdlePowerBeforeW, MIdlePowerAfterW, MIdlePowerW, MIdleEnergyJ, MDynPackageJ, MDynPackageW, MEnergyPerSuccess, MEnergyPer1M,
	MWallEnergyJ, MWallPowerW,
	MAttrPower, MAttrEnergyPerReq, MAttrEnergyPerOp, MDBCalls, MErrorRate}

var Units = map[string]string{
	MThroughput: "req/s", MLatAvg: "ms", MLatP50: "ms", MLatP90: "ms", MLatP95: "ms", MLatP99: "ms", MLatP999: "ms",
	MCPUPercent: "% (100 = one core)", MCPUCores: "cores", MCPUPerReq: "µs/request",
	MMemAvg: "MB", MMemPeak: "MB", MAllocs: "allocs/op", MAllocBytes: "B/op",
	MPower: "W", MEnergyJ: "J", MEnergyWh: "Wh", MEnergyPerReq: "J/request",
	MPackageJ: "J", MPackageW: "W",
	MIdlePowerBeforeW: "W", MIdlePowerAfterW: "W", MIdlePowerW: "W", MIdleEnergyJ: "J",
	MDynPackageJ: "J", MDynPackageW: "W", MEnergyPerSuccess: "J/request", MEnergyPer1M: "J/1M requests",
	MWallEnergyJ: "J", MWallPowerW: "W",
	MAttrPower: "W", MAttrEnergyPerReq: "J/request", MAttrEnergyPerOp: "J/operation",
	MDBCalls: "statements/request", MErrorRate: "ratio",
}

// MetricKind separates what the hardware reported from what was computed from it.
const (
	KindMeasurement = "measurement" // read from a hardware counter
	KindDerived     = "derived"     // computed from a measurement plus the idle baseline model
	KindEstimate    = "estimate"    // a model, not a measurement of the thing it is named after
)

// metricKind classifies every energy key; everything else is a plain measurement.
var metricKind = map[string]string{
	MPackageJ: KindMeasurement, MPackageW: KindMeasurement, MPower: KindMeasurement,
	MEnergyJ: KindMeasurement, MEnergyWh: KindMeasurement, MEnergyPerReq: KindMeasurement,
	MWallEnergyJ: KindMeasurement, MWallPowerW: KindMeasurement,
	MIdlePowerBeforeW: KindMeasurement, MIdlePowerAfterW: KindMeasurement, MIdlePowerW: KindMeasurement,
	MIdleEnergyJ: KindDerived, MDynPackageJ: KindDerived, MDynPackageW: KindDerived,
	MEnergyPerSuccess: KindDerived, MEnergyPer1M: KindDerived,
	MAttrPower: KindEstimate, MAttrEnergyPerReq: KindEstimate, MAttrEnergyPerOp: KindEstimate,
}

// KindOf is how a metric was obtained.
func KindOf(key string) string {
	if k, ok := metricKind[key]; ok {
		return k
	}
	return KindMeasurement
}

// IsEnergyMetric reports whether a key is governed by the energy methodology (and therefore by the
// measurement-quality rules).
func IsEnergyMetric(key string) bool { _, ok := metricKind[key]; return ok }

func IsMetric(k string) bool { _, ok := Units[k]; return ok }

// HigherIsBetter is true only for throughput; every other metric is better when lower.
func HigherIsBetter(metric string) bool { return metric == MThroughput }

// Metric is one measurement. Unavailable metrics carry a Reason and never a Value.
type Metric struct {
	Value     *float64 `json:"value"`
	Unit      string   `json:"unit"`
	Available bool     `json:"available"`
	Source    string   `json:"source,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	// Kind is "measurement", "derived" or "estimate"; Quality is the energy measurement quality the
	// value was obtained under (empty for non-energy metrics). A consumer must not rank an estimate
	// against a measurement, nor a shared-host value against an isolated-DUT one.
	Kind    string `json:"kind,omitempty"`
	Quality string `json:"quality,omitempty"`
}

func Measured(key string, v float64, source string) Metric {
	return Metric{Value: &v, Unit: Units[key], Available: true, Source: source, Kind: KindOf(key)}
}

// MeasuredAt is Measured with the energy measurement quality the value was obtained under.
func MeasuredAt(key string, v float64, source string, q energy.Quality) Metric {
	m := Measured(key, v, source)
	m.Quality = string(q)
	return m
}

func Unavailable(key, reason string) Metric {
	return Metric{Unit: Units[key], Available: false, Reason: reason, Kind: KindOf(key)}
}

type Aggregated struct {
	Unit           string         `json:"unit"`
	Available      bool           `json:"available"`
	Source         string         `json:"source,omitempty"`
	Reason         string         `json:"reason,omitempty"`
	Rounds         int            `json:"rounds_available"`
	Summary        *stats.Summary `json:"summary,omitempty"`
	Kind           string         `json:"kind,omitempty"`
	Quality        string         `json:"quality,omitempty"`
	PooledValue    *float64       `json:"pooled_value,omitempty"`
	PooledSamples  int64          `json:"pooled_samples,omitempty"`
	PooledRequired bool           `json:"pooled_required,omitempty"`
	PooledReason   string         `json:"pooled_reason,omitempty"`
}

// ---------------------------------------------------------------- energy record

// Energy measurement scopes.
const (
	ScopeDUTPackage  = "dut_cpu_package"             // the RAPL package domains of the measured machine
	ScopeWholeServer = "whole_server_external_meter" // only with a real AC meter attached
	ScopeNone        = ""
)

// Energy measurement sources.
const (
	EnergySourceRAPL = "rapl_powercap"
	EnergySourceNone = "none"
)

// CgroupDiagnostics is the cgroup v2 accounting of one measured window. It explains where the CPU
// time went; it is NOT used as an energy measurement, because equal CPU time is not equal energy.
type CgroupDiagnostics struct {
	Available         bool    `json:"available"`
	Reason            string  `json:"reason,omitempty"`
	SUTCPUSeconds     float64 `json:"sut_cpu_seconds"`
	SUTUserSeconds    float64 `json:"sut_user_cpu_seconds,omitempty"`
	SUTSysSeconds     float64 `json:"sut_system_cpu_seconds,omitempty"`
	SUTCores          float64 `json:"sut_cpu_cores"`
	SUTMemPeakMB      float64 `json:"sut_memory_peak_mb,omitempty"`
	SUTProcs          int     `json:"sut_procs,omitempty"`
	DBCPUSeconds      float64 `json:"db_cpu_seconds,omitempty"`
	DBCores           float64 `json:"db_cpu_cores,omitempty"`
	HostBusySeconds   float64 `json:"host_busy_cpu_seconds"`
	HostBusyCores     float64 `json:"host_busy_cpu_cores"`
	HostBusyAvailable bool    `json:"host_busy_available"`
	// Throttling of the SUT's own cgroup inside the window. Any throttling makes an
	// energy-per-request figure a property of the quota, not of the implementation.
	ThrottledPeriods uint64  `json:"throttled_periods"`
	ThrottledSeconds float64 `json:"throttled_seconds"`
	// UnexplainedCPUShare is the fraction of the DUT's busy CPU time that is neither the SUT nor
	// its database. On an isolated DUT it should be small; on a shared host it is mostly the load generator.
	UnexplainedCPUShare float64 `json:"unexplained_cpu_share"`
}

// LegacyAttribution is the pre-v3 CPU-time-share energy estimate, retained so historical
// comparisons remain possible. It is explicitly an estimate and is never presented as a
// hardware measurement of an implementation's energy.
type LegacyAttribution struct {
	Available   bool    `json:"available"`
	Deprecated  bool    `json:"deprecated"`
	Method      string  `json:"method"`
	CPUShare    float64 `json:"cpu_share,omitempty"`
	PowerW      float64 `json:"attributed_power_w,omitempty"`
	EnergyJ     float64 `json:"attributed_energy_j,omitempty"`
	PerRequestJ float64 `json:"attributed_energy_per_request_j,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}

// WallEnergy is whole-server energy from an independent AC meter. It exists only when such a meter
// is attached: it is never derived from CPU counters.
type WallEnergy struct {
	Available bool    `json:"available"`
	Source    string  `json:"source,omitempty"`
	EnergyJ   float64 `json:"energy_j,omitempty"`
	PowerW    float64 `json:"power_w,omitempty"`
	Method    string  `json:"method,omitempty"`
	Reason    string  `json:"reason,omitempty"`
}

// EnergyMeasurement is the complete, self-describing energy record of one measured round. Everything
// a reader needs to judge the number is here: where it came from, what it covers, what the machine
// was, how the baseline behaved, which checks passed, and why it is missing when it is.
type EnergyMeasurement struct {
	Methodology string         `json:"methodology"` // e.g. "breeze-energy/3"
	Quality     energy.Quality `json:"quality"`     // isolated_dut_hardware | shared_host_estimate | unavailable
	Scope       string         `json:"scope"`       // what the number physically covers
	Source      string         `json:"source"`      // rapl_powercap | none
	Unavailable string         `json:"unavailable_reason,omitempty"`

	// identity of the machines
	DUTHost        string   `json:"dut_host,omitempty"`
	DUTCPUModel    string   `json:"dut_cpu_model,omitempty"`
	DUTLogicalCPUs int      `json:"dut_logical_cpus,omitempty"`
	CPUPackages    int      `json:"cpu_packages,omitempty"`
	RAPLDomains    []string `json:"rapl_domains,omitempty"`
	LoadgenHost    string   `json:"loadgen_host,omitempty"`

	// raw counter output
	PackageEnergyJ float64            `json:"package_energy_j"`
	PackagePowerW  float64            `json:"package_power_w"`
	PerDomainJ     map[string]float64 `json:"per_domain_j,omitempty"`
	WrappedDomains []string           `json:"wrapped_domains,omitempty"`
	DurationSec    float64            `json:"measurement_duration_seconds"`
	Successes      int64              `json:"successful_requests"`

	// derived
	IdlePowerBeforeW     float64 `json:"idle_power_before_w"`
	IdlePowerAfterW      float64 `json:"idle_power_after_w"`
	IdlePowerW           float64 `json:"idle_power_w"`
	IdleEnergyJ          float64 `json:"idle_energy_j"`
	DynamicPackageJ      float64 `json:"dynamic_package_energy_j"`
	DynamicPackagePowerW float64 `json:"dynamic_package_power_w"`
	EnergyPerSuccessJ    float64 `json:"energy_per_success_j"`
	EnergyPer1MSuccessJ  float64 `json:"energy_per_1m_success_j"`

	Baseline *energy.Baseline   `json:"idle_baseline,omitempty"`
	Validity *energy.Validity   `json:"validity,omitempty"`
	Cgroup   *CgroupDiagnostics `json:"cgroup,omitempty"`
	Wall     *WallEnergy        `json:"wall_energy,omitempty"`
	Legacy   *LegacyAttribution `json:"legacy_cpu_share_estimate,omitempty"`
}

// Unmeasured is the record of a round whose energy could not be measured at all.
func Unmeasured(reason string, q energy.Quality) *EnergyMeasurement {
	return &EnergyMeasurement{Methodology: energy.Name, Quality: q, Scope: ScopeNone,
		Source: EnergySourceNone, Unavailable: reason}
}

// RunConfig controls one benchmark run. Zero values are replaced by Normalize.
type RunConfig struct {
	Mode           string    `json:"mode,omitempty"`             // partial (default) | full, see the Mode* constants
	Suites         []string  `json:"suites,omitempty"`           // framework, orm (default both)
	Frameworks     []string  `json:"frameworks,omitempty"`       // ids like "go-gin"; empty = all
	ORMs           []string  `json:"orms,omitempty"`             // ids like "go-gorm"; empty = all
	Languages      []string  `json:"languages,omitempty"`        // restrict to these languages
	Endpoints      []string  `json:"endpoints,omitempty"`        // empty = all
	ORMConcurrency int       `json:"orm_concurrency,omitempty"`  // direct operations in flight, default 10; never an HTTP sweep
	Connections    []int     `json:"connections,omitempty"`      // Zrk -c (default [128, 256, 512])
	RateRampStart  int       `json:"rate_ramp_start,omitempty"`  // offered ops/s at the start of every measured ramp (default 100)
	RateRampEnd    int       `json:"rate_ramp_end,omitempty"`    // offered ops/s at the end of every measured ramp (default 5000)
	Threads        int       `json:"threads,omitempty"`          // Zrk -t (default: scaled to the host's CPUs)
	DurationSec    int       `json:"duration_seconds,omitempty"` // measured seconds per run, preceded by a 5-second warm-up (default 10)
	Rounds         int       `json:"rounds,omitempty"`           // independent repetitions of the complete rate ramp (default 2)
	CapacityRounds int       `json:"capacity_rounds,omitempty"`  // overload runs used to find the max throughput
	LoadLevels     []float64 `json:"load_levels,omitempty"`      // deprecated: replaced by one rate ramp per round
	CooldownSec    *int      `json:"cooldown_seconds,omitempty"`
	PayloadValues  int       `json:"payload_values,omitempty"` // numbers in the POST /json body
	MaxErrorRate   float64   `json:"max_error_rate,omitempty"`
	ProbeRate      *int      `json:"probe_rate,omitempty"`  // integrity probes per second while load runs
	AuditCases     int       `json:"audit_cases,omitempty"` // randomised conformance cases per endpoint
	SQLAudit       string    `json:"sql_audit,omitempty"`   // enforce | report | off (default: platform setting)
	Seed           int64     `json:"seed,omitempty"`
	ShuffleOrder   *bool     `json:"shuffle_order,omitempty"`
	NoPublish      bool      `json:"no_publish,omitempty"` // dry run: do not touch the snapshot or results.json (used by CI)
	// InheritSettings copies the measurement settings of the stored snapshot into this run before
	// anything is measured. A filtered run (single implementation, -frameworks, -endpoints) then
	// measures under the same settings as the dataset it is merged into, so publishing it can only
	// replace the selected measurements instead of making every other implementation incompatible.
	InheritSettings bool `json:"inherit_settings,omitempty"`

	// Energy-specific measurement settings. Energy uses a longer window because counters are coarse
	// and the idle baseline is re-established around every workload. EnergyRounds defaults to Rounds.
	EnergyDurationSec int     `json:"energy_duration_seconds,omitempty"` // measured seconds of a rate-ramp energy window (default 30, 0 = use duration_seconds)
	EnergyRounds      int     `json:"energy_rounds,omitempty"`           // measured rate-ramp rounds when energy is available (default: rounds)
	IdleWindows       int     `json:"idle_windows,omitempty"`            // idle windows measured on EACH side of a workload (default 2)
	IdleWindowSec     int     `json:"idle_window_seconds,omitempty"`     // length of one idle window (default 8)
	IdleMaxSpread     float64 `json:"idle_max_spread,omitempty"`         // tolerated (max-min)/mean across the idle windows (default 0.10)
	IdleMaxDrift      float64 `json:"idle_max_drift,omitempty"`          // tolerated |after-before|/mean (default 0.07)
}

// EnergyDuration is the measured window length used when energy is being collected.
func (c RunConfig) EnergyDuration() int {
	if c.EnergyDurationSec > 0 {
		return c.EnergyDurationSec
	}
	return c.DurationSec
}

// EnergyRoundCount is the number of rate-ramp rounds taken when energy is being collected.
func (c RunConfig) EnergyRoundCount() int {
	if c.EnergyRounds > 0 {
		return c.EnergyRounds
	}
	return c.Rounds
}

// BaselinePolicy turns the run's idle settings into the stability gate.
func (c RunConfig) BaselinePolicy() energy.BaselinePolicy {
	p := energy.DefaultPolicy()
	if c.IdleWindows > 0 {
		p.MinWindowsPerSide = c.IdleWindows
	}
	if c.IdleMaxSpread > 0 {
		p.MaxSpreadRatio = c.IdleMaxSpread
	}
	if c.IdleMaxDrift > 0 {
		p.MaxDriftRatio = c.IdleMaxDrift
	}
	return p
}

// Benchmark modes.
//
//	full     measure every selected implementation from scratch.
//	partial  re-measure only what changed: implementations that are new, whose source, platform kit,
//	         dependencies, canonical SQL, run settings or benchmark machine differ from the stored
//	         result. Everything else is carried over untouched (see runner/reuse.go).
const (
	ModePartial = "partial"
	ModeFull    = "full"
)

func intp(v int) *int { return &v }

// AutoThreads is the default number of Zrk OS threads: half of the host's logical CPUs, at least 2
// and at most 16. Zrk's -t controls scheduler parallelism independently of its -c connections.
func AutoThreads() int {
	return min(max(runtime.NumCPU()/2, 2), 16)
}

func (c *RunConfig) Normalize() error {
	switch c.Mode {
	case "":
		c.Mode = ModePartial
	case ModePartial, ModeFull:
	default:
		return fmt.Errorf("mode must be %q or %q", ModePartial, ModeFull)
	}
	if len(c.Suites) == 0 {
		c.Suites = []string{SuiteFramework, SuiteORM}
	}
	for _, s := range c.Suites {
		if s != SuiteFramework && s != SuiteORM {
			return fmt.Errorf("unknown suite %q (want %q or %q)", s, SuiteFramework, SuiteORM)
		}
	}
	if c.ORMConcurrency == 0 {
		c.ORMConcurrency = 10
	}
	if c.ORMConcurrency < 1 || c.ORMConcurrency > 1024 {
		return fmt.Errorf("orm_concurrency must be 1..1024")
	}
	if len(c.Connections) == 0 {
		c.Connections = []int{128, 256, 512}
	}
	if c.Threads == 0 {
		c.Threads = AutoThreads()
	}
	if c.Threads < 1 || c.Threads > 64 {
		return fmt.Errorf("threads must be 1..64")
	}
	for _, n := range c.Connections {
		if n < 1 || n > 65536 {
			return fmt.Errorf("connections %d must be between 1 and 65536", n)
		}
	}
	if c.DurationSec == 0 {
		c.DurationSec = 10
	}
	if c.DurationSec < 10 || c.DurationSec > 600 {
		return fmt.Errorf("duration_seconds must be 10..600 (each measured Zrk run has a separate 5-second warm-up)")
	}
	if c.Rounds == 0 {
		c.Rounds = 2
	}
	if c.CapacityRounds == 0 {
		c.CapacityRounds = 2
	}
	if c.Rounds < 1 || c.Rounds > 50 || c.CapacityRounds < 1 || c.CapacityRounds > 10 {
		return fmt.Errorf("rounds must be 1..50 and capacity_rounds 1..10")
	}
	// Keep accepting legacy JSON configs carrying load_levels; the old fractions are
	// intentionally ignored because Phase B is now one complete rate ramp per round.
	c.LoadLevels = nil
	if c.RateRampStart == 0 {
		c.RateRampStart = 100
	}
	if c.RateRampEnd == 0 {
		c.RateRampEnd = 5000
	}
	if c.RateRampStart < 1 || c.RateRampStart > 10000000 || c.RateRampEnd < 1 || c.RateRampEnd > 10000000 {
		return fmt.Errorf("rate ramp endpoints must be between 1 and 10000000 ops/s")
	}
	if c.CooldownSec == nil {
		c.CooldownSec = intp(3)
	}
	if *c.CooldownSec < 0 {
		return fmt.Errorf("cooldown_seconds must not be negative")
	}
	if c.PayloadValues == 0 {
		c.PayloadValues = 100
	}
	if c.PayloadValues < 1 || c.PayloadValues > 10000 {
		return fmt.Errorf("payload_values must be 1..10000")
	}
	if c.MaxErrorRate == 0 {
		c.MaxErrorRate = 0.01
	}
	if c.ProbeRate == nil {
		c.ProbeRate = intp(10)
	}
	if *c.ProbeRate < 0 || *c.ProbeRate > 200 {
		return fmt.Errorf("probe_rate must be 0..200")
	}
	if c.AuditCases == 0 {
		c.AuditCases = 30
	}
	if c.AuditCases < 5 || c.AuditCases > 1000 {
		return fmt.Errorf("audit_cases must be 5..1000")
	}
	switch c.SQLAudit {
	case "", "enforce", "report", "off":
	default:
		return fmt.Errorf("sql_audit must be enforce, report or off")
	}
	if c.Seed == 0 {
		c.Seed = 1
	}
	if c.ShuffleOrder == nil {
		t := true
		c.ShuffleOrder = &t
	}
	if c.EnergyDurationSec == 0 {
		c.EnergyDurationSec = 30
	}
	if c.EnergyDurationSec < 10 || c.EnergyDurationSec > 1800 {
		return fmt.Errorf("energy_duration_seconds must be 10..1800")
	}
	if c.EnergyRounds == 0 {
		c.EnergyRounds = c.Rounds
	}
	if c.EnergyRounds < 1 || c.EnergyRounds > 50 {
		return fmt.Errorf("energy_rounds must be 1..50")
	}
	if c.IdleWindows == 0 {
		c.IdleWindows = 2
	}
	if c.IdleWindows < 1 || c.IdleWindows > 20 {
		return fmt.Errorf("idle_windows must be 1..20 (they are measured on each side of every workload)")
	}
	if c.IdleWindowSec == 0 {
		c.IdleWindowSec = 8
	}
	if c.IdleWindowSec < 2 || c.IdleWindowSec > 120 {
		return fmt.Errorf("idle_window_seconds must be 2..120")
	}
	if c.IdleMaxSpread == 0 {
		c.IdleMaxSpread = energy.DefaultPolicy().MaxSpreadRatio
	}
	if c.IdleMaxSpread <= 0 || c.IdleMaxSpread > 1 {
		return fmt.Errorf("idle_max_spread must be in (0, 1]")
	}
	if c.IdleMaxDrift == 0 {
		c.IdleMaxDrift = energy.DefaultPolicy().MaxDriftRatio
	}
	if c.IdleMaxDrift <= 0 || c.IdleMaxDrift > 1 {
		return fmt.Errorf("idle_max_drift must be in (0, 1]")
	}
	return nil
}

type Progress struct {
	Current string `json:"current"`
	Done    int    `json:"stages_done"`
	Total   int    `json:"stages_total"`
}

// Run is the full record of one benchmark execution.
type Run struct {
	ID           string               `json:"id"`
	Status       string               `json:"status"` // queued, running, completed, failed, canceled, interrupted
	Error        string               `json:"error,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
	StartedAt    *time.Time           `json:"started_at,omitempty"`
	FinishedAt   *time.Time           `json:"finished_at,omitempty"`
	Config       RunConfig            `json:"config"`
	Environment  *Environment         `json:"environment,omitempty"`
	Order        []string             `json:"order,omitempty"`
	Progress     Progress             `json:"progress"`
	Integrations []*IntegrationResult `json:"integrations"`
}

// Measured and Reused count the implementations that were benchmarked in this run versus carried
// over unchanged from an earlier one (always 0 reused in full mode).
func (r *Run) Measured() (measured, reused int) {
	for _, ir := range r.Integrations {
		if ir.Reused {
			reused++
		} else {
			measured++
		}
	}
	return
}

type RunSummary struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Suites     []string   `json:"suites"`
	Count      int        `json:"integrations"`
	Mode       string     `json:"mode,omitempty"`
	Reused     int        `json:"reused,omitempty"`
}

type Environment struct {
	Timestamp       time.Time `json:"timestamp"`
	CPUModel        string    `json:"cpu_model"`
	LogicalCPUs     int       `json:"logical_cpus"`
	MemTotalMB      int       `json:"mem_total_mb"`
	HostOS          string    `json:"host_os"`
	Kernel          string    `json:"kernel"`
	Arch            string    `json:"arch"`
	DockerVersion   string    `json:"docker_version"`
	CgroupVersion   string    `json:"cgroup_version"`
	DockerNCPU      int       `json:"docker_ncpu"`
	DockerMemMB     int       `json:"docker_mem_mb"`
	PostgresVersion string    `json:"postgres_version"`
	ZrkVersion      string    `json:"zrk_version"`
	ZrkCommit       string    `json:"zrk_commit"`
	SUTCPUs         string    `json:"sut_cpus"`
	SUTMemory       string    `json:"sut_memory"`
	SUTCPUSet       string    `json:"sut_cpuset,omitempty"`
	LoadgenCPUSet   string    `json:"loadgen_cpuset,omitempty"`
	DBPoolSize      int       `json:"db_pool_size"`
	PowerAvailable  bool      `json:"power_available"`
	PowerReason     string    `json:"power_reason,omitempty"`

	// Energy measurement topology. EnergyQuality is the best quality this environment can produce;
	// an individual round may still be worse (an unstable baseline, a throttled SUT).
	EnergyMethodology string         `json:"energy_methodology,omitempty"` // "breeze-energy/3"
	EnergyQuality     energy.Quality `json:"energy_quality,omitempty"`
	EnergyScope       string         `json:"energy_scope,omitempty"`
	EnergySource      string         `json:"energy_source,omitempty"`
	DUTHost           string         `json:"dut_host,omitempty"`      // machine whose counters are read
	DUTCPUModel       string         `json:"dut_cpu_model,omitempty"` // may differ from CPUModel in the isolated topology
	DUTLogicalCPUs    int            `json:"dut_logical_cpus,omitempty"`
	DUTAgent          string         `json:"dut_agent,omitempty"` // how the DUT is reached
	CPUPackages       int            `json:"cpu_packages,omitempty"`
	RAPLDomains       []string       `json:"rapl_domains,omitempty"`
	CgroupV2          bool           `json:"cgroup_v2"`
	CgroupV2Reason    string         `json:"cgroup_v2_reason,omitempty"`
	LoadgenHost       string         `json:"loadgen_host,omitempty"` // machine that generates load
	LoadgenIsolated   bool           `json:"loadgen_isolated"`
	ExternalMeter     string         `json:"external_power_meter,omitempty"`
}

// Signature identifies the benchmark machine and its fixed limits. Two results are comparable (and one
// may stand in for the other in a partial run) only if their signatures are equal. It deliberately
// leaves out the kernel and Docker versions so a routine system update does not discard results, and it
// includes PostgreSQL only for ORMs: framework containers never see a database.
//
// Hostnames are deliberately NOT part of the signature. A Docker container gets a new hostname every
// time it is recreated, so including it would make every run look like a different machine and wipe
// the stored dataset on each single-implementation run. The hardware that can change a result (CPU
// model, logical CPU count, memory, DUT CPU model and package count) is what comparability means.
//
// Energy topology is deliberately excluded; it has its own EnergySignature so changes in RAPL
// availability cannot discard otherwise comparable performance results.
func (e *Environment) Signature(withDB bool) string {
	return e.signature(withDB, false, false)
}

// LegacySignature reproduces the pre-split signature stored by older snapshots. It is used only
// to recognize compatible historical performance data during migration.
func (e *Environment) LegacySignature(withDB bool) string {
	if e == nil {
		return ""
	}
	h := sha256.New()
	e.writeSignatureBase(h, withDB)
	// The pre-split signature mixed the energy topology into the performance signature. Reproduce
	// it exactly (including the hostname fields) so an old snapshot can still be recognized.
	fmt.Fprintf(h, "|energy=%s|quality=%s|dut=%s|dutcpu=%s|pkgs=%d|isolated=%t|loadgen=%s|meter=%s",
		e.EnergyMethodology, e.EnergyQuality, e.DUTHost, e.DUTCPUModel, e.CPUPackages, e.LoadgenIsolated,
		e.LoadgenHost, e.ExternalMeter)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// LegacyPerformanceSignature reproduces the performance-only signature used before hostnames were
// removed from comparability. It exists only so a snapshot written by that version can be merged
// instead of being discarded on the first run after the upgrade.
func (e *Environment) LegacyPerformanceSignature(withDB bool) string {
	return e.signature(withDB, false, true)
}

// EnergySignature identifies the energy measurement topology independently from performance
// comparability. A change in RAPL availability/quality must trigger a fresh measurement for the
// selected implementation, but must not erase unrelated implementations' RPS/latency data.
//
// Like the performance signature it deliberately excludes hostnames: the agent and runner containers
// are recreated between runs, and a changed container ID must not invalidate stored energy results.
func (e *Environment) EnergySignature() string {
	if e == nil {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "energy=%s|quality=%s|scope=%s|source=%s|dutcpu=%s|dutn=%d|pkgs=%d|domains=%v|isolated=%t|meter=%s",
		e.EnergyMethodology, e.EnergyQuality, e.EnergyScope, e.EnergySource, e.DUTCPUModel,
		e.DUTLogicalCPUs, e.CPUPackages, e.RAPLDomains, e.LoadgenIsolated, e.ExternalMeter)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (e *Environment) writeSignatureBase(h hash.Hash, withDB bool) {
	if !withDB {
		fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|zrk=%s|zrk_version=%s|sutcpus=%s|sutmem=%s|sutset=%s|loadset=%s", e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.ZrkCommit, e.ZrkVersion, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet, e.LoadgenCPUSet)
	} else {
		fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|sutcpus=%s|sutmem=%s|sutset=%s|driver=orm-direct-v3", e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet)
	}
	if withDB {
		fmt.Fprintf(h, "|pg=%s|pool=%d", e.PostgresVersion, e.DBPoolSize)
	}
}

func (e *Environment) signature(withDB, includeEnergy, includeHost bool) string {
	if e == nil {
		return ""
	}
	h := sha256.New()
	e.writeSignatureBase(h, withDB)
	// In remote-DUT mode CPUModel describes the runner, not the measured machine. The DUT's
	// hardware (not its container hostname) is what performance comparability depends on.
	if includeHost {
		fmt.Fprintf(h, "|dut=%s|dutcpu=%s|dutn=%d", e.DUTHost, e.DUTCPUModel, e.DUTLogicalCPUs)
	} else {
		fmt.Fprintf(h, "|dutcpu=%s|dutn=%d", e.DUTCPUModel, e.DUTLogicalCPUs)
	}
	if includeEnergy {
		fmt.Fprintf(h, "|energy=%s|quality=%s|dutcpu=%s|pkgs=%d|isolated=%t|meter=%s",
			e.EnergyMethodology, e.EnergyQuality, e.DUTCPUModel, e.CPUPackages, e.LoadgenIsolated,
			e.ExternalMeter)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// PerformanceCompatible accepts the current performance-only signature, the pre-hostname performance
// signature and the older pre-split signature, but only when the old and new performance environments
// are identical. Hostnames are not part of that comparison (see Signature).
func PerformanceCompatible(storedSig string, previous, current *Environment, withDB bool) bool {
	if previous == nil || current == nil || storedSig == "" {
		return false
	}
	if previous.Signature(withDB) != current.Signature(withDB) {
		return false
	}
	return storedSig == previous.Signature(withDB) ||
		storedSig == previous.LegacyPerformanceSignature(withDB) ||
		storedSig == previous.LegacySignature(withDB)
}

// IntegrationResult is one framework (kind=framework) or ORM (kind=orm) implementation.
type IntegrationResult struct {
	Kind         string            `json:"kind"` // framework | orm
	ID           string            `json:"id"`   // <language>-<directory>
	Language     string            `json:"language"`
	Name         string            `json:"name"`
	Version      string            `json:"declared_version"`
	Website      string            `json:"website,omitempty"`
	Notes        string            `json:"notes,omitempty"`
	RawSQL       []string          `json:"raw_sql,omitempty"` // endpoints the ORM runs through raw SQL (declared)
	Runtime      string            `json:"runtime,omitempty"` // reported by the image, not by the contributor
	Dependencies string            `json:"dependencies,omitempty"`
	SourceSHA256 string            `json:"source_sha256,omitempty"`
	ImageID      string            `json:"image_id,omitempty"`
	Lint         *LintResult       `json:"lint,omitempty"`
	Audit        *AuditResult      `json:"audit,omitempty"`
	Status       string            `json:"status"` // ok, failed
	Error        string            `json:"error,omitempty"`
	Endpoints    []*EndpointResult `json:"endpoints"`

	// Provenance of the numbers. Fingerprint covers everything that can change a result (source,
	// platform kit, dependencies, canonical SQL, measurement settings, benchmark machine); a partial run
	// reuses a stored result only when the fingerprint is identical.
	Fingerprint string     `json:"fingerprint,omitempty"`
	EnvSig      string     `json:"env_signature,omitempty"` // performance environment; energy topology is tracked separately
	EnergySig   string     `json:"energy_signature,omitempty"`
	MeasuredRun string     `json:"measured_run,omitempty"` // id of the run that actually produced the numbers
	MeasuredAt  *time.Time `json:"measured_at,omitempty"`
	Reused      bool       `json:"reused,omitempty"` // true when this run carried the numbers over
}

type LintResult struct {
	OK         bool     `json:"ok"`
	Files      int      `json:"files"`
	Bytes      int64    `json:"bytes"`
	Violations []string `json:"violations,omitempty"`
}

type Check struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type Conformance struct {
	OK       bool     `json:"ok"`
	Cases    int      `json:"cases"`
	Failures int      `json:"failures"`
	Examples []string `json:"examples,omitempty"`
}

type StmtObs struct {
	Query string `json:"query"`
	Calls int64  `json:"calls"`
	Rows  int64  `json:"rows"`
	Role  string `json:"role"` // canonical:<name> | transaction | session-setup | unexpected
}

type SQLAudit struct {
	Mode     string    `json:"mode"`
	OK       bool      `json:"ok"`
	Problems []string  `json:"problems,omitempty"`
	Observed []StmtObs `json:"observed,omitempty"`
}

// AuditResult is everything the platform verified about an implementation before measuring it.
type AuditResult struct {
	Ready         bool                    `json:"ready"`
	UnknownRoutes Check                   `json:"unknown_routes"`
	Conformance   map[string]*Conformance `json:"conformance"`
	SQL           map[string]*SQLAudit    `json:"sql,omitempty"`
	// IdlePower is a one-off PREFLIGHT reading taken once, at audit time. Since methodology v3 it is
	// no longer the reference any energy figure is computed against: every measured window gets its
	// own paired idle baseline (see RoundResult.Energy.Baseline). It is kept because an idle reading
	// taken before anything is measured is a useful sanity check of the counters.
	IdlePower Metric `json:"idle_power"`
}

type ProbeStats struct {
	Total           int64    `json:"total"`
	Failed          int64    `json:"failed"` // wrong answers while under load: invalidates the result
	TransportErrors int64    `json:"transport_errors"`
	Examples        []string `json:"examples,omitempty"`
}

type EndpointResult struct {
	Endpoint      string         `json:"endpoint"`
	Method        string         `json:"method"`
	Path          string         `json:"path"`
	Connections   int            `json:"connections"`
	Threads       int            `json:"threads"`
	Valid         bool           `json:"valid"`
	InvalidReason string         `json:"invalid_reason,omitempty"`
	Levels        []*LevelResult `json:"levels"`
}

// LevelResult is one measurement mode of one endpoint: overload capacity (kind=capacity) or one
// complete linear rate-ramp scenario (kind=ramp).
type LevelResult struct {
	Kind          string                `json:"kind"` // capacity | ramp
	Fraction      float64               `json:"fraction,omitempty"`
	TargetRPS     float64               `json:"target_rps"`
	RateRampStart int                   `json:"rate_ramp_start,omitempty"`
	RateRampEnd   int                   `json:"rate_ramp_end,omitempty"`
	Saturated     bool                  `json:"saturated,omitempty"`     // achieved < 97% of the target rate
	LoadgenBound  bool                  `json:"loadgen_bound,omitempty"` // Zrk used (nearly) all of its worker threads in at least one round
	Rounds        []RoundResult         `json:"rounds"`
	Aggregate     map[string]Aggregated `json:"aggregate"`

	// EnergyCategory keeps the two energy experiments apart. The configured rate-ramp is the
	// comparable workload; the overload capacity run is separate because its energy is the cost
	// of running flat out.
	EnergyCategory string         `json:"energy_category,omitempty"` // fixed_rate_matched | capacity
	EnergyQuality  energy.Quality `json:"energy_quality,omitempty"`  // worst quality of the rounds in this level
}

// Energy categories.
const (
	EnergyCategoryMatched  = "fixed_rate_matched"
	EnergyCategoryCapacity = "capacity"
)

type RoundResult struct {
	Round                  int               `json:"round"`
	DurationSec            float64           `json:"duration_seconds"` // measured Zrk window
	Requests               int64             `json:"requests"`
	Errors                 int64             `json:"errors"` // non-2xx + socket errors
	Timeouts               int64             `json:"timeouts"`
	BytesRead              int64             `json:"bytes_read"`
	Probes                 ProbeStats        `json:"probes"`
	Metrics                map[string]Metric `json:"metrics"`
	RawFile                string            `json:"raw_file,omitempty"` // Zrk JSON summary, NDJSON series and console output + sampler series
	LatencyHistogram       string            `json:"latency_histogram,omitempty"`
	LatencyHistogramFormat string            `json:"latency_histogram_format,omitempty"`
	LatencySamples         int64             `json:"latency_samples,omitempty"`

	// Energy is the complete, self-describing energy record of this round: source, scope, machine,
	// RAPL domains, raw counters, paired idle baseline, derived figures, validity and quality.
	Energy *EnergyMeasurement `json:"energy,omitempty"`

	// LoadgenCores is the CPU Zrk itself used (cores). LoadgenBound means the framework load generator
	// was the limiting factor; LoadgenRateRatio records delivery of the offered rate schedule.
	LoadgenCores            float64 `json:"loadgen_cores,omitempty"`
	LoadgenBound            bool    `json:"loadgen_bound,omitempty"`
	LoadgenRateRatio        float64 `json:"loadgen_rate_ratio,omitempty"`
	LoadgenMaxScheduleLagUS float64 `json:"loadgen_max_schedule_lag_us,omitempty"`
	LoadgenWorkloadShare    float64 `json:"loadgen_workload_share,omitempty"`
}

// ConnectionsFor returns HTTP connection counts for frameworks, but exactly one operation
// concurrency for ORMs. Connections remains the legacy result field; it is not a DB pool size.
func (c RunConfig) ConnectionsFor(kind string) []int {
	if kind == SuiteORM {
		n := c.ORMConcurrency
		if n == 0 {
			n = 10
		}
		return []int{n}
	}
	if len(c.Connections) == 0 {
		return []int{128, 256, 512}
	}
	return c.Connections
}
