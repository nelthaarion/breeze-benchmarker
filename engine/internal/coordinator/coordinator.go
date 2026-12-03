// Package coordinator is the network-mode backend. It runs on the orchestrator machine (machine A,
// where Zrk and the benchmark runner live) and coordinates the device under test (machine B):
//
//   - the DUT agent registers itself (URL, token, host description, isolation attestation);
//   - a run is started through the coordinator, which builds a runner for the registered DUT and
//     executes the same two-phase benchmark the local one-shot command runs;
//   - progress, results, coverage and the DUT state are exposed over one authenticated HTTP API.
//
// The HTTP layer is the Breeze framework (the same one the dashboard uses), so the network mode has
// one consistent backend instead of a collection of ad-hoc curl calls. The local mode is unchanged:
// `benchd run` still runs in-process with no listener at all.
package coordinator

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	breeze "github.com/nelthaarion/breeze/v2"

	"benchplatform/internal/bootstrap"
	"benchplatform/internal/config"
	"benchplatform/internal/dut"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/runner"
	"benchplatform/internal/store"
)

// DUTRegistration is what machine B announces to the coordinator. The token is never returned by
// GET endpoints; it is kept only to build the measurement client.
type DUTRegistration struct {
	URL              string    `json:"url"`
	Token            string    `json:"token"`
	ConfirmIsolation bool      `json:"confirm_isolation"`
	Host             string    `json:"host,omitempty"`
	BootID           string    `json:"boot_id,omitempty"`
	CPUModel         string    `json:"cpu_model,omitempty"`
	LogicalCPUs      int       `json:"logical_cpus,omitempty"`
	RAPLAvailable    bool      `json:"rapl_available"`
	RAPLReason       string    `json:"rapl_reason,omitempty"`
	CgroupV2         bool      `json:"cgroup_v2"`
	Isolated         bool      `json:"isolated"`
	RegisteredAt     time.Time `json:"registered_at"`
}

// DUTView is the public form of a registration (no token).
type DUTView struct {
	URL              string    `json:"url"`
	ConfirmIsolation bool      `json:"confirm_isolation"`
	Host             string    `json:"host,omitempty"`
	BootID           string    `json:"boot_id,omitempty"`
	CPUModel         string    `json:"cpu_model,omitempty"`
	LogicalCPUs      int       `json:"logical_cpus,omitempty"`
	RAPLAvailable    bool      `json:"rapl_available"`
	RAPLReason       string    `json:"rapl_reason,omitempty"`
	CgroupV2         bool      `json:"cgroup_v2"`
	Isolated         bool      `json:"isolated"`
	RegisteredAt     time.Time `json:"registered_at"`
}

func (r *DUTRegistration) view() DUTView {
	if r == nil {
		return DUTView{}
	}
	return DUTView{URL: r.URL, ConfirmIsolation: r.ConfirmIsolation, Host: r.Host, BootID: r.BootID,
		CPUModel: r.CPUModel, LogicalCPUs: r.LogicalCPUs, RAPLAvailable: r.RAPLAvailable,
		RAPLReason: r.RAPLReason, CgroupV2: r.CgroupV2, Isolated: r.Isolated, RegisteredAt: r.RegisteredAt}
}

// runController is the part of runner.Manager the coordinator needs. It exists so the HTTP layer
// can be tested without Docker: a fake controller can start a run record and report cancellation.
type runController interface {
	Start(model.RunConfig) (*model.Run, error)
	Cancel(id string) error
	Wait()
}

// runFactory builds a controller for one run. The default builds a runner for the registered DUT
// and wraps it in a runner.Manager; tests inject a fake.
type runFactory func(ctx context.Context, cfg platform.Config) (runController, error)

// dutProber verifies a DUT agent registration. The default calls the agent's /v1/host; tests inject
// a fake so no RAPL hardware is needed.
type dutProber func(ctx context.Context, url, token string, confirm bool) (dut.HostInfo, bool, error)

// Server is the coordinator backend.
type Server struct {
	Eng        *bootstrap.Engine
	Log        *slog.Logger
	Token      string
	PublishDir string
	DataDir    string

	ctx    context.Context
	cancel context.CancelFunc

	newRun   runFactory
	probeDUT dutProber

	mu     sync.Mutex
	dut    *DUTRegistration
	ctrl   runController
	active string
}

// New builds a coordinator. token may be empty only for a coordinator bound to a private network;
// the scripts always set one.
func New(eng *bootstrap.Engine, token string) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{Eng: eng, Log: eng.Log, Token: token, PublishDir: eng.Cfg.PublishDir,
		DataDir: eng.Cfg.DataDir, ctx: ctx, cancel: cancel}
	s.newRun = func(ctx context.Context, cfg platform.Config) (runController, error) {
		rn, err := s.Eng.Runner(ctx, cfg)
		if err != nil {
			return nil, err
		}
		return runner.NewManager(ctx, rn), nil
	}
	s.probeDUT = func(ctx context.Context, url, token string, confirm bool) (dut.HostInfo, bool, error) {
		remote, err := dut.NewRemoteWithIsolation(url, token, confirm)
		if err != nil {
			return dut.HostInfo{}, false, err
		}
		info, err := remote.Host(ctx)
		return info, remote.Isolated(), err
	}
	return s
}

// Close cancels any active run and releases the coordinator's context.
func (s *Server) Close() { s.cancel() }

// LoadDUT restores a registration written by a previous coordinator process.
func (s *Server) LoadDUT() error {
	path := filepath.Join(s.DataDir, "dut.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var r DUTRegistration
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("%s is corrupt: %w", path, err)
	}
	s.mu.Lock()
	s.dut = &r
	s.mu.Unlock()
	return nil
}

func (s *Server) saveDUT(r *DUTRegistration) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.DataDir, 0o755); err != nil {
		return err
	}
	final := filepath.Join(s.DataDir, "dut.json")
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}

// Handler builds the Breeze router.
func (s *Server) Handler() *breeze.Router {
	r := breeze.NewRouter()
	r.Use(s.auth)
	r.Handle(breeze.GET, "/health", s.health)
	r.Handle(breeze.GET, "/api/v1/status", s.status)
	r.Handle(breeze.POST, "/api/v1/dut/register", s.registerDUT)
	r.Handle(breeze.GET, "/api/v1/dut", s.getDUT)
	r.Handle(breeze.POST, "/api/v1/runs", s.startRun)
	r.Handle(breeze.GET, "/api/v1/runs", s.listRuns)
	r.Handle(breeze.GET, "/api/v1/runs/:id", s.getRun)
	r.Handle(breeze.GET, "/api/v1/runs/:id/status", s.runStatus)
	r.Handle(breeze.POST, "/api/v1/runs/:id/cancel", s.cancelRun)
	r.Handle(breeze.GET, "/api/v1/results", s.results)
	r.Handle(breeze.GET, "/api/v1/coverage", s.coverage)
	r.Handle(breeze.GET, "/api/v1/frameworks", s.listImplementations(config.KindFramework))
	r.Handle(breeze.GET, "/api/v1/orms", s.listImplementations(config.KindORM))
	return r
}

// Run serves the coordinator on all interfaces until ctx is cancelled.
func (s *Server) Run(ctx context.Context, port int) error { return s.RunOn(ctx, "", port) }

// RunOn serves the coordinator on a specific interface ("" = all interfaces) until ctx is cancelled.
func (s *Server) RunOn(ctx context.Context, host string, port int) error {
	pool := breeze.NewEventLoopWorkerPool(runtime.NumCPU())
	srv := breeze.New(s.Handler(), pool)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Stop(sctx)
		pool.Shutdown(sctx)
	}()
	return srv.RunOn(host, port, true)
}

func (s *Server) authorized(ctx *breeze.Context) bool {
	if s.Token == "" || ctx.Req == nil {
		return false
	}
	// Breeze lowercases request header names while parsing; GetHeader reads RESPONSE headers.
	raw := ctx.Req.Header["authorization"]
	got := strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

func (s *Server) auth(ctx *breeze.Context) error {
	if ctx.Req != nil && strings.TrimSuffix(ctx.Req.Path, "/") == "/health" {
		return ctx.Next()
	}
	if !s.authorized(ctx) {
		ctx.Status(httpUnauthorized)
		return ctx.JSON(map[string]string{"error": "missing or invalid bearer token"})
	}
	return ctx.Next()
}

const httpUnauthorized = 401

func (s *Server) health(ctx *breeze.Context) error {
	return ctx.JSON(map[string]any{"status": "ok", "mode": "network", "api_version": 1})
}

func (s *Server) status(ctx *breeze.Context) error {
	s.mu.Lock()
	active, dutView := s.active, s.dut.view()
	s.mu.Unlock()
	topology := "local"
	if dutView.URL != "" {
		topology = "remote" // a DUT is registered, but isolation may still be unproven
	}
	if dutView.Isolated {
		topology = "isolated"
	}
	return ctx.JSON(map[string]any{
		"status":          "ok",
		"mode":            "network",
		"topology":        topology,
		"active_run":      active,
		"dut":             dutView,
		"implementations": len(s.Eng.Reg.List("")),
		"data_dir":        s.DataDir,
		"publish_dir":     s.PublishDir,
	})
}

func (s *Server) getDUT(ctx *breeze.Context) error {
	s.mu.Lock()
	view := s.dut.view()
	s.mu.Unlock()
	if view.URL == "" {
		ctx.Status(404)
		return ctx.JSON(map[string]string{"error": "no DUT is registered"})
	}
	return ctx.JSON(view)
}

func (s *Server) registerDUT(ctx *breeze.Context) error {
	var body struct {
		URL              string `json:"url"`
		Token            string `json:"token"`
		ConfirmIsolation bool   `json:"confirm_isolation"`
	}
	if err := ctx.Bind(&body); err != nil {
		return nil // Bind already wrote the 400/422 response
	}
	u, err := url.Parse(strings.TrimSpace(body.URL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		ctx.Status(400)
		return ctx.JSON(map[string]string{"error": "url must be a valid http(s) agent URL"})
	}
	if len(strings.TrimSpace(body.Token)) < 16 {
		ctx.Status(400)
		return ctx.JSON(map[string]string{"error": "token must be a random secret of at least 16 characters"})
	}
	s.mu.Lock()
	if s.active != "" {
		s.mu.Unlock()
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": "a benchmark run is active; register the DUT before or after it"})
	}
	s.mu.Unlock()

	hctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	info, isolated, err := s.probeDUT(hctx, body.URL, body.Token, body.ConfirmIsolation)
	if err != nil {
		ctx.Status(502)
		return ctx.JSON(map[string]string{"error": "cannot reach the DUT agent: " + err.Error()})
	}
	reg := &DUTRegistration{URL: body.URL, Token: body.Token, ConfirmIsolation: body.ConfirmIsolation,
		Host: info.Host, BootID: info.KernelBootID, CPUModel: info.CPUModel, LogicalCPUs: info.LogicalCPUs,
		RAPLAvailable: info.RAPLAvailable, RAPLReason: info.RAPLReason, CgroupV2: info.CgroupV2,
		Isolated: isolated, RegisteredAt: time.Now().UTC()}
	// Commit the registration under the same lock startRun uses, so a run cannot begin between
	// the active-run check and the assignment and then measure against a DUT that changed mid-run.
	s.mu.Lock()
	if s.active != "" {
		s.mu.Unlock()
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": "a benchmark run became active; register the DUT after it"})
	}
	if err := s.saveDUT(reg); err != nil {
		s.mu.Unlock()
		ctx.Status(500)
		return ctx.JSON(map[string]string{"error": "cannot persist the DUT registration: " + err.Error()})
	}
	s.dut = reg
	s.mu.Unlock()
	s.Log.Info("DUT registered", "url", reg.URL, "host", reg.Host, "isolated", reg.Isolated,
		"rapl", reg.RAPLAvailable, "confirm_isolation", reg.ConfirmIsolation)
	ctx.Status(202)
	return ctx.JSON(reg.view())
}

func (s *Server) startRun(ctx *breeze.Context) error {
	var cfg model.RunConfig
	if err := ctx.Bind(&cfg); err != nil {
		return nil
	}
	s.mu.Lock()
	if s.active != "" {
		s.mu.Unlock()
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": "a benchmark run is already active", "active_run": s.active})
	}
	s.mu.Unlock()

	runCfg := s.Eng.Cfg
	// A registration is authoritative; otherwise fall back to the agent configured at startup
	// (BENCH_DUT_AGENT_URL / BENCH_DUT_AGENT_TOKEN), so an env-only setup works without a
	// registration call.
	dutURL, dutToken, confirm := runCfg.DUTAgentURL, runCfg.DUTAgentToken, runCfg.ConfirmPhysicalDUTIsolation
	s.mu.Lock()
	if s.dut != nil {
		dutURL, dutToken, confirm = s.dut.URL, s.dut.Token, s.dut.ConfirmIsolation
	}
	s.mu.Unlock()
	if dutURL != "" {
		// Refuse to start (and silently downgrade to a shared-host estimate) when the DUT agent
		// is unreachable: a network-mode run is requested precisely because the energy number
		// must come from the measured machine.
		hctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		_, _, err := s.probeDUT(hctx, dutURL, dutToken, confirm)
		cancel()
		if err != nil {
			ctx.Status(502)
			return ctx.JSON(map[string]string{"error": "the registered DUT agent is unreachable: " + err.Error()})
		}
		runCfg.DUTAgentURL, runCfg.DUTAgentToken, runCfg.ConfirmPhysicalDUTIsolation = dutURL, dutToken, confirm
		// The SUT containers are created on the DUT through DOCKER_HOST. The agent URL's host is
		// the routable address of that machine, so use it for both the published bind and the
		// address the load generator connects to when the operator did not set them explicitly.
		if u, err := url.Parse(dutURL); err == nil && u.Hostname() != "" {
			if runCfg.SUTHost == "" {
				runCfg.SUTHost = u.Hostname()
			}
			if runCfg.SUTPublishBind == "" {
				runCfg.SUTPublishBind = u.Hostname()
			}
			// PostgreSQL runs on the DUT too. The compose default points at the local service
			// name "postgres"; rewrite the host part so ORM runs and the SQL audit reach the
			// database on the measured machine.
			host := u.Hostname()
			runCfg.DBURL = strings.Replace(runCfg.DBURL, "@postgres:", "@"+host+":", 1)
			runCfg.AppDBURL = strings.Replace(runCfg.AppDBURL, "@postgres:", "@"+host+":", 1)
		}
	}

	ctrl, err := s.newRun(s.ctx, runCfg)
	if err != nil {
		ctx.Status(500)
		return ctx.JSON(map[string]string{"error": "cannot build the benchmark runner: " + err.Error()})
	}
	run, err := ctrl.Start(cfg)
	switch {
	case errors.Is(err, runner.ErrBusy):
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": err.Error()})
	case err != nil:
		ctx.Status(400)
		return ctx.JSON(map[string]string{"error": err.Error()})
	}
	s.mu.Lock()
	s.ctrl, s.active = ctrl, run.ID
	s.mu.Unlock()
	go func() {
		ctrl.Wait()
		s.mu.Lock()
		if s.active == run.ID {
			s.active, s.ctrl = "", nil
		}
		s.mu.Unlock()
	}()
	ctx.Status(202)
	return ctx.JSON(run)
}

func (s *Server) listRuns(ctx *breeze.Context) error {
	list, err := s.Eng.St.List()
	if err != nil {
		ctx.Status(500)
		return ctx.JSON(map[string]string{"error": err.Error()})
	}
	s.mu.Lock()
	active := s.active
	s.mu.Unlock()
	return ctx.JSON(map[string]any{"runs": list, "active_run": active})
}

func (s *Server) loadRun(ctx *breeze.Context) (*model.Run, bool) {
	run, err := s.Eng.St.Get(ctx.Param("id"))
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		ctx.Status(404)
		_ = ctx.JSON(map[string]string{"error": "run not found"})
		return nil, false
	}
	if err != nil {
		ctx.Status(400)
		_ = ctx.JSON(map[string]string{"error": err.Error()})
		return nil, false
	}
	return run, true
}

func (s *Server) getRun(ctx *breeze.Context) error {
	run, ok := s.loadRun(ctx)
	if !ok {
		return nil
	}
	return ctx.JSON(run)
}

func (s *Server) runStatus(ctx *breeze.Context) error {
	run, ok := s.loadRun(ctx)
	if !ok {
		return nil
	}
	return ctx.JSON(map[string]any{"id": run.ID, "status": run.Status, "error": run.Error,
		"progress": run.Progress, "started_at": run.StartedAt, "finished_at": run.FinishedAt})
}

func (s *Server) cancelRun(ctx *breeze.Context) error {
	s.mu.Lock()
	ctrl := s.ctrl
	s.mu.Unlock()
	if ctrl == nil {
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": "no active run"})
	}
	if err := ctrl.Cancel(ctx.Param("id")); err != nil {
		ctx.Status(409)
		return ctx.JSON(map[string]string{"error": err.Error()})
	}
	ctx.Status(202)
	return ctx.JSON(map[string]string{"status": "canceling"})
}

func (s *Server) results(ctx *breeze.Context) error {
	path := filepath.Join(s.PublishDir, "results.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		ctx.Status(404)
		return ctx.JSON(map[string]string{"error": "no results have been published yet"})
	}
	if err != nil {
		ctx.Status(500)
		return ctx.JSON(map[string]string{"error": err.Error()})
	}
	return ctx.JSON(json.RawMessage(data))
}

func (s *Server) coverage(ctx *breeze.Context) error {
	kind := ctx.Query("kind")
	id := ctx.Query("id")
	connections := []int{128, 256, 512}
	if v := ctx.Query("connections"); v != "" {
		connections = connections[:0]
		for _, p := range strings.Split(v, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				ctx.Status(400)
				return ctx.JSON(map[string]string{"error": "connections must be a comma-separated list of integers"})
			}
			connections = append(connections, n)
		}
	}
	rateStart, rateEnd := 100, 5000
	if v, err := strconv.Atoi(ctx.Query("rate_ramp_start")); err == nil && v > 0 {
		rateStart = v
	}
	if v, err := strconv.Atoi(ctx.Query("rate_ramp_end")); err == nil && v > 0 {
		rateEnd = v
	}
	ormConcurrency := 10
	if v, err := strconv.Atoi(ctx.Query("orm_concurrency")); err == nil && v > 0 {
		ormConcurrency = v
	}
	cov, err := runner.InspectCoverage(s.Eng.St, s.Eng.Reg, kind, id, connections, rateStart, rateEnd, ormConcurrency)
	if err != nil {
		ctx.Status(400)
		return ctx.JSON(map[string]string{"error": err.Error()})
	}
	return ctx.JSON(map[string]any{"coverage": cov})
}

func (s *Server) listImplementations(kind string) breeze.HandlerFunc {
	return func(ctx *breeze.Context) error {
		out := []map[string]any{}
		for _, i := range s.Eng.Reg.List(kind) {
			out = append(out, map[string]any{"id": i.ID, "name": i.Manifest.Name, "language": i.Language,
				"version": i.Manifest.Version, "path": i.Path})
		}
		return ctx.JSON(map[string]any{"implementations": out})
	}
}
