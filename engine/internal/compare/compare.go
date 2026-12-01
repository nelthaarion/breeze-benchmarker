// Package compare ranks implementations. Comparisons are always scoped to ONE suite (framework or
// orm), one connection count and, for everything except capacity, one *identical offered load*
// (the load level), so rankings never mix suites or compare numbers taken under different load.
package compare

import (
        "fmt"
        "math"
        "sort"
        "time"

        "benchplatform/internal/energy"
        "benchplatform/internal/model"
        "benchplatform/internal/spec"
)

type Entry struct {
        Kind         string   `json:"kind"`
        ID           string   `json:"id"`
        Name         string   `json:"name"`
        Language     string   `json:"language"`
        Version      string   `json:"version"`
        RunID        string   `json:"run_id"`
        Raw          bool     `json:"raw_sql,omitempty"` // endpoint executed through raw SQL (ORM)
        Unit         string   `json:"unit"`
        Value        *float64 `json:"value"` // pooled histogram percentile for ramp latency; round median for other metrics
        Mean         *float64 `json:"mean,omitempty"`
        CI95Low      *float64 `json:"ci95_low,omitempty"`
        CI95High     *float64 `json:"ci95_high,omitempty"`
        CV           *float64 `json:"cv,omitempty"`
        Rank         int      `json:"rank,omitempty"` // 0 = not ranked
        RatioToBest  *float64 `json:"ratio_to_best,omitempty"`
        Valid        bool     `json:"valid"`
        Saturated    bool     `json:"saturated,omitempty"`
        LoadgenBound bool     `json:"loadgen_bound,omitempty"`
        Reason       string   `json:"reason,omitempty"`
        Source       string   `json:"source,omitempty"`
        // MetricKind and EnergyQuality travel with the number so no consumer can present an estimate
        // as a measurement, or a shared-host figure as an isolated-DUT one.
        MetricKind    string `json:"metric_kind,omitempty"`
        EnergyQuality string `json:"energy_quality,omitempty"`
}

type Result struct {
        Suite          string   `json:"suite"`
        Endpoint       string   `json:"endpoint"`
        Metric         string   `json:"metric"`
        Connections    int      `json:"connections"`
        Level          float64  `json:"level"` // 0 for the single configured rate-ramp scenario
        RateRampStart  int      `json:"rate_ramp_start,omitempty"`
        RateRampEnd    int      `json:"rate_ramp_end,omitempty"`
        HigherIsBetter bool     `json:"higher_is_better"`
        Entries        []Entry  `json:"entries"`
        Warnings       []string `json:"warnings,omitempty"`
        // MetricKind is "measurement", "derived" or "estimate"; RankedQuality is the energy measurement
        // quality the ranking was produced at (empty for non-energy metrics).
        MetricKind    string `json:"metric_kind,omitempty"`
        RankedQuality string `json:"ranked_energy_quality,omitempty"`
}

func checkSuite(suite string) error {
        if suite != model.SuiteFramework && suite != model.SuiteORM {
                return fmt.Errorf("suite must be %q or %q", model.SuiteFramework, model.SuiteORM)
        }
        return nil
}

func contains(xs []string, x string) bool {
        for _, v := range xs {
                if v == x {
                        return true
                }
        }
        return false
}

// pickLevel selects the measurement mode: throughput comes from capacity; latency and other
// non-throughput metrics come from the single configured rate-ramp level. The level argument
// remains for compatibility with callers and historical fixed-level snapshots.
func pickLevel(er *model.EndpointResult, metric string, level float64) *model.LevelResult {
        if metric == model.MThroughput {
                for _, l := range er.Levels {
                        if l.Kind == "capacity" {
                                return l
                        }
                }
                return nil
        }
        for _, l := range er.Levels {
                if l != nil && l.Kind == "ramp" {
                        return l
                }
        }
        var first *model.LevelResult
        for _, l := range er.Levels {
                if l.Kind != "fixed" {
                        continue
                }
                if first == nil {
                        first = l
                }
                if level > 0 && math.Abs(l.Fraction-level) < 1e-9 {
                        return l
                }
        }
        if level > 0 {
                return nil
        }
        return first
}

func find(ir *model.IntegrationResult, endpoint string, conns int) *model.EndpointResult {
        for _, er := range ir.Endpoints {
                if er.Endpoint == endpoint && (conns == 0 || er.Connections == conns) {
                        return er
                }
        }
        return nil
}

// Endpoint compares one metric of one endpoint. Runs are searched in the order given (newest
// first) and the first run containing an implementation supplies its entry.
func Endpoint(runs []*model.Run, suite, endpoint, metric string, conns int, level float64, languages, only []string) (*Result, error) {
        if err := checkSuite(suite); err != nil {
                return nil, err
        }
        if !model.IsMetric(metric) {
                return nil, fmt.Errorf("unknown metric %q", metric)
        }
        res := &Result{Suite: suite, Endpoint: endpoint, Metric: metric, Connections: conns, Level: level,
                HigherIsBetter: model.HigherIsBetter(metric), Entries: []Entry{}, MetricKind: model.KindOf(metric)}
        seen, runIDs := map[string]bool{}, map[string]bool{}
        for _, run := range runs {
                if res.RateRampStart == 0 {
                        res.RateRampStart, res.RateRampEnd = run.Config.RateRampStart, run.Config.RateRampEnd
                }
                for _, ir := range run.Integrations {
                        if ir.Kind != suite || seen[ir.ID] || (len(only) > 0 && !contains(only, ir.ID)) ||
                                (len(languages) > 0 && !contains(languages, ir.Language)) {
                                continue
                        }
                        er := find(ir, endpoint, conns)
                        if er == nil {
                                continue
                        }
                        seen[ir.ID], runIDs[run.ID] = true, true
                        res.Connections = er.Connections
                        e := Entry{Kind: ir.Kind, ID: ir.ID, Name: ir.Name, Language: ir.Language, Version: ir.Version, RunID: run.ID,
                                Raw: contains(ir.RawSQL, endpoint), Unit: model.Units[metric], Valid: er.Valid, Reason: er.InvalidReason}
                        if l := pickLevel(er, metric, level); l == nil {
                                if e.Reason == "" {
                                        e.Reason = "level not measured"
                                }
                        } else if ag := l.Aggregate[metric]; ag.PooledRequired {
                                if ag.PooledValue != nil {
                                        e.Value = ag.PooledValue
                                        // This is a quantile of all merged request samples, not a statistic across rounds.
                                        // Do not attach CI/CV computed from two per-round percentile values.
                                        e.Source, e.Saturated, e.LoadgenBound = ag.Source, l.Saturated, l.LoadgenBound
                                        e.MetricKind, e.EnergyQuality = ag.Kind, ag.Quality
                                } else {
                                        e.Reason = ag.PooledReason
                                        if e.Reason == "" {
                                                e.Reason = "pooled latency histogram unavailable"
                                        }
                                        e.MetricKind, e.EnergyQuality = ag.Kind, ag.Quality
                                }
                        } else if ag := l.Aggregate[metric]; ag.Available && ag.Summary != nil {
                                s := ag.Summary
                                e.Value = &s.Median
                                e.Mean, e.CI95Low, e.CI95High, e.CV = &s.Mean, &s.CI95Low, &s.CI95High, &s.CV
                                e.Source, e.Saturated, e.LoadgenBound = ag.Source, l.Saturated, l.LoadgenBound
                                e.MetricKind, e.EnergyQuality = ag.Kind, ag.Quality
                                if l.Kind == "fixed" {
                                        res.Level = l.Fraction
                                }
                        } else if ag.Reason != "" || ag.PooledReason != "" {
                                e.Reason = ag.Reason
                                if ag.PooledReason != "" {
                                        e.Reason = ag.PooledReason
                                }
                                e.MetricKind, e.EnergyQuality = ag.Kind, ag.Quality
                        }
                        res.Entries = append(res.Entries, e)
                }
        }
        if model.IsEnergyMetric(metric) {
                gateEnergyQuality(res)
        }
        rank(res)
        if len(runIDs) > 1 {
                res.Warnings = append(res.Warnings, "entries come from different runs; hardware, load settings and time of day may differ")
        }
        return res, nil
}

// gateEnergyQuality makes sure an energy comparison contains exactly one measurement quality.
//
// A shared-host estimate and an isolated-DUT hardware measurement answer different questions and
// carry errors of a different order; ranking them against each other would silently present the
// estimate as a measurement. Only the best quality present is kept rankable; everything worse keeps
// its value but is excluded from the ranking with a reason that says why.
func gateEnergyQuality(res *Result) {
        best := ""
        rankOf := func(q string) int {
                switch energy.Quality(q) {
                case energy.QualityIsolatedDUT:
                        return 2
                case energy.QualitySharedHost:
                        return 1
                default:
                        return 0
                }
        }
        for _, e := range res.Entries {
                if e.Value != nil && rankOf(e.EnergyQuality) > rankOf(best) {
                        best = e.EnergyQuality
                }
        }
        res.RankedQuality = best
        if rankOf(best) == 0 {
                // Nothing trustworthy at all: no energy ranking is produced.
                for i := range res.Entries {
                        if res.Entries[i].Value != nil {
                                res.Entries[i].Value = nil
                                if res.Entries[i].Reason == "" {
                                        res.Entries[i].Reason = "energy measurement quality is 'unavailable': not comparable"
                                }
                        }
                }
                return
        }
        for i := range res.Entries {
                e := &res.Entries[i]
                if e.Value == nil || e.EnergyQuality == best {
                        continue
                }
                e.Value = nil
                e.Reason = fmt.Sprintf("measured as %q while the comparison is %q: energy results from different "+
                        "measurement topologies are never ranked together", energy.Quality(e.EnergyQuality).Label(), energy.Quality(best).Label())
        }
        if best == string(energy.QualitySharedHost) {
                res.Warnings = append(res.Warnings, "this energy comparison is a SHARED-HOST ESTIMATE: the load generator ran on "+
                        "the same CPU packages as the system under test, so the counters include it. Run the load generator on a "+
                        "separate machine (benchd agent on the DUT) for a hardware measurement.")
        }
}

func rank(res *Result) {
        var idx []int
        for i, e := range res.Entries {
                if e.Valid && e.Value != nil {
                        idx = append(idx, i)
                } else if e.Reason == "" {
                        res.Entries[i].Reason = "excluded from ranking"
                }
        }
        sort.SliceStable(idx, func(a, b int) bool {
                va, vb := *res.Entries[idx[a]].Value, *res.Entries[idx[b]].Value
                if res.HigherIsBetter {
                        return va > vb
                }
                return va < vb
        })
        var prev float64
        var prevRank int
        for pos, i := range idx {
                v := *res.Entries[i].Value
                r := pos + 1
                if pos > 0 && v == prev {
                        r = prevRank
                }
                res.Entries[i].Rank = r
                if best := *res.Entries[idx[0]].Value; best != 0 {
                        ratio := v / best
                        res.Entries[i].RatioToBest = &ratio
                }
                prev, prevRank = v, r
        }
        sort.SliceStable(res.Entries, func(a, b int) bool {
                ra, rb := res.Entries[a].Rank, res.Entries[b].Rank
                if (ra == 0) != (rb == 0) {
                        return ra != 0 // ranked entries first
                }
                return ra < rb
        })
}

type OverallEntry struct {
        ID        string  `json:"id"`
        Name      string  `json:"name"`
        Language  string  `json:"language"`
        Score     float64 `json:"score"` // geometric mean of capacity relative to the best, 1.0 = best everywhere
        Rank      int     `json:"rank"`
        Endpoints int     `json:"endpoints"`
}

type Overall struct {
        Suite       string         `json:"suite"`
        Connections int            `json:"connections"`
        Endpoints   []string       `json:"endpoints"`
        Entries     []OverallEntry `json:"entries"`
        Incomplete  []string       `json:"incomplete,omitempty"` // not valid on every endpoint: not scored
}

// OverallRanking scores implementations within a single suite of a single run. Only
// implementations that are valid on every endpoint receive a score.
func OverallRanking(run *model.Run, suite string, conns int, languages []string) (*Overall, error) {
        if err := checkSuite(suite); err != nil {
                return nil, err
        }
        out := &Overall{Suite: suite, Connections: conns, Entries: []OverallEntry{}}
        var eps []string
        seen := map[string]bool{}
        for _, ir := range run.Integrations {
                if ir.Kind != suite {
                        continue
                }
                for _, er := range ir.Endpoints {
                        if out.Connections == 0 {
                                out.Connections = er.Connections
                        }
                        if er.Connections == out.Connections && !seen[er.Endpoint] {
                                seen[er.Endpoint] = true
                                eps = append(eps, er.Endpoint)
                        }
                }
        }
        out.Endpoints = eps
        logSum, covered := map[string]float64{}, map[string]int{}
        for _, ep := range eps {
                r, err := Endpoint([]*model.Run{run}, suite, ep, model.MThroughput, out.Connections, 0, languages, nil)
                if err != nil {
                        return nil, err
                }
                for _, e := range r.Entries {
                        if e.Rank > 0 && e.RatioToBest != nil && *e.RatioToBest > 0 {
                                logSum[e.ID] += math.Log(*e.RatioToBest)
                                covered[e.ID]++
                        }
                }
        }
        for _, ir := range run.Integrations {
                if ir.Kind != suite || (len(languages) > 0 && !contains(languages, ir.Language)) {
                        continue
                }
                if len(eps) == 0 || covered[ir.ID] != len(eps) {
                        out.Incomplete = append(out.Incomplete, ir.ID)
                        continue
                }
                out.Entries = append(out.Entries, OverallEntry{ID: ir.ID, Name: ir.Name, Language: ir.Language,
                        Score: math.Exp(logSum[ir.ID] / float64(len(eps))), Endpoints: len(eps)})
        }
        sort.SliceStable(out.Entries, func(i, j int) bool { return out.Entries[i].Score > out.Entries[j].Score })
        for i := range out.Entries {
                out.Entries[i].Rank = i + 1
        }
        return out, nil
}

// ---------------------------------------------------------------- dashboard report

// ReportMetrics are the metrics rendered into every published view (results.json). Values computed
// by the engine must be listed here or they are silently dropped from the dashboard data.
var ReportMetrics = []string{model.MThroughput, model.MLatAvg, model.MLatP50, model.MLatP90, model.MLatP95, model.MLatP99, model.MLatP999,
        model.MCPUPerReq, model.MCPUPercent, model.MCPUCores,
        model.MMemAvg, model.MMemPeak, model.MAllocs, model.MAllocBytes,
        model.MPackageJ, model.MPackageW, model.MPower, model.MEnergyJ, model.MEnergyWh, model.MEnergyPerReq,
        model.MIdlePowerBeforeW, model.MIdlePowerAfterW, model.MIdlePowerW, model.MIdleEnergyJ,
        model.MDynPackageJ, model.MDynPackageW, model.MEnergyPerSuccess, model.MEnergyPer1M,
        model.MWallEnergyJ, model.MWallPowerW,
        model.MAttrPower, model.MAttrEnergyPerReq, model.MAttrEnergyPerOp, model.MDBCalls, model.MErrorRate}

type Cell struct {
        Value   *float64 `json:"value"`
        Rank    int      `json:"rank,omitempty"`
        Ratio   *float64 `json:"ratio_to_best,omitempty"`
        Low     *float64 `json:"ci95_low,omitempty"`
        High    *float64 `json:"ci95_high,omitempty"`
        Reason  string   `json:"reason,omitempty"`
        Kind    string   `json:"kind,omitempty"`
        Quality string   `json:"energy_quality,omitempty"`
}

type Row struct {
        ID           string          `json:"id"`
        Name         string          `json:"name"`
        Language     string          `json:"language"`
        Version      string          `json:"version"`
        Raw          bool            `json:"raw_sql,omitempty"`
        Valid        bool            `json:"valid"`
        Reason       string          `json:"reason,omitempty"`
        Saturated    bool            `json:"saturated,omitempty"`
        LoadgenBound bool            `json:"loadgen_bound,omitempty"`
        Cells        map[string]Cell `json:"cells"`
}

type EndpointReport struct {
        Endpoint string `json:"endpoint"`
        Name     string `json:"name"`
        Method   string `json:"method"`
        Path     string `json:"path"`
        Rows     []Row  `json:"rows"`
}

type Info struct {
        ID           string             `json:"id"`
        Name         string             `json:"name"`
        Language     string             `json:"language"`
        Version      string             `json:"version"`
        Website      string             `json:"website,omitempty"`
        Runtime      string             `json:"runtime,omitempty"`
        Status       string             `json:"status"`
        Error        string             `json:"error,omitempty"`
        Notes        string             `json:"notes,omitempty"`
        RawSQL       []string           `json:"raw_sql,omitempty"`
        SourceSHA256 string             `json:"source_sha256,omitempty"`
        ImageID      string             `json:"image_id,omitempty"`
        Dependencies string             `json:"dependencies,omitempty"`
        Lint         *model.LintResult  `json:"lint,omitempty"`
        Audit        *model.AuditResult `json:"audit,omitempty"`
        MeasuredAt   *time.Time         `json:"measured_at,omitempty"`
}

type Report struct {
        RunID         string             `json:"run_id"`
        Status        string             `json:"status"`
        Suite         string             `json:"suite"`
        Connections   int                `json:"connections"`
        Level         float64            `json:"level"`
        RateRampStart int                `json:"rate_ramp_start,omitempty"`
        RateRampEnd   int                `json:"rate_ramp_end,omitempty"`
        Levels        []float64          `json:"levels"` // load levels that exist in this run
        ConnOptions   []int              `json:"connections_available"`
        Languages     []string           `json:"languages"`
        Language      string             `json:"language,omitempty"` // active filter
        Metrics       []string           `json:"metrics"`
        Environment   *model.Environment `json:"environment,omitempty"`
        Overall       *Overall           `json:"overall"`
        Endpoints     []EndpointReport   `json:"endpoints"`
        Integrations  []Info             `json:"integrations"`
}

func sortedInts(set map[int]bool) []int {
        var out []int
        for k := range set {
                out = append(out, k)
        }
        sort.Ints(out)
        return out
}

// BuildReport assembles everything one dashboard page needs in a single pass.
func BuildReport(run *model.Run, suite string, conns int, level float64, language string) (*Report, error) {
        if err := checkSuite(suite); err != nil {
                return nil, err
        }
        var langs []string
        if language != "" {
                langs = []string{language}
        }
        rep := &Report{RunID: run.ID, Status: run.Status, Suite: suite, Level: level,
                RateRampStart: run.Config.RateRampStart, RateRampEnd: run.Config.RateRampEnd,
                Language: language, Metrics: ReportMetrics, Environment: run.Environment,
                Endpoints: []EndpointReport{}, Integrations: []Info{}}
        langSet, levelSet, connSet := map[string]bool{}, map[float64]bool{}, map[int]bool{}
        for _, ir := range run.Integrations {
                if ir.Kind != suite {
                        continue
                }
                langSet[ir.Language] = true
                for _, er := range ir.Endpoints {
                        connSet[er.Connections] = true
                        for _, l := range er.Levels {
                                if l.Kind == "fixed" {
                                        levelSet[l.Fraction] = true
                                }
                        }
                }
                if language == "" || ir.Language == language {
                        rep.Integrations = append(rep.Integrations, Info{ID: ir.ID, Name: ir.Name, Language: ir.Language, Version: ir.Version,
                                Website: ir.Website, Runtime: ir.Runtime, Status: ir.Status, Error: ir.Error, Notes: ir.Notes, RawSQL: ir.RawSQL,
                                SourceSHA256: ir.SourceSHA256, ImageID: ir.ImageID, Dependencies: ir.Dependencies, Lint: ir.Lint, Audit: ir.Audit,
                                MeasuredAt: ir.MeasuredAt})
                }
        }
        for l := range langSet {
                rep.Languages = append(rep.Languages, l)
        }
        sort.Strings(rep.Languages)
        for f := range levelSet {
                rep.Levels = append(rep.Levels, f)
        }
        sort.Float64s(rep.Levels)
        rep.ConnOptions = sortedInts(connSet)
        if conns == 0 && len(rep.ConnOptions) > 0 {
                conns = rep.ConnOptions[0]
        }
        rep.Connections = conns
        if level == 0 && len(rep.Levels) > 0 {
                rep.Level = rep.Levels[0]
        }
        ov, err := OverallRanking(run, suite, conns, langs)
        if err != nil {
                return nil, err
        }
        rep.Overall = ov

        for _, ep := range spec.BySuite(suite, nil) {
                cells := map[string]map[string]Cell{} // id -> metric -> cell
                rows := map[string]*Row{}
                var order []string
                for _, metric := range ReportMetrics {
                        r, err := Endpoint([]*model.Run{run}, suite, ep.ID, metric, conns, rep.Level, langs, nil)
                        if err != nil {
                                return nil, err
                        }
                        for _, e := range r.Entries {
                                if rows[e.ID] == nil {
                                        rows[e.ID] = &Row{ID: e.ID, Name: e.Name, Language: e.Language, Version: e.Version, Raw: e.Raw, Valid: e.Valid, Reason: e.Reason}
                                        cells[e.ID] = map[string]Cell{}
                                        if metric == model.MThroughput {
                                                order = append(order, e.ID)
                                        }
                                }
                                if metric == model.MThroughput {
                                        rows[e.ID].Saturated, rows[e.ID].LoadgenBound = e.Saturated, e.LoadgenBound
                                }
                                cells[e.ID][metric] = Cell{Value: e.Value, Rank: e.Rank, Ratio: e.RatioToBest, Low: e.CI95Low,
                                        High: e.CI95High, Reason: e.Reason, Kind: e.MetricKind, Quality: e.EnergyQuality}
                        }
                }
                if len(rows) == 0 {
                        continue
                }
                er := EndpointReport{Endpoint: ep.ID, Name: ep.Name, Method: ep.Method, Path: ep.Path, Rows: []Row{}}
                for _, id := range order {
                        rows[id].Cells = cells[id]
                        er.Rows = append(er.Rows, *rows[id])
                }
                sort.SliceStable(er.Rows, func(i, j int) bool {
                        ri, rj := er.Rows[i].Cells[model.MThroughput].Rank, er.Rows[j].Cells[model.MThroughput].Rank
                        if (ri == 0) != (rj == 0) {
                                return ri != 0
                        }
                        return ri < rj
                })
                rep.Endpoints = append(rep.Endpoints, er)
        }
        return rep, nil
}
