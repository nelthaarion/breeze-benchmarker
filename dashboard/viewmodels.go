package main

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- shared view-model types (templates read these via .Data)

type Base struct {
	Title  string
	Active string
	Error  string
}

type Tab struct {
	Label  string
	Href   string
	Active bool
}

type KV struct{ K, V string }

type Stat struct{ Value, Label string }

// LaneRow is one implementation in a ranking. LangClass selects the language colour in CSS.
type LaneRow struct {
	Wins      int
	Rank      int
	ID        string
	Name      string
	Language  string
	LangClass string
	Version   string
	Score     string
	Pct       int
	Medal     string
	Search    string
}

type HeatCell struct {
	Pct   int
	Title string
}

type HeatRow struct {
	Name      string
	LangClass string
	Cells     []HeatCell
}

// EnergyRow is one implementation in the landing page's efficiency list (mJ per request, lowest first).
type EnergyRow struct {
	Name      string
	LangClass string
	Value     string
	Pct       int
}

type Lane struct {
	Label       string
	Link        string
	CompareLink string
	Top         []LaneRow // the podium
	Rest        []LaneRow // the next ones, as ranking bars
	Total       int
	Valid       int
	Heat        []HeatRow
	HeatHead    []string
	Donut       string
	Scatter     string
	Energy      []EnergyRow
	EnergyNote  string
	// EnergyTitle and EnergyQuality label the efficiency list so an estimate is never shown as a
	// measurement, and a shared-host number is never shown as an isolated-DUT one.
	EnergyTitle   string
	EnergyQuality string
	EnergyWarning string
}

type Winner struct {
	Name      string
	Method    string
	Path      string
	Link      string
	Winner    string
	WinnerID  string // the implementation's id: two implementations may share a display name
	Language  string
	LangClass string
	Value     string
	Margin    string
}

// CellView is one number of a table. V and V2 are the machine-readable values the table is sorted by
// ("" = nothing to sort by); Heat (0-100) only matters when the visitor switches the heat map on.
type CellView struct {
	Text     string
	Class    string
	Title    string
	Heat     int
	V        string
	V2       string
	Lat      string
	Medal    string
	Rank     int
	MedalTip string
}

// ColView is a column header. Dir is the sort direction that puts the best value first ("desc" or "asc").
type ColView struct{ Label, Unit, Dir string }

type RowView struct {
	Ix        int
	ID        string
	Name      string
	Language  string
	LangClass string
	Version   string
	Search    string
	Valid     bool
	Raw       bool
	Saturated bool
	Reason    string
	Cells     []CellView
}

type EndpointHead struct {
	Name     string
	Method   string
	Path     string
	Link     string
	Dir      string // sort direction that puts the best value first
	SubDir   string
	SubLabel string
}

type GridRow struct {
	Ix        int
	ID        string
	Name      string
	Language  string
	Version   string
	LangClass string
	Search    string
	Score     string
	ScoreV    string
	Gold      int
	Silver    int
	Bronze    int
	MedalTip  string
	Cells     []CellView
}

type HomePage struct {
	Base
	Updated    string
	Stats      []Stat
	Frameworks *Lane
	ORMs       *Lane
	Winners    []Winner
	ORMWinners []Winner
	Env        []KV
}

type SuitePage struct {
	Base
	Label       string
	Path        string
	Updated     string
	Q           string
	Languages   []Tab
	Levels      []Tab
	Conns       []Tab
	Metrics     []Tab
	MetricLabel string
	MetricNote  string
	MetricDir   string
	SubLabel    string
	SubDir      string
	Level       string
	Connections string
	Overall     []LaneRow
	Notes       []string
	Header      []EndpointHead
	Grid        []GridRow
	CompareLink string
	Total       int
	Fields      []KV
}

type EndpointPage struct {
	Base
	Label       string
	Path        string
	Q           string
	Endpoint    string
	Name        string
	Method      string
	ReqPath     string
	Level       string
	Languages   []Tab
	Levels      []Tab
	Conns       []Tab
	Others      []Tab
	Cols        []ColView
	Rows        []RowView
	CompareLink string
	Fields      []KV
}

type HistLine struct {
	ID     string
	When   string
	Suites string
	Count  int
}

type HistoryPage struct {
	Base
	Runs []HistLine
}

type ConfLine struct {
	Endpoint string
	OK       bool
	Detail   string
}

type IntegrityView struct {
	Kind        string
	ID          string
	Name        string
	Language    string
	LangClass   string
	Version     string
	Runtime     string
	Hash        string
	Image       string
	Status      string
	Error       string
	LintOK      bool
	Violations  []string
	RoutesOK    bool
	RoutesNote  string
	Conformance []ConfLine
	SQL         []ConfLine
	Raw         string
	Measured    string
	Search      string
}

// IntOption is one entry of the integrity page's searchable dropdown.
type IntOption struct {
	Key       string
	Name      string
	Language  string
	LangClass string
	Kind      string
	OK        bool
	Selected  bool
	Href      string
	Search    string
}

type IntegrityPage struct {
	Base
	Updated   string
	Env       []KV
	Options   []IntOption
	Attention []IntOption
	Chosen    []IntegrityView
	ChosenKey string
	Total     int
	Verified  int
}

type AboutPage struct{ Base }

type ErrorPage struct{ Base }

// ---------------------------------------------------------------- the filter selection that every link carries

type state struct {
	Lang     string
	Conns    int
	Level    float64
	Q        string
	Impl     []string
	Endpoint string
	Metric   string
}

// with returns a modified copy.
func (s state) with(f func(*state)) state {
	c := s
	c.Impl = append([]string(nil), s.Impl...)
	f(&c)
	return c
}

// Hidden lists the selection (everything except the search text) as form fields, so submitting the
// search box without scripts keeps the current filters.
func (s state) Hidden() []KV {
	var out []KV
	add := func(k, v string) { out = append(out, KV{k, v}) }
	if s.Lang != "" {
		add("lang", s.Lang)
	}
	if s.Conns > 0 {
		add("c", strconv.Itoa(s.Conns))
	}
	if s.Level > 0 {
		add("level", strconv.FormatFloat(s.Level, 'g', -1, 64))
	}
	if len(s.Impl) > 0 {
		add("impl", strings.Join(s.Impl, ","))
	}
	if s.Endpoint != "" {
		add("endpoint", s.Endpoint)
	}
	if s.Metric != "" {
		add("metric", s.Metric)
	}
	return out
}

// URL renders the selection as a link to path; defaults are left out so URLs stay short. Values are
// identifiers or numbers and need no escaping; only the free-text search term is percent-encoded.
func (s state) URL(path string) string {
	var parts []string
	add := func(k, v string) { parts = append(parts, k+"="+v) }
	if s.Lang != "" {
		add("lang", url.QueryEscape(s.Lang))
	}
	if s.Conns > 0 {
		add("c", strconv.Itoa(s.Conns))
	}
	if s.Level > 0 {
		add("level", strconv.FormatFloat(s.Level, 'g', -1, 64))
	}
	if s.Q != "" {
		add("q", url.QueryEscape(s.Q))
	}
	if len(s.Impl) > 0 {
		ids := make([]string, len(s.Impl))
		for i, id := range s.Impl {
			ids[i] = url.QueryEscape(id)
		}
		add("impl", strings.Join(ids, ","))
	}
	if s.Endpoint != "" {
		add("endpoint", url.QueryEscape(s.Endpoint))
	}
	if s.Metric != "" {
		add("metric", url.QueryEscape(s.Metric))
	}
	if len(parts) == 0 {
		return path
	}
	return path + "?" + strings.Join(parts, "&")
}

// ---------------------------------------------------------------- formatting

func groupInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func fmtNum(v float64) string {
	switch a := math.Abs(v); {
	case a == 0:
		return "0"
	case a >= 1000:
		return groupInt(int64(math.Round(v)))
	case a >= 100:
		return fmt.Sprintf("%.0f", v)
	case a >= 10:
		return fmt.Sprintf("%.1f", v)
	case a >= 1:
		return fmt.Sprintf("%.2f", v)
	}
	return fmt.Sprintf("%.3g", v)
}

func medal(rank int) string {
	switch rank {
	case 1:
		return "gold"
	case 2:
		return "silver"
	case 3:
		return "bronze"
	}
	return ""
}

func when(t time.Time) string { return t.UTC().Format("2 Jan 2006, 15:04 UTC") }

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// langClass maps a language to one of the colours defined in CSS (l-go, l-node, ...; x0..x7 for the rest).
func langClass(lang string) string {
	switch l := strings.ToLower(lang); l {
	case "go", "node", "python", "rust", "java", "csharp", "ruby", "php", "elixir", "kotlin", "swift", "zig", "cpp":
		return "l-" + l
	}
	h := 0
	for _, c := range lang {
		h = (h*31 + int(c)) % 8
	}
	return "l-x" + strconv.Itoa(h)
}

// matches reports whether every word of q occurs in one of the parts (case-insensitive). An empty q matches.
func matches(q string, parts ...string) bool {
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func search(parts ...string) string { return strings.ToLower(strings.Join(parts, " ")) }

// ---------------------------------------------------------------- metrics

type metricCol struct {
	Key    string
	Label  string
	Short  string
	Unit   string
	Higher bool
	// Note is shown with the column so a reader can never mistake what the number represents.
	Note string
}

// allMetrics is the catalogue of visible columns. Deprecated CPU-time-share request/power estimates
// remain readable in historical snapshots but are intentionally not exposed in the dashboard.
var allMetrics = []metricCol{
	{Key: "throughput_rps", Label: "Capacity", Short: "Capacity", Unit: "req/s", Higher: true},
	{Key: "latency_p50_ms", Label: "Latency p50", Short: "p50", Unit: "ms"},
	{Key: "latency_p90_ms", Label: "Latency p90", Short: "p90", Unit: "ms"},
	{Key: "latency_p95_ms", Label: "Latency p95", Short: "p95", Unit: "ms"},
	{Key: "latency_p99_ms", Label: "Latency p99", Short: "p99", Unit: "ms"},
	{Key: "latency_p99_9_ms", Label: "Latency p99.9", Short: "p99.9", Unit: "ms"},
	{Key: "cpu_time_per_request_us", Label: "CPU time per request", Short: "CPU / request", Unit: "µs"},
	{Key: "memory_avg_mb", Label: "Memory (average)", Short: "Memory", Unit: "MB"},
	{Key: "allocs_per_request", Label: "Allocations per request", Short: "Allocs / request", Unit: ""},
	{Key: "energy_per_success_j", Label: "Dynamic energy per request", Short: "Energy / request", Unit: "mJ",
		Note: "Dynamic DUT CPU package energy (hardware counters minus the paired idle baseline) divided by successful requests."},
	{Key: "dynamic_package_energy_j", Label: "Dynamic package energy", Short: "Dynamic energy", Unit: "J",
		Note: "CPU package energy of the measured window minus the idle energy of the same machine over the same time."},
	{Key: "package_energy_j", Label: "CPU package energy", Short: "Package energy", Unit: "J",
		Note: "Raw RAPL package counters of the device under test. Covers the framework, the kernel and colocated dependencies. Not per-process energy."},
	{Key: "dynamic_package_power_w", Label: "Dynamic package power", Short: "Dynamic power", Unit: "W",
		Note: "Dynamic package energy per second."},
	{Key: "package_power_w", Label: "CPU package power", Short: "Package power", Unit: "W",
		Note: "Raw RAPL package power of the device under test, including its idle draw."},
	{Key: "idle_power_w", Label: "Idle power (baseline)", Short: "Idle power", Unit: "W",
		Note: "Paired idle windows measured immediately before and after the workload, service running and unloaded. This is the figure subtracted from package energy."},
	{Key: "wall_energy_j", Label: "Whole-server energy (AC meter)", Short: "Wall energy", Unit: "J",
		Note: "Measured by an independent external AC power meter. Never derived from CPU counters."},
	{Key: "attributed_energy_per_operation_j", Label: "Estimated attribution per database operation", Short: "Est. attribution / DB op", Unit: "mJ",
		Note: "DEPRECATED ESTIMATE divided by statements per request."},
	{Key: "db_statements_per_request", Label: "Database statements per request", Short: "DB statements / request", Unit: ""},
}

// ormOnly are the metrics that only exist for database-backed implementations.
func ormOnly(key string) bool {
	return key == "db_statements_per_request" || key == "attributed_energy_per_operation_j"
}

// energyMetric reports whether a column is governed by the energy methodology.
func energyMetric(key string) bool {
	switch key {
	case "energy_per_success_j", "energy_per_1m_success_j", "dynamic_package_energy_j", "dynamic_package_power_w",
		"package_energy_j", "package_power_w", "total_energy_j", "total_energy_wh", "energy_per_request_j",
		"avg_power_w", "idle_power_before_w", "idle_power_after_w", "idle_power_w", "idle_energy_j",
		"wall_energy_j", "wall_power_w",
		"attributed_energy_per_request_j", "attributed_power_w", "attributed_energy_per_operation_j":
		return true
	}
	return false
}

// estimateMetric reports whether a column is the deprecated CPU-share attribution.
func estimateMetric(key string) bool {
	switch key {
	case "attributed_energy_per_request_j", "attributed_power_w", "attributed_energy_per_operation_j":
		return true
	}
	return false
}

// metricsFor lists the metrics a suite has (frameworks have no database).
func metricsFor(suite string) []metricCol {
	if suite == "orm" {
		out := append([]metricCol(nil), allMetrics...)
		out[0].Unit = "ops/s"
		out[0].Label = "Operation capacity"
		for i := range out {
			out[i].Unit = strings.ReplaceAll(out[i].Unit, "request", "operation")
		}
		return out
	}
	var out []metricCol
	for _, m := range allMetrics {
		if !ormOnly(m.Key) {
			out = append(out, m)
		}
	}
	return out
}

// tableCols are the columns of the per-endpoint table. Absolute window energies and raw power draws
// stay in comparison charts; the endpoint table shows per-request energy only.
func tableCols(suite string) []metricCol {
	skip := map[string]bool{
		"latency_p95_ms":  true,
		"package_power_w": true, "dynamic_package_power_w": true,
		"package_energy_j": true, "dynamic_package_energy_j": true, "wall_energy_j": true,
	}
	var out []metricCol
	for _, m := range metricsFor(suite) {
		if !skip[m.Key] {
			out = append(out, m)
		}
	}
	return out
}

func metricByKey(suite, key string) metricCol {
	for _, m := range metricsFor(suite) {
		if m.Key == key {
			return m
		}
	}
	return allMetrics[0]
}

// ---------------------------------------------------------------- builders

func laneRows(o *Overall, q string) []LaneRow {
	if o == nil {
		return nil
	}
	rows := make([]LaneRow, 0, len(o.Entries))
	for _, e := range o.Entries {
		if !matches(q, e.Name, e.Language, e.ID) {
			continue
		}
		rows = append(rows, LaneRow{Rank: e.Rank, ID: e.ID, Name: e.Name, Language: e.Language, LangClass: langClass(e.Language),
			Score: fmt.Sprintf("%.0f%%", e.Score*100), Pct: int(math.Round(e.Score * 100)), Medal: medal(e.Rank), Search: search(e.Name, e.Language, e.ID)})
	}
	return rows
}

func envKV(e *Env) []KV {
	if e == nil {
		return nil
	}
	cpus := "all CPUs, no quota"
	if e.SUTCPUs != "" {
		cpus = e.SUTCPUs + " CPUs"
	}
	pin := "not pinned to cores"
	if e.SUTCPUSet != "" {
		pin = "cores " + e.SUTCPUSet
	}
	load := "not pinned"
	if e.LoadgenCPUSet != "" {
		load = "cores " + e.LoadgenCPUSet
	}
	power := "RAPL CPU package counters available"
	if !e.PowerAvailable {
		power = "not available"
		if e.PowerReason != "" {
			power += ": " + e.PowerReason
		}
	}
	loadgen := "Zrk v" + e.ZrkVersion + " @ " + e.ZrkCommit + " (" + load + ")"
	if e.LoadgenHost != "" {
		loadgen += " on " + e.LoadgenHost
	}
	kv := []KV{
		{"CPU", fmt.Sprintf("%s (%d logical)", e.CPUModel, e.LogicalCPUs)},
		{"Memory", fmt.Sprintf("%d MB", e.MemTotalMB)},
		{"Host", strings.TrimSpace(e.HostOS + " · kernel " + e.Kernel)},
		{"Docker", e.DockerVersion},
		{"PostgreSQL", e.PostgresVersion},
		{"Load generator", loadgen},
		{"System under test", fmt.Sprintf("%s, %s RAM, %s, DB pool %d", cpus, e.SUTMemory, pin, e.DBPoolSize)},
		{"Power / energy", power},
	}
	topology := "load generator shares the measured CPU packages with the system under test — energy figures are ESTIMATES"
	if e.LoadgenIsolated {
		topology = "isolated: the load generator runs on a separate machine, so nothing of the harness is on the measured packages"
	}
	kv = append(kv,
		KV{"Energy methodology", nonEmpty(e.EnergyMethodology, "not recorded")},
		KV{"Energy measurement", qualityText(e.EnergyQuality)},
		KV{"Measurement topology", topology})
	if e.DUTHost != "" {
		dut := e.DUTHost
		if e.DUTCPUModel != "" {
			dut += " · " + e.DUTCPUModel
		}
		if e.DUTLogicalCPUs > 0 {
			dut += fmt.Sprintf(" (%d logical)", e.DUTLogicalCPUs)
		}
		kv = append(kv, KV{"Device under test", dut})
	}
	if e.DUTAgent != "" {
		kv = append(kv, KV{"DUT measurement agent", e.DUTAgent})
	}
	if e.CPUPackages > 0 {
		domains := "none recorded"
		if len(e.RAPLDomains) > 0 {
			domains = strings.Join(e.RAPLDomains, ", ")
		}
		kv = append(kv, KV{"CPU packages measured", fmt.Sprintf("%d", e.CPUPackages)}, KV{"RAPL domains", domains})
	}
	kv = append(kv, KV{"cgroup v2 accounting", yesNo(e.CgroupV2)})
	meter := "none (whole-server energy is never derived from CPU counters)"
	if e.ExternalMeter != "" {
		meter = e.ExternalMeter
	}
	kv = append(kv, KV{"External AC power meter", meter})
	return kv
}

func nonEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "available"
	}
	return "not available"
}

// qualityText is the human-readable form of an energy measurement quality.
func qualityText(q string) string {
	switch q {
	case qualityIsolated:
		return "isolated DUT, hardware counters (comparable)"
	case qualityShared:
		return "shared host — ESTIMATE ONLY, not comparable with isolated-DUT measurements"
	default:
		return "unavailable"
	}
}

// tabs builds the language / load / connection selectors for a page, keeping every other selection.
func tabs(path string, rep *Report, st state) (langs, levels, conns []Tab) {
	st = st.with(func(s *state) { s.Lang, s.Conns, s.Level = rep.Language, rep.Connections, rep.Level })
	if len(rep.Languages) > 1 {
		langs = append(langs, Tab{"All languages", st.with(func(s *state) { s.Lang = "" }).URL(path), rep.Language == ""})
		for _, l := range rep.Languages {
			l := l
			langs = append(langs, Tab{l, st.with(func(s *state) { s.Lang = l }).URL(path), rep.Language == l})
		}
	}
	if len(rep.Levels) > 1 {
		for _, f := range rep.Levels {
			f := f
			levels = append(levels, Tab{fmt.Sprintf("%.0f%% load", f*100), st.with(func(s *state) { s.Level = f }).URL(path), math.Abs(f-rep.Level) < 1e-9})
		}
	}
	if len(rep.ConnOptions) > 1 {
		for _, c := range rep.ConnOptions {
			c := c
			label := fmt.Sprintf("%d connections", c)
			if rep.Suite == "orm" {
				label = fmt.Sprintf("%d concurrent operations", c)
			}
			conns = append(conns, Tab{label, st.with(func(s *state) { s.Conns = c }).URL(path), c == rep.Connections})
		}
	}
	return
}

func ordinal(n int) string {
	switch n {
	case 1:
		return "1st"
	case 2:
		return "2nd"
	case 3:
		return "3rd"
	}
	return strconv.Itoa(n) + "th"
}

// shortReason turns an engine error into one readable line (the full text stays in the tooltip).
func shortReason(s string) string {
	switch {
	case strings.Contains(s, "hdr_histogram") || strings.Contains(s, "core dumped"):
		return "the load generator crashed during this measurement; it is repeated on the next run"
	}
	s = firstLine(strings.TrimSpace(s))
	if len(s) > 140 {
		s = s[:137] + "…"
	}
	return s
}

// rankIdx holds, per endpoint, implementation and metric, the rank among ALL valid implementations of
// the full field (not just the ones a filter currently shows): medals are always earned against everyone.
type rankIdx map[string]map[string]map[string]int

func buildRanks(rep *Report) rankIdx {
	out := rankIdx{}
	if rep == nil {
		return out
	}
	for _, e := range rep.Endpoints {
		m := map[string]map[string]int{}
		for _, r := range e.Rows {
			if !r.Valid {
				continue
			}
			cm := map[string]int{}
			for k, c := range r.Cells {
				if c.Rank > 0 {
					cm[k] = c.Rank
				}
			}
			m[r.ID] = cm
		}
		out[e.Endpoint] = m
	}
	return out
}

func (ri rankIdx) rank(endpoint, id, metric string) int { return ri[endpoint][id][metric] }

// cellView renders one metric of one row. best is the value of the rank-1 row of the column, rank the
// implementation's place among everyone (medals for 1-3), colName names the column in the medal tooltip.
func cellView(c Cell, col metricCol, best float64, valid bool, rank int, colName, why string) CellView {
	if c.Value == nil {
		reason := c.Reason
		if reason == "" {
			reason = "not measured"
		}
		return CellView{Text: "n/a", Class: "na", Title: "unavailable: " + shortReason(reason)}
	}
	v := *c.Value
	cv := CellView{Text: fmtNum(v)}
	if c.Low != nil && c.High != nil {
		cv.Title = fmt.Sprintf("95%% CI %s – %s over the measured rounds", fmtNum(*c.Low), fmtNum(*c.High))
	}
	if !valid {
		cv.Class, cv.Title = "invalid", "excluded from the ranking: "+shortReason(why)
		return cv
	}
	cv.V = strconv.FormatFloat(v, 'f', -1, 64)
	switch {
	case best > 0 && v > 0 && col.Higher:
		cv.Heat = int(math.Round(100 * v / best))
	case best > 0 && v > 0:
		cv.Heat = int(math.Round(100 * best / v))
	case best > 0 && v == 0 && !col.Higher:
		cv.Heat = 100
	}
	if rank >= 1 && rank <= 3 {
		cv.Medal, cv.Rank = medal(rank), rank
		cv.MedalTip = fmt.Sprintf("%s place · %s", ordinal(rank), colName)
	}
	return cv
}

// markFloor flags a capacity figure that the load generator, not the implementation, limited.
func markFloor(cv *CellView) {
	if cv.Text == "n/a" || cv.Text == "–" {
		return
	}
	cv.Text = "≥ " + cv.Text
	cv.Title = strings.TrimSpace(cv.Title + " The load generator used all of its threads, so this is a lower bound: the implementation can do at least this much.")
}

func bestOf(rows []Row, col metricCol) float64 {
	for _, r := range rows {
		if c, ok := r.Cells[col.Key]; ok && c.Rank == 1 && c.Value != nil {
			return *c.Value
		}
	}
	return 0
}

// byCapacity orders rows by requests/s, best first; rows without a valid capacity come last.
func byCapacity(rows []Row) []Row {
	out := append([]Row(nil), rows...)
	val := func(r Row) (float64, bool) {
		c := r.Cells[allMetrics[0].Key]
		if !r.Valid || c.Value == nil {
			return 0, false
		}
		return *c.Value, true
	}
	sort.SliceStable(out, func(i, j int) bool {
		vi, oi := val(out[i])
		vj, oj := val(out[j])
		if oi != oj {
			return oi
		}
		return vi > vj
	})
	return out
}

// rowViews builds the per-endpoint table. Columns that no row has a value for (for example energy on a
// machine without power counters) are left out instead of showing a wall of n/a.
func rowViews(rows []Row, cols []metricCol, q string, ranks rankIdx, endpoint string) ([]RowView, []metricCol) {
	rows = byCapacity(rows)
	best := make([]float64, len(cols))
	for i, c := range cols {
		best[i] = bestOf(rows, c)
	}
	var out []RowView
	for _, r := range rows {
		if !matches(q, r.Name, r.Language, r.ID, r.Version) {
			continue
		}
		rv := RowView{ID: r.ID, Name: r.Name, Language: r.Language, LangClass: langClass(r.Language), Version: r.Version,
			Search: search(r.Name, r.Language, r.ID, r.Version), Valid: r.Valid, Raw: r.Raw, Saturated: r.Saturated, Reason: shortReason(r.Reason)}
		for i, c := range cols {
			cv := cellView(r.Cells[c.Key], c, best[i], r.Valid, ranks.rank(endpoint, r.ID, c.Key), c.Label, r.Reason)
			if c.Key == allMetrics[0].Key && r.LoadgenBound {
				markFloor(&cv)
			}
			rv.Cells = append(rv.Cells, cv)
		}
		out = append(out, rv)
	}
	// drop columns that are n/a everywhere
	keep := make([]bool, len(cols))
	for _, rv := range out {
		for i, c := range rv.Cells {
			if c.Text != "n/a" {
				keep[i] = true
			}
		}
	}
	for _, r := range rows { // columns of rows hidden by the search still count
		for i, c := range cols {
			if r.Cells[c.Key].Value != nil {
				keep[i] = true
			}
		}
	}
	var kept []metricCol
	for i, c := range cols {
		if keep[i] {
			kept = append(kept, c)
		}
	}
	for ri := range out {
		var cells []CellView
		for i, c := range out[ri].Cells {
			if keep[i] {
				cells = append(cells, c)
			}
		}
		out[ri].Cells, out[ri].Ix = cells, ri+1
	}
	return out, kept
}

// topIDs returns the ids of the n best-ranked implementations of a report.
func topIDs(rep *Report, n int) []string {
	var ids []string
	if rep.Overall != nil {
		for _, e := range rep.Overall.Entries {
			if len(ids) < n {
				ids = append(ids, e.ID)
			}
		}
	}
	if len(ids) == 0 && len(rep.Endpoints) > 0 {
		for _, r := range rep.Endpoints[0].Rows {
			if len(ids) < n {
				ids = append(ids, r.ID)
			}
		}
	}
	return ids
}

func rateRampLabel(start, end int) string {
	if start > 0 && end > 0 {
		return fmt.Sprintf("%d→%d ops/s", start, end)
	}
	return "configured rate ramp"
}

func suitePage(path, label, comparePath string, rep *Report, st state, updated string) *SuitePage {
	// Medals and ranks are always those of the implementations shown: filter by language and the
	// medals are recalculated for that language.
	ranks := buildRanks(rep)
	metric := metricByKey(rep.Suite, st.Metric)
	capCol := allMetrics[0]
	sub := metricByKey(rep.Suite, "latency_p99_ms")
	if metric.Key == capCol.Key {
		sub = metricByKey(rep.Suite, "latency_p99_ms")
	} else {
		sub = capCol
	}
	p := &SuitePage{Base: Base{Title: label, Active: path}, Label: label, Path: path, Updated: updated, Q: st.Q,
		Overall: laneRows(rep.Overall, st.Q), Level: rateRampLabel(rep.RateRampStart, rep.RateRampEnd),
		Connections: strconv.Itoa(rep.Connections), Total: len(rep.Integrations), MetricLabel: metric.Label,
		Fields: state{Lang: rep.Language, Conns: rep.Connections, Level: rep.Level, Metric: st.Metric}.Hidden()}
	p.Languages, p.Levels, p.Conns = tabs(path, rep, st)
	here := st.with(func(s *state) { s.Lang, s.Conns, s.Level = rep.Language, rep.Connections, rep.Level })
	for _, m := range metricsFor(rep.Suite) {
		m := m
		key := m.Key
		if key == capCol.Key {
			key = ""
		}
		p.Metrics = append(p.Metrics, Tab{m.Short, here.with(func(s *state) { s.Metric = key }).URL(path), m.Key == metric.Key})
	}
	p.MetricDir, p.SubDir = "asc", "asc"
	if metric.Higher {
		p.MetricDir = "desc"
	}
	if sub.Higher {
		p.SubDir = "desc"
	}
	p.SubLabel = sub.Short
	if sub.Key == capCol.Key {
		p.SubLabel = "req/s"
	}
	if metric.Key == capCol.Key {
		p.MetricNote = "Capacity is measured separately in closed-loop mode. The p99 latency is measured during the configured linear rate ramp (" + p.Level + ")."
	} else {
		p.MetricNote = metric.Label + " is measured during the same configured linear rate ramp (" + p.Level + ") for every implementation in this suite."
	}
	if ids := topIDs(rep, 4); len(ids) > 1 {
		p.CompareLink = state{Conns: rep.Connections, Level: rep.Level, Impl: ids}.URL(comparePath)
	}
	if rep.Overall != nil && len(rep.Overall.Incomplete) > 0 {
		p.Notes = append(p.Notes, "Not scored (no valid result on at least one endpoint): "+strings.Join(rep.Overall.Incomplete, ", "))
	}
	for _, in := range rep.Integrations {
		if in.Status != "ok" {
			p.Notes = append(p.Notes, in.Name+" could not be benchmarked: "+shortReason(in.Error))
		}
	}

	score := map[string]OverallEntry{}
	if rep.Overall != nil {
		for _, e := range rep.Overall.Entries {
			score[e.ID] = e
		}
	}
	var ids []string
	ident := map[string]Row{}
	for _, e := range rep.Endpoints {
		for _, r := range e.Rows {
			if _, ok := ident[r.ID]; !ok {
				ident[r.ID] = r
				ids = append(ids, r.ID)
			}
		}
		p.Header = append(p.Header, EndpointHead{Name: e.Name, Method: e.Method, Path: e.Path,
			Link: here.URL(path + "/" + e.Endpoint), Dir: p.MetricDir, SubDir: p.SubDir, SubLabel: p.SubLabel})
	}
	rank := map[string]int{}
	for id, e := range score {
		rank[id] = e.Rank
	}
	rankedOrder(ids, ident, rank)
	n := 0
	for _, id := range ids {
		r := ident[id]
		if !matches(st.Q, r.Name, r.Language, r.ID, r.Version) {
			continue
		}
		n++
		g := GridRow{Ix: n, ID: id, Name: r.Name, Language: r.Language, Version: r.Version, LangClass: langClass(r.Language),
			Search: search(r.Name, r.Language, r.ID, r.Version)}
		if e, ok := score[id]; ok {
			g.Score, g.ScoreV = fmt.Sprintf("%.0f%%", e.Score*100), strconv.FormatFloat(e.Score*100, 'f', 2, 64)
		} else {
			g.Score = "–"
		}
		var won [4][]string
		for _, e := range rep.Endpoints {
			row := rowOf(&e, id)
			if row == nil {
				g.Cells = append(g.Cells, CellView{Text: "–", Class: "na", Title: "not run"})
				continue
			}
			rk := ranks.rank(e.Endpoint, id, metric.Key)
			cv := cellView(row.Cells[metric.Key], metric, bestOf(e.Rows, metric), row.Valid, rk, e.Name+" · "+metric.Label, row.Reason)
			if metric.Key == capCol.Key && row.LoadgenBound {
				markFloor(&cv)
			}
			if sc := row.Cells[sub.Key]; row.Valid && sc.Value != nil {
				if sub.Key == capCol.Key {
					cv.Lat = fmtNum(*sc.Value) + " req/s"
				} else {
					cv.Lat = "p99 " + fmtNum(*sc.Value) + " ms"
				}
				cv.V2 = strconv.FormatFloat(*sc.Value, 'f', -1, 64)
			}
			if cv.Medal != "" {
				won[cv.Rank] = append(won[cv.Rank], e.Name)
				switch cv.Rank {
				case 1:
					g.Gold++
				case 2:
					g.Silver++
				case 3:
					g.Bronze++
				}
			}
			g.Cells = append(g.Cells, cv)
		}
		var tip []string
		for rk, names := range won {
			if len(names) > 0 {
				tip = append(tip, ordinal(rk)+": "+strings.Join(names, ", "))
			}
		}
		g.MedalTip = strings.Join(tip, " · ")
		p.Grid = append(p.Grid, g)
	}
	return p
}

func endpointPage(path, label, comparePath string, rep *Report, ep *EndpointReport, st state) *EndpointPage {
	rows, cols := rowViews(ep.Rows, tableCols(rep.Suite), st.Q, buildRanks(rep), ep.Endpoint)
	p := &EndpointPage{Base: Base{Title: ep.Name + " · " + label, Active: path}, Label: label, Path: path, Q: st.Q,
		Endpoint: ep.Endpoint, Name: ep.Name, Method: ep.Method, ReqPath: ep.Path, Level: rateRampLabel(rep.RateRampStart, rep.RateRampEnd),
		Rows: rows, Fields: state{Lang: rep.Language, Conns: rep.Connections, Level: rep.Level}.Hidden()}
	for _, c := range cols {
		dir := "asc"
		if c.Higher {
			dir = "desc"
		}
		p.Cols = append(p.Cols, ColView{Label: c.Short, Unit: c.Unit, Dir: dir})
	}
	p.Languages, p.Levels, p.Conns = tabs(path+"/"+ep.Endpoint, rep, st)
	here := st.with(func(s *state) { s.Lang, s.Conns, s.Level = rep.Language, rep.Connections, rep.Level })
	for _, o := range rep.Endpoints {
		p.Others = append(p.Others, Tab{o.Name, here.URL(path + "/" + o.Endpoint), o.Endpoint == ep.Endpoint})
	}
	var top []string
	for _, r := range byCapacity(ep.Rows) {
		if r.Valid && len(top) < 4 {
			top = append(top, r.ID)
		}
	}
	if len(top) > 1 {
		p.CompareLink = state{Conns: rep.Connections, Level: rep.Level, Impl: top, Endpoint: ep.Endpoint}.URL(comparePath)
	}
	return p
}

// heatRows is the hero's mini heat map: the best implementations against every endpoint, shaded by how
// close each comes to the endpoint's best.
func heatRows(rep *Report, rows []LaneRow) ([]HeatRow, []string) {
	capCol := allMetrics[0]
	var head []string
	for _, e := range rep.Endpoints {
		head = append(head, e.Name)
	}
	var out []HeatRow
	for _, lr := range rows {
		hr := HeatRow{Name: lr.Name, LangClass: lr.LangClass}
		for i := range rep.Endpoints {
			e := &rep.Endpoints[i]
			row := rowOf(e, lr.ID)
			c, why := usable(row, capCol.Key)
			if why != "" {
				hr.Cells = append(hr.Cells, HeatCell{Pct: 0, Title: lr.Name + " · " + e.Name + ": " + shortReason(why)})
				continue
			}
			pct := 0
			if b := bestOf(e.Rows, capCol); b > 0 {
				pct = int(math.Round(100 * *c.Value / b))
			}
			hr.Cells = append(hr.Cells, HeatCell{Pct: pct, Title: fmt.Sprintf("%s · %s: %s req/s (%d%% of the best)", lr.Name, e.Name, fmtNum(*c.Value), pct)})
		}
		out = append(out, hr)
	}
	return out, head
}

// winsDonut is the payload of the hero's donut: how many endpoints each language wins.
func winsDonut(ws []Winner, label string) string {
	counts := map[string]int{}
	cls := map[string]string{}
	var order []string
	for _, w := range ws {
		if counts[w.Language] == 0 {
			order = append(order, w.Language)
			cls[w.Language] = w.LangClass
		}
		counts[w.Language]++
	}
	if len(order) == 0 {
		return ""
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	type slice struct {
		Label string `json:"label"`
		Value int    `json:"value"`
		Cls   string `json:"cls"`
	}
	var sl []slice
	for _, l := range order {
		sl = append(sl, slice{l, counts[l], cls[l]})
	}
	return payload(map[string]any{"slices": sl, "total": len(ws), "label": label})
}

func integrity(kind string, infos []Info) []IntegrityView {
	var out []IntegrityView
	for _, i := range infos {
		v := IntegrityView{Kind: kind, ID: i.ID, Name: i.Name, Language: i.Language, LangClass: langClass(i.Language), Version: i.Version,
			Runtime: firstLine(i.Runtime), Hash: i.SourceSHA256, Image: i.ImageID, Status: i.Status, Error: i.Error,
			LintOK: i.Lint == nil || i.Lint.OK, RoutesOK: true, Search: search(i.Name, i.Language, i.ID, i.Version)}
		if i.MeasuredAt != nil {
			v.Measured = when(*i.MeasuredAt)
		}
		if i.Lint != nil {
			v.Violations = i.Lint.Violations
		}
		if len(i.RawSQL) > 0 {
			v.Raw = strings.Join(i.RawSQL, ", ")
		}
		if a := i.Audit; a != nil {
			v.RoutesOK, v.RoutesNote = a.UnknownRoutes.OK, a.UnknownRoutes.Detail
			var eps []string
			for ep := range a.Conformance {
				eps = append(eps, ep)
			}
			sort.Strings(eps)
			for _, ep := range eps {
				c := a.Conformance[ep]
				if c == nil {
					continue
				}
				line := ConfLine{Endpoint: ep, OK: c.OK, Detail: fmt.Sprintf("%d randomised cases", c.Cases)}
				if !c.OK && len(c.Examples) > 0 {
					line.Detail = fmt.Sprintf("%d of %d wrong, e.g. %s", c.Failures, c.Cases, c.Examples[0])
				}
				v.Conformance = append(v.Conformance, line)
			}
			var sqls []string
			for ep := range a.SQL {
				sqls = append(sqls, ep)
			}
			sort.Strings(sqls)
			for _, ep := range sqls {
				s := a.SQL[ep]
				if s == nil {
					continue
				}
				line := ConfLine{Endpoint: ep, OK: s.OK, Detail: "executes the canonical queries (" + s.Mode + ")"}
				if !s.OK && len(s.Problems) > 0 {
					line.Detail = strings.Join(s.Problems, "; ")
				}
				v.SQL = append(v.SQL, line)
			}
		}
		out = append(out, v)
	}
	return out
}

// auditChecks counts the integrity checks recorded for an implementation and how many passed.
func auditChecks(i Info) (passed, total int) {
	count := func(ok bool) {
		total++
		if ok {
			passed++
		}
	}
	if i.Lint != nil {
		count(i.Lint.OK)
	}
	if a := i.Audit; a != nil {
		count(a.UnknownRoutes.OK)
		for _, c := range a.Conformance {
			if c != nil {
				count(c.OK)
			}
		}
		for _, s := range a.SQL {
			if s != nil {
				count(s.OK)
			}
		}
	}
	return
}

// countWins is the number of endpoint wins per implementation id. Counting by display name would add up the wins of
// two implementations that happen to share one (a copy of a framework kept under the same name, say).
func countWins(ws []Winner) map[string]int {
	wins := map[string]int{}
	for _, w := range ws {
		wins[w.WinnerID]++
	}
	return wins
}

// winners lists the fastest valid implementation of every endpoint and its margin over the runner-up.
func winners(path string, rep *Report) []Winner {
	capCol := allMetrics[0]
	var out []Winner
	for _, e := range rep.Endpoints {
		var first, second *Row
		for k := range e.Rows {
			r := &e.Rows[k]
			c, ok := r.Cells[capCol.Key]
			if !r.Valid || !ok || c.Value == nil {
				continue
			}
			switch c.Rank {
			case 1:
				first = r
			case 2:
				second = r
			}
		}
		if first == nil {
			continue
		}
		w := Winner{Name: e.Name, Method: e.Method, Path: e.Path, Link: path + "/" + e.Endpoint, Winner: first.Name, WinnerID: first.ID, Language: first.Language,
			LangClass: langClass(first.Language), Value: fmtNum(*first.Cells[capCol.Key].Value)}
		if second != nil && *second.Cells[capCol.Key].Value > 0 {
			w.Margin = fmt.Sprintf("%.2f× ahead of %s", *first.Cells[capCol.Key].Value / *second.Cells[capCol.Key].Value, second.Name)
		}
		out = append(out, w)
	}
	return out
}

// meanOf is the geometric mean of a metric over the endpoints where the implementation is valid (0 if none).
func geoMean(rep *Report, id, key string) float64 {
	sum, n := 0.0, 0
	for i := range rep.Endpoints {
		row := rowOf(&rep.Endpoints[i], id)
		c, why := usable(row, key)
		if why != "" || *c.Value <= 0 {
			continue
		}
		sum += math.Log(*c.Value)
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Exp(sum / float64(n))
}

// scatterPayload plots every ranked implementation: overall score against p99 latency (up and left is better
// on neither axis alone: high and left is the best corner, fast and low-latency).
func scatterPayload(rep *Report, rows []LaneRow) string {
	type pt struct {
		Name string  `json:"name"`
		Lang string  `json:"lang"`
		Cls  string  `json:"cls"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
	}
	var pts []pt
	for _, r := range rows {
		y := geoMean(rep, r.ID, "latency_p99_ms")
		if y <= 0 {
			continue
		}
		pts = append(pts, pt{r.Name, r.Language, r.LangClass, float64(r.Pct), y})
	}
	if len(pts) < 2 {
		return ""
	}
	return payload(map[string]any{"points": pts, "xlabel": "Overall score (%)", "ylabel": "p99 latency (ms)"})
}

// energyLane fills a lane's efficiency list, preferring the hardware measurement and falling back
// to the deprecated estimate only when no measurement exists - and saying so either way.
func energyLane(lane *Lane, rep *Report, all []LaneRow) {
	quality := ""
	if rep.Energy != nil {
		quality = rep.Energy.Quality
	}
	lane.EnergyQuality = qualityText(quality)

	if rows := energyRows(rep, all, "energy_per_success_j"); len(rows) > 0 {
		lane.Energy = rows
		lane.EnergyTitle = "Dynamic energy per request"
		lane.EnergyNote = "Dynamic DUT CPU package energy (hardware counters minus the paired idle baseline) " +
			"divided by successful requests. It is the energy of the whole CPU package attributable to the workload, not per-process energy."
		if quality == qualityShared {
			lane.EnergyWarning = "The load generator ran on the same CPU packages as the system under test, so these counters " +
				"include it. Treat this list as an estimate and do not compare it with isolated-DUT results."
		}
		return
	}

	lane.EnergyTitle = "Energy per request"
	lane.EnergyNote = "Energy needs a Linux device under test with readable RAPL package counters. " +
		"For a measurement rather than an estimate, run the load generator on a separate machine and `benchd agent` on the DUT."
	if rep.Energy != nil && rep.Energy.Reason != "" {
		lane.EnergyNote += " Reason: " + rep.Energy.Reason
	}
}

// energyRows ranks the implementations by the geometric mean of one energy metric (mJ per request).
func energyRows(rep *Report, rows []LaneRow, key string) []EnergyRow {
	type e struct {
		r LaneRow
		v float64
	}
	var all []e
	for _, r := range rows {
		if v := geoMean(rep, r.ID, key); v > 0 {
			all = append(all, e{r, v})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].v < all[j].v })
	var out []EnergyRow
	for i, x := range all {
		if i == 6 {
			break
		}
		out = append(out, EnergyRow{Name: x.r.Name, LangClass: x.r.LangClass, Value: fmtNum(x.v), Pct: int(math.Round(100 * all[0].v / x.v))})
	}
	return out
}
