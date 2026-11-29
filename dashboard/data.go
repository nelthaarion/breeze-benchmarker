package main

// The dashboard is standalone: its only input is results.json, written by the benchmark runner when a run
// completes. Nothing here talks to the runner, Docker or a database. These types mirror only what is shown.

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"sync"
	"time"
)

// supportedSchema is the results.json layout this dashboard understands.
// 4 = one rate-ramp scenario with pooled latency histograms (in addition to energy methodology v3).
const supportedSchema = 4

// Energy measurement qualities, mirrored from the engine.
const (
	qualityIsolated = "isolated_dut_hardware"
	qualityShared   = "shared_host_estimate"
	qualityNone     = "unavailable"
)

type Cell struct {
	Value  *float64 `json:"value"`
	Rank   int      `json:"rank"`
	Ratio  *float64 `json:"ratio_to_best"`
	Low    *float64 `json:"ci95_low"`
	High   *float64 `json:"ci95_high"`
	Reason string   `json:"reason"`
	// Kind is "measurement", "derived" or "estimate"; Quality is the energy measurement quality.
	// The dashboard must label an estimate as an estimate and must not rank a shared-host number
	// next to an isolated-DUT one.
	Kind    string `json:"kind"`
	Quality string `json:"energy_quality"`
}

// EnergyInfo describes what the energy numbers in this file actually are.
type EnergyInfo struct {
	Methodology string   `json:"methodology"`
	Quality     string   `json:"quality"`
	QualityText string   `json:"quality_text"`
	Scope       string   `json:"scope"`
	Source      string   `json:"source"`
	Reason      string   `json:"reason"`
	DUTHost     string   `json:"dut_host"`
	DUTCPUModel string   `json:"dut_cpu_model"`
	LoadgenHost string   `json:"loadgen_host"`
	Isolated    bool     `json:"isolated_load_generator"`
	Packages    int      `json:"cpu_packages"`
	RAPLDomains []string `json:"rapl_domains"`
	Meter       string   `json:"external_power_meter"`
}

type Row struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Language     string          `json:"language"`
	Version      string          `json:"version"`
	Raw          bool            `json:"raw_sql"`
	Valid        bool            `json:"valid"`
	Reason       string          `json:"reason"`
	Saturated    bool            `json:"saturated"`
	LoadgenBound bool            `json:"loadgen_bound"`
	Cells        map[string]Cell `json:"cells"`
}

type EndpointReport struct {
	Endpoint string `json:"endpoint"`
	Name     string `json:"name"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Rows     []Row  `json:"rows"`
}

type OverallEntry struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Language string  `json:"language"`
	Score    float64 `json:"score"`
	Rank     int     `json:"rank"`
}

type Overall struct {
	Entries    []OverallEntry `json:"entries"`
	Incomplete []string       `json:"incomplete"`
}

type Env struct {
	CPUModel        string `json:"cpu_model"`
	LogicalCPUs     int    `json:"logical_cpus"`
	MemTotalMB      int    `json:"mem_total_mb"`
	HostOS          string `json:"host_os"`
	Kernel          string `json:"kernel"`
	DockerVersion   string `json:"docker_version"`
	PostgresVersion string `json:"postgres_version"`
	ZrkVersion      string `json:"zrk_version"`
	ZrkCommit       string `json:"zrk_commit"`
	SUTCPUs         string `json:"sut_cpus"`
	SUTMemory       string `json:"sut_memory"`
	SUTCPUSet       string `json:"sut_cpuset"`
	LoadgenCPUSet   string `json:"loadgen_cpuset"`
	DBPoolSize      int    `json:"db_pool_size"`
	PowerAvailable  bool   `json:"power_available"`
	PowerReason     string `json:"power_reason"`

	EnergyMethodology string   `json:"energy_methodology"`
	EnergyQuality     string   `json:"energy_quality"`
	EnergyScope       string   `json:"energy_scope"`
	DUTHost           string   `json:"dut_host"`
	DUTCPUModel       string   `json:"dut_cpu_model"`
	DUTLogicalCPUs    int      `json:"dut_logical_cpus"`
	DUTAgent          string   `json:"dut_agent"`
	CPUPackages       int      `json:"cpu_packages"`
	RAPLDomains       []string `json:"rapl_domains"`
	CgroupV2          bool     `json:"cgroup_v2"`
	LoadgenHost       string   `json:"loadgen_host"`
	LoadgenIsolated   bool     `json:"loadgen_isolated"`
	ExternalMeter     string   `json:"external_power_meter"`
}

type Check struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type Conformance struct {
	OK       bool     `json:"ok"`
	Cases    int      `json:"cases"`
	Failures int      `json:"failures"`
	Examples []string `json:"examples"`
}

type SQLAudit struct {
	Mode     string   `json:"mode"`
	OK       bool     `json:"ok"`
	Problems []string `json:"problems"`
}

type Audit struct {
	UnknownRoutes Check                   `json:"unknown_routes"`
	Conformance   map[string]*Conformance `json:"conformance"`
	SQL           map[string]*SQLAudit    `json:"sql"`
}

type Lint struct {
	OK         bool     `json:"ok"`
	Files      int      `json:"files"`
	Violations []string `json:"violations"`
}

type Info struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Language     string     `json:"language"`
	Version      string     `json:"version"`
	Website      string     `json:"website"`
	Runtime      string     `json:"runtime"`
	Status       string     `json:"status"`
	Error        string     `json:"error"`
	Notes        string     `json:"notes"`
	RawSQL       []string   `json:"raw_sql"`
	SourceSHA256 string     `json:"source_sha256"`
	ImageID      string     `json:"image_id"`
	Lint         *Lint      `json:"lint"`
	Audit        *Audit     `json:"audit"`
	MeasuredAt   *time.Time `json:"measured_at"`
}

type Report struct {
	Suite         string           `json:"suite"`
	Connections   int              `json:"connections"`
	Level         float64          `json:"level"`
	RateRampStart int              `json:"rate_ramp_start,omitempty"`
	RateRampEnd   int              `json:"rate_ramp_end,omitempty"`
	Levels        []float64        `json:"levels"`
	ConnOptions   []int            `json:"connections_available"`
	Languages     []string         `json:"languages"`
	Language      string           `json:"language"`
	Environment   *Env             `json:"environment"`
	Energy        *EnergyInfo      `json:"-"` // attached from the bundle, not stored per view
	Overall       *Overall         `json:"overall"`
	Endpoints     []EndpointReport `json:"endpoints"`
	Integrations  []Info           `json:"integrations"`
}

type HistoryEntry struct {
	ID              string    `json:"id"`
	Date            time.Time `json:"date"`
	Suites          []string  `json:"suites"`
	Implementations int       `json:"implementations"`
}

// View is one pre-computed report (language "" = all languages).
type View struct {
	Language    string  `json:"language"`
	Connections int     `json:"connections"`
	Level       float64 `json:"level"`
	Report      *Report `json:"report"`
}

type SuiteData struct {
	Languages     []string  `json:"languages"`
	Connections   []int     `json:"connections"`
	Levels        []float64 `json:"levels"`
	RateRampStart int       `json:"rate_ramp_start,omitempty"`
	RateRampEnd   int       `json:"rate_ramp_end,omitempty"`
	Integrations  []Info    `json:"integrations"`
	Views         []View    `json:"views"`
}

type Bundle struct {
	Schema      int                   `json:"schema"`
	GeneratedAt time.Time             `json:"generated_at"`
	RunID       string                `json:"run_id"`
	Environment *Env                  `json:"environment"`
	Energy      *EnergyInfo           `json:"energy"`
	History     []HistoryEntry        `json:"history"`
	Suites      map[string]*SuiteData `json:"suites"`
}

// Report returns the pre-computed report for a suite and filter selection. Zero connections / level
// mean "the first available", an unknown language means "all languages". The integrity records and
// the environment are attached here because results.json stores them once.
func (b *Bundle) Report(suite, language string, conns int, level float64) (*Report, error) {
	s := b.Suites[suite]
	if s == nil || len(s.Views) == 0 {
		return nil, fmt.Errorf("no %s results have been published yet", suite)
	}
	known := language == ""
	for _, l := range s.Languages {
		known = known || l == language
	}
	if !known {
		language = ""
	}
	if conns == 0 && len(s.Connections) > 0 {
		conns = s.Connections[0]
	}
	if level == 0 && len(s.Levels) > 0 {
		level = s.Levels[0]
	}
	var pick *View
	for i := range s.Views {
		v := &s.Views[i]
		if v.Language != language || v.Report == nil {
			continue
		}
		if pick == nil {
			pick = v // fallback: first view of the language
		}
		if v.Connections == conns && math.Abs(v.Level-level) < 1e-9 {
			pick = v
			break
		}
	}
	if pick == nil {
		return nil, fmt.Errorf("no %s results for this selection", suite)
	}
	rep := *pick.Report
	rep.Environment = b.Environment
	rep.Energy = b.Energy
	rep.Integrations = nil
	for _, in := range s.Integrations {
		if language == "" || in.Language == language {
			rep.Integrations = append(rep.Integrations, in)
		}
	}
	return &rep, nil
}

// ---------------------------------------------------------------- the file store

// Store serves the bundle from results.json and picks up a newer file without a restart.
type Store struct {
	path    string
	mu      sync.Mutex
	b       *Bundle
	mod     time.Time
	size    int64
	checked time.Time
}

func NewStore(path string) *Store { return &Store{path: path} }

// Get returns the current bundle. The file is looked at most every two seconds; a file that fails to parse
// never replaces good data that is already loaded.
func (s *Store) Get() (*Bundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b != nil && time.Since(s.checked) < 2*time.Second {
		return s.b, nil
	}
	s.checked = time.Now()
	fi, err := os.Stat(s.path)
	if err != nil {
		if s.b != nil {
			return s.b, nil // the file vanished (being replaced?): keep serving what we have
		}
		return nil, fmt.Errorf("no results have been published yet")
	}
	if s.b != nil && fi.ModTime().Equal(s.mod) && fi.Size() == s.size {
		return s.b, nil
	}
	data, err := os.ReadFile(s.path)
	if err == nil {
		var b Bundle
		if err = json.Unmarshal(data, &b); err == nil && b.Schema != supportedSchema {
			err = fmt.Errorf("results.json has schema %d, this dashboard supports %d", b.Schema, supportedSchema)
		}
		if err == nil {
			scaleEnergy(&b)
			s.b, s.mod, s.size = &b, fi.ModTime(), fi.Size()
			log.Printf("loaded %s (%d bytes, run %s)", s.path, len(data), b.RunID)
			return s.b, nil
		}
	}
	log.Printf("cannot load %s: %v", s.path, err)
	if s.b != nil {
		return s.b, nil
	}
	return nil, fmt.Errorf("the published results cannot be read right now")
}

// The engine stores energy in joules; a request costs millijoules, so the dashboard shows mJ.
// Only PER-REQUEST figures are rescaled; absolute window energies stay in joules.
var jouleKeys = []string{"energy_per_success_j", "energy_per_request_j", "attributed_energy_per_operation_j"}

func milli(v *float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v * 1000
	return &x
}

func scaleEnergy(b *Bundle) {
	for _, s := range b.Suites {
		for vi := range s.Views {
			rep := s.Views[vi].Report
			if rep == nil {
				continue
			}
			for ei := range rep.Endpoints {
				for ri := range rep.Endpoints[ei].Rows {
					row := &rep.Endpoints[ei].Rows[ri]
					for _, k := range jouleKeys {
						if c, ok := row.Cells[k]; ok {
							c.Value, c.Low, c.High = milli(c.Value), milli(c.Low), milli(c.High)
							row.Cells[k] = c
						}
					}
				}
			}
		}
	}
}
