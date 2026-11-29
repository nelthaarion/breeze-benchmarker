package main

// The comparison page: the visitor picks implementations (frameworks or ORMs) and sees them side by side in
// charts. Everything is a plain link (no forms, no scripts needed to choose): each chip toggles one
// implementation in the URL. The charts are drawn in the browser from the JSON payloads built here;
// a values table below them carries the same numbers for anyone without scripts.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
)

const maxSeries = 8

type PickChip struct {
	ID        string
	Name      string
	Language  string
	LangClass string
	Search    string
	Selected  bool
	Idx       int
	Href      string
}

type CompareCell struct {
	Text  string
	Sub   string
	Class string
	Title string
}

type CompareRow struct {
	Name      string
	Language  string
	LangClass string
	Idx       int
	Valid     bool
	Reason    string
	Cells     []CompareCell
}

type ChartBox struct {
	ID    string
	Title string
	Note  string
	Kind  string
	Data  string
	Wide  bool
}

type ComparePage struct {
	Base
	Label        string
	Path         string
	Updated      string
	Q            string
	Languages    []Tab
	Endpoints    []Tab
	Metrics      []Tab
	Levels       []Tab
	Conns        []Tab
	Picker       []PickChip
	Selected     []PickChip
	Hidden       int
	Ready        bool
	EndpointName string
	MetricLabel  string
	Level        string
	Charts       []ChartBox
	Cols         []ColView
	Rows         []CompareRow
	Insights     []string
	Problem      string
	Fields       []KV
	TopHref      string
	ClearHref    string
	Max          int
}

// ---- chart payloads (compact keys: they travel in the page)

type chartSeries struct {
	I int    `json:"i"`
	N string `json:"n"`
	L string `json:"l"`
}

type chartItem struct {
	S   int      `json:"s"`
	V   *float64 `json:"v"`
	Lo  *float64 `json:"lo,omitempty"`
	Hi  *float64 `json:"hi,omitempty"`
	Why string   `json:"why,omitempty"`
}

type chartGroup struct {
	Label string      `json:"label"`
	Items []chartItem `json:"items"`
}

type radarAxis struct {
	Label string     `json:"label"`
	Vals  []*float64 `json:"vals"`
}

// payload encodes v so it is safe inside an HTML attribute whatever the template engine does with it.
func payload(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return url.PathEscape(string(b))
}

// rankedOrder sorts ids: ranked implementations first (by rank), then by name.
func rankedOrder(ids []string, ident map[string]Row, rank map[string]int) {
	sort.SliceStable(ids, func(i, j int) bool {
		ri, rj := rank[ids[i]], rank[ids[j]]
		if (ri == 0) != (rj == 0) {
			return ri != 0
		}
		if ri != rj {
			return ri < rj
		}
		return ident[ids[i]].Name < ident[ids[j]].Name
	})
}

func rowOf(ep *EndpointReport, id string) *Row {
	for k := range ep.Rows {
		if ep.Rows[k].ID == id {
			return &ep.Rows[k]
		}
	}
	return nil
}

// usable returns the value of a metric for an implementation, or why there is none. Rows that are
// excluded from the ranking are not compared: their numbers are not trustworthy.
func usable(r *Row, key string) (c Cell, why string) {
	if r == nil {
		return Cell{}, "not measured"
	}
	c = r.Cells[key]
	switch {
	case !r.Valid:
		return Cell{}, "excluded from the ranking: " + shortReason(r.Reason)
	case c.Value == nil && c.Reason != "":
		return Cell{}, shortReason(c.Reason)
	case c.Value == nil:
		return Cell{}, "not measured"
	}
	return c, ""
}

// bestAmong is the best usable value of a metric among the given rows; ok is false when none has a value.
// Zero is a legitimate best for lower-is-better metrics (e.g. 0 allocations per request).
func bestAmong(rows []*Row, col metricCol) (best float64, ok bool) {
	for _, r := range rows {
		c, why := usable(r, col.Key)
		if why != "" {
			continue
		}
		v := *c.Value
		if !ok || (col.Higher && v > best) || (!col.Higher && v < best) {
			best, ok = v, true
		}
	}
	return best, ok
}

// score is 0..1: how close v is to the best (1 = best), whichever direction is better.
func score(v, best float64, higher bool) float64 {
	switch {
	case best <= 0 && higher, v < 0:
		return 0
	case higher:
		return math.Min(v/best, 1)
	case v <= 0:
		return 1
	}
	return math.Min(best/v, 1)
}

func comparePage(path, label string, rep *Report, st state, updated string) *ComparePage {
	suite := rep.Suite
	p := &ComparePage{Base: Base{Title: "Compare " + strings.ToLower(label), Active: "/compare"}, Label: label, Path: path, Updated: updated,
		Q: st.Q, Max: maxSeries, Level: rateRampLabel(rep.RateRampStart, rep.RateRampEnd)}

	// every implementation of this view, best ranked first
	ident := map[string]Row{}
	var order []string
	rank := map[string]int{}
	if rep.Overall != nil {
		for _, e := range rep.Overall.Entries {
			rank[e.ID] = e.Rank
		}
	}
	for _, e := range rep.Endpoints {
		for _, r := range e.Rows {
			if _, ok := ident[r.ID]; !ok {
				ident[r.ID] = r
				order = append(order, r.ID)
			}
		}
	}
	rankedOrder(order, ident, rank)

	// selection: the URL's choice, or the three best when the visitor has not chosen yet ("-" = nothing)
	var sel []string
	seen := map[string]bool{}
	for _, id := range st.Impl {
		if _, ok := ident[id]; ok && !seen[id] && len(sel) < maxSeries {
			sel = append(sel, id)
			seen[id] = true
		}
	}
	if len(st.Impl) == 0 {
		for _, id := range topIDs(rep, 3) {
			sel = append(sel, id)
		}
	}
	p.Ready = len(sel) > 0

	// chosen endpoint and metric
	var ep *EndpointReport
	for k := range rep.Endpoints {
		if rep.Endpoints[k].Endpoint == st.Endpoint {
			ep = &rep.Endpoints[k]
		}
	}
	if ep == nil && len(rep.Endpoints) > 0 {
		ep = &rep.Endpoints[0]
	}
	metric := metricByKey(suite, st.Metric)
	if ep == nil {
		p.Ready = false
		return p
	}
	p.EndpointName, p.MetricLabel = ep.Name, metric.Label

	// links keep the whole selection
	explicit := sel
	if len(explicit) == 0 {
		explicit = []string{"-"}
	}
	keep := st.with(func(s *state) {
		s.Conns, s.Level, s.Impl, s.Endpoint, s.Metric = rep.Connections, rep.Level, explicit, ep.Endpoint, metric.Key
	})

	toggle := func(id string) string {
		var next []string
		found := false
		for _, s := range sel {
			if s == id {
				found = true
			} else {
				next = append(next, s)
			}
		}
		if !found {
			if len(sel) >= maxSeries {
				return ""
			}
			next = append(next, id)
		}
		if len(next) == 0 {
			next = []string{"-"}
		}
		return keep.with(func(s *state) { s.Impl = next }).URL(path)
	}
	idx := map[string]int{}
	for i, id := range sel {
		idx[id] = i
	}
	for _, id := range order {
		r := ident[id]
		chip := PickChip{ID: id, Name: r.Name, Language: r.Language, LangClass: langClass(r.Language), Search: search(r.Name, r.Language, r.ID, r.Version), Href: toggle(id)}
		if i, ok := idx[id]; ok {
			chip.Selected, chip.Idx = true, i
			p.Selected = append(p.Selected, chip)
		}
		if chip.Selected || ((st.Lang == "" || r.Language == st.Lang) && matches(st.Q, r.Name, r.Language, r.ID, r.Version)) {
			p.Picker = append(p.Picker, chip)
		} else {
			p.Hidden++
		}
	}
	sort.SliceStable(p.Selected, func(i, j int) bool { return p.Selected[i].Idx < p.Selected[j].Idx })

	// selectors
	if len(rep.Languages) > 1 {
		p.Languages = append(p.Languages, Tab{"All languages", keep.with(func(s *state) { s.Lang = "" }).URL(path), st.Lang == ""})
		for _, l := range rep.Languages {
			l := l
			p.Languages = append(p.Languages, Tab{l, keep.with(func(s *state) { s.Lang = l }).URL(path), st.Lang == l})
		}
	}
	for _, e := range rep.Endpoints {
		e := e
		p.Endpoints = append(p.Endpoints, Tab{e.Name, keep.with(func(s *state) { s.Endpoint = e.Endpoint }).URL(path), e.Endpoint == ep.Endpoint})
	}
	// A metric nobody measured on this endpoint (energy on a host without power counters) is not offered as a
	// tab; the chosen one always stays so a link to it still explains itself.
	measured := func(key string) bool {
		for k := range ep.Rows {
			if _, why := usable(&ep.Rows[k], key); why == "" {
				return true
			}
		}
		return false
	}
	for _, m := range metricsFor(suite) {
		m := m
		if m.Key != metric.Key && !measured(m.Key) {
			continue
		}
		p.Metrics = append(p.Metrics, Tab{m.Short, keep.with(func(s *state) { s.Metric = m.Key }).URL(path), m.Key == metric.Key})
	}
	if len(rep.Levels) > 1 {
		for _, f := range rep.Levels {
			f := f
			p.Levels = append(p.Levels, Tab{fmt.Sprintf("%.0f%% load", f*100), keep.with(func(s *state) { s.Level = f }).URL(path), math.Abs(f-rep.Level) < 1e-9})
		}
	}
	if len(rep.ConnOptions) > 1 {
		for _, c := range rep.ConnOptions {
			c := c
			p.Conns = append(p.Conns, Tab{fmt.Sprintf("%d connections", c), keep.with(func(s *state) { s.Conns = c }).URL(path), c == rep.Connections})
		}
	}
	if top := topIDs(rep, 3); len(top) > 0 {
		p.TopHref = keep.with(func(s *state) { s.Impl = nil }).URL(path)
	}
	p.ClearHref = keep.with(func(s *state) { s.Impl = []string{"-"} }).URL(path)
	p.Fields = keep.with(func(s *state) { s.Q = "" }).Hidden()
	if !p.Ready {
		return p
	}

	// ---- data for the selection
	var series []chartSeries
	var rowsAt []*Row
	for i, id := range sel {
		r := ident[id]
		series = append(series, chartSeries{I: i, N: r.Name, L: r.Language})
		rowsAt = append(rowsAt, rowOf(ep, id))
	}

	// explain an empty result instead of drawing empty charts
	usableCount := 0
	for _, r := range rowsAt {
		if _, why := usable(r, metric.Key); why == "" {
			usableCount++
		}
	}
	if usableCount == 0 {
		_, why := usable(rowsAt[0], metric.Key)
		p.Problem = "None of the selected implementations has a valid " + strings.ToLower(metric.Label) + " result on " + ep.Name + " (" + why + "). Pick other implementations or another endpoint."
	}

	// 1. the chosen metric on the chosen endpoint
	var items []chartItem
	for i, r := range rowsAt {
		c, why := usable(r, metric.Key)
		it := chartItem{S: i, Why: why}
		if why == "" {
			it.V, it.Lo, it.Hi = c.Value, c.Low, c.High
		}
		items = append(items, it)
	}
	barBox := ChartBox{ID: "c-bar", Kind: "bar", Wide: true, Title: metric.Label + " · " + ep.Name,
		Note: "Sorted best first. Whiskers show the 95% confidence interval over the measured rounds.",
		Data: payload(map[string]any{"metric": metric.Label, "unit": metric.Unit, "higher": metric.Higher, "series": series, "items": items})}

	// 2. the chosen metric on every endpoint
	var groups []chartGroup
	for k := range rep.Endpoints {
		e := &rep.Endpoints[k]
		g := chartGroup{Label: e.Name}
		for i, id := range sel {
			c, why := usable(rowOf(e, id), metric.Key)
			it := chartItem{S: i, Why: why}
			if why == "" {
				it.V = c.Value
			}
			g.Items = append(g.Items, it)
		}
		groups = append(groups, g)
	}
	groupedBox := ChartBox{ID: "c-grouped", Kind: "grouped", Wide: true, Title: metric.Label + " on every endpoint",
		Note: "One group per endpoint; a missing bar means the value was not measured or the implementation was excluded there.",
		Data: payload(map[string]any{"metric": metric.Label, "unit": metric.Unit, "higher": metric.Higher, "series": series, "groups": groups})}

	// 3. latency percentiles on the chosen endpoint
	var lat []chartGroup
	for _, key := range []string{"latency_p50_ms", "latency_p90_ms", "latency_p95_ms", "latency_p99_ms", "latency_p99_9_ms"} {
		m := metricByKey(suite, key)
		g := chartGroup{Label: m.Short}
		for i, r := range rowsAt {
			c, why := usable(r, key)
			it := chartItem{S: i, Why: why}
			if why == "" {
				it.V = c.Value
			}
			g.Items = append(g.Items, it)
		}
		lat = append(lat, g)
	}
	latencyNote := "Coordinated-omission-corrected across the same configured linear rate ramp for every framework. Percentiles are calculated from the merged native histograms of the two rounds. Lower is better."
	if suite == "orm" {
		latencyNote = "Direct Store operations, measured from scheduled start to completion under the same configured linear rate ramp for every ORM; includes queueing and lightweight result checks. No Zrk or per-operation HTTP. Percentiles use the merged two-round operation histogram. Lower is better."
	}
	latencyBox := ChartBox{ID: "c-latency", Kind: "grouped", Wide: len(sel) < 2, Title: "Latency percentiles · " + ep.Name,
		Note: latencyNote,
		Data: payload(map[string]any{"metric": "Latency", "unit": "ms", "higher": false, "series": series, "groups": lat})}

	// 4. profile: every metric scaled so the best of the selection is 100
	var radarBox *ChartBox
	if len(sel) > 1 {
		var axes []radarAxis
		for _, m := range metricsFor(suite) {
			best, found := bestAmong(rowsAt, m)
			if !found || (m.Higher && best <= 0) {
				continue
			}
			ax := radarAxis{Label: m.Short}
			have := 0
			for _, r := range rowsAt {
				c, why := usable(r, m.Key)
				if why != "" {
					ax.Vals = append(ax.Vals, nil)
					continue
				}
				v := math.Round(100 * score(*c.Value, best, m.Higher))
				ax.Vals = append(ax.Vals, &v)
				have++
			}
			if have > 0 {
				axes = append(axes, ax)
			}
		}
		if len(axes) >= 3 {
			radarBox = &ChartBox{ID: "c-radar", Kind: "radar", Title: "Profile · " + ep.Name,
				Note: "Every axis is scaled so the best implementation of your selection scores 100; further out is better on every axis.",
				Data: payload(map[string]any{"series": series, "axes": axes})}
		}
	}
	// layout: the bar chart across the page, radar and latency side by side, then every endpoint
	p.Charts = append(p.Charts, barBox)
	if radarBox != nil {
		p.Charts = append(p.Charts, *radarBox)
	}
	p.Charts = append(p.Charts, latencyBox, groupedBox)

	// ---- the values table
	// Columns that none of the chosen implementations has a value for (for example energy without power counters)
	// are left out, as on the endpoint page; the column of the chosen metric always stays.
	var cols []metricCol
	for _, c := range tableCols(suite) {
		if c.Key != metric.Key {
			have := false
			for _, r := range rowsAt {
				if _, why := usable(r, c.Key); why == "" {
					have = true
					break
				}
			}
			if !have {
				continue
			}
		}
		cols = append(cols, c)
	}
	for _, c := range cols {
		p.Cols = append(p.Cols, ColView{Label: c.Short, Unit: c.Unit})
	}
	bests := make([]float64, len(cols))
	haveBest := make([]bool, len(cols))
	for i, c := range cols {
		bests[i], haveBest[i] = bestAmong(rowsAt, c)
	}
	for i, id := range sel {
		r := ident[id]
		cr := CompareRow{Name: r.Name, Language: r.Language, LangClass: langClass(r.Language), Idx: i, Valid: true}
		if row := rowsAt[i]; row == nil {
			cr.Valid, cr.Reason = false, "not measured on this endpoint"
		} else if !row.Valid {
			cr.Valid, cr.Reason = false, shortReason(row.Reason)
		}
		for k, c := range cols {
			cell, why := usable(rowsAt[i], c.Key)
			if why != "" {
				cr.Cells = append(cr.Cells, CompareCell{Text: "n/a", Class: "na", Title: why})
				continue
			}
			cc := CompareCell{Text: fmtNum(*cell.Value)}
			if cell.Low != nil && cell.High != nil {
				cc.Title = fmt.Sprintf("95%% CI %s – %s", fmtNum(*cell.Low), fmtNum(*cell.High))
			}
			if haveBest[k] && (bests[k] > 0 || !c.Higher) {
				pct := int(math.Round(100 * score(*cell.Value, bests[k], c.Higher)))
				if pct >= 100 {
					cc.Sub, cc.Class = "best", "best"
				} else {
					cc.Sub = fmt.Sprintf("%d%% of best", pct)
				}
			}
			cr.Cells = append(cr.Cells, cc)
		}
		p.Rows = append(p.Rows, cr)
	}

	// ---- plain-language takeaways for the chosen metric
	type pair struct {
		name string
		v    float64
	}
	var vals []pair
	for i, r := range rowsAt {
		if c, why := usable(r, metric.Key); why == "" {
			vals = append(vals, pair{series[i].N, *c.Value})
		}
	}
	sort.SliceStable(vals, func(i, j int) bool {
		if metric.Higher {
			return vals[i].v > vals[j].v
		}
		return vals[i].v < vals[j].v
	})
	if len(vals) > 0 {
		unit := ""
		if metric.Unit != "" {
			unit = " " + metric.Unit
		}
		p.Insights = append(p.Insights, fmt.Sprintf("%s is best for %s on %s: %s%s.", vals[0].name, strings.ToLower(metric.Label), ep.Name, fmtNum(vals[0].v), unit))
	}
	if n := len(vals); n > 1 && vals[0].v > 0 && vals[n-1].v > 0 {
		spread := vals[n-1].v / vals[0].v
		if metric.Higher {
			spread = vals[0].v / vals[n-1].v
		}
		p.Insights = append(p.Insights, fmt.Sprintf("%s is %.2f× behind the best of your selection.", vals[n-1].name, spread))
	}
	return p
}
