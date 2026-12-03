package publish

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"benchplatform/internal/model"
	"benchplatform/internal/stats"
)

func result(kind, id, lang, envSig string) *model.IntegrationResult {
	s := stats.Summarize([]float64{500})
	return &model.IntegrationResult{
		Kind: kind, ID: id, Language: lang, Name: id, Status: "ok", EnvSig: envSig,
		Endpoints: []*model.EndpointResult{
			{
				Endpoint: "json", Method: "GET", Path: "/json", Connections: 64, Valid: true,
				Levels: []*model.LevelResult{
					{Kind: "capacity", Aggregate: map[string]model.Aggregated{model.MThroughput: {Available: true, Summary: &s}}},
					{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000},
				},
			},
		},
	}
}

func TestMergeKeepsOnlyComparableResultsOfRegisteredImplementations(t *testing.T) {
	env := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8}
	sig := env.Signature(false)
	prev := &model.Run{ID: "old", Integrations: []*model.IntegrationResult{
		result("framework", "go-gin", "go", sig),
		result("framework", "go-removed", "go", sig),
		result("framework", "node-far", "node", "another-machine"),
	}}
	run := &model.Run{ID: "new", Environment: env, Integrations: []*model.IntegrationResult{result("framework", "go-fiber", "go", sig)}}
	registered := map[string]bool{"framework/go-gin": true, "framework/go-fiber": true, "framework/node-far": true}

	snap := Merge(prev, run, registered)
	var ids []string
	for _, ir := range snap.Integrations {
		ids = append(ids, ir.ID)
	}
	if got := strings.Join(ids, ","); got != "go-fiber,go-gin" {
		t.Fatalf("snapshot = %s; want the new run plus the still-registered result from the same machine", got)
	}
	if snap.ID != "new" || snap.Status != "completed" {
		t.Fatalf("snapshot takes its identity from the newest run: %+v", snap)
	}
}

// This is the single_run regression: a new runner container gets a new hostname. The stored
// signature was written with the old hostname-inclusive algorithm, and the stored environment
// carries that old hostname. Merging must keep every other implementation, not replace the whole
// dataset with the one implementation this run measured.
func TestMergeKeepsOtherImplementationsWhenOnlyTheContainerHostnameChanged(t *testing.T) {
	oldEnv := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, DUTHost: "container-old"}
	newEnv := *oldEnv
	newEnv.DUTHost = "container-new"
	oldSig := oldEnv.LegacyPerformanceSignature(false)
	prev := &model.Run{ID: "full", Environment: oldEnv, Integrations: []*model.IntegrationResult{
		result("framework", "go-gin", "go", oldSig),
		result("framework", "node-express", "node", oldSig),
	}}
	run := &model.Run{ID: "single", Environment: &newEnv,
		Integrations: []*model.IntegrationResult{result("framework", "go-breeze", "go", newEnv.Signature(false))}}
	registered := map[string]bool{"framework/go-gin": true, "framework/node-express": true, "framework/go-breeze": true}

	snap := Merge(prev, run, registered)
	if len(snap.Integrations) != 3 {
		ids := []string{}
		for _, ir := range snap.Integrations {
			ids = append(ids, ir.ID)
		}
		t.Fatalf("a single-implementation run must replace only its own result; snapshot has %d: %v", len(snap.Integrations), ids)
	}
	for _, ir := range snap.Integrations {
		if ir.ID == "go-breeze" && ir.Reused {
			t.Fatal("the measured implementation must be the fresh result, not a carried-over one")
		}
	}
	// A real hardware change must still refuse to merge.
	newEnv.CPUModel = "different cpu"
	run.Environment = &newEnv
	snap = Merge(prev, run, registered)
	if len(snap.Integrations) != 1 {
		t.Fatalf("different performance hardware must not be merged; got %d", len(snap.Integrations))
	}
}

func TestMergeRetainsUnselectedLegacyResultsWhenOnlyEnergyTopologyChanges(t *testing.T) {
	oldEnv := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, EnergyQuality: "unavailable", EnergyMethodology: "breeze-energy/3"}
	newEnv := *oldEnv
	newEnv.EnergyQuality = "shared_host_estimate"
	old := result("framework", "go-gin", "go", oldEnv.LegacySignature(false))
	newResult := result("framework", "go-breeze", "go", newEnv.Signature(false))
	run := &model.Run{ID: "new", Environment: &newEnv, Integrations: []*model.IntegrationResult{newResult}}
	prev := &model.Run{ID: "old", Environment: oldEnv, Integrations: []*model.IntegrationResult{old}}
	snap := Merge(prev, run, map[string]bool{"framework/go-gin": true, "framework/go-breeze": true})
	if len(snap.Integrations) != 2 {
		t.Fatalf("expected selected new implementation plus retained old implementation; got %d", len(snap.Integrations))
	}
	for _, ir := range snap.Integrations {
		if ir.ID == "go-gin" && ir.EnvSig != old.EnvSig {
			t.Fatal("unselected historical result should be retained unchanged")
		}
	}
}

func TestMergeAppendsFilteredEndpointsOnlyForIdenticalFingerprint(t *testing.T) {
	env := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8}
	sig := env.Signature(false)
	old := result("framework", "go-gin", "go", sig)
	old.Fingerprint = "same-source-and-settings"
	old.Endpoints = append(old.Endpoints, &model.EndpointResult{Endpoint: "query", Method: "GET", Path: "/query", Connections: 64, Valid: true,
		Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}}, {Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000}}})
	current := result("framework", "go-gin", "go", sig)
	current.Fingerprint = old.Fingerprint
	current.Endpoints[0].Endpoint = "json"
	run := &model.Run{ID: "filtered", Environment: env, Config: model.RunConfig{Endpoints: []string{"json"}, Connections: []int{64}, RateRampStart: 100, RateRampEnd: 5000}, Integrations: []*model.IntegrationResult{current}}
	snap := Merge(&model.Run{Integrations: []*model.IntegrationResult{old}}, run, map[string]bool{})
	if len(snap.Integrations) != 1 || len(snap.Integrations[0].Endpoints) != 2 {
		t.Fatalf("filtered merge must append current endpoint and retain the previous one: %+v", snap.Integrations)
	}
	// A changed fingerprint invalidates every previous endpoint for that implementation.
	current.Fingerprint = "changed-source"
	snap = Merge(&model.Run{Integrations: []*model.IntegrationResult{old}}, run, map[string]bool{})
	if len(snap.Integrations) != 1 || len(snap.Integrations[0].Endpoints) != 1 || snap.Integrations[0].Endpoints[0].Endpoint != "json" {
		t.Fatalf("changed fingerprint must replace, not mix, endpoint results: %+v", snap.Integrations)
	}
}

func TestMergeDoesNotReviveIncompleteEndpointSelectedByRun(t *testing.T) {
	env := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8}
	sig := env.Signature(false)
	old := result("framework", "go-gin", "go", sig)
	old.Fingerprint = "same"
	old.Endpoints = []*model.EndpointResult{{Endpoint: "query", Connections: 64, Valid: true,
		Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}}}}}
	current := result("framework", "go-gin", "go", sig)
	current.Fingerprint = "same"
	current.Endpoints = nil // the selected endpoint failed before producing a result
	run := &model.Run{ID: "retry", Environment: env, Config: model.RunConfig{
		Endpoints: []string{"query"}, Connections: []int{64}, RateRampStart: 100, RateRampEnd: 5000,
	}, Integrations: []*model.IntegrationResult{current}}
	snap := Merge(&model.Run{Integrations: []*model.IntegrationResult{old}}, run, nil)
	if got := len(snap.Integrations[0].Endpoints); got != 0 {
		t.Fatalf("incomplete selected endpoint must not be resurrected; got %d endpoints", got)
	}
}

func TestBuildContainsFinishedResultsOnlyAndWritesAtomically(t *testing.T) {
	snap := &model.Run{ID: "r1", Status: "completed", Environment: &model.Environment{CPUModel: "cpu"},
		Integrations: []*model.IntegrationResult{result("framework", "go-gin", "go", "x"), result("framework", "node-express", "node", "x")}}
	history := []model.RunSummary{
		{ID: "r1", Status: "completed", CreatedAt: time.Now(), Suites: []string{"framework"}, Count: 2},
		{ID: "r0", Status: "failed"},
		{ID: "rq", Status: "running"},
	}
	b, err := Build(snap, history)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Suites["orm"]; ok {
		t.Fatal("a suite without implementations must not appear")
	}
	s := b.Suites["framework"]
	if s == nil || len(s.Views) != 3 { // all languages, go, node
		t.Fatalf("views: %+v", s)
	}
	if len(b.History) != 1 || b.History[0].ID != "r1" {
		t.Fatalf("only completed runs belong in the history: %+v", b.History)
	}

	dir := t.TempDir()
	path, err := Write(dir, b)
	if err != nil || filepath.Base(path) != FileName {
		t.Fatalf("%v %s", err, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := json.Unmarshal(data, &generic); err != nil || generic["schema"] != float64(Schema) {
		t.Fatalf("not valid JSON of the expected schema: %v", err)
	}
	for _, leak := range []string{"progress", "queued", "running", "stages_done", "active_run"} {
		if strings.Contains(string(data), leak) {
			t.Errorf("results.json must not reveal runner internals, found %q", leak)
		}
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("temporary file left behind")
	}
	if _, err := Build(nil, nil); err == nil {
		t.Fatal("nothing to publish must be an error")
	}
}
