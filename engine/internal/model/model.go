// Package model defines the data structures shared by the engine, storage and API.
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"time"

	"benchplatform/internal/stats"
)

const (
	SuiteFramework = "framework"
	SuiteORM       = "orm"
)

// Metric keys.
const (
	MAttrPower        = "attributed_power_w"
	MAttrEnergyPerReq = "attributed_energy_per_request_j"
	MAttrEnergyPerOp  = "attributed_energy_per_operation_j"
	MThroughput       = "throughput_rps"
	MLatAvg           = "latency_avg_ms"
	MLatP50           = "latency_p50_ms"
	MLatP90           = "latency_p90_ms"
	MLatP95           = "latency_p95_ms"
	MLatP99           = "latency_p99_ms"
	MCPUPercent       = "cpu_percent"
	MCPUCores         = "cpu_cores"
	MCPUPerReq        = "cpu_time_per_request_us"
	MMemAvg           = "memory_avg_mb"
	MMemPeak          = "memory_peak_mb"
	MAllocs           = "allocs_per_request"
	MAllocBytes       = "alloc_bytes_per_request"
	MPower            = "avg_power_w"
	MEnergyJ          = "total_energy_j"
	MEnergyWh         = "total_energy_wh"
	MEnergyPerReq     = "energy_per_request_j"
	MDBCalls          = "db_statements_per_request"
	MErrorRate        = "error_rate"
)

var MetricOrder = []string{MThroughput, MLatAvg, MLatP50, MLatP90, MLatP95, MLatP99, MCPUPercent, MCPUCores,
	MCPUPerReq, MMemAvg, MMemPeak, MAllocs, MAllocBytes, MPower, MEnergyJ, MEnergyWh, MEnergyPerReq, MAttrPower, MAttrEnergyPerReq, MAttrEnergyPerOp, MDBCalls, MErrorRate}

var Units = map[string]string{
	MThroughput: "req/s", MLatAvg: "ms", MLatP50: "ms", MLatP90: "ms", MLatP95: "ms", MLatP99: "ms",
	MCPUPercent: "% (100 = one core)", MCPUCores: "cores", MCPUPerReq: "µs/request",
	MMemAvg: "MB", MMemPeak: "MB", MAllocs: "allocs/op", MAllocBytes: "B/op",
	MPower: "W", MEnergyJ: "J", MEnergyWh: "Wh", MEnergyPerReq: "J/request",
	MAttrPower: "W", MAttrEnergyPerReq: "J/request", MAttrEnergyPerOp: "J/operation",
	MDBCalls: "statements/request", MErrorRate: "ratio",
}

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
}

func Measured(key string, v float64, source string) Metric {
	return Metric{Value: &v, Unit: Units[key], Available: true, Source: source}
}

func Unavailable(key, reason string) Metric {
	return Metric{Unit: Units[key], Available: false, Reason: reason}
}

type Aggregated struct {
	Unit      string         `json:"unit"`
	Available bool           `json:"available"`
	Source    string         `json:"source,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	Rounds    int            `json:"rounds_available"`
	Summary   *stats.Summary `json:"summary,omitempty"`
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
	Threads        int       `json:"threads,omitempty"`          // Zrk -t (default: scaled to the host's CPUs)
	DurationSec    int       `json:"duration_seconds,omitempty"` // measured seconds per run, preceded by a 5-second warm-up (default 10)
	Rounds         int       `json:"rounds,omitempty"`           // independent rounds per fixed-rate level
	CapacityRounds int       `json:"capacity_rounds,omitempty"`  // overload runs used to find the max throughput
	LoadLevels     []float64 `json:"load_levels,omitempty"`      // fixed-rate levels, fractions of the reference capacity
	CooldownSec    *int      `json:"cooldown_seconds,omitempty"`
	PayloadValues  int       `json:"payload_values,omitempty"` // numbers in the POST /json body
	MaxErrorRate   float64   `json:"max_error_rate,omitempty"`
	ProbeRate      *int      `json:"probe_rate,omitempty"`  // integrity probes per second while load runs
	AuditCases     int       `json:"audit_cases,omitempty"` // randomised conformance cases per endpoint
	SQLAudit       string    `json:"sql_audit,omitempty"`   // enforce | report | off (default: platform setting)
	Seed           int64     `json:"seed,omitempty"`
	ShuffleOrder   *bool     `json:"shuffle_order,omitempty"`
	NoPublish      bool      `json:"no_publish,omitempty"` // dry run: do not touch the snapshot or results.json (used by CI)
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
	if len(c.LoadLevels) == 0 {
		c.LoadLevels = []float64{0.5, 0.9}
	}
	for _, f := range c.LoadLevels {
		if f <= 0 || f > 1.5 {
			return fmt.Errorf("load level %v must be in (0, 1.5]", f)
		}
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
}

// Signature identifies the benchmark machine and its fixed limits. Two results are comparable (and one
// may stand in for the other in a partial run) only if their signatures are equal. It deliberately
// leaves out the kernel and Docker versions so a routine system update does not discard results, and it
// includes PostgreSQL only for ORMs: framework containers never see a database.
func (e *Environment) Signature(withDB bool) string {
	if e == nil {
		return ""
	}
	h := sha256.New()
	if !withDB {
		fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|zrk=%s|zrk_version=%s|sutcpus=%s|sutmem=%s|sutset=%s|loadset=%s", e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.ZrkCommit, e.ZrkVersion, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet, e.LoadgenCPUSet)
	} else {
		fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|sutcpus=%s|sutmem=%s|sutset=%s|driver=orm-direct-v1", e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet)
	}
	if withDB {
		fmt.Fprintf(h, "|pg=%s|pool=%d", e.PostgresVersion, e.DBPoolSize)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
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
	EnvSig      string     `json:"env_signature,omitempty"` // benchmark machine; results of different machines are never mixed
	MeasuredRun string     `json:"measured_run,omitempty"`  // id of the run that actually produced the numbers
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
	IdlePower     Metric                  `json:"idle_power"`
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

// LevelResult is one load level of one endpoint: the overload run that finds the capacity
// (kind=capacity) or a constant-rate run at a fraction of the reference capacity (kind=fixed).
type LevelResult struct {
	Kind         string                `json:"kind"` // capacity | fixed
	Fraction     float64               `json:"fraction,omitempty"`
	TargetRPS    float64               `json:"target_rps"`
	Saturated    bool                  `json:"saturated,omitempty"`     // achieved < 97% of the target rate
	LoadgenBound bool                  `json:"loadgen_bound,omitempty"` // Zrk used (nearly) all of its worker threads in at least one round
	Rounds       []RoundResult         `json:"rounds"`
	Aggregate    map[string]Aggregated `json:"aggregate"`
}

type RoundResult struct {
	Round       int               `json:"round"`
	DurationSec float64           `json:"duration_seconds"` // measured Zrk window
	Requests    int64             `json:"requests"`
	Errors      int64             `json:"errors"` // non-2xx + socket errors
	Timeouts    int64             `json:"timeouts"`
	BytesRead   int64             `json:"bytes_read"`
	Probes      ProbeStats        `json:"probes"`
	Metrics     map[string]Metric `json:"metrics"`
	RawFile     string            `json:"raw_file,omitempty"` // Zrk JSON summary, NDJSON series and console output + sampler series

	// LoadgenCores is the CPU Zrk itself used (cores). LoadgenBound also covers a fixed-rate delivery shortfall
	// (rate_ratio < 0.97), in which case the achieved throughput is only a lower bound and latency is not comparable.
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
