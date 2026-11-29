// Results dashboard for the benchmark platform, written with the Breeze framework
// (github.com/nelthaarion/breeze) and its SPA template engine: a layout, per-page views and
// reusable components under views/ and components/. Clicking a link swaps only #breeze-app,
// so navigation between pages never reloads the shell.
//
// The dashboard is STANDALONE and read-only. Its only input is results.json, the file the benchmark
// runner writes when a run completes (default /data/results.json, or the first command line argument).
// It has no connection to the runner, Docker or a database, and nothing about the runner's activity
// (queued, running or failed runs, progress) can appear here because it is never written to the file.
// The file is re-read whenever it changes, so new results show up without a restart.
package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	breeze "github.com/nelthaarion/breeze/v2"
	middleware "github.com/nelthaarion/breeze/v2/middlewares"
)

type app struct {
	s  *Store
	te *breeze.TemplateEngine
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// page renders a view from a builder. Builder failures become an error page, never a blank screen, and
// every failure (including a panic or a template error) is logged so it shows up in `docker logs`.
func (a *app) page(view string, build func(ctx *breeze.Context) (any, error)) func(ctx *breeze.Context) error {
	return func(ctx *breeze.Context) (err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic while rendering %q: %v\n%s", view, r, debug.Stack())
				err = ctx.JSON(map[string]string{"error": "the page could not be rendered"})
			}
		}()
		// Results may change between navigations; do not cache route fragments in Breeze.
		ctx.SetHeader("Cache-Control", "no-store")
		data, berr := build(ctx)
		if berr != nil {
			log.Printf("%s: %v", view, berr)
			view, data = "error", &ErrorPage{Base{Title: "No results", Error: berr.Error()}}
		}
		if rerr := a.te.RenderView(ctx, view, data); rerr != nil {
			log.Printf("rendering %q failed: %v", view, rerr)
			return ctx.JSON(map[string]string{"error": "the page could not be rendered"})
		}
		return nil
	}
}

func queryFloat(ctx *breeze.Context, k string) float64 {
	v, _ := strconv.ParseFloat(ctx.Query(k), 64)
	return v
}

func queryInt(ctx *breeze.Context, k string) int {
	v, _ := strconv.Atoi(ctx.Query(k))
	return v
}

// param reads a query parameter, undoing percent/plus encoding if the framework left it in place.
func param(ctx *breeze.Context, k string, max int) string {
	v := ctx.Query(k)
	if strings.ContainsAny(v, "%+") {
		if d, err := url.QueryUnescape(v); err == nil {
			v = d
		}
	}
	v = strings.TrimSpace(v)
	if len(v) > max {
		v = v[:max]
	}
	return v
}

// parseState reads the filter selection from the query string.
func parseState(ctx *breeze.Context) state {
	st := state{Lang: param(ctx, "lang", 40), Conns: queryInt(ctx, "c"), Level: queryFloat(ctx, "level"), Q: param(ctx, "q", 80),
		Endpoint: param(ctx, "endpoint", 40), Metric: param(ctx, "metric", 40)}
	for _, id := range strings.Split(param(ctx, "impl", 400), ",") {
		if id = strings.TrimSpace(id); id != "" && len(st.Impl) < 16 {
			st.Impl = append(st.Impl, id)
		}
	}
	return st
}

// updatedAt is when the newest result in the file was measured.
func updatedAt(b *Bundle) string {
	var latest time.Time
	for _, s := range b.Suites {
		for _, in := range s.Integrations {
			if in.MeasuredAt != nil && in.MeasuredAt.After(latest) {
				latest = *in.MeasuredAt
			}
		}
	}
	if latest.IsZero() {
		latest = b.GeneratedAt
	}
	if latest.IsZero() {
		return ""
	}
	return when(latest)
}

type suiteInfo struct {
	Name, Path, Label, Compare string
}

var (
	frameworkSuite = suiteInfo{"framework", "/frameworks", "Frameworks", "/compare/frameworks"}
	ormSuite       = suiteInfo{"orm", "/orms", "ORMs", "/compare/orms"}
)

func (a *app) home(ctx *breeze.Context) (any, error) {
	b, err := a.s.Get()
	if err != nil {
		return nil, err
	}
	p := &HomePage{Base: Base{Title: "Open, audited web benchmarks", Active: "/"}, Updated: updatedAt(b), Env: envKV(b.Environment)}
	impls, endpoints, passed, checks := 0, 0, 0, 0
	langs := map[string]bool{}
	for _, si := range []suiteInfo{frameworkSuite, ormSuite} {
		sd := b.Suites[si.Name]
		if sd == nil {
			continue
		}
		for _, in := range sd.Integrations {
			impls++
			langs[in.Language] = true
			ok, all := auditChecks(in)
			passed, checks = passed+ok, checks+all
		}
		rep, err := b.Report(si.Name, "", 0, 0)
		if err != nil {
			continue
		}
		endpoints += len(rep.Endpoints)
		all := laneRows(rep.Overall, "")
		ws := winners(si.Path, rep)
		wins := countWins(ws)
		for i := range all {
			all[i].Wins = wins[all[i].ID]
		}
		lane := &Lane{Label: si.Label, Link: si.Path, CompareLink: si.Compare, Total: len(rep.Integrations), Valid: len(all)}
		lane.Top = all[:min(3, len(all))]
		if len(all) > 3 {
			lane.Rest = all[3:min(6, len(all))]
		}
		lane.Heat, lane.HeatHead = heatRows(rep, all[:min(8, len(all))])
		lane.Donut = winsDonut(ws, "endpoint wins")
		lane.Scatter = scatterPayload(rep, all)
		energyLane(lane, rep, all)
		if si.Name == "orm" {
			p.ORMs, p.ORMWinners = lane, ws
		} else {
			p.Frameworks, p.Winners = lane, ws
		}
	}
	if impls == 0 {
		return nil, fmt.Errorf("the results file is empty")
	}
	p.Stats = []Stat{
		{groupInt(int64(impls)), "implementations benchmarked"},
		{groupInt(int64(len(langs))), "languages"},
		{groupInt(int64(endpoints)), "endpoints measured"},
		{groupInt(int64(passed)), fmt.Sprintf("of %s audit checks passed", groupInt(int64(checks)))},
	}
	return p, nil
}

func (a *app) suite(si suiteInfo) func(ctx *breeze.Context) (any, error) {
	return func(ctx *breeze.Context) (any, error) {
		b, err := a.s.Get()
		if err != nil {
			return nil, err
		}
		st := parseState(ctx)
		rep, err := b.Report(si.Name, st.Lang, st.Conns, st.Level)
		if err != nil {
			return nil, err
		}
		return suitePage(si.Path, si.Label, si.Compare, rep, st, updatedAt(b)), nil
	}
}

func (a *app) endpoint(si suiteInfo) func(ctx *breeze.Context) (any, error) {
	return func(ctx *breeze.Context) (any, error) {
		b, err := a.s.Get()
		if err != nil {
			return nil, err
		}
		st := parseState(ctx)
		rep, err := b.Report(si.Name, st.Lang, st.Conns, st.Level)
		if err != nil {
			return nil, err
		}
		want := ctx.Param("endpoint")
		for i := range rep.Endpoints {
			if rep.Endpoints[i].Endpoint == want {
				return endpointPage(si.Path, si.Label, si.Compare, rep, &rep.Endpoints[i], st), nil
			}
		}
		return nil, fmt.Errorf("there are no results for endpoint %q", want)
	}
}

func (a *app) compare(si suiteInfo) func(ctx *breeze.Context) (any, error) {
	return func(ctx *breeze.Context) (any, error) {
		b, err := a.s.Get()
		if err != nil {
			return nil, err
		}
		st := parseState(ctx)
		// Always the all-languages report: the language only filters the list of implementations to pick from.
		rep, err := b.Report(si.Name, "", st.Conns, st.Level)
		if err != nil {
			return nil, err
		}
		return comparePage(si.Compare, si.Label, rep, st, updatedAt(b)), nil
	}
}

func (a *app) integrity(ctx *breeze.Context) (any, error) {
	b, err := a.s.Get()
	if err != nil {
		return nil, err
	}
	st := parseState(ctx)
	p := &IntegrityPage{Base: Base{Title: "Integrity", Active: "/integrity"}, Updated: updatedAt(b), Env: envKV(b.Environment)}
	var all []IntegrityView
	if s := b.Suites["framework"]; s != nil {
		all = append(all, integrity("framework", s.Integrations)...)
	}
	if s := b.Suites["orm"]; s != nil {
		all = append(all, integrity("orm", s.Integrations)...)
	}
	passed := func(v IntegrityView) bool {
		ok := v.Status == "ok" && v.LintOK && v.RoutesOK
		for _, c := range v.Conformance {
			ok = ok && c.OK
		}
		for _, c := range v.SQL {
			ok = ok && c.OK
		}
		return ok
	}
	want := ""
	if len(st.Impl) > 0 {
		want = st.Impl[0]
	}
	chosen := -1
	for i, v := range all {
		key := v.Kind + "~" + v.ID
		if key == want {
			chosen = i
		}
		if chosen == -1 && !passed(v) {
			chosen = -2 - i // remember the first one that needs attention
		}
	}
	if chosen <= -2 {
		chosen = -2 - chosen
	}
	if chosen < 0 && len(all) > 0 {
		chosen = 0
	}
	for i, v := range all {
		key := v.Kind + "~" + v.ID
		ok := passed(v)
		opt := IntOption{Key: key, Name: v.Name, Language: v.Language, LangClass: v.LangClass, Kind: v.Kind, OK: ok, Selected: i == chosen,
			Href: state{Impl: []string{key}}.URL("/integrity"), Search: v.Search + " " + v.Kind}
		p.Options = append(p.Options, opt)
		p.Total++
		if ok {
			p.Verified++
		} else {
			p.Attention = append(p.Attention, opt)
		}
		if i == chosen {
			p.Chosen, p.ChosenKey = []IntegrityView{v}, key
		}
	}
	return p, nil
}

func (a *app) history(ctx *breeze.Context) (any, error) {
	b, err := a.s.Get()
	if err != nil {
		return nil, err
	}
	p := &HistoryPage{Base: Base{Title: "History", Active: "/history"}}
	for _, h := range b.History {
		p.Runs = append(p.Runs, HistLine{ID: h.ID, When: when(h.Date), Suites: strings.Join(h.Suites, " + "), Count: h.Implementations})
	}
	return p, nil
}

func (a *app) about(ctx *breeze.Context) (any, error) {
	return &AboutPage{Base{Title: "How it works", Active: "/about"}}, nil
}

func main() {
	dataPath := env("DASHBOARD_DATA", "/data/results.json")
	if len(os.Args) > 1 {
		dataPath = os.Args[1] // `./dashboard results.json` runs it without Docker
	}
	a := &app{s: NewStore(dataPath)}

	// Breeze SPA template engine: views/layout.html wraps every view; components/ holds reusable parts.
	a.te = breeze.NewTemplateEngine(breeze.TemplateConfig{
		ViewsDir:      "views",
		ComponentsDir: "components",
		LayoutFile:    "views/layout.html",
	})
	a.te.Preload() // surface template errors at startup, not on the first request

	router := breeze.NewRouter()
	router.Use(middleware.RecoveryMiddleware())

	// Pages read results.json (file I/O), so they run on Breeze's worker pool instead of an event loop.
	router.Handle(breeze.GET, "/healthz", func(ctx *breeze.Context) error {
		return ctx.JSON(map[string]string{"status": "ok"})
	})
	router.HandleBlocking(breeze.GET, "/", a.page("home", a.home))
	router.HandleBlocking(breeze.GET, "/frameworks", a.page("suite", a.suite(frameworkSuite)))
	router.HandleBlocking(breeze.GET, "/orms", a.page("suite", a.suite(ormSuite)))
	router.HandleBlocking(breeze.GET, "/frameworks/:endpoint", a.page("endpoint", a.endpoint(frameworkSuite)))
	router.HandleBlocking(breeze.GET, "/orms/:endpoint", a.page("endpoint", a.endpoint(ormSuite)))
	router.HandleBlocking(breeze.GET, "/compare/frameworks", a.page("compare", a.compare(frameworkSuite)))
	router.HandleBlocking(breeze.GET, "/compare/orms", a.page("compare", a.compare(ormSuite)))
	router.HandleBlocking(breeze.GET, "/integrity", a.page("integrity", a.integrity))
	router.HandleBlocking(breeze.GET, "/history", a.page("history", a.history))
	router.HandleBlocking(breeze.GET, "/about", a.page("about", a.about))
	router.EnableReRender(a.te) // client-side breeze.render() support

	pool := breeze.NewEventLoopWorkerPool(runtime.NumCPU())
	srv := breeze.New(router, pool)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Stop(sctx)
		pool.Shutdown(sctx)
	}()

	port, err := strconv.Atoi(env("DASHBOARD_PORT", "3000"))
	if err != nil {
		log.Fatalf("DASHBOARD_PORT: %v", err)
	}
	log.Printf("dashboard on :%d, reading %s", port, dataPath)
	if err := srv.Run(port, true); err != nil {
		log.Fatal(err)
	}
}
