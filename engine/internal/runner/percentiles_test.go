package runner

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strconv"
	"testing"

	"benchplatform/internal/export"
	"benchplatform/internal/model"
	"benchplatform/internal/publish"
)

// Trace one native summary through the same round -> aggregate -> publication/CSV
// path as a real run, for both suites. No run per percentile is necessary.
func TestPercentilesSurviveJSONCSVAndPublishedViews(t *testing.T) {
	for _, suite := range []string{model.SuiteFramework, model.SuiteORM} {
		t.Run(suite, func(t *testing.T) {
			rr, _, _ := buildRound(synthetic())
			rr.Round = 1
			endpoint := "json"
			if suite == model.SuiteORM {
				endpoint = "orm_single"
			}
			run := &model.Run{ID: "percentiles", Status: "completed", Environment: &model.Environment{},
				Integrations: []*model.IntegrationResult{{Kind: suite, ID: "go-example", Name: "Example", Language: "go", Status: "ok",
					Endpoints: []*model.EndpointResult{{Endpoint: endpoint, Connections: 64, Valid: true,
						Levels: []*model.LevelResult{levelOf("capacity", 0, 2000, []model.RoundResult{rr}), levelOf("fixed", .5, 2000, []model.RoundResult{rr})}}}}}}
			want := map[string]float64{model.MLatP50: 1, model.MLatP90: 2, model.MLatP99: 4}
			// Run/store payload remains round-trippable with all metrics in the same round.
			data, err := json.Marshal(run)
			if err != nil {
				t.Fatal(err)
			}
			var copy model.Run
			if err = json.Unmarshal(data, &copy); err != nil {
				t.Fatal(err)
			}
			round := copy.Integrations[0].Endpoints[0].Levels[1].Rounds[0]
			for key, v := range want {
				m := round.Metrics[key]
				if m.Value == nil || *m.Value != v {
					t.Fatalf("JSON %s: %+v", key, m)
				}
			}
			bundle, err := publish.Build(run, nil)
			if err != nil {
				t.Fatal(err)
			}
			views := bundle.Suites[suite].Views
			if len(views) == 0 {
				t.Fatal("no published views")
			}
			for _, view := range views {
				for _, ep := range view.Report.Endpoints {
					for _, row := range ep.Rows {
						for key, v := range want {
							c := row.Cells[key]
							if c.Value == nil || *c.Value != v {
								t.Fatalf("published %s: %+v", key, c)
							}
						}
					}
				}
			}
			var buf bytes.Buffer
			if err = export.WriteCSV(&buf, run, suite); err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(&buf).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			col := map[string]int{}
			for n, key := range rows[0] {
				if _, ok := col[key]; ok {
					t.Fatalf("duplicate CSV column %s", key)
				}
				col[key] = n
			}
			for key, v := range want {
				n, ok := col[key]
				if !ok {
					t.Fatalf("missing CSV column %s", key)
				}
				for _, row := range rows[1:] {
					got, err := strconv.ParseFloat(row[n], 64)
					if err != nil || got != v {
						t.Fatalf("CSV %s: %s (%v)", key, row[n], err)
					}
				}
			}
		})
	}
}
