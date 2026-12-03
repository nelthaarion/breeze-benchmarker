// Package runner orchestrates benchmark runs. It does not depend on the HTTP API: the API only
// starts runs through Manager and reads results from the store.
//
// Per suite the run has two phases. Phase A measures closed-loop capacity independently for each
// implementation. Phase B then applies the same configured linear offered-rate ramp to every
// implementation and connection count, with the configured number of complete repetitions. One
// invocation returns all latency percentiles; the measured-round histograms are merged for pooled
// percentiles. ORM runs use the dedicated direct Store driver and never invoke Zrk.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"benchplatform/internal/config"
	"benchplatform/internal/dut"
	"benchplatform/internal/energy"
	"benchplatform/internal/lint"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/probe"
	"benchplatform/internal/spec"
	"benchplatform/internal/sqlaudit"
	"benchplatform/internal/stage"
	"benchplatform/internal/store"
	"benchplatform/internal/sysmetrics"
)

type Runner struct {
	P   platform.Config
	D   *sysmetrics.Docker
	Reg *config.Registry
	St  *store.Store

	// DUT is the measurement source of the device under test. In the isolated topology it is a
	// client of the agent running on the other machine; otherwise it reads this machine, and every
	// energy result it produces is marked `shared_host_estimate` because Zrk runs here too.
	DUT         dut.Source
	DUTInfo     dut.HostInfo
	LoadgenHost string // identity of the machine that generates load
	MeterName   string // external AC power meter, "" when none is attached

	DB       *sqlaudit.DB
	Canon    *sqlaudit.File // canonical SQL; nil if it could not be prepared
	CanonErr string
	Log      *slog.Logger
	dbCont   string // PostgreSQL container id, looked up once (its CPU time is a diagnostic for ORM runs)
}

// energyAvailable reports whether hardware energy counters can be read on the DUT.
func (r *Runner) energyAvailable() bool { return r.DUT != nil && r.DUTInfo.RAPLAvailable }

// energyReason explains why energy is unavailable ("" when it is available).
func (r *Runner) energyReason() string {
	switch {
	case r.DUT == nil:
		return "no device-under-test measurement source is configured"
	case !r.DUTInfo.RAPLAvailable:
		return r.DUTInfo.RAPLReason
	default:
		return ""
	}
}

// isolated reports whether the load generator runs on a different machine than the one measured.
func (r *Runner) isolated() bool { return r.DUT != nil && r.DUT.Isolated() }

// measuredSeconds is the length of one measured window.
//
// The configured rate ramp is the measured comparison, and energy needs a longer window
// than latency does: the counters are coarse and the idle baseline has to be re-established around
// every workload. So when energy is being collected, rate-ramp runs use the energy window length.
// Capacity runs keep the normal duration: finding the throughput ceiling is a different question and
// a separate energy category.
func (r *Runner) measuredSeconds(cfg model.RunConfig, rate int) int {
	if rate > 0 && r.energyAvailable() {
		return cfg.EnergyDuration()
	}
	return cfg.DurationSec
}

// rampRounds is how many repetitions each rate-ramp scenario gets. Keep the configured
// repetitions: every invocation already returns the complete latency summary, so latency is
// collected from these same rounds rather than by running separate P50/P90/P99 benchmarks.
func (r *Runner) rampRounds(cfg model.RunConfig) int {
	if r.energyAvailable() {
		return cfg.EnergyRoundCount()
	}
	return cfg.Rounds
}

// bestQuality is the best measurement quality this runner's topology can produce.
func (r *Runner) bestQuality() energy.Quality {
	switch {
	case !r.energyAvailable():
		return energy.QualityUnavailable
	case r.isolated():
		return energy.QualityIsolatedDUT
	default:
		return energy.QualitySharedHost
	}
}

// session is one running container of one implementation.
type session struct {
	run         *model.Run
	impl        *config.Implementation
	ir          *model.IntegrationResult
	suite       string
	cname       string
	addr        string // host:8080
	stats       string // host:9100 (platform-injected runtime counters)
	sqlMode     string
	canon       map[string][]sqlaudit.Canon
	sqlProblems map[string][]string
	dirty       bool // database changed since the last reset
	n           int  // Zrk invocations so far (unique nonces)
	idledAfter  bool // the last invocation ended with a measured idle window: the machine already sat quiet
}

func (s *session) enforce() bool { return s.sqlMode == "enforce" }

// oneShot is used for control-plane requests so they leave no idle connections on the SUT.
var oneShot = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func (r *Runner) save(run *model.Run) {
	if err := r.St.Save(run); err != nil {
		r.Log.Error("saving run", "run", run.ID, "err", err)
	}
}

func getJSON(ctx context.Context, url string, v any) (int, error) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "GET", url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := oneShot.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(v)
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// resolve picks the implementations a run covers.
func (r *Runner) resolve(cfg model.RunConfig) ([]*config.Implementation, error) {
	if err := r.Reg.Scan(); err != nil {
		return nil, err
	}
	var out []*config.Implementation
	for _, kind := range []string{config.KindFramework, config.KindORM} {
		if !contains(cfg.Suites, kind) { // suite names equal kind names
			continue
		}
		want := cfg.Frameworks
		if kind == config.KindORM {
			want = cfg.ORMs
		}
		for _, id := range want {
			if _, ok := r.Reg.Get(kind, id); !ok {
				return nil, fmt.Errorf("unknown or invalid %s %q", kind, id)
			}
		}
		for _, impl := range r.Reg.List(kind) {
			if len(want) > 0 && !contains(want, impl.ID) {
				continue
			}
			if len(cfg.Languages) > 0 && !contains(cfg.Languages, impl.Language) {
				continue
			}
			out = append(out, impl)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no registered implementation matches the request")
	}
	return out, nil
}

func (r *Runner) stagesFor(cfg model.RunConfig, impl *config.Implementation) int {
	eps := len(spec.BySuite(impl.Kind, cfg.Endpoints)) * len(cfg.ConnectionsFor(impl.Kind))
	return 2 + eps*(cfg.CapacityRounds+r.rampRounds(cfg)) // build + audit + capacity + ramp rounds
}

func (r *Runner) newResult(impl *config.Implementation) *model.IntegrationResult {
	return &model.IntegrationResult{Kind: impl.Kind, ID: impl.ID, Language: impl.Language, Name: impl.Manifest.Name,
		Version: impl.Manifest.Version, Website: impl.Manifest.Website, Notes: impl.Manifest.Notes,
		RawSQL: impl.Manifest.RawSQL, Status: "ok", Endpoints: []*model.EndpointResult{}}
}

// built is one implementation after its lint + build step.
type built struct {
	impl   *config.Implementation
	ir     *model.IntegrationResult
	tag    string
	err    error
	reused bool // the stored result is carried over; no audit or capacity run needed
}

// buildAll lints and builds every target, up to BuildParallel at a time. Builds run before the first
// measurement starts, so running them side by side cannot disturb a result; it only shortens the wait.
func (r *Runner) buildAll(ctx context.Context, run *model.Run, targets []*config.Implementation) []*built {
	out := make([]*built, len(targets))
	sem := make(chan struct{}, max(r.P.BuildParallel, 1))
	done := make(chan int, len(targets))
	for i, impl := range targets {
		go func(i int, impl *config.Implementation) {
			sem <- struct{}{}
			defer func() { <-sem; done <- i }()
			b := &built{impl: impl, ir: r.newResult(impl)}
			if err := ctx.Err(); err != nil {
				b.err = err
			} else {
				b.tag, b.err = r.build(ctx, run, impl, b.ir)
			}
			out[i] = b
		}(i, impl)
	}
	for range targets {
		i := <-done
		run.Progress.Done++
		run.Progress.Current = out[i].impl.ID + ": built"
		r.save(run)
	}
	return out
}

// previous returns the stored result of every implementation (empty in full mode).
func (r *Runner) previous(cfg model.RunConfig) (map[string]*model.IntegrationResult, model.RunConfig, *model.Environment) {
	out := map[string]*model.IntegrationResult{}
	if cfg.Mode != model.ModePartial || r.St == nil {
		return out, model.RunConfig{}, nil
	}
	snap, err := r.St.LoadSnapshot()
	if err != nil {
		r.Log.Warn("ignoring unreadable snapshot: everything is measured again", "err", err)
		return out, model.RunConfig{}, nil
	}
	if snap != nil {
		for _, ir := range snap.Integrations {
			if ir != nil {
				out[ir.Kind+"/"+ir.ID] = ir
			}
		}
		return out, snap.Config, snap.Environment
	}
	return out, model.RunConfig{}, nil
}

// Execute runs a benchmark to completion (or until ctx is cancelled), persisting progress.
func (r *Runner) Execute(ctx context.Context, run *model.Run) {
	now := time.Now().UTC()
	run.Status, run.StartedAt = "running", &now
	defer func() {
		fin := time.Now().UTC()
		run.FinishedAt = &fin
		switch {
		case ctx.Err() != nil:
			run.Status = "canceled"
		case run.Error != "":
			run.Status = "failed"
		default:
			run.Status = "completed"
			run.Progress.Done = run.Progress.Total
		}
		run.Progress.Current = ""
		r.save(run)
		if run.Status == "completed" {
			r.publishResults(run)
		}
	}()

	run.Environment = r.collectEnvironment(ctx)
	targets, err := r.resolve(run.Config)
	if err != nil {
		run.Error = err.Error()
		return
	}
	for _, target := range targets {
		if target.Kind != config.KindFramework {
			continue
		}
		if err := r.checkZrk(ctx); err != nil {
			run.Error = err.Error()
			return
		}
		break
	}
	if run.Config.ShuffleOrder == nil || *run.Config.ShuffleOrder {
		// Seeded shuffle: no implementation is always measured first (thermal drift), yet the order is reproducible.
		rng := rand.New(rand.NewSource(run.Config.Seed))
		rng.Shuffle(len(targets), func(i, j int) { targets[i], targets[j] = targets[j], targets[i] })
	}
	for _, t := range targets {
		run.Order = append(run.Order, t.Kind+"/"+t.ID)
		run.Progress.Total += r.stagesFor(run.Config, t)
	}
	r.save(run)

	hasORM := false
	for _, t := range targets {
		hasORM = hasORM || t.Kind == config.KindORM
	}
	if hasORM && r.sqlMode(run.Config) != "off" && r.Canon == nil {
		run.Error = "ORM suite requested but the canonical SQL / PostgreSQL audit is unavailable: " + r.CanonErr +
			" (set sql_audit=off to skip the database audit)"
		return
	}

	// Build everything first: a broken implementation is reported before any long benchmark starts.
	builds := r.buildAll(ctx, run, targets)
	if ctx.Err() != nil {
		return
	}
	prev, previousConfig, previousEnv := r.previous(run.Config)
	var ok []*built
	for _, b := range builds {
		started := time.Now().UTC()
		b.ir.MeasuredRun, b.ir.MeasuredAt = run.ID, &started
		b.ir.EnvSig = run.Environment.Signature(b.impl.Kind == config.KindORM)
		b.ir.EnergySig = run.Environment.EnergySignature()
		if b.err != nil {
			b.ir.Status, b.ir.Error = "failed", b.err.Error()
			run.Progress.Done += r.stagesFor(run.Config, b.impl) - 1
			r.Log.Error("build failed", "impl", b.impl.ID, "err", b.err)
			run.Integrations = append(run.Integrations, b.ir)
			continue
		}
		if old := prev[b.impl.Kind+"/"+b.impl.ID]; reusable(run.Config, b.impl, b.ir, old) {
			if ru := reuseOf(old, run.Config, rampRoundsOf(run.Config, r.energyAvailable())); ru != nil {
				b.ir, b.reused = ru, true
				// the audit and the capacity runs of the kept endpoints are done; the rate-ramp runs are
				// credited as they are kept or repeated
				run.Progress.Done += 1 + len(ru.Endpoints)*run.Config.CapacityRounds
				r.Log.Info("unchanged: keeping stored results", "impl", b.impl.ID, "endpoints_kept", len(ru.Endpoints),
					"endpoints_to_measure", missingCount(ru, run.Config, b.impl), "measured_in", ru.MeasuredRun)
			}
		}
		run.Integrations = append(run.Integrations, b.ir)
		ok = append(ok, b)
	}
	r.save(run)

	for _, suite := range []string{model.SuiteFramework, model.SuiteORM} {
		if !contains(run.Config.Suites, suite) {
			continue
		}
		var group []*built
		for _, b := range ok {
			if b.impl.Kind == suite {
				group = append(group, b)
			}
		}
		// phase A: audits + capacity (carried-over results already have both)
		for _, b := range group {
			if ctx.Err() != nil {
				return
			}
			if b.reused && missingCount(b.ir, run.Config, b.impl) == 0 {
				continue
			}
			if !b.reused {
				t := time.Now().UTC()
				b.ir.MeasuredAt = &t
			}
			err := r.withSession(ctx, run, b.impl, b.ir, b.tag, func(ctx context.Context, s *session) { r.phaseA(ctx, s) })
			if errors.Is(err, errSUTLifecycle) {
				b.ir.Status, b.ir.Error = "failed", err.Error()
				run.Error = err.Error()
				r.Log.Error("benchmark stopped: container lifecycle not confirmed", "impl", b.impl.ID, "err", err)
				return
			}
			if err != nil && ctx.Err() == nil {
				b.ir.Status, b.ir.Error = "failed", err.Error()
				r.Log.Error("phase A failed", "impl", b.impl.ID, "err", err)
			}
			r.save(run)
		}
		// The configured rate ramp is part of the comparison, not a moving side effect of a
		// filtered run. When compatible saved suite capacities exist, keep those reference rates
		// stable and benchmark only the selected target(s) against them. Otherwise a faster/slower
		// single target would silently change the load of every retained implementation. For an
		// endpoint/connection pair with no saved reference, fall back to the current run's capacity.
		var currentResults []*model.IntegrationResult
		for _, b := range group {
			currentResults = append(currentResults, b.ir)
		}
		filtered := len(run.Config.Languages) > 0 ||
			(suite == config.KindFramework && len(run.Config.Frameworks) > 0) ||
			(suite == config.KindORM && len(run.Config.ORMs) > 0)
		refs := map[string]float64{}
		if filtered {
			var compatiblePrevious []*model.IntegrationResult
			settingsMatch := settingsSignature(previousConfig, r.sqlMode(previousConfig), suite) ==
				settingsSignature(run.Config, r.sqlMode(run.Config), suite)
			for _, old := range prev {
				if old == nil || old.Kind != suite || old.Status != "ok" || old.Fingerprint == "" || !settingsMatch {
					continue
				}
				if !model.PerformanceCompatible(old.EnvSig, previousEnv, run.Environment, old.Kind == config.KindORM) {
					continue
				}
				compatiblePrevious = append(compatiblePrevious, old)
			}
			refs = references(compatiblePrevious)
		}
		for key, rate := range references(currentResults) {
			if _, exists := refs[key]; !exists {
				refs[key] = rate
			}
		}
		// phase B: one linear rate ramp per endpoint/connection, repeated by configured rounds
		for _, b := range group {
			if ctx.Err() != nil {
				return
			}
			if b.ir.Status != "ok" {
				continue
			}
			if b.reused && !needsPhaseB(run.Config, b.ir, refs, rampRoundsOf(run.Config, r.energyAvailable())) {
				run.Progress.Done += len(b.ir.Endpoints) * r.rampRounds(run.Config)
				continue
			}
			err := r.withSession(ctx, run, b.impl, b.ir, b.tag, func(ctx context.Context, s *session) { r.phaseB(ctx, s, refs) })
			if errors.Is(err, errSUTLifecycle) {
				b.ir.Status, b.ir.Error = "failed", err.Error()
				run.Error = err.Error()
				r.Log.Error("benchmark stopped: container lifecycle not confirmed", "impl", b.impl.ID, "err", err)
				return
			}
			if err != nil && ctx.Err() == nil {
				b.ir.Status, b.ir.Error = "failed", err.Error()
				r.Log.Error("phase B failed", "impl", b.impl.ID, "err", err)
			}
			r.save(run)
		}
	}
}

func (r *Runner) sqlMode(cfg model.RunConfig) string {
	if cfg.SQLAudit != "" {
		return cfg.SQLAudit
	}
	return r.P.SQLAudit
}

// build lints the source, stages the kit + contributor files, builds the image and reads the facts
// (runtime, dependency versions) that the image itself reports. It also computes the fingerprint
// that decides, in partial mode, whether a stored result is still valid.
func (r *Runner) build(ctx context.Context, run *model.Run, impl *config.Implementation, ir *model.IntegrationResult) (string, error) {
	lr := lint.Check(impl.Kit, impl.Path)
	ir.Lint = &lr
	if !lr.OK {
		return "", fmt.Errorf("lint failed: %s", strings.Join(lr.Violations, "; "))
	}
	st, err := stage.Stage(impl, r.P.QueriesPath)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(st.Dir)
	ir.SourceSHA256 = st.SourceSHA256
	tag := "bench-" + impl.Kind + "-" + impl.ID
	if err := r.D.Build(ctx, tag, st.Dir, st.Dockerfile); err != nil {
		return "", err
	}
	ir.ImageID = r.D.ImageID(ctx, tag)
	ir.Runtime, _ = r.D.ReadImageFile(ctx, tag, "/etc/bench/runtime.txt")
	deps, _ := r.D.ReadImageFile(ctx, tag, "/etc/bench/deps.txt")
	if len(deps) > 6000 {
		deps = deps[:6000] + "\n…"
	}
	ir.Dependencies = deps

	orm := impl.Kind == config.KindORM
	ir.EnvSig = run.Environment.Signature(orm)
	ir.EnergySig = run.Environment.EnergySignature()
	parts := []string{strconv.Itoa(methodVersionOf(impl.Kind)), impl.Kind, impl.ID, st.CodeSHA256, st.KitSHA256, ir.Runtime, deps, ir.EnvSig, ir.EnergySig,
		settingsSignature(run.Config, r.sqlMode(run.Config), impl.Kind)}
	if orm {
		// the canonical SQL and the database scripts (schema, seed, reset) shape every ORM number
		parts = append(parts, st.QueriesSHA256, stage.HashTree(filepath.Dir(r.P.ResetSQL)))
	}
	ir.Fingerprint = fingerprint(parts...)
	return tag, nil
}

func (r *Runner) resetDB(ctx context.Context, scratchRows int) error {
	started := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, "psql", r.P.DBURL, "-X", "-q", "-v", "ON_ERROR_STOP=1",
		"-v", "scratch_rows="+strconv.Itoa(scratchRows), "-f", r.P.ResetSQL)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("database reset failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if d := time.Since(started); d > 10*time.Second {
		r.Log.Info("slow database reset", "took", d.Round(time.Second).String(), "scratch_rows", scratchRows)
	}
	return nil
}

var errSUTLifecycle = errors.New("benchmark container lifecycle")

// withSession starts a fresh sandboxed container (cold caches, empty pools), waits until it
// answers, supervises it, runs fn and always removes the container.
func (r *Runner) withSession(ctx context.Context, run *model.Run, impl *config.Implementation, ir *model.IntegrationResult,
	tag string, fn func(context.Context, *session)) (sessionErr error) {
	cname := "bench-" + impl.Kind + "-" + impl.ID
	checkCtx, cancelCheck := context.WithTimeout(ctx, 30*time.Second)
	ids, err := r.D.SUTs(checkCtx)
	cancelCheck()
	if err != nil {
		return fmt.Errorf("%w: cannot check for previous containers: %v", errSUTLifecycle, err)
	}
	if len(ids) > 0 {
		return fmt.Errorf("%w: refusing to start %s while benchmark containers remain on %s: %v", errSUTLifecycle, cname, r.D.Network, ids)
	}

	env := map[string]string{"PORT": "8080"}
	if impl.Kind == config.KindORM {
		if err := r.resetDB(ctx, 0); err != nil {
			return err
		}
		env["DATABASE_URL"] = r.P.AppDBURL
		env["DB_POOL_SIZE"] = strconv.Itoa(r.P.DBPoolSize)
	} // framework containers never receive database settings

	run.Progress.Current = impl.ID + ": starting container"
	r.save(run)
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := r.D.RemoveSUT(cleanupCtx, cname); err != nil {
			sessionErr = errors.Join(sessionErr, fmt.Errorf("%w: could not remove %s: %v", errSUTLifecycle, cname, err))
		}
	}()
	// Let Docker finish creating the container before cleanup, even on cancellation.
	startCtx, cancelStart := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancelStart()
	if err := r.D.Run(startCtx, cname, tag, env); err != nil {
		if startCtx.Err() != nil {
			return fmt.Errorf("%w: startup timed out for %s: %v", errSUTLifecycle, cname, err)
		}
		return err
	}

	// Same-host topology: reach the SUT by its container name on the shared internal network.
	// Isolated topology: the container was created on the device under test, so it is reached at
	// that machine's address on the ports the runner asked Docker to publish there.
	host := cname
	if r.P.SUTHost != "" {
		host = r.P.SUTHost
	}
	s := &session{run: run, impl: impl, ir: ir, suite: impl.Kind, cname: cname, addr: host + ":8080", stats: host + ":9100",
		sqlMode: r.sqlMode(run.Config), sqlProblems: map[string][]string{}, canon: map[string][]sqlaudit.Canon{}}
	if r.Canon != nil {
		s.canon = r.Canon.Endpoints
	}
	if err := r.waitReady(ctx, s, 120*time.Second); err != nil {
		return err
	}
	sctx, cancel := context.WithCancelCause(ctx)
	watchDone := make(chan struct{})
	defer func() {
		cancel(nil)
		<-watchDone
	}()
	go func() {
		defer close(watchDone)
		r.watchdog(sctx, cname, cancel)
	}()
	fn(sctx, s)
	if ctx.Err() == nil && sctx.Err() != nil {
		return context.Cause(sctx)
	}
	return nil
}

func (r *Runner) waitReady(ctx context.Context, s *session, timeout time.Duration) error {
	path := "/plaintext" // the framework contract's own route: no extra health endpoint exists
	if s.suite == model.SuiteORM {
		path = "/orm/single?id=1"
	}
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := probe.New(s.addr)
		c.Timeout = 2 * time.Second
		resp, err := c.Do(spec.Request{Method: "GET", Path: path})
		c.Close()
		if err == nil && resp.Status == 200 {
			return nil
		}
		if running, rerr := r.D.Running(ctx, s.cname); rerr == nil && !running {
			return fmt.Errorf("container exited during startup:\n%s", r.D.Logs(ctx, s.cname, 40))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("GET %s not answering 200 after %s\n%s", path, timeout, r.D.Logs(ctx, s.cname, 40))
		}
		sleepCtx(ctx, 300*time.Millisecond)
	}
}

func (r *Runner) watchdog(ctx context.Context, cname string, cancel context.CancelCauseFunc) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if running, err := r.D.Running(ctx, cname); err == nil && !running {
				cancel(fmt.Errorf("container exited unexpectedly (crash or OOM kill):\n%s", r.D.Logs(ctx, cname, 40)))
				return
			}
		}
	}
}

// idlePower is the PREFLIGHT idle reading taken once during the audit. Since methodology v3 it is
// only a sanity check that the counters work and that the machine is quiet: every measured window
// gets its own paired baseline (see baselineAround).
func (r *Runner) idlePower(ctx context.Context, s *session, d time.Duration) model.Metric {
	if !r.energyAvailable() {
		return model.Unavailable(model.MPower, r.energyReason())
	}
	w, err := dut.MeasureIdle(ctx, r.DUT, d, r.targetsOf(ctx, s), "preflight")
	if err != nil {
		return model.Unavailable(model.MPower, "idle preflight failed: "+err.Error())
	}
	return model.Measured(model.MPower, w.PowerW(),
		"preflight idle reading of the DUT CPU packages with the service up and unloaded (not the baseline any figure is computed against)")
}

// targetsOf names the containers whose cgroups the DUT should read for this session.
func (r *Runner) targetsOf(ctx context.Context, s *session) dut.Targets {
	t := dut.Targets{SUT: s.cname}
	if s.suite == model.SuiteORM {
		t.DB = r.dbContainer(ctx)
	}
	return t
}

// baselineAround measures the paired idle baseline of one workload.
//
// The sequence the methodology requires is: the SUT and its dependencies are already up, warm-up has
// finished, then idle windows are measured immediately BEFORE the workload and immediately AFTER it.
// Nothing is stopped in between - the service stays running and warm, which is what makes the
// subtraction meaningful. `before` is passed back in so the two sides can be combined.
func (r *Runner) measureIdleWindows(ctx context.Context, s *session, when string) []energy.IdleWindow {
	if !r.energyAvailable() {
		return nil
	}
	cfg := s.run.Config
	n, sec := cfg.IdleWindows, cfg.IdleWindowSec
	if n <= 0 {
		n = 2
	}
	if sec <= 0 {
		sec = 8
	}
	// Let the transient after the warm-up (or after the load) decay before the first window.
	sleepCtx(ctx, time.Second)
	windows, err := dut.MeasureIdleSeries(ctx, r.DUT, n, time.Duration(sec)*time.Second, r.targetsOf(ctx, s), when)
	if err != nil && ctx.Err() == nil {
		r.Log.Warn("idle baseline window failed", "impl", s.impl.ID, "when", when, "err", err)
	}
	return windows
}

// audit verifies the implementation before a single benchmark request is sent.
func (r *Runner) audit(ctx context.Context, s *session, eps []spec.Endpoint) {
	cfg := s.run.Config
	a := &model.AuditResult{Ready: true, Conformance: map[string]*model.Conformance{}}
	if s.suite == model.SuiteORM {
		a.SQL = map[string]*model.SQLAudit{}
	}
	s.ir.Audit = a
	s.run.Progress.Current = s.impl.ID + ": integrity audit"
	r.save(s.run)

	c := probe.New(s.addr)
	defer c.Close()
	gen := spec.NewGen(cfg.Seed*31+7, spec.Params{PayloadValues: cfg.PayloadValues}, "a"+s.run.ID)
	a.UnknownRoutes = probe.UnknownRoutes(c, s.suite, gen)

	for _, ep := range eps {
		if ctx.Err() != nil {
			return
		}
		if s.suite == model.SuiteORM && (ep.Mutating || s.dirty) {
			scratch := 0
			if ep.ID == "orm_delete" {
				scratch = cfg.AuditCases + 50
			}
			if err := r.resetDB(ctx, scratch); err != nil {
				a.Conformance[ep.ID] = &model.Conformance{Cases: 0, Examples: []string{err.Error()}}
				continue
			}
			s.dirty = false
		}
		next := 0
		gen.DeleteID = func() int { next++; return next }
		var before []sqlaudit.Stmt
		audit := s.suite == model.SuiteORM && s.sqlMode != "off" && r.DB != nil
		if audit {
			before, _ = r.DB.Snapshot(ctx)
		}
		conf := probe.Conform(c, ep, gen, cfg.AuditCases)
		a.Conformance[ep.ID] = &conf
		if ep.Mutating {
			s.dirty = true
		}
		if audit {
			after, err := r.DB.Snapshot(ctx)
			sa := model.SQLAudit{Mode: s.sqlMode}
			if err != nil {
				sa.Problems = []string{"could not read pg_stat_statements: " + err.Error()}
			} else {
				r.DB.Refresh(ctx, s.canon[ep.ID])
				res, _ := r.DB.Check(ctx, s.canon[ep.ID], sqlaudit.Diff(before, after), float64(cfg.AuditCases), 0)
				sa.OK, sa.Problems, sa.Observed = res.OK, res.Problems, res.Observed
			}
			a.SQL[ep.ID] = &sa
		}
	}
	a.IdlePower = r.idlePower(ctx, s, 6*time.Second) // preflight only; the real baselines are measured around every workload
	s.run.Progress.Done++
	r.save(s.run)
}

// verdict returns why an endpoint may not be measured ("" = it may).
func verdict(s *session, epID string) string {
	a := s.ir.Audit
	switch {
	case a == nil:
		return "not audited"
	case !a.UnknownRoutes.OK:
		return "serves routes outside the contract: " + a.UnknownRoutes.Detail
	}
	if c := a.Conformance[epID]; c == nil || !c.OK {
		detail := "not checked"
		if c != nil && len(c.Examples) > 0 {
			detail = fmt.Sprintf("%d of %d randomised cases wrong, e.g. %s", c.Failures, c.Cases, c.Examples[0])
		}
		return "conformance failed: " + detail
	}
	if sa := a.SQL[epID]; sa != nil && !sa.OK && s.enforce() {
		return "SQL audit failed: " + strings.Join(sa.Problems, "; ")
	}
	return ""
}

func (r *Runner) phaseA(ctx context.Context, s *session) {
	cfg := s.run.Config
	eps := spec.BySuite(s.suite, cfg.Endpoints)
	if !s.ir.Reused { // a carried-over implementation keeps its audit: identical code audits identically
		r.audit(ctx, s, eps)
	}
	cooldown := time.Duration(*cfg.CooldownSec) * time.Second
	perEndpoint := cfg.CapacityRounds + r.rampRounds(cfg)
	for _, ep := range eps {
		for _, conns := range cfg.ConnectionsFor(s.suite) {
			if findEndpoint(s.ir, ep.ID, conns) != nil {
				continue // finished in an earlier run
			}
			er := &model.EndpointResult{Endpoint: ep.ID, Method: ep.Method, Path: ep.Path, Connections: conns,
				Threads: cfg.Threads, Valid: true, Levels: []*model.LevelResult{}}
			if s.suite == model.SuiteORM {
				er.Method = "DIRECT"
				er.Path = "Store." + strings.TrimPrefix(ep.ID, "orm_")
				er.Threads = 0
			}
			s.ir.Endpoints = append(s.ir.Endpoints, er)
			if why := verdict(s, ep.ID); why != "" {
				er.Valid, er.InvalidReason = false, why
				s.run.Progress.Done += perEndpoint
				continue
			}
			if ctx.Err() != nil {
				return
			}
			var rounds []model.RoundResult
			for i := 1; i <= cfg.CapacityRounds && ctx.Err() == nil; i++ {
				s.run.Progress.Current = fmt.Sprintf("%s: %s closed-loop capacity @ c=%d (%d/%d)", s.impl.ID, ep.ID, conns, i, cfg.CapacityRounds)
				r.save(s.run)
				rr, err := r.invoke(ctx, s, ep, conns, 0, 0) // both rate endpoints zero select Zrk --closed
				s.run.Progress.Done++
				if err != nil {
					er.Valid, er.InvalidReason = false, err.Error()
					break
				}
				rr.Round = i
				rounds = append(rounds, rr)
				if rr.Probes.Failed > 0 {
					break
				}
				// The paired idle baseline measured right after the load IS a cooldown: the
				// machine has already sat quiet for the whole baseline, so the fixed cooldown
				// would only add dead time on top of it.
				if !s.idledAfter {
					sleepCtx(ctx, cooldown)
				}
			}
			if len(rounds) > 0 {
				er.Levels = append(er.Levels, levelOf("capacity", 0, 0, rounds))
			}
			judge(er, cfg, s.sqlProblems[ep.ID], s.enforce())
			r.save(s.run)
		}
	}
}

// references returns, per endpoint|connections, the capacity of the slowest valid implementation.
func references(irs []*model.IntegrationResult) map[string]float64 {
	ref := map[string]float64{}
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		for _, er := range ir.Endpoints {
			if er == nil || !er.Valid {
				continue
			}
			var capacity *model.LevelResult
			for _, level := range er.Levels {
				if level != nil && level.Kind == "capacity" {
					capacity = level
					break
				}
			}
			if capacity == nil {
				continue
			}
			c := median(capacity, model.MThroughput)
			if c <= 0 {
				continue
			}
			k := er.Endpoint + "|" + strconv.Itoa(er.Connections)
			if cur, ok := ref[k]; !ok || c < cur {
				ref[k] = c
			}
		}
	}
	return ref
}

func (r *Runner) phaseB(ctx context.Context, s *session, refs map[string]float64) {
	cfg := s.run.Config
	cooldown := time.Duration(*cfg.CooldownSec) * time.Second
	// Drop endpoints that are not in the current contract before measuring. They can only come
	// from an old stored result; a removed route has no generator, no audit and no comparable
	// meaning, so carrying it into a new run would produce a bogus measurement.
	kept := s.ir.Endpoints[:0]
	for _, er := range s.ir.Endpoints {
		if _, ok := epByID(er.Endpoint); ok {
			kept = append(kept, er)
		} else {
			r.Log.Warn("dropping endpoint that is no longer in the contract", "impl", s.impl.ID, "endpoint", er.Endpoint)
		}
	}
	s.ir.Endpoints = kept
	for _, er := range s.ir.Endpoints {
		if !er.Valid {
			continue
		}
		ep, _ := epByID(er.Endpoint)
		// Capacity remains a prerequisite: it proves the endpoint passed the capacity phase.
		// The measured ramp itself is identical across implementations and no longer depends
		// on a reference-capacity fraction.
		if refs[er.Endpoint+"|"+strconv.Itoa(er.Connections)] <= 0 {
			er.Valid, er.InvalidReason = false, errNoCapacity.Error()
			continue
		}
		if s.ir.Reused {
			if rampMatches(er, cfg.RateRampStart, cfg.RateRampEnd, r.rampRounds(cfg)) {
				s.run.Progress.Done += r.rampRounds(cfg)
				continue
			}
			er.Levels = capacityOnly(er.Levels)
		}
		rounds := r.rampRounds(cfg)
		var measured []model.RoundResult
		for i := 1; i <= rounds && ctx.Err() == nil && er.Valid; i++ {
			s.run.Progress.Current = fmt.Sprintf("%s: %s @ %d→%d ops/s rate ramp (c=%d) round %d/%d",
				s.impl.ID, er.Endpoint, cfg.RateRampStart, cfg.RateRampEnd, er.Connections, i, rounds)
			r.save(s.run)
			rr, err := r.invoke(ctx, s, ep, er.Connections, cfg.RateRampStart, cfg.RateRampEnd)
			s.run.Progress.Done++
			if err != nil {
				er.Valid, er.InvalidReason = false, err.Error()
				break
			}
			rr.Round = i
			measured = append(measured, rr)
			if rr.Probes.Failed > 0 {
				break
			}
			// The paired idle baseline measured right after the load IS a cooldown: the
			// machine has already sat quiet for the whole baseline, so the fixed cooldown
			// would only add dead time on top of it.
			if !s.idledAfter {
				sleepCtx(ctx, cooldown)
			}
		}
		if len(measured) > 0 {
			avgRate := float64(cfg.RateRampStart+cfg.RateRampEnd) / 2
			l := levelOf("ramp", 0, avgRate, measured)
			l.RateRampStart, l.RateRampEnd = cfg.RateRampStart, cfg.RateRampEnd
			er.Levels = append(er.Levels, l)
		}
		if len(measured) != rounds && er.Valid {
			er.Valid = false
			er.InvalidReason = fmt.Sprintf("rate ramp incomplete: completed %d of %d rounds", len(measured), rounds)
		}
		judge(er, cfg, s.sqlProblems[er.Endpoint], s.enforce())
		r.save(s.run)
	}
}

func epByID(id string) (spec.Endpoint, bool) {
	for _, e := range spec.Catalog() {
		if e.ID == id {
			return e, true
		}
	}
	return spec.Endpoint{}, false
}

func (r *Runner) checkZrk(ctx context.Context) error {
	path, err := exec.LookPath(r.P.ZrkBin)
	if err != nil {
		return fmt.Errorf("framework load generator unavailable: %w", err)
	}
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("Zrk --version: %w: %s", err, out)
	}
	data, err := os.ReadFile(r.P.ZrkVersionFile)
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(data))
	if version != platform.RequiredZrkVersion || !strings.Contains(string(out), version) {
		return fmt.Errorf("Zrk version mismatch: require %s, file %q, binary %q", platform.RequiredZrkVersion, version, out)
	}
	return nil
}
