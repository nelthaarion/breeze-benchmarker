package dut

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Agent exposes a Local source over HTTP so an orchestrator on another machine can read this
// machine's counters. It is the measurement half of the isolated topology: the agent runs on the
// DUT next to the framework and PostgreSQL, the orchestrator and Zrk run elsewhere.
//
// The agent does no load generation, builds nothing and runs no benchmark logic. Serving one
// request is a handful of small sysfs reads, so its own contribution to the package energy it
// reports is far below the noise floor of the counters (the orchestrator polls it 4x per second).
//
// Routes (all require `Authorization: Bearer <token>` except /health):
//
//	GET /health                      liveness, no authentication, no information
//	GET /v1/host                     HostInfo: CPU, packages, RAPL domains, cgroup v2 availability
//	GET /v1/sample?sut=NAME&db=NAME  one Sample
//	GET /v1/idle?seconds=S&...       measure one idle window on the DUT and return it
type Agent struct {
	Src   *Local
	Token string
	Log   *slog.Logger
}

func (a *Agent) authorized(r *http.Request) bool {
	if a.Token == "" {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	return subtle.ConstantTimeCompare([]byte(got), []byte(a.Token)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Handler returns the agent's HTTP routes.
func (a *Agent) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "api_version": APIVersion})
	})
	mux.HandleFunc("GET /v1/host", a.guard(func(w http.ResponseWriter, r *http.Request) {
		info, err := a.Src.Host(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, info)
	}))
	mux.HandleFunc("GET /v1/sample", a.guard(func(w http.ResponseWriter, r *http.Request) {
		received := time.Now()
		s, err := a.Src.Sample(r.Context(), Targets{SUT: r.URL.Query().Get("sut"), DB: r.URL.Query().Get("db")})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.AgentRecvWall, s.AgentSendWall = received, time.Now()
		writeJSON(w, http.StatusOK, s)
	}))
	mux.HandleFunc("GET /v1/idle", a.guard(func(w http.ResponseWriter, r *http.Request) {
		seconds := 6.0
		if v := r.URL.Query().Get("seconds"); v != "" {
			if f, err := time.ParseDuration(v + "s"); err == nil && f > 0 {
				seconds = f.Seconds()
			}
		}
		if seconds > 120 {
			seconds = 120
		}
		win, err := MeasureIdle(r.Context(), a.Src, time.Duration(seconds*float64(time.Second)),
			Targets{SUT: r.URL.Query().Get("sut"), DB: r.URL.Query().Get("db")}, r.URL.Query().Get("when"))
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, win)
	}))
	return mux
}

func (a *Agent) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a bearer token is required"})
			return
		}
		h(w, r)
	}
}

// ServeHTTP lets the agent be used directly as a handler (and in tests).
func (a *Agent) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.Handler().ServeHTTP(w, r) }

var _ = context.Background
