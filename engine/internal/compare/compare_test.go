package compare

import (
	"testing"

	"benchplatform/internal/model"
	"benchplatform/internal/stats"
)

func agg(v float64) model.Aggregated {
	s := stats.Summarize([]float64{v})
	return model.Aggregated{Available: true, Summary: &s, Rounds: 1}
}

func integ(kind, id, lang string, valid bool, capacity, p99 float64, endpoints ...string) *model.IntegrationResult {
	if len(endpoints) == 0 {
		endpoints = []string{"json"}
	}
	ir := &model.IntegrationResult{Kind: kind, ID: id, Name: id, Language: lang, Status: "ok"}
	for _, ep := range endpoints {
		ir.Endpoints = append(ir.Endpoints, &model.EndpointResult{Endpoint: ep, Connections: 64, Valid: valid, Levels: []*model.LevelResult{
			{Kind: "capacity", Aggregate: map[string]model.Aggregated{model.MThroughput: agg(capacity)}},
			{Kind: "fixed", Fraction: 0.5, TargetRPS: 100, Aggregate: map[string]model.Aggregated{
				model.MLatP99: agg(p99), model.MThroughput: agg(100), model.MPower: {Reason: "no RAPL"}}},
		}})
	}
	return ir
}

func run() *model.Run {
	return &model.Run{ID: "r", Status: "completed", Integrations: []*model.IntegrationResult{
		integ("framework", "go-slow", "go", true, 100, 9),
		integ("framework", "go-fast", "go", true, 300, 3),
		integ("framework", "node-tied", "node", true, 300, 3),
		integ("framework", "go-cheat", "go", false, 900, 1), // invalid: must never be ranked
		integ("orm", "go-gorm", "go", true, 5, 1),
	}}
}

func TestThroughputComesFromCapacityAndRanksWithTies(t *testing.T) {
	r, err := Endpoint([]*model.Run{run()}, "framework", "json", model.MThroughput, 64, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ranks := map[string]int{}
	for _, e := range r.Entries {
		ranks[e.ID] = e.Rank
	}
	if ranks["go-fast"] != 1 || ranks["node-tied"] != 1 || ranks["go-slow"] != 3 || ranks["go-cheat"] != 0 {
		t.Fatalf("ranks %v", ranks)
	}
	if last := r.Entries[len(r.Entries)-1]; last.ID != "go-cheat" || last.Rank != 0 {
		t.Fatalf("invalid entries sort last, unranked: %+v", last)
	}
	if ratio := *r.Entries[2].RatioToBest; ratio < 0.33 || ratio > 0.34 {
		t.Fatalf("ratio %v", ratio)
	}
}

func TestOtherMetricsComeFromTheSameLoadLevelAndLowerIsBetter(t *testing.T) {
	r, _ := Endpoint([]*model.Run{run()}, "framework", "json", model.MLatP99, 64, 0.5, nil, nil)
	if r.HigherIsBetter || r.Entries[0].Value == nil || *r.Entries[0].Value != 3 || r.Level != 0.5 {
		t.Fatalf("%+v", r)
	}
	missing, _ := Endpoint([]*model.Run{run()}, "framework", "json", model.MLatP99, 64, 0.9, nil, nil)
	for _, e := range missing.Entries {
		if e.Value != nil || e.Rank != 0 || e.Reason == "" {
			t.Fatalf("a load level that was not measured must not be compared: %+v", e)
		}
	}
}

func TestUnavailableMetricIsNeverRanked(t *testing.T) {
	r, _ := Endpoint([]*model.Run{run()}, "framework", "json", model.MPower, 64, 0, nil, nil)
	for _, e := range r.Entries {
		if e.Value != nil || e.Rank != 0 || (e.Valid && e.Reason != "no RAPL") {
			t.Fatalf("%+v", e)
		}
	}
}

func TestSuitesAndLanguagesAreFilters(t *testing.T) {
	r, _ := Endpoint([]*model.Run{run()}, "framework", "json", model.MThroughput, 64, 0, nil, nil)
	for _, e := range r.Entries {
		if e.Kind != "framework" {
			t.Fatalf("ORM leaked into a framework comparison: %+v", e)
		}
	}
	g, _ := Endpoint([]*model.Run{run()}, "framework", "json", model.MThroughput, 64, 0, []string{"go"}, nil)
	for _, e := range g.Entries {
		if e.Language != "go" {
			t.Fatalf("language filter: %+v", e)
		}
	}
	if _, err := Endpoint([]*model.Run{run()}, "", "json", model.MThroughput, 0, 0, nil, nil); err == nil {
		t.Fatal("suite is mandatory")
	}
	if _, err := Endpoint([]*model.Run{run()}, "framework", "json", "nope", 0, 0, nil, nil); err == nil {
		t.Fatal("unknown metric must be rejected")
	}
}

func TestOverallIsGeometricMeanWithinOneSuite(t *testing.T) {
	rn := &model.Run{ID: "r", Integrations: []*model.IntegrationResult{
		integ("framework", "a", "go", true, 100, 1, "json", "query"),
		integ("framework", "b", "go", true, 200, 1, "json", "query"),
		integ("framework", "c", "go", false, 999, 1, "json", "query"),
	}}
	// a is half as fast as b on both endpoints
	rn.Integrations[0].Endpoints[1].Levels[0].Aggregate[model.MThroughput] = agg(100)
	o, err := OverallRanking(rn, "framework", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Entries) != 2 || o.Entries[0].ID != "b" || o.Entries[0].Score != 1 || o.Entries[1].Score < 0.49 || o.Entries[1].Score > 0.51 {
		t.Fatalf("%+v", o)
	}
	if len(o.Incomplete) != 1 || o.Incomplete[0] != "c" {
		t.Fatalf("invalid implementations must be excluded, not scored: %+v", o.Incomplete)
	}
	if _, err := OverallRanking(rn, "everything", 0, nil); err == nil {
		t.Fatal("overall ranking must reject a non-suite")
	}
}

func TestReportForTheDashboard(t *testing.T) {
	rep, err := BuildReport(run(), "framework", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Connections != 64 || rep.Level != 0.5 || len(rep.Languages) != 2 || len(rep.Endpoints) != 1 {
		t.Fatalf("%+v", rep)
	}
	rows := rep.Endpoints[0].Rows
	if len(rows) != 4 || rows[0].Cells[model.MThroughput].Rank != 1 || rows[3].ID != "go-cheat" || rows[3].Valid {
		t.Fatalf("rows not sorted by throughput rank, invalid last: %+v", rows)
	}
	if c := rows[0].Cells[model.MLatP99]; c.Value == nil || *c.Value != 3 || c.Rank != 1 {
		t.Fatalf("%+v", c)
	}
	only, _ := BuildReport(run(), "framework", 0, 0, "node")
	if len(only.Endpoints[0].Rows) != 1 || only.Language != "node" {
		t.Fatalf("language tab: %+v", only.Endpoints)
	}
}

// ---------------------------------------------------------------- energy quality gating

// energyAgg is one aggregated energy value measured at a given quality.
func energyAgg(v float64, quality string) model.Aggregated {
	a := agg(v)
	a.Kind, a.Quality = model.KindDerived, quality
	return a
}

// energyRun builds a run where each implementation measured energy at its own quality.
func energyRun(qualities map[string]string, values map[string]float64) *model.Run {
	r := &model.Run{ID: "r", Status: "completed"}
	for id, q := range qualities {
		ir := &model.IntegrationResult{Kind: "framework", ID: id, Name: id, Language: "go", Status: "ok"}
		ir.Endpoints = []*model.EndpointResult{{Endpoint: "json", Connections: 64, Valid: true, Levels: []*model.LevelResult{
			{Kind: "capacity", Aggregate: map[string]model.Aggregated{model.MThroughput: agg(100)}},
			{Kind: "fixed", Fraction: 0.5, TargetRPS: 100, Aggregate: map[string]model.Aggregated{
				model.MThroughput:       agg(100),
				model.MEnergyPerSuccess: energyAgg(values[id], q),
			}},
		}}}
		r.Integrations = append(r.Integrations, ir)
	}
	return r
}

func TestSharedHostEstimatesAreNeverRankedAgainstIsolatedMeasurements(t *testing.T) {
	run := energyRun(
		map[string]string{"go-isolated": "isolated_dut_hardware", "go-shared": "shared_host_estimate"},
		map[string]float64{"go-isolated": 0.02, "go-shared": 0.001}) // the estimate looks far better
	res, err := Endpoint([]*model.Run{run}, "framework", "json", model.MEnergyPerSuccess, 64, 0.5, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.RankedQuality != "isolated_dut_hardware" {
		t.Fatalf("the comparison must be held at the best quality present, got %q", res.RankedQuality)
	}
	for _, e := range res.Entries {
		switch e.ID {
		case "go-isolated":
			if e.Rank != 1 || e.Value == nil {
				t.Fatalf("the hardware measurement must be ranked: %+v", e)
			}
		case "go-shared":
			if e.Value != nil || e.Rank != 0 {
				t.Fatalf("a shared-host estimate must not be ranked next to a measurement: %+v", e)
			}
			if e.Reason == "" {
				t.Fatal("the exclusion must be explained")
			}
		}
	}
}

func TestAnAllSharedHostComparisonIsRankedButWarned(t *testing.T) {
	run := energyRun(
		map[string]string{"a": "shared_host_estimate", "b": "shared_host_estimate"},
		map[string]float64{"a": 0.02, "b": 0.03})
	res, err := Endpoint([]*model.Run{run}, "framework", "json", model.MEnergyPerSuccess, 64, 0.5, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.RankedQuality != "shared_host_estimate" {
		t.Fatalf("quality %q", res.RankedQuality)
	}
	ranked := 0
	for _, e := range res.Entries {
		if e.Rank > 0 {
			ranked++
		}
	}
	if ranked != 2 {
		t.Fatalf("estimates may be compared with each other, %d ranked", ranked)
	}
	joined := ""
	for _, w := range res.Warnings {
		joined += w
	}
	if joined == "" {
		t.Fatal("a shared-host energy comparison must carry a warning")
	}
}

func TestUnavailableQualityProducesNoEnergyRanking(t *testing.T) {
	run := energyRun(
		map[string]string{"a": "unavailable", "b": "unavailable"},
		map[string]float64{"a": 0.02, "b": 0.03})
	res, err := Endpoint([]*model.Run{run}, "framework", "json", model.MEnergyPerSuccess, 64, 0.5, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Value != nil || e.Rank != 0 {
			t.Fatalf("an untrustworthy energy figure must not be published for ranking: %+v", e)
		}
	}
}

func TestNonEnergyMetricsAreNotQualityGated(t *testing.T) {
	res, err := Endpoint([]*model.Run{run()}, "framework", "json", model.MThroughput, 64, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.RankedQuality != "" {
		t.Fatalf("throughput has no energy quality, got %q", res.RankedQuality)
	}
	ranked := 0
	for _, e := range res.Entries {
		if e.Rank > 0 {
			ranked++
		}
	}
	if ranked < 3 {
		t.Fatalf("throughput ranking must be unaffected by the energy rules, %d ranked", ranked)
	}
}

func TestEntriesCarryTheirMetricKind(t *testing.T) {
	run := energyRun(map[string]string{"a": "isolated_dut_hardware"}, map[string]float64{"a": 0.02})
	res, _ := Endpoint([]*model.Run{run}, "framework", "json", model.MEnergyPerSuccess, 64, 0.5, nil, nil)
	if res.MetricKind != model.KindDerived {
		t.Fatalf("result metric kind %q", res.MetricKind)
	}
	if len(res.Entries) != 1 || res.Entries[0].MetricKind != model.KindDerived {
		t.Fatalf("entries must carry the kind: %+v", res.Entries)
	}
}

func TestReportMetricsCoverTheNewEnergyKeys(t *testing.T) {
	have := map[string]bool{}
	for _, m := range ReportMetrics {
		have[m] = true
	}
	for _, k := range []string{model.MPackageJ, model.MDynPackageJ, model.MEnergyPerSuccess,
		model.MIdlePowerBeforeW, model.MIdlePowerAfterW, model.MWallEnergyJ, model.MAttrEnergyPerReq} {
		if !have[k] {
			t.Errorf("%s is missing from the dashboard report metrics", k)
		}
	}
}
