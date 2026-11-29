package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/runner"
	"benchplatform/internal/stats"
	"benchplatform/internal/store"
)

const kitYAML = "id: go\nname: Go\nallowed_files: ['*.go', benchmark.yaml]\nsource_globs: ['*.go']\nforbidden:\n  - {pattern: 'os/exec', message: no processes}\n"

func put(t *testing.T, p, c string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newServer(t *testing.T, token string) (*httptest.Server, string, *store.Store) {
	t.Helper()
	root := t.TempDir()
	fw, orm := filepath.Join(root, "frameworks"), filepath.Join(root, "orms")
	for _, b := range []string{fw, orm} {
		put(t, filepath.Join(b, "go", "_platform", "language.yaml"), kitYAML)
		put(t, filepath.Join(b, "go", "_platform", "Dockerfile"), "FROM scratch\n")
	}
	put(t, filepath.Join(fw, "go", "gin", "benchmark.yaml"), "name: Gin\n")
	put(t, filepath.Join(fw, "go", "gin", "main.go"), "package main\n")
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := config.NewRegistry(fw, orm)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	mgr := runner.NewManager(ctx, &runner.Runner{Reg: reg, St: st, Log: log})
	// Handler() panics on conflicting route patterns, so merely building it is a test.
	srv := httptest.NewServer((&Server{Reg: reg, Mgr: mgr, St: st, Log: log, Token: token}).Handler())
	t.Cleanup(srv.Close)
	return srv, fw, st
}

func do(t *testing.T, method, url, body, auth string) (int, http.Header, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func TestContractAndDiscoveryWithoutRestart(t *testing.T) {
	srv, fw, _ := newServer(t, "")
	_, _, body := do(t, "GET", srv.URL+"/api/v1/endpoints", "", "")
	var eps struct {
		Endpoints []map[string]any `json:"endpoints"`
	}
	if err := json.Unmarshal([]byte(body), &eps); err != nil || len(eps.Endpoints) != 16 {
		t.Fatalf("%v %s", err, body)
	}
	count := func() int {
		_, _, b := do(t, "GET", srv.URL+"/api/v1/frameworks", "", "")
		var out struct {
			Implementations []map[string]any `json:"implementations"`
		}
		_ = json.Unmarshal([]byte(b), &out)
		return len(out.Implementations)
	}
	if count() != 1 {
		t.Fatal("go-gin should be listed")
	}
	put(t, filepath.Join(fw, "go", "fiber", "benchmark.yaml"), "name: Fiber\n")
	if count() != 2 {
		t.Fatal("a new directory must be discovered without a restart")
	}
	if code, _, b := do(t, "GET", srv.URL+"/api/v1/orms", "", ""); code != 200 || !strings.Contains(b, `"implementations": []`) {
		t.Fatalf("orms: %d %s", code, b)
	}
}

func TestValidateRunsTheLintWithoutBuilding(t *testing.T) {
	srv, fw, _ := newServer(t, "")
	req := `{"kind":"framework","language":"go","dir":"gin"}`
	if code, _, b := do(t, "POST", srv.URL+"/api/v1/validate", req, ""); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	put(t, filepath.Join(fw, "go", "gin", "main.go"), "package main\nimport \"os/exec\"\n")
	if code, _, b := do(t, "POST", srv.URL+"/api/v1/validate", req, ""); code != 422 || !strings.Contains(b, "no processes") {
		t.Fatalf("lint violations must be reported: %d %s", code, b)
	}
	if code, _, _ := do(t, "POST", srv.URL+"/api/v1/validate", `{"kind":"framework","language":"go","dir":"nope"}`, ""); code != 404 {
		t.Fatalf("unknown dir: %d", code)
	}
}

func TestEveryCallNeedsTheTokenWhenConfigured(t *testing.T) {
	srv, _, _ := newServer(t, "s3cret")
	if code, _, _ := do(t, "POST", srv.URL+"/api/v1/runs", "{}", ""); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	if code, _, _ := do(t, "POST", srv.URL+"/api/v1/runs", "{}", "Bearer wrong"); code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	if code, _, b := do(t, "GET", srv.URL+"/api/v1/health", "", ""); code != 200 || strings.Contains(b, "active_run") {
		t.Fatalf("health stays open for probes but reveals nothing: %d %s", code, b)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs", "", ""); code != 401 {
		t.Fatalf("results are not public either: %d", code)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs", "", "Bearer s3cret"); code != 200 {
		t.Fatalf("authorised read: %d", code)
	}
	if code, _, b := do(t, "GET", srv.URL+"/api/v1/health", "", "Bearer s3cret"); code != 200 || !strings.Contains(b, "active_run") {
		t.Fatalf("authorised health: %d %s", code, b)
	}
	// with the right token the request passes auth and is rejected by validation (unknown implementation)
	if code, _, _ := do(t, "POST", srv.URL+"/api/v1/runs", `{"frameworks":["nope"]}`, "Bearer s3cret"); code != 400 {
		t.Fatalf("authorised bad request: %d", code)
	}
}

func TestRunRequestValidation(t *testing.T) {
	srv, _, _ := newServer(t, "")
	for name, body := range map[string]string{
		"unknown framework": `{"frameworks":["nope"]}`, "unknown field": `{"bogus":1}`, "bad suite": `{"suites":["all"]}`,
		"too short": `{"duration_seconds":9}`,
	} {
		if code, _, _ := do(t, "POST", srv.URL+"/api/v1/runs", body, ""); code != 400 {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs/missing", "", ""); code != 404 {
		t.Errorf("missing run: %d", code)
	}
	if code, _, _ := do(t, "POST", srv.URL+"/api/v1/runs/missing/cancel", "", ""); code != 409 {
		t.Errorf("cancel inactive: %d", code)
	}
}

func TestReportExportCompare(t *testing.T) {
	srv, _, st := newServer(t, "")
	s := stats.Summarize([]float64{500})
	run := &model.Run{ID: "r1", Status: "completed", CreatedAt: time.Now(), Integrations: []*model.IntegrationResult{{
		Kind: "framework", ID: "go-gin", Name: "Gin", Language: "go", Status: "ok",
		Endpoints: []*model.EndpointResult{{Endpoint: "json", Method: "GET", Path: "/json", Connections: 64, Valid: true,
			Levels: []*model.LevelResult{{Kind: "capacity", Aggregate: map[string]model.Aggregated{model.MThroughput: {Available: true, Summary: &s}}}}}}}}}
	if err := st.Save(run); err != nil {
		t.Fatal(err)
	}
	if code, _, b := do(t, "GET", srv.URL+"/api/v1/runs/r1/report?suite=framework", "", ""); code != 200 || !strings.Contains(b, `"go-gin"`) {
		t.Fatalf("report: %d %s", code, b)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs/r1/report", "", ""); code != 400 {
		t.Errorf("report without suite: %d", code)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs/r1/export?format=csv", "", ""); code != 400 {
		t.Errorf("csv without suite: %d", code)
	}
	code, hdr, _ := do(t, "GET", srv.URL+"/api/v1/runs/r1/export?format=csv&suite=framework", "", "")
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/csv") {
		t.Errorf("csv: %d %s", code, hdr.Get("Content-Type"))
	}
	if code, _, b := do(t, "GET", srv.URL+"/api/v1/compare?suite=framework&endpoint=json", "", ""); code != 200 || !strings.Contains(b, `"rank": 1`) {
		t.Errorf("compare: %d %s", code, b)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/compare?endpoint=json", "", ""); code != 400 {
		t.Errorf("compare without suite: %d", code)
	}
	if code, _, _ := do(t, "GET", srv.URL+"/api/v1/runs?status=completed&limit=1", "", ""); code != 200 {
		t.Errorf("runs list: %d", code)
	}
}
