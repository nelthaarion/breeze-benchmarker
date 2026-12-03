package coordinator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"benchplatform/internal/bootstrap"
	"benchplatform/internal/dut"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/store"
)

const testToken = "coordinator-token-with-enough-length"

// newEngine builds a real store + registry with one synthetic framework, and no Docker.
func newEngine(t *testing.T) *bootstrap.Engine {
	t.Helper()
	root := t.TempDir()
	fw := filepath.Join(root, "frameworks", "go")
	if err := os.MkdirAll(filepath.Join(fw, "_platform"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fw, "example"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(fw, "_platform", "language.yaml"), "id: go\nname: Go\nallowed_files:\n  - \"*.go\"\n")
	write(filepath.Join(fw, "_platform", "Dockerfile"), "FROM scratch\n")
	write(filepath.Join(fw, "example", "benchmark.yaml"), "schema_version: 1\nname: Example\nversion: \"1.0\"\n")
	if err := os.MkdirAll(filepath.Join(root, "orms"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := platform.Config{FrameworksDir: filepath.Join(root, "frameworks"), ORMsDir: filepath.Join(root, "orms"),
		DataDir: filepath.Join(root, "data"), PublishDir: filepath.Join(root, "results"),
		DBURL:    "postgres://bench:bench@postgres:5432/bench?sslmode=disable",
		AppDBURL: "postgres://bench_app:bench_app@postgres:5432/bench?sslmode=disable"}
	eng, err := bootstrap.Open(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

// start runs the coordinator on a free port and waits until /health answers.
func start(t *testing.T, s *Server) (string, func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Run(ctx, port)
	}()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(base + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return base, func() { cancel(); <-done; s.Close() }
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	s.Close()
	t.Fatal("coordinator did not become healthy")
	return "", func() {}
}

func call(t *testing.T, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

func TestHealthIsOpenAndEverythingElseNeedsTheToken(t *testing.T) {
	s := New(newEngine(t), testToken)
	base, stop := start(t, s)
	defer stop()

	if code, _ := call(t, http.MethodGet, base+"/health", "", nil); code != http.StatusOK {
		t.Fatalf("/health must be open, got %d", code)
	}
	if code, _ := call(t, http.MethodGet, base+"/api/v1/status", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("/api/v1/status without a token must be 401, got %d", code)
	}
	code, body := call(t, http.MethodGet, base+"/api/v1/status", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("authorized status: %d %s", code, body)
	}
}

func TestRegisterDUTPersistsAndDoesNotLeakTheToken(t *testing.T) {
	eng := newEngine(t)
	s := New(eng, testToken)
	s.probeDUT = func(context.Context, string, string, bool) (dut.HostInfo, bool, error) {
		return dut.HostInfo{Host: "dut-01", KernelBootID: "boot-1", CPUModel: "Test CPU", LogicalCPUs: 8,
			RAPLAvailable: true, CgroupV2: true}, false, nil
	}
	base, stop := start(t, s)
	defer stop()

	code, body := call(t, http.MethodPost, base+"/api/v1/dut/register", testToken,
		map[string]any{"url": "http://10.0.0.7:8100", "token": "agent-token-with-enough-length", "confirm_isolation": false})
	if code != http.StatusAccepted {
		t.Fatalf("register: %d %s", code, body)
	}
	if strings.Contains(string(body), "agent-token") {
		t.Fatalf("the registration response leaked the agent token: %s", body)
	}
	code, body = call(t, http.MethodGet, base+"/api/v1/dut", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"host":"dut-01"`) || strings.Contains(string(body), "agent-token") {
		t.Fatalf("GET dut: %d %s", code, body)
	}
	code, body = call(t, http.MethodGet, base+"/api/v1/status", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"topology":"remote"`) {
		t.Fatalf("status after registration: %d %s", code, body)
	}
	data, err := os.ReadFile(filepath.Join(eng.Cfg.DataDir, "dut.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "agent-token") {
		t.Fatal("dut.json must persist the token so the coordinator can build the measurement client")
	}
	if fi, err := os.Stat(filepath.Join(eng.Cfg.DataDir, "dut.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("dut.json must be private, got %v %v", fi, err)
	}
	// A short token is rejected before any agent is contacted.
	if code, _ = call(t, http.MethodPost, base+"/api/v1/dut/register", testToken,
		map[string]any{"url": "http://10.0.0.7:8100", "token": "short"}); code != http.StatusBadRequest {
		t.Fatalf("a short agent token must be rejected, got %d", code)
	}
}

// fakeController stands in for runner.Manager so the run endpoints can be tested without Docker.
type fakeController struct {
	st       *store.Store
	id       string
	canceled chan struct{}
	once     chan struct{}
}

func (f *fakeController) Start(cfg model.RunConfig) (*model.Run, error) {
	run := &model.Run{ID: f.id, Status: "running", Config: cfg}
	if err := f.st.Save(run); err != nil {
		return nil, err
	}
	return run, nil
}

func (f *fakeController) Cancel(id string) error {
	if id != f.id {
		return fmt.Errorf("run %q is not the active run", id)
	}
	close(f.canceled)
	return nil
}

func (f *fakeController) Wait() {
	<-f.canceled
	run, err := f.st.Get(f.id)
	if err == nil {
		run.Status = "canceled"
		_ = f.st.Save(run)
	}
	close(f.once)
}

func TestStartStatusAndCancelRun(t *testing.T) {
	eng := newEngine(t)
	s := New(eng, testToken)
	ctrl := &fakeController{st: eng.St, id: "run-1", canceled: make(chan struct{}), once: make(chan struct{})}
	s.newRun = func(context.Context, platform.Config) (runController, error) { return ctrl, nil }
	base, stop := start(t, s)
	defer stop()

	code, body := call(t, http.MethodPost, base+"/api/v1/runs", testToken, map[string]any{"mode": "partial"})
	if code != http.StatusAccepted || !strings.Contains(string(body), `"id":"run-1"`) {
		t.Fatalf("start: %d %s", code, body)
	}
	// A second run while the first is active must be refused.
	if code, _ = call(t, http.MethodPost, base+"/api/v1/runs", testToken, map[string]any{"mode": "partial"}); code != http.StatusConflict {
		t.Fatalf("a second concurrent run must be 409, got %d", code)
	}
	code, body = call(t, http.MethodGet, base+"/api/v1/runs/run-1/status", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"status":"running"`) {
		t.Fatalf("status: %d %s", code, body)
	}
	if code, _ = call(t, http.MethodPost, base+"/api/v1/runs/run-1/cancel", testToken, nil); code != http.StatusAccepted {
		t.Fatalf("cancel must be accepted, got %d", code)
	}
	select {
	case <-ctrl.once:
	case <-time.After(5 * time.Second):
		t.Fatal("the controller was not waited for")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, body = call(t, http.MethodGet, base+"/api/v1/status", testToken, nil)
		if strings.Contains(string(body), `"active_run":""`) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the active run was not cleared after cancellation: %s", body)
}

func TestResultsAndCoverageEndpoints(t *testing.T) {
	eng := newEngine(t)
	s := New(eng, testToken)
	base, stop := start(t, s)
	defer stop()

	if code, _ := call(t, http.MethodGet, base+"/api/v1/results", testToken, nil); code != http.StatusNotFound {
		t.Fatalf("no results yet must be 404, got %d", code)
	}
	if err := os.MkdirAll(eng.Cfg.PublishDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(eng.Cfg.PublishDir, "results.json"), []byte(`{"schema":4}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := call(t, http.MethodGet, base+"/api/v1/results", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"schema":4`) {
		t.Fatalf("results: %d %s", code, body)
	}
	code, body = call(t, http.MethodGet, base+"/api/v1/frameworks", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "go-example") {
		t.Fatalf("frameworks: %d %s", code, body)
	}
	code, body = call(t, http.MethodGet, base+"/api/v1/coverage?kind=framework", testToken, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "go-example") {
		t.Fatalf("coverage: %d %s", code, body)
	}
}

func TestLoadDUTWithoutARegistration(t *testing.T) {
	eng := newEngine(t)
	s := New(eng, testToken)
	if err := s.LoadDUT(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(eng.Cfg.DataDir, "dut.json")); !os.IsNotExist(err) {
		t.Fatalf("LoadDUT must not create a file, got %v", err)
	}
}

func TestStartRunUsesTheRegisteredDUTAddresses(t *testing.T) {
	eng := newEngine(t)
	s := New(eng, testToken)
	s.probeDUT = func(context.Context, string, string, bool) (dut.HostInfo, bool, error) {
		return dut.HostInfo{Host: "dut-01", KernelBootID: "boot-1", CPUModel: "Test CPU", RAPLAvailable: true}, true, nil
	}
	gotCh := make(chan platform.Config, 1)
	ctrl := &fakeController{st: eng.St, id: "run-dut", canceled: make(chan struct{}), once: make(chan struct{})}
	s.newRun = func(_ context.Context, cfg platform.Config) (runController, error) {
		gotCh <- cfg
		return ctrl, nil
	}
	base, stop := start(t, s)
	defer stop()

	if code, body := call(t, http.MethodPost, base+"/api/v1/dut/register", testToken,
		map[string]any{"url": "http://10.0.0.7:8100", "token": "agent-token-with-enough-length", "confirm_isolation": true}); code != http.StatusAccepted {
		t.Fatalf("register: %d %s", code, body)
	}
	if code, body := call(t, http.MethodPost, base+"/api/v1/runs", testToken, map[string]any{"mode": "partial"}); code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, body)
	}
	var got platform.Config
	select {
	case got = <-gotCh:
	case <-time.After(5 * time.Second):
		t.Fatal("the runner factory was not called")
	}
	if got.SUTHost != "10.0.0.7" || got.SUTPublishBind != "10.0.0.7" {
		t.Fatalf("the SUT address must come from the registered agent URL: %+v", got)
	}
	if !strings.Contains(got.DBURL, "@10.0.0.7:5432") || !strings.Contains(got.AppDBURL, "@10.0.0.7:5432") {
		t.Fatalf("PostgreSQL must be reached on the DUT: %q %q", got.DBURL, got.AppDBURL)
	}
	if got.DUTAgentURL != "http://10.0.0.7:8100" || !got.ConfirmPhysicalDUTIsolation {
		t.Fatalf("the DUT settings were not passed to the runner: %+v", got)
	}
	if code, _ := call(t, http.MethodPost, base+"/api/v1/runs/run-dut/cancel", testToken, nil); code != http.StatusAccepted {
		t.Fatalf("cancel failed")
	}
	select {
	case <-ctrl.once:
	case <-time.After(5 * time.Second):
		t.Fatal("the fake controller was not released")
	}
}

func TestStartRunUsesTheStartupDUTWhenNothingIsRegistered(t *testing.T) {
	eng := newEngine(t)
	eng.Cfg.DUTAgentURL = "http://10.0.0.9:8100"
	eng.Cfg.DUTAgentToken = "startup-agent-token-with-length"
	eng.Cfg.ConfirmPhysicalDUTIsolation = true
	s := New(eng, testToken)
	s.probeDUT = func(context.Context, string, string, bool) (dut.HostInfo, bool, error) {
		return dut.HostInfo{Host: "dut-startup", CPUModel: "Test CPU", RAPLAvailable: true}, true, nil
	}
	gotCh := make(chan platform.Config, 1)
	ctrl := &fakeController{st: eng.St, id: "run-env", canceled: make(chan struct{}), once: make(chan struct{})}
	s.newRun = func(_ context.Context, cfg platform.Config) (runController, error) {
		gotCh <- cfg
		return ctrl, nil
	}
	base, stop := start(t, s)
	defer stop()
	if code, body := call(t, http.MethodPost, base+"/api/v1/runs", testToken, map[string]any{"mode": "partial"}); code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, body)
	}
	var got platform.Config
	select {
	case got = <-gotCh:
	case <-time.After(5 * time.Second):
		t.Fatal("the runner factory was not called")
	}
	if got.SUTHost != "10.0.0.9" || !strings.Contains(got.DBURL, "@10.0.0.9:5432") || !got.ConfirmPhysicalDUTIsolation {
		t.Fatalf("the startup DUT settings were not used: %+v", got)
	}
	if code, _ := call(t, http.MethodPost, base+"/api/v1/runs/run-env/cancel", testToken, nil); code != http.StatusAccepted {
		t.Fatalf("cancel failed")
	}
	select {
	case <-ctrl.once:
	case <-time.After(5 * time.Second):
		t.Fatal("the fake controller was not released")
	}
}

func TestStartRunRefusesAnUnreachableDUT(t *testing.T) {
	eng := newEngine(t)
	eng.Cfg.DUTAgentURL = "http://10.0.0.9:8100"
	eng.Cfg.DUTAgentToken = "agent-token-with-enough-length"
	s := New(eng, testToken)
	s.probeDUT = func(context.Context, string, string, bool) (dut.HostInfo, bool, error) {
		return dut.HostInfo{}, false, errors.New("connection refused")
	}
	s.newRun = func(context.Context, platform.Config) (runController, error) {
		t.Error("a runner must not be built when the DUT is unreachable")
		return nil, errors.New("unreachable DUT")
	}
	base, stop := start(t, s)
	defer stop()
	if code, body := call(t, http.MethodPost, base+"/api/v1/runs", testToken, map[string]any{"mode": "partial"}); code != http.StatusBadGateway {
		t.Fatalf("an unreachable DUT must refuse the run with 502, got %d %s", code, body)
	}
}
