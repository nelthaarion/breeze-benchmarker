package export

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"

	"benchplatform/internal/model"
	"benchplatform/internal/stats"
)

func TestCSVBlankForUnavailableAndSuiteRequired(t *testing.T) {
	s := stats.Summarize([]float64{100})
	run := &model.Run{ID: "r", Integrations: []*model.IntegrationResult{{
		Kind: "framework", ID: "go-gin", Name: "Gin", Language: "go",
		Endpoints: []*model.EndpointResult{{Endpoint: "json", Method: "GET", Path: "/json", Connections: 64, Valid: true,
			Levels: []*model.LevelResult{{Kind: "fixed", Fraction: 0.5, TargetRPS: 1000,
				Rounds: []model.RoundResult{{Round: 1, Requests: 5, Metrics: map[string]model.Metric{
					model.MThroughput: model.Measured(model.MThroughput, 100, "x"),
					model.MPower:      model.Unavailable(model.MPower, "no RAPL")}}},
				Aggregate: map[string]model.Aggregated{model.MThroughput: {Available: true, Summary: &s}}}}}},
	}, {Kind: "orm", ID: "go-gorm"}}}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, run, model.SuiteFramework); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows=%d err=%v\n%s", len(rows), err, buf.String())
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	if rows[1][col[model.MThroughput]] != "100" || rows[1][col[model.MPower]] != "" || rows[2][col["scope"]] != "median" || rows[1][col["fraction"]] != "0.5" {
		t.Fatalf("unexpected rows: %v", rows)
	}
	if strings.Contains(buf.String(), "go-gorm") {
		t.Fatal("an ORM must never appear in a framework export")
	}
	if err := WriteCSV(&buf, run, ""); err == nil {
		t.Fatal("empty suite must be rejected")
	}
}
