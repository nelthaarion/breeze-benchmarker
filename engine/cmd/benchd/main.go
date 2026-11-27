// benchd is the benchmark engine: implementation discovery, benchmark execution (Zrk), integrity
// audits, result storage and publishing, in one binary with a few commands:
//
//	benchd run [flags]    one-shot benchmark run, then exit (no network listener at all)
//	benchd serve          the HTTP API (needs BENCH_API_TOKEN); meant for 127.0.0.1 only
//	benchd export         rewrite results.json from the stored results
//	benchd validate ...   static anti-cheat rules for one implementation (CI)
//	benchd energycheck    self-test of the energy attribution (native Linux with RAPL, host otherwise idle)
//
// The dashboard needs none of these: it only reads the results.json that a completed run publishes.
// Benchmark execution lives in internal/runner and has no dependency on the API layer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"benchplatform/internal/api"
	"benchplatform/internal/config"
	"benchplatform/internal/energycheck"
	"benchplatform/internal/lint"
	"benchplatform/internal/model"
	"benchplatform/internal/platform"
	"benchplatform/internal/runner"
	"benchplatform/internal/sqlaudit"
	"benchplatform/internal/store"
	"benchplatform/internal/sysmetrics"
)

const usageText = `benchd - benchmark engine

usage:
  benchd run [flags]       run a benchmark once and exit
  benchd serve             start the HTTP API (BENCH_API_TOKEN is required, at least 16 characters)
  benchd export            rewrite results.json from the stored results
  benchd plan              inspect saved endpoint coverage before a partial/single run
  benchd validate -kind framework|orm -language go -dir name
  benchd validate -all     check one / every implementation against the static anti-cheat rules
  benchd energycheck       self-test of the energy attribution: -seconds 8 -max-threads N (native Linux with RAPL,
                           run as root, host otherwise idle; exit 0 = all checks passed, 1 = some did not, 2 = cannot run)

run flags:
  -mode partial|full       partial (default) measures only what changed; full measures everything
  -suites framework,orm    -frameworks go-gin,...   -orms go-gorm,...   -languages go,node   -endpoints json,query
  -connections 128,256,512  -threads N   -duration SECONDS   -rounds N   -capacity-rounds N
  -load-levels 0.5,0.9     -cooldown SECONDS   -probe-rate N   -audit-cases N   -sql-audit enforce|report|off
  -seed N                  -config FILE.json (a run configuration; flags override it)
  -no-publish              keep the results with the run, but do not update results.json
  -require-valid           exit non-zero unless every selected implementation passes every check
`

// engine bundles what every command needs.
type engine struct {
	cfg platform.Config
	log *slog.Logger
	st  *store.Store
	reg *config.Registry
	rn  *runner.Runner  // nil unless the command executes benchmarks
	mgr *runner.Manager // nil unless the command executes benchmarks
}

// newEngine opens the data directory and discovers implementations. With withRunner it also connects
// to Docker, fingerprints the canonical SQL through PostgreSQL and prepares the runner.
func newEngine(ctx context.Context, log *slog.Logger, withRunner bool) (*engine, error) {
	cfg := platform.FromEnv()
	st, err := store.New(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("cannot open data dir: %w", err)
	}
	reg := config.NewRegistry(cfg.FrameworksDir, cfg.ORMsDir)
	_ = reg.Scan()
	for _, i := range reg.List("") {
		log.Info("registered", "kind", i.Kind, "id", i.ID, "name", i.Manifest.Name)
	}
	for _, inv := range reg.Invalid() {
		log.Warn("rejected", "kind", inv.Kind, "path", inv.Path, "reason", inv.Error)
	}
	e := &engine{cfg: cfg, log: log, st: st, reg: reg}
	if !withRunner {
		return e, nil
	}

	zrkPath, err := exec.LookPath(cfg.ZrkBin)
	if err != nil {
		return nil, fmt.Errorf("Zrk binary not found: %s: %w", cfg.ZrkBin, err)
	}
	versionOutput, err := exec.CommandContext(ctx, zrkPath, "--version").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("cannot execute Zrk --version: %w: %s", err, strings.TrimSpace(string(versionOutput)))
	}
	versionFile, err := os.ReadFile(cfg.ZrkVersionFile)
	if err != nil {
		return nil, fmt.Errorf("cannot read Zrk version file %s: %w", cfg.ZrkVersionFile, err)
	}
	version := strings.TrimSpace(string(versionFile))
	if version != platform.RequiredZrkVersion || !strings.Contains(string(versionOutput), version) {
		return nil, fmt.Errorf("Zrk version mismatch: required %s, version file %q, binary reports %q", platform.RequiredZrkVersion, version, strings.TrimSpace(string(versionOutput)))
	}
	d := sysmetrics.NewDocker(cfg.DockerSock)
	d.Network, d.CPUs, d.Memory, d.CPUSet = cfg.Network, cfg.SUTCPUs, cfg.SUTMemory, cfg.SUTCPUSet
	rapl, reason := sysmetrics.OpenRAPL(cfg.RAPLPath)
	if rapl == nil {
		log.Info("power/energy metrics disabled", "reason", reason)
	}

	rn := &runner.Runner{P: cfg, D: d, Reg: reg, St: st, RAPL: rapl, RAPLReason: reason, Log: log,
		DB: sqlaudit.New(cfg.DBURL, cfg.AppRole)}
	if cfg.SQLAudit != "off" {
		// The canonical SQL is fingerprinted through PostgreSQL itself, so the database must be reachable.
		var perr error
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			f, lerr := sqlaudit.Load(cfg.QueriesPath)
			if lerr != nil {
				perr = lerr
				break
			}
			if perr = rn.DB.CheckServer(ctx); perr == nil {
				if perr = rn.DB.Prepare(ctx, f); perr == nil {
					rn.Canon = f
					break
				}
			}
			time.Sleep(3 * time.Second)
		}
		if rn.Canon == nil {
			rn.CanonErr = "canonical SQL not prepared"
			if perr != nil {
				rn.CanonErr = perr.Error()
			}
			log.Warn("SQL audit unavailable; ORM runs will be refused unless sql_audit=off", "err", rn.CanonErr)
		} else {
			log.Info("canonical SQL fingerprinted", "endpoints", len(rn.Canon.Endpoints))
		}
	}
	e.rn = rn
	e.mgr = runner.NewManager(ctx, rn)
	return e, nil
}

func main() {
	cmd, args := "serve", []string(nil)
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	level := slog.LevelInfo
	if cmd == "validate" || cmd == "export" {
		level = slog.LevelWarn // these print their own result; discovery chatter would only hide it
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	var code int
	switch cmd {
	case "serve":
		code = serve(ctx, log)
	case "run":
		code = runOnce(ctx, log, args)
	case "export":
		code = exportResults(ctx, log)
	case "plan":
		code = planResults(ctx, log, args)
	case "validate":
		code = validate(ctx, log, args)
	case "energycheck":
		code = energyCheck(ctx, args)
	case "help", "-h", "--help":
		fmt.Print(usageText)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usageText)
		code = 2
	}
	stop()
	os.Exit(code)
}

// ---------------------------------------------------------------- energycheck

// energyCheck burns known CPU loads and checks, with the same attribution function the benchmark uses, that zero
// load is billed (almost) nothing, that shares add up, and that a second consumer on the host does not change what
// the first is billed. It needs native Linux with readable RAPL, root, and a host with nothing else busy.
func energyCheck(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("energycheck", flag.ContinueOnError)
	seconds := fs.Int("seconds", 8, "length of every measured window, in seconds")
	maxThreads := fs.Int("max-threads", 0, "most busy threads (default: half of the logical CPUs)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg := platform.FromEnv()
	rapl, reason := sysmetrics.OpenRAPL(cfg.RAPLPath)
	if rapl == nil {
		fmt.Fprintf(os.Stderr, "energycheck: energy cannot be measured here: %s\n", reason)
		return 2
	}
	fmt.Println("energycheck: keep the machine otherwise idle (no benchmark, no browser, no other containers) ...")
	rep, err := energycheck.Run(ctx, rapl, runner.AttributeEnergy, energycheck.Options{
		Seconds: time.Duration(*seconds) * time.Second, MaxThreads: *maxThreads, Out: os.Stdout})
	if err != nil {
		fmt.Fprintln(os.Stderr, "energycheck:", err)
		return 2
	}
	rep.Print(os.Stdout)
	if !rep.Pass() {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------- serve

func serve(ctx context.Context, log *slog.Logger) int {
	if len(os.Getenv("BENCH_API_TOKEN")) < 16 {
		log.Error("refusing to start the API without a strong token: set BENCH_API_TOKEN to a random secret of at least 16 characters, e.g. `openssl rand -hex 24`")
		return 2
	}
	e, err := newEngine(ctx, log, true)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	unlock, err := acquireLock(e.cfg.DataDir)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	defer unlock()
	cleanupCtx, cancelCleanup := context.WithTimeout(ctx, 60*time.Second)
	err = e.rn.D.CleanupStale(cleanupCtx)
	cancelCleanup()
	if err != nil {
		log.Error("cannot clean up stale benchmark containers", "err", err)
		return 1
	}
	_ = e.st.MarkInterrupted()

	srv := &http.Server{Addr: e.cfg.Listen,
		Handler:           (&api.Server{Reg: e.reg, Mgr: e.mgr, St: e.st, Log: log, Token: e.cfg.APIToken}).Handler(),
		ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("benchmark engine API listening (keep it on 127.0.0.1)", "addr", e.cfg.Listen)
	code := 0
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server error", "err", err)
		code = 1
	}
	time.Sleep(2 * time.Second) // let an active run remove its container after cancellation
	return code
}

// ---------------------------------------------------------------- run

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitInts(s string) ([]int, error) {
	var out []int
	for _, p := range splitList(s) {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("%q is not a whole number", p)
		}
		out = append(out, n)
	}
	return out, nil
}

func splitFloats(s string) ([]float64, error) {
	var out []float64
	for _, p := range splitList(s) {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a number", p)
		}
		out = append(out, f)
	}
	return out, nil
}

// parseRunFlags builds the run configuration from -config and the flags (flags win).
func parseRunFlags(args []string) (model.RunConfig, bool, error) {
	var cfg model.RunConfig
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	file := fs.String("config", "", "")
	mode := fs.String("mode", "", "")
	suites := fs.String("suites", "", "")
	frameworks := fs.String("frameworks", "", "")
	orms := fs.String("orms", "", "")
	languages := fs.String("languages", "", "")
	endpoints := fs.String("endpoints", "", "")
	conns := fs.String("connections", "", "")
	threads := fs.Int("threads", 0, "")
	duration := fs.Int("duration", 0, "")
	rounds := fs.Int("rounds", 0, "")
	capRounds := fs.Int("capacity-rounds", 0, "")
	levels := fs.String("load-levels", "", "")
	cooldown := fs.Int("cooldown", 0, "")
	probeRate := fs.Int("probe-rate", 0, "")
	auditCases := fs.Int("audit-cases", 0, "")
	sqlMode := fs.String("sql-audit", "", "")
	seed := fs.Int64("seed", 0, "")
	noPublish := fs.Bool("no-publish", false, "")
	require := fs.Bool("require-valid", false, "")
	if err := fs.Parse(args); err != nil {
		return cfg, false, err
	}
	if *file != "" {
		data, err := os.ReadFile(*file)
		if err != nil {
			return cfg, false, err
		}
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return cfg, false, fmt.Errorf("%s: %w", *file, err)
		}
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["mode"] {
		cfg.Mode = *mode
	}
	if set["suites"] {
		cfg.Suites = splitList(*suites)
	}
	if set["frameworks"] {
		cfg.Frameworks = splitList(*frameworks)
	}
	if set["orms"] {
		cfg.ORMs = splitList(*orms)
	}
	if set["languages"] {
		cfg.Languages = splitList(*languages)
	}
	if set["endpoints"] {
		cfg.Endpoints = splitList(*endpoints)
	}
	if set["connections"] {
		v, err := splitInts(*conns)
		if err != nil {
			return cfg, false, fmt.Errorf("-connections: %w", err)
		}
		cfg.Connections = v
	}
	if set["load-levels"] {
		v, err := splitFloats(*levels)
		if err != nil {
			return cfg, false, fmt.Errorf("-load-levels: %w", err)
		}
		cfg.LoadLevels = v
	}
	if set["threads"] {
		cfg.Threads = *threads
	}
	if set["duration"] {
		cfg.DurationSec = *duration
	}
	if set["rounds"] {
		cfg.Rounds = *rounds
	}
	if set["capacity-rounds"] {
		cfg.CapacityRounds = *capRounds
	}
	if set["cooldown"] {
		v := *cooldown
		cfg.CooldownSec = &v
	}
	if set["probe-rate"] {
		v := *probeRate
		cfg.ProbeRate = &v
	}
	if set["audit-cases"] {
		cfg.AuditCases = *auditCases
	}
	if set["sql-audit"] {
		cfg.SQLAudit = *sqlMode
	}
	if set["seed"] {
		cfg.Seed = *seed
	}
	if set["no-publish"] {
		cfg.NoPublish = *noPublish
	}
	return cfg, *require, nil
}

// problems lists everything that stops an implementation from being fully valid.
func problems(run *model.Run) []string {
	var out []string
	for _, ir := range run.Integrations {
		if ir.Status != "ok" {
			out = append(out, fmt.Sprintf("%s: %s", ir.ID, ir.Error))
			continue
		}
		if ir.Lint != nil && !ir.Lint.OK {
			out = append(out, fmt.Sprintf("%s: static lint failed", ir.ID))
		}
		if ir.Audit == nil || !ir.Audit.UnknownRoutes.OK {
			out = append(out, fmt.Sprintf("%s: serves routes outside the contract", ir.ID))
		}
		if len(ir.Endpoints) == 0 {
			out = append(out, fmt.Sprintf("%s: nothing was measured", ir.ID))
		}
		for _, er := range ir.Endpoints {
			if !er.Valid {
				out = append(out, fmt.Sprintf("%s %s: %s", ir.ID, er.Endpoint, er.InvalidReason))
			}
		}
	}
	return out
}

func printSummary(run *model.Run) {
	measured, reused := run.Measured()
	fmt.Printf("\nrun %s: %s (%d measured, %d unchanged and carried over)\n", run.ID, run.Status, measured, reused)
	if run.Error != "" {
		fmt.Printf("  error: %s\n", run.Error)
	}
	for _, ir := range run.Integrations {
		valid := 0
		for _, er := range ir.Endpoints {
			if er.Valid {
				valid++
			}
		}
		state := "measured"
		if ir.Reused {
			state = "unchanged"
		}
		fmt.Printf("  %-9s %-24s %-7s %-9s %d/%d endpoints valid\n", ir.Kind, ir.ID, ir.Status, state, valid, len(ir.Endpoints))
		if ir.Error != "" {
			fmt.Printf("      error: %s\n", oneLine(ir.Error))
		}
		// why endpoints were excluded, most common reason first
		count := map[string]int{}
		for _, er := range ir.Endpoints {
			if !er.Valid {
				count[oneLine(er.InvalidReason)]++
			}
		}
		var reasons []string
		for r := range count {
			reasons = append(reasons, r)
		}
		sort.Slice(reasons, func(i, j int) bool {
			return count[reasons[i]] > count[reasons[j]] || (count[reasons[i]] == count[reasons[j]] && reasons[i] < reasons[j])
		})
		for i, r := range reasons {
			if i == 3 {
				fmt.Printf("      ... and %d more kind(s) of reason\n", len(reasons)-3)
				break
			}
			fmt.Printf("      %dx %s\n", count[r], r)
		}
	}
}

// oneLine keeps only the first line of a message and bounds its length.
func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 220 {
		s = s[:217] + "..."
	}
	return s
}

// runOnce executes one benchmark run in this process and exits. There is no listener: nothing on the
// network can start, stop or observe it.
func runOnce(ctx context.Context, log *slog.Logger, args []string) int {
	cfg, requireValid, err := parseRunFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n\n%s", err, usageText)
		return 2
	}
	e, err := newEngine(ctx, log, true)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	unlock, err := acquireLock(e.cfg.DataDir)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	defer unlock()
	cleanupCtx, cancelCleanup := context.WithTimeout(ctx, 60*time.Second)
	err = e.rn.D.CleanupStale(cleanupCtx)
	cancelCleanup()
	if err != nil {
		log.Error("cannot clean up stale benchmark containers", "err", err)
		return 1
	}
	_ = e.st.MarkInterrupted()

	run, err := e.mgr.Start(cfg)
	if err != nil {
		log.Error("cannot start the run", "err", err)
		return 1
	}
	log.Info("benchmark started", "run", run.ID, "mode", run.Config.Mode, "threads", run.Config.Threads)

	stopProgress := make(chan struct{})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		last := ""
		for {
			select {
			case <-stopProgress:
				return
			case <-t.C:
				if r, err := e.st.Get(run.ID); err == nil {
					if line := fmt.Sprintf("%d/%d  %s", r.Progress.Done, r.Progress.Total, r.Progress.Current); line != last {
						fmt.Println("progress:", line)
						last = line
					}
				}
			}
		}
	}()
	e.mgr.Wait()
	close(stopProgress)

	final, err := e.st.Get(run.ID)
	if err != nil {
		log.Error("cannot read the finished run", "err", err)
		return 1
	}
	printSummary(final)
	if final.Status != "completed" {
		return 1
	}
	if !cfg.NoPublish {
		path := filepath.Join(e.cfg.PublishDir, "results.json")
		if fi, err := os.Stat(path); err == nil && e.cfg.PublishDir != "" && fi.ModTime().After(final.CreatedAt) {
			fmt.Printf("\nresults published: %s (%d bytes)\n", path, fi.Size())
		} else {
			fmt.Println("\nresults.json was NOT written by this run (a filtered run, or an error: see the log above).")
			fmt.Println("Run `benchd export` to see the reason.")
		}
	}
	if requireValid {
		if ps := problems(final); len(ps) > 0 {
			fmt.Fprintln(os.Stderr, "\nnot valid:")
			for _, p := range ps {
				fmt.Fprintln(os.Stderr, "  -", p)
			}
			return 1
		}
	}
	return 0
}

// ---------------------------------------------------------------- export, validate

func exportResults(ctx context.Context, log *slog.Logger) int {
	e, err := newEngine(ctx, log, false)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	path, err := (&runner.Runner{P: e.cfg, Reg: e.reg, St: e.st, Log: log}).Republish()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if path == "" {
		fmt.Println("BENCH_PUBLISH_DIR is empty: nothing written")
		return 0
	}
	fmt.Println(path)
	return 0
}

func planResults(ctx context.Context, log *slog.Logger, args []string) int {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	kind := fs.String("kind", "", "framework or orm; empty means both")
	id := fs.String("id", "", "implementation id, e.g. go-breeze")
	conns := fs.String("connections", "128,256,512", "comma-separated connection counts to inspect")
	levels := fs.String("load-levels", "0.5,0.9", "fixed-rate levels that must be present")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *kind != "" && *kind != config.KindFramework && *kind != config.KindORM {
		fmt.Fprintln(os.Stderr, "-kind must be framework or orm")
		return 2
	}
	connections, err := splitInts(*conns)
	if err != nil || len(connections) == 0 {
		fmt.Fprintf(os.Stderr, "invalid -connections: %v\n", err)
		return 2
	}
	loadLevels, err := splitFloats(*levels)
	if err != nil || len(loadLevels) == 0 {
		fmt.Fprintf(os.Stderr, "invalid -load-levels: %v\n", err)
		return 2
	}
	e, err := newEngine(ctx, log, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	coverage, err := runner.InspectCoverage(e.st, e.reg, *kind, *id, connections, loadLevels)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	snapshot, snapErr := e.st.LoadSnapshot()
	if snapErr != nil {
		fmt.Fprintf(os.Stderr, "snapshot: unreadable (%v); all measurements will be treated as missing\n", snapErr)
	} else if snapshot == nil {
		fmt.Println("snapshot: not found; all measurements are missing")
		if e.cfg.PublishDir != "" {
			path := filepath.Join(e.cfg.PublishDir, "results.json")
			if _, statErr := os.Stat(path); statErr == nil {
				fmt.Printf("dashboard JSON: %s exists but its canonical snapshot is missing; safe append is impossible because the projection omits full measurements and fingerprints\n", path)
				fmt.Println("refusing to run a partial/single-target update that could overwrite those results; restore /data/snapshot.json or move the JSON aside before a full benchmark")
				return 1
			} else if !errors.Is(statErr, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "cannot inspect dashboard JSON %s: %v\n", path, statErr)
				return 1
			}
		}
	} else {
		fmt.Printf("snapshot: %s (%d implementations)\n", snapshot.ID, len(snapshot.Integrations))
	}
	fmt.Printf("coverage matrix: connections=%v, fixed-load-levels=%v\n", connections, loadLevels)
	for _, item := range coverage {
		fmt.Printf("%-9s %-24s %-7s %d/%d complete", item.Kind, item.ID, item.State, item.Present, item.Total)
		if item.Invalid > 0 {
			fmt.Printf(" (%d deterministic invalid)", item.Invalid)
		}
		fmt.Println()
		if len(item.Missing) > 0 {
			limit := min(len(item.Missing), 12)
			fmt.Printf("  missing: %s", strings.Join(item.Missing[:limit], ", "))
			if len(item.Missing) > limit {
				fmt.Printf(" ... (+%d)", len(item.Missing)-limit)
			}
			fmt.Println()
		}
	}
	// results.json is only a rendered view; report whether it tracks the authoritative snapshot.
	if e.cfg.PublishDir != "" && snapshot != nil {
		path := filepath.Join(e.cfg.PublishDir, "results.json")
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			fmt.Printf("dashboard JSON: not available (%s)\n", path)
		} else {
			var view struct {
				RunID string `json:"run_id"`
			}
			if json.Unmarshal(data, &view) == nil && view.RunID == snapshot.ID {
				fmt.Printf("dashboard JSON: current (%s)\n", path)
			} else {
				fmt.Printf("dashboard JSON: stale or invalid (run_id does not match snapshot; run benchd export to rebuild)\n")
			}
		}
	}
	return 0
}

func validate(ctx context.Context, log *slog.Logger, args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	kind := fs.String("kind", "", "framework or orm")
	language := fs.String("language", "", "language directory, e.g. go")
	dir := fs.String("dir", "", "implementation directory")
	all := fs.Bool("all", false, "check every implementation")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*all && (*kind == "" || *language == "" || *dir == "") {
		fmt.Fprint(os.Stderr, "validate needs -all, or -kind, -language and -dir\n")
		return 2
	}
	e, err := newEngine(ctx, log, false)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	if *all {
		bad := 0
		for _, inv := range e.reg.Invalid() {
			fmt.Fprintf(os.Stderr, "rejected %s: %s\n", inv.Path, inv.Error)
			bad++
		}
		for _, impl := range e.reg.List("") {
			lr := lint.Check(impl.Kit, impl.Path)
			if lr.OK {
				fmt.Printf("ok       %-9s %s\n", impl.Kind, impl.ID)
				continue
			}
			bad++
			fmt.Fprintf(os.Stderr, "BREAKS   %-9s %s\n", impl.Kind, impl.ID)
			for _, v := range lr.Violations {
				fmt.Fprintln(os.Stderr, "  -", v)
			}
		}
		if bad > 0 {
			return 1
		}
		return 0
	}
	impl, ok := e.reg.Get(*kind, *language+"-"+*dir)
	if !ok {
		for _, inv := range e.reg.Invalid() {
			if inv.Kind == *kind && strings.HasSuffix(inv.Path, "/"+*language+"/"+*dir) {
				fmt.Fprintf(os.Stderr, "rejected: %s\n", inv.Error)
				return 1
			}
		}
		fmt.Fprintf(os.Stderr, "%s %s/%s not found\n", *kind, *language, *dir)
		return 1
	}
	lr := lint.Check(impl.Kit, impl.Path)
	if !lr.OK {
		fmt.Fprintf(os.Stderr, "%s %s breaks the static rules:\n", *kind, impl.ID)
		for _, v := range lr.Violations {
			fmt.Fprintln(os.Stderr, "  -", v)
		}
		return 1
	}
	fmt.Printf("ok: %s %s passes the static rules (%d files)\n", *kind, impl.ID, lr.Files)
	return 0
}
