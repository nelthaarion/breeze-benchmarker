package main

import "testing"

// Two implementations with the same display name must keep their own win counts.
func TestWinsAreCountedPerImplementationNotPerName(t *testing.T) {
	ws := []Winner{
		{Winner: "Gin", WinnerID: "go-gin"},
		{Winner: "Gin", WinnerID: "go-gin-trial"},
		{Winner: "Gin", WinnerID: "go-gin-trial"},
		{Winner: "Breeze", WinnerID: "go-breeze"},
	}
	got := countWins(ws)
	if got["go-gin"] != 1 || got["go-gin-trial"] != 2 || got["go-breeze"] != 1 || len(got) != 3 {
		t.Fatalf("wins per id: %v", got)
	}
}

func TestWinnersCarryTheImplementationID(t *testing.T) {
	one, two := 100.0, 50.0
	row := func(id, name string, v *float64, rank int) Row {
		return Row{ID: id, Name: name, Language: "go", Valid: true, Cells: map[string]Cell{allMetrics[0].Key: {Value: v, Rank: rank}}}
	}
	rep := &Report{Endpoints: []EndpointReport{{Endpoint: "plaintext", Name: "Plain text", Method: "GET", Path: "/",
		Rows: []Row{row("go-gin", "Gin", &two, 2), row("go-gin-trial", "Gin", &one, 1)}}}}
	ws := winners("/frameworks", rep)
	if len(ws) != 1 || ws[0].WinnerID != "go-gin-trial" || ws[0].Winner != "Gin" {
		t.Fatalf("winner: %+v", ws)
	}
}

func TestPercentilesAvailableTogetherInBothSuites(t *testing.T) {
	for _, suite := range []string{"framework", "orm"} {
		counts := map[string]int{}
		for _, m := range tableCols(suite) {
			counts[m.Key]++
		}
		for _, key := range []string{"latency_p50_ms", "latency_p90_ms", "latency_p99_ms"} {
			if counts[key] != 1 {
				t.Fatalf("%s: %s appears %d times", suite, key, counts[key])
			}
			m := metricByKey(suite, key)
			if m.Unit != "ms" || m.Higher {
				t.Fatalf("invalid latency metric: %+v", m)
			}
		}
	}
}
