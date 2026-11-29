// Package api exposes the engine over HTTP/JSON. It never runs benchmarks itself: it starts them
// through runner.Manager and reads results from the store. When a bearer token is configured, every
// call except /health needs it. The dashboard does not use this API at all (it reads results.json).
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"benchplatform/internal/compare"
	"benchplatform/internal/config"
	"benchplatform/internal/export"
	"benchplatform/internal/lint"
	"benchplatform/internal/model"
	"benchplatform/internal/runner"
	"benchplatform/internal/spec"
	"benchplatform/internal/store"
)

type Server struct {
	Reg   *config.Registry
	Mgr   *runner.Manager
	St    *store.Store
	Log   *slog.Logger
	Token string
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/endpoints", s.endpoints)
	mux.HandleFunc("GET /api/v1/languages", s.languages)
	mux.HandleFunc("GET /api/v1/frameworks", s.list(config.KindFramework))
	mux.HandleFunc("GET /api/v1/orms", s.list(config.KindORM))
	mux.HandleFunc("POST /api/v1/validate", s.validate)
	mux.HandleFunc("POST /api/v1/rescan", s.rescan)

	mux.HandleFunc("POST /api/v1/runs", s.startRun)
	mux.HandleFunc("GET /api/v1/runs", s.listRuns)
	mux.HandleFunc("GET /api/v1/runs/{id}", s.getRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/status", s.runStatus)
	mux.HandleFunc("POST /api/v1/runs/{id}/cancel", s.cancelRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/export", s.exportRun)
	mux.HandleFunc("GET /api/v1/runs/{id}/overall", s.overall)
	mux.HandleFunc("GET /api/v1/runs/{id}/report", s.report)
	mux.HandleFunc("GET /api/v1/runs/{id}/raw", s.rawList)
	mux.HandleFunc("GET /api/v1/runs/{id}/raw/{path...}", s.rawFile)
	mux.HandleFunc("GET /api/v1/compare", s.compare)
	return s.auth(mux)
}

// authorized reports whether the request carries the configured bearer token (always true without one).
func (s *Server) authorized(r *http.Request) bool {
	if s.Token == "" {
		return true
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

// auth protects the whole API when a token is configured: starting runs, but also reading results,
// raw reports and implementation details. Only /health stays open (and then reveals nothing).
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/health" && !s.authorized(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeErr(w, http.StatusUnauthorized, errors.New("missing or invalid bearer token"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"status": "ok"}
	if s.authorized(r) { // whether a benchmark is running is none of an anonymous caller's business
		out["active_run"] = s.Mgr.Current()
	}
	writeJSON(w, 200, out)
}

func (s *Server) endpoints(w http.ResponseWriter, r *http.Request) {
	type ep struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Suite    string `json:"suite"`
		Method   string `json:"method"`
		Path     string `json:"path"`
		Mutating bool   `json:"mutating"`
	}
	out := []ep{}
	for _, e := range spec.Catalog() {
		out = append(out, ep{e.ID, e.Name, e.Suite, e.Method, e.Path, e.Mutating})
	}
	writeJSON(w, 200, map[string]any{"endpoints": out})
}

func (s *Server) languages(w http.ResponseWriter, r *http.Request) {
	_ = s.Reg.Scan()
	writeJSON(w, 200, map[string]any{"frameworks": s.Reg.Languages(config.KindFramework), "orms": s.Reg.Languages(config.KindORM)})
}

type implView struct {
	*config.Implementation
	Lint model.LintResult `json:"lint"`
}

func (s *Server) list(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = s.Reg.Scan() // auto-discovery: new directories appear without a restart
		out := []implView{}
		for _, i := range s.Reg.List(kind) {
			if lang := r.URL.Query().Get("language"); lang != "" && lang != i.Language {
				continue
			}
			out = append(out, implView{i, lint.Check(i.Kit, i.Path)})
		}
		var invalid []config.Invalid
		for _, inv := range s.Reg.Invalid() {
			if inv.Kind == kind {
				invalid = append(invalid, inv)
			}
		}
		writeJSON(w, 200, map[string]any{"implementations": out, "invalid": invalid})
	}
}

// validate lints one implementation directory without building or running it (contributors and CI).
func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	var body struct{ Kind, Language, Dir string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, 400, fmt.Errorf("invalid JSON body: %w", err))
		return
	}
	_ = s.Reg.Scan()
	impl, ok := s.Reg.Get(body.Kind, body.Language+"-"+body.Dir)
	if !ok {
		for _, inv := range s.Reg.Invalid() {
			if inv.Kind == body.Kind && strings.HasSuffix(inv.Path, "/"+body.Language+"/"+body.Dir) {
				writeErr(w, 422, errors.New(inv.Error))
				return
			}
		}
		writeErr(w, 404, errors.New("implementation not found"))
		return
	}
	lr := lint.Check(impl.Kit, impl.Path)
	code := 200
	if !lr.OK {
		code = 422
	}
	writeJSON(w, code, map[string]any{"implementation": impl, "lint": lr})
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	if err := s.Reg.Scan(); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"frameworks": len(s.Reg.List(config.KindFramework)), "orms": len(s.Reg.List(config.KindORM)), "invalid": s.Reg.Invalid()})
}

// ---------------------------------------------------------------- runs

func (s *Server) startRun(w http.ResponseWriter, r *http.Request) {
	var cfg model.RunConfig
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields() // typos in option names must not silently fall back to defaults
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, 400, fmt.Errorf("invalid run configuration: %w", err))
		return
	}
	run, err := s.Mgr.Start(cfg)
	switch {
	case errors.Is(err, runner.ErrBusy):
		writeErr(w, 409, err)
	case err != nil:
		writeErr(w, 400, err)
	default:
		w.Header().Set("Location", "/api/v1/runs/"+run.ID)
		writeJSON(w, 202, run)
	}
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.List()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	if st := r.URL.Query().Get("status"); st != "" {
		var f []model.RunSummary
		for _, x := range list {
			if x.Status == st {
				f = append(f, x)
			}
		}
		list = f
	}
	if n, _ := strconv.Atoi(r.URL.Query().Get("limit")); n > 0 && len(list) > n {
		list = list[:n]
	}
	writeJSON(w, 200, map[string]any{"runs": list, "active_run": s.Mgr.Current()})
}

func (s *Server) loadRun(w http.ResponseWriter, r *http.Request) (*model.Run, bool) {
	run, err := s.St.Get(r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, err)
	case err != nil:
		writeErr(w, 400, err)
	default:
		return run, true
	}
	return nil, false
}

func filterSuite(run *model.Run, suite string) *model.Run {
	cp := *run
	cp.Integrations = nil
	for _, ir := range run.Integrations {
		if ir.Kind == suite {
			cp.Integrations = append(cp.Integrations, ir)
		}
	}
	return &cp
}

func validSuite(s string) bool { return s == model.SuiteFramework || s == model.SuiteORM }

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, ok := s.loadRun(w, r)
	if !ok {
		return
	}
	if suite := r.URL.Query().Get("suite"); suite != "" {
		if !validSuite(suite) {
			writeErr(w, 400, errors.New("suite must be framework or orm"))
			return
		}
		run = filterSuite(run, suite)
	}
	writeJSON(w, 200, run)
}

func (s *Server) runStatus(w http.ResponseWriter, r *http.Request) {
	run, ok := s.loadRun(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{"id": run.ID, "status": run.Status, "error": run.Error, "progress": run.Progress,
		"started_at": run.StartedAt, "finished_at": run.FinishedAt})
}

func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	if err := s.Mgr.Cancel(r.PathValue("id")); err != nil {
		writeErr(w, 409, err)
		return
	}
	writeJSON(w, 202, map[string]string{"status": "canceling"})
}

func (s *Server) exportRun(w http.ResponseWriter, r *http.Request) {
	run, ok := s.loadRun(w, r)
	if !ok {
		return
	}
	suite := r.URL.Query().Get("suite")
	switch r.URL.Query().Get("format") {
	case "csv":
		var buf strings.Builder
		if err := export.WriteCSV(&buf, run, suite); err != nil {
			writeErr(w, 400, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.csv"`, run.ID, suite))
		_, _ = io.WriteString(w, buf.String())
	case "", "json":
		if suite != "" {
			if !validSuite(suite) {
				writeErr(w, 400, errors.New("suite must be framework or orm"))
				return
			}
			run = filterSuite(run, suite)
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.json"`, run.ID))
		writeJSON(w, 200, run)
	default:
		writeErr(w, 400, errors.New("format must be json or csv"))
	}
}

func queryFloat(r *http.Request, k string) float64 {
	v, _ := strconv.ParseFloat(r.URL.Query().Get(k), 64)
	return v
}

func queryInt(r *http.Request, k string) int {
	v, _ := strconv.Atoi(r.URL.Query().Get(k))
	return v
}

func queryList(r *http.Request, k string) []string {
	if v := r.URL.Query().Get(k); v != "" {
		return strings.Split(v, ",")
	}
	return nil
}

func (s *Server) overall(w http.ResponseWriter, r *http.Request) {
	run, ok := s.loadRun(w, r)
	if !ok {
		return
	}
	res, err := compare.OverallRanking(run, r.URL.Query().Get("suite"), queryInt(r, "connections"), queryList(r, "languages"))
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, res)
}

// report is the single call the dashboard needs per page.
func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	run, ok := s.loadRun(w, r)
	if !ok {
		return
	}
	rep, err := compare.BuildReport(run, r.URL.Query().Get("suite"), queryInt(r, "connections"), queryFloat(r, "level"), r.URL.Query().Get("language"))
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, rep)
}

func (s *Server) rawList(w http.ResponseWriter, r *http.Request) {
	files, err := s.St.RawFiles(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"format": "gzip: Zrk JSON/NDJSON/HdrHistogram reports and sampler summaries", "files": files})
}

func (s *Server) rawFile(w http.ResponseWriter, r *http.Request) {
	f, err := s.St.OpenRaw(r.PathValue("id"), r.PathValue("path"))
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	_, _ = io.Copy(w, f)
}

// GET /api/v1/compare?suite=framework&endpoint=json&metric=latency_p99_ms[&connections=64][&level=0.5]
//
//	[&languages=go,node][&integrations=go-gin,node-fastify][&run=<id>[,<id>]]
//
// Without run=, the newest completed result of each implementation is used.
func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	suite, endpoint := q.Get("suite"), q.Get("endpoint")
	if suite == "" || endpoint == "" {
		writeErr(w, 400, errors.New("suite and endpoint are required (suites are never combined)"))
		return
	}
	metric := q.Get("metric")
	if metric == "" {
		metric = model.MThroughput
	}
	var runs []*model.Run
	if ids := queryList(r, "run"); len(ids) > 0 {
		for _, id := range ids {
			run, err := s.St.Get(id)
			if err != nil {
				writeErr(w, 404, fmt.Errorf("run %q: %w", id, err))
				return
			}
			runs = append(runs, run)
		}
	} else {
		list, err := s.St.List()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
		for _, sum := range list {
			if sum.Status != "completed" || len(runs) >= 50 {
				continue
			}
			if run, err := s.St.Get(sum.ID); err == nil {
				runs = append(runs, run)
			}
		}
	}
	res, err := compare.Endpoint(runs, suite, endpoint, metric, queryInt(r, "connections"), queryFloat(r, "level"),
		queryList(r, "languages"), queryList(r, "integrations"))
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, res)
}
