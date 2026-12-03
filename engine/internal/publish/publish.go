// Package publish turns benchmark results into the one file the dashboard needs.
//
// The dashboard never talks to the engine. When a run completes, the engine
//
//  1. merges the run into the "snapshot": the newest result of every implementation (Merge),
//  2. renders every view the dashboard offers (suite x connections x load level x language) with the
//     same code that produces the engine's own reports (Build), and
//  3. writes the result atomically to <dir>/results.json (Write).
//
// results.json carries finished results only. Nothing about queued, running or failed runs, progress,
// containers or the engine's API ever reaches it, so a public dashboard cannot reveal what the runner
// is doing.
package publish

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"benchplatform/internal/compare"
	"benchplatform/internal/energy"
	"benchplatform/internal/model"
)

// FileName is the name of the file the dashboard reads.
const FileName = "results.json"

// Schema is bumped whenever the layout below changes incompatibly.
//
//	4  one fixed ramp scenario and pooled percentile results from merged native histograms.
//	3  energy methodology v3: metric cells carry kind + energy quality, the environment records the
//	   measurement topology (DUT host, RAPL domains, isolated load generator, external meter), and
//	   the new package/dynamic/per-success energy metrics replace the single attributed estimate.
const Schema = 4

// maxHistory bounds the run history shipped to the dashboard.
const maxHistory = 50

// Bundle is the content of results.json.
type Bundle struct {
	Schema      int                `json:"schema"`
	GeneratedAt time.Time          `json:"generated_at"`
	RunID       string             `json:"run_id"`
	Environment *model.Environment `json:"environment,omitempty"`
	Energy      *EnergyInfo        `json:"energy,omitempty"`
	History     []HistoryEntry     `json:"history"`
	Suites      map[string]*Suite  `json:"suites"`
}

// EnergyInfo tells the dashboard, in one place, what the energy numbers in this file are.
type EnergyInfo struct {
	Methodology string         `json:"methodology"`
	Quality     energy.Quality `json:"quality"`
	QualityText string         `json:"quality_text"`
	Scope       string         `json:"scope"`
	Source      string         `json:"source"`
	Reason      string         `json:"reason,omitempty"`
	DUTHost     string         `json:"dut_host,omitempty"`
	DUTCPUModel string         `json:"dut_cpu_model,omitempty"`
	LoadgenHost string         `json:"loadgen_host,omitempty"`
	Isolated    bool           `json:"isolated_load_generator"`
	Packages    int            `json:"cpu_packages,omitempty"`
	RAPLDomains []string       `json:"rapl_domains,omitempty"`
	Meter       string         `json:"external_power_meter,omitempty"`
}

// energyInfoOf summarises the measurement topology recorded with the snapshot.
func energyInfoOf(e *model.Environment) *EnergyInfo {
	if e == nil {
		return nil
	}
	q := e.EnergyQuality
	if q == "" {
		q = energy.QualityUnavailable
	}
	return &EnergyInfo{Methodology: e.EnergyMethodology, Quality: q, QualityText: q.Label(),
		Scope: e.EnergyScope, Source: e.EnergySource, Reason: e.PowerReason,
		DUTHost: e.DUTHost, DUTCPUModel: e.DUTCPUModel, LoadgenHost: e.LoadgenHost,
		Isolated: e.LoadgenIsolated, Packages: e.CPUPackages, RAPLDomains: e.RAPLDomains, Meter: e.ExternalMeter}
}

// HistoryEntry is one completed run, shown on the dashboard's history page.
type HistoryEntry struct {
	ID              string    `json:"id"`
	Date            time.Time `json:"date"`
	Suites          []string  `json:"suites"`
	Implementations int       `json:"implementations"`
}

// Suite is everything shown for frameworks or for ORMs.
type Suite struct {
	Languages     []string       `json:"languages"`
	Connections   []int          `json:"connections"`
	Levels        []float64      `json:"levels"`
	RateRampStart int            `json:"rate_ramp_start,omitempty"`
	RateRampEnd   int            `json:"rate_ramp_end,omitempty"`
	Integrations  []compare.Info `json:"integrations"` // integrity record of every implementation
	Views         []View         `json:"views"`
}

// View is one pre-computed report. Language "" means all languages.
type View struct {
	Language    string          `json:"language"`
	Connections int             `json:"connections"`
	Level       float64         `json:"level"`
	Report      *compare.Report `json:"report"`
}

func key(ir *model.IntegrationResult) string {
	if ir == nil {
		return ""
	}
	return ir.Kind + "/" + ir.ID
}

func compatibleEnvironment(storedSig string, previous, current *model.Environment, withDB bool) bool {
	if previous != nil {
		return model.PerformanceCompatible(storedSig, previous, current, withDB)
	}
	// A snapshot without environment metadata cannot be migrated, but exact current signatures
	// remain safe to compare for older test fixtures and partially populated legacy snapshots.
	return current != nil && storedSig != "" && storedSig == current.Signature(withDB)
}

// Merge returns the new snapshot: every implementation of run, plus the implementations that are still
// registered but were not part of this run (a filtered run) and whose stored result was measured on the
// same machine. Results from another machine, or of implementations that no longer exist, are dropped
// so the dashboard never ranks numbers that are not comparable.
func Merge(prev, run *model.Run, registered map[string]bool) *model.Run {
	out := &model.Run{ID: run.ID, Status: "completed", CreatedAt: run.CreatedAt, StartedAt: run.StartedAt,
		FinishedAt: run.FinishedAt, Config: run.Config, Environment: run.Environment, Integrations: []*model.IntegrationResult{}}
	previous := map[string]*model.IntegrationResult{}
	if prev != nil {
		for _, ir := range prev.Integrations {
			if ir != nil {
				previous[key(ir)] = ir
			}
		}
	}
	have := map[string]bool{}
	for _, current := range run.Integrations {
		if current == nil {
			continue
		}
		id := key(current)
		have[id] = true
		// A filtered run often contains only the endpoint(s) requested by the caller. When the
		// implementation fingerprint and machine signature are unchanged, keep its other endpoint
		// measurements. Never combine measurements across source/build/settings or environments.
		if old := previous[id]; old != nil && current.Fingerprint != "" &&
			current.Fingerprint == old.Fingerprint && current.EnvSig != "" &&
			compatibleEnvironment(old.EnvSig, prev.Environment, run.Environment, old.Kind == model.SuiteORM) {
			current = mergeEndpoints(old, current, run.Config)
		}
		out.Integrations = append(out.Integrations, current)
	}
	if prev != nil {
		for _, ir := range prev.Integrations {
			if ir == nil || have[key(ir)] || !registered[key(ir)] {
				continue
			}
			if compatibleEnvironment(ir.EnvSig, prev.Environment, run.Environment, ir.Kind == model.SuiteORM) {
				out.Integrations = append(out.Integrations, ir)
			}
		}
	}
	sort.SliceStable(out.Integrations, func(i, j int) bool {
		a, b := out.Integrations[i], out.Integrations[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	return out
}

// selectedByRun reports whether the current run targeted the previous endpoint/connection pair.
// Empty endpoint filters mean the full endpoint contract; connections are always explicit in RunConfig.
func selectedByRun(cfg model.RunConfig, er *model.EndpointResult) bool {
	if er == nil {
		return false
	}
	if len(cfg.Endpoints) > 0 {
		found := false
		for _, endpoint := range cfg.Endpoints {
			if endpoint == er.Endpoint {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(cfg.Connections) == 0 {
		return true
	}
	for _, connections := range cfg.Connections {
		if connections == er.Connections {
			return true
		}
	}
	return false
}

// endpointComplete mirrors the reuse rule at the publish boundary. It prevents an old transient
// failure or half-written endpoint from being revived merely because a filtered run did not target it.
func endpointComplete(er *model.EndpointResult, rateStart, rateEnd, requiredRounds int) bool {
	if er == nil {
		return false
	}
	if !er.Valid {
		for _, prefix := range []string{"serves routes outside the contract", "conformance failed", "SQL audit failed"} {
			if strings.HasPrefix(er.InvalidReason, prefix) {
				return true
			}
		}
		return false
	}
	capacity := false
	ramp := false
	for _, level := range er.Levels {
		if level == nil {
			continue
		}
		if level.Kind == "capacity" && (len(level.Rounds) > 0 || level.Aggregate[model.MThroughput].Summary != nil) {
			capacity = true
		} else if level.Kind == "ramp" && level.RateRampStart == rateStart && level.RateRampEnd == rateEnd && len(level.Rounds) >= requiredRounds {
			ramp = true
		}
	}
	return capacity && ramp
}

// mergeEndpoints combines endpoint/connection pairs from two versions of the same unchanged
// implementation. The current run wins on duplicate pairs; previous-only pairs retain provenance.
func mergeEndpoints(previous, current *model.IntegrationResult, cfg model.RunConfig) *model.IntegrationResult {
	if current.Kind == model.SuiteORM {
		cfg.Connections = cfg.ConnectionsFor(model.SuiteORM)
	}
	merged := *current
	byKey := make(map[string]*model.EndpointResult, len(current.Endpoints)+len(previous.Endpoints))
	keyOf := func(er *model.EndpointResult) string { return fmt.Sprintf("%s|%d", er.Endpoint, er.Connections) }
	for _, er := range current.Endpoints {
		if er != nil {
			byKey[keyOf(er)] = er
		}
	}
	for _, er := range previous.Endpoints {
		if er == nil {
			continue
		}
		// Previous measurements inside the requested endpoint/connection scope must not
		// survive a failed or incomplete remeasurement. The current run wins when it has
		// a record; otherwise the old selected pair is intentionally dropped for retry.
		if selectedByRun(cfg, er) || !endpointComplete(er, cfg.RateRampStart, cfg.RateRampEnd, cfg.Rounds) {
			continue
		}
		if _, exists := byKey[keyOf(er)]; !exists {
			byKey[keyOf(er)] = er
		}
	}
	merged.Endpoints = make([]*model.EndpointResult, 0, len(byKey))
	for _, er := range byKey {
		merged.Endpoints = append(merged.Endpoints, er)
	}
	sort.Slice(merged.Endpoints, func(i, j int) bool {
		if merged.Endpoints[i].Endpoint != merged.Endpoints[j].Endpoint {
			return merged.Endpoints[i].Endpoint < merged.Endpoints[j].Endpoint
		}
		return merged.Endpoints[i].Connections < merged.Endpoints[j].Connections
	})
	return &merged
}

func buildSuite(snap *model.Run, suite string) (*Suite, error) {
	// The unfiltered report says which languages, connection counts and load levels exist.
	base, err := compare.BuildReport(snap, suite, 0, 0, "")
	if err != nil {
		return nil, err
	}
	if len(base.Integrations) == 0 {
		return nil, nil
	}
	s := &Suite{Languages: base.Languages, Connections: base.ConnOptions, Levels: base.Levels, RateRampStart: snap.Config.RateRampStart, RateRampEnd: snap.Config.RateRampEnd,
		Integrations: base.Integrations, Views: []View{}}
	if s.Languages == nil {
		s.Languages = []string{}
	}
	if s.Connections == nil {
		s.Connections = []int{}
	}
	if s.Levels == nil {
		s.Levels = []float64{}
	}
	langs := append([]string{""}, base.Languages...)
	conns := base.ConnOptions
	if len(conns) == 0 {
		conns = []int{0}
	}
	levels := base.Levels
	if len(levels) == 0 {
		levels = []float64{0}
	}
	for _, c := range conns {
		for _, l := range levels {
			for _, lang := range langs {
				rep, err := compare.BuildReport(snap, suite, c, l, lang)
				if err != nil {
					return nil, err
				}
				// Integrity records and the environment are stored once per suite / bundle.
				rep.Integrations, rep.Environment = nil, nil
				s.Views = append(s.Views, View{Language: lang, Connections: rep.Connections, Level: rep.Level, Report: rep})
			}
		}
	}
	return s, nil
}

// Build renders the bundle from a snapshot and the run history (only completed runs are kept).
func Build(snap *model.Run, history []model.RunSummary) (*Bundle, error) {
	if snap == nil {
		return nil, fmt.Errorf("no results to publish yet")
	}
	b := &Bundle{Schema: Schema, GeneratedAt: time.Now().UTC(), RunID: snap.ID, Environment: snap.Environment,
		Energy: energyInfoOf(snap.Environment), History: []HistoryEntry{}, Suites: map[string]*Suite{}}
	for _, h := range history {
		if h.Status != "completed" || len(b.History) >= maxHistory {
			continue
		}
		when := h.CreatedAt
		if h.FinishedAt != nil {
			when = *h.FinishedAt
		}
		suites := h.Suites
		if suites == nil {
			suites = []string{}
		}
		b.History = append(b.History, HistoryEntry{ID: h.ID, Date: when, Suites: suites, Implementations: h.Count})
	}
	for _, suite := range []string{model.SuiteFramework, model.SuiteORM} {
		s, err := buildSuite(snap, suite)
		if err != nil {
			return nil, err
		}
		if s != nil {
			b.Suites[suite] = s
		}
	}
	return b, nil
}

// Write stores the bundle as <dir>/results.json. The file is replaced atomically (temp file + rename),
// so a dashboard that is reading it never sees a half-written file.
func Write(dir string, b *Bundle) (string, error) {
	data, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	final := filepath.Join(dir, FileName)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	return final, nil
}
