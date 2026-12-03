package runner

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/publish"
	"benchplatform/internal/stats"
	"benchplatform/internal/store"
)

// This is the end-to-end regression for single_run: the stored snapshot was written by a full run
// whose runner container had one hostname; the single-implementation run is a new container with a
// new hostname. Publishing it must replace only the measured implementation and keep every other
// compatible implementation. It must not replace the dataset with the one-implementation result.
func TestPublishResultsKeepsOtherImplementationsWhenTheContainerHostnameChanges(t *testing.T) {
	root := t.TempDir()
	fw := filepath.Join(root, "frameworks", "go")
	for _, dir := range []string{"_platform", "alpha", "beta"} {
		if err := os.MkdirAll(filepath.Join(fw, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(fw, "_platform", "language.yaml"), "id: go\nname: Go\nallowed_files:\n  - \"*.go\"\n")
	write(filepath.Join(fw, "_platform", "Dockerfile"), "FROM scratch\n")
	write(filepath.Join(fw, "alpha", "benchmark.yaml"), "schema_version: 1\nname: Alpha\nversion: \"1\"\n")
	write(filepath.Join(fw, "beta", "benchmark.yaml"), "schema_version: 1\nname: Beta\nversion: \"1\"\n")
	if err := os.MkdirAll(filepath.Join(root, "orms"), 0o755); err != nil {
		t.Fatal(err)
	}

	reg := config.NewRegistry(filepath.Join(root, "frameworks"), filepath.Join(root, "orms"))
	if err := reg.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(reg.List("")) != 2 {
		t.Fatalf("fixture registry: %d implementations", len(reg.List("")))
	}

	st, err := store.New(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.RunConfig{Mode: model.ModePartial}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	oldEnv := &model.Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, DUTHost: "container-old"}
	newEnv := *oldEnv
	newEnv.DUTHost = "container-new"
	oldSig := oldEnv.LegacyPerformanceSignature(false)

	s := stats.Summarize([]float64{1000})
	impl := func(id string, sig string) *model.IntegrationResult {
		return &model.IntegrationResult{Kind: model.SuiteFramework, ID: id, Language: "go", Name: id, Status: "ok",
			Fingerprint: "same-" + id, EnvSig: sig,
			Endpoints: []*model.EndpointResult{{Endpoint: "json", Connections: 128, Valid: true,
				Levels: []*model.LevelResult{{Kind: "capacity", Aggregate: map[string]model.Aggregated{model.MThroughput: {Available: true, Summary: &s}}},
					{Kind: "ramp", RateRampStart: cfg.RateRampStart, RateRampEnd: cfg.RateRampEnd,
						Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}}}}}
	}
	prev := &model.Run{ID: "full", Status: "completed", Config: cfg, Environment: oldEnv,
		Integrations: []*model.IntegrationResult{impl("go-alpha", oldSig), impl("go-beta", oldSig)}}
	if err := st.SaveSnapshot(prev); err != nil {
		t.Fatal(err)
	}

	r := &Runner{St: st, Reg: reg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		P: platform.Config{PublishDir: filepath.Join(root, "results")}}
	run := &model.Run{ID: "single", Status: "completed", Config: cfg, Environment: &newEnv,
		Integrations: []*model.IntegrationResult{impl("go-alpha", newEnv.Signature(false))}}
	r.publishResults(run)

	snap, err := st.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap == nil {
		t.Fatal("no snapshot was written")
	}
	if len(snap.Integrations) != 2 {
		ids := []string{}
		for _, ir := range snap.Integrations {
			ids = append(ids, ir.ID)
		}
		t.Fatalf("single-implementation publish must keep the other implementation; got %d: %v", len(snap.Integrations), ids)
	}
	for _, ir := range snap.Integrations {
		if ir.ID == "go-beta" && ir.MeasuredRun == "single" {
			t.Fatal("the unselected implementation must keep its original provenance")
		}
	}
	if _, err := os.Stat(filepath.Join(root, "results", publish.FileName)); err != nil {
		t.Fatalf("results.json was not published: %v", err)
	}
}
