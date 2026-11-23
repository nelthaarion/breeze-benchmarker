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
	"time"

	"benchplatform/internal/compare"
	"benchplatform/internal/model"
)

// FileName is the name of the file the dashboard reads.
const FileName = "results.json"

// Schema is bumped whenever the layout below changes incompatibly.
const Schema = 2

// maxHistory bounds the run history shipped to the dashboard.
const maxHistory = 50

// Bundle is the content of results.json.
type Bundle struct {
	Schema      int                `json:"schema"`
	GeneratedAt time.Time          `json:"generated_at"`
	RunID       string             `json:"run_id"`
	Environment *model.Environment `json:"environment,omitempty"`
	History     []HistoryEntry     `json:"history"`
	Suites      map[string]*Suite  `json:"suites"`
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
	Languages    []string       `json:"languages"`
	Connections  []int          `json:"connections"`
	Levels       []float64      `json:"levels"`
	Integrations []compare.Info `json:"integrations"` // integrity record of every implementation
	Views        []View         `json:"views"`
}

// View is one pre-computed report. Language "" means all languages.
type View struct {
	Language    string          `json:"language"`
	Connections int             `json:"connections"`
	Level       float64         `json:"level"`
	Report      *compare.Report `json:"report"`
}

func key(ir *model.IntegrationResult) string { return ir.Kind + "/" + ir.ID }

// Merge returns the new snapshot: every implementation of run, plus the implementations that are still
// registered but were not part of this run (a filtered run) and whose stored result was measured on the
// same machine. Results from another machine, or of implementations that no longer exist, are dropped
// so the dashboard never ranks numbers that are not comparable.
func Merge(prev, run *model.Run, registered map[string]bool) *model.Run {
	out := &model.Run{ID: run.ID, Status: "completed", CreatedAt: run.CreatedAt, StartedAt: run.StartedAt,
		FinishedAt: run.FinishedAt, Config: run.Config, Environment: run.Environment, Integrations: []*model.IntegrationResult{}}
	have := map[string]bool{}
	for _, ir := range run.Integrations {
		have[key(ir)] = true
		out.Integrations = append(out.Integrations, ir)
	}
	if prev != nil {
		for _, ir := range prev.Integrations {
			if have[key(ir)] || !registered[key(ir)] {
				continue
			}
			if ir.EnvSig != "" && ir.EnvSig == run.Environment.Signature(ir.Kind == model.SuiteORM) {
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

func buildSuite(snap *model.Run, suite string) (*Suite, error) {
	// The unfiltered report says which languages, connection counts and load levels exist.
	base, err := compare.BuildReport(snap, suite, 0, 0, "")
	if err != nil {
		return nil, err
	}
	if len(base.Integrations) == 0 {
		return nil, nil
	}
	s := &Suite{Languages: base.Languages, Connections: base.ConnOptions, Levels: base.Levels,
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
		History: []HistoryEntry{}, Suites: map[string]*Suite{}}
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
