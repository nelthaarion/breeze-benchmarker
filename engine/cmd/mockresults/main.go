// Command mockresults writes a SYNTHETIC results.json for dashboard layout and behaviour tests.
//
// EVERY NUMBER IT WRITES IS INVENTED. It exists so the dashboard (landing page, tables, comparison, energy
// columns) can be exercised in a browser without running a benchmark. The file is stamped as mock data in its
// environment block and run id, and it must never be published or shown as a result.
//
//	go run ./cmd/mockresults -out ../results-mock                  # isolated DUT, hardware energy columns
//	go run ./cmd/mockresults -out ../results-mock -shared-host     # the same numbers marked as estimates
//	go run ./cmd/mockresults -out ../results-mock -power=false     # a host without RAPL
//	./dashboard ../results-mock/results.json
package main

import (
	"flag"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"os"
	"time"

	"benchplatform/internal/energy"
	"benchplatform/internal/model"
	"benchplatform/internal/publish"
	"benchplatform/internal/spec"
	"benchplatform/internal/stats"
)

type impl struct {
	kind, lang, dir, name, version string
	base                           float64 // invented capacity of the fastest endpoint, req/s
	cores                          float64 // invented CPU cores used at capacity
	raw                            []string
	failEndpoint                   string // endpoint whose audit fails (shows the n/a-with-reason path)
	loadgenBound                   bool   // the capacity figure is a floor (shows the "≥" marker)
	failed                         bool   // the whole implementation failed to start
}

var frameworks = []impl{
	{kind: "framework", lang: "go", dir: "breeze", name: "Breeze", version: "v2.3.0", base: 640000, cores: 7.2, loadgenBound: true},
	{kind: "framework", lang: "go", dir: "fiber", name: "Fiber", version: "v3.0.0", base: 470000, cores: 7.1},
	{kind: "framework", lang: "go", dir: "gin", name: "Gin", version: "v1.10.1", base: 330000, cores: 7.4},
	{kind: "framework", lang: "go", dir: "nethttp", name: "net/http (ServeMux)", version: "go1.27.4", base: 300000, cores: 7.5},
	{kind: "framework", lang: "go", dir: "echo", name: "Echo", version: "v4.13.3", base: 310000, cores: 7.3},
	{kind: "framework", lang: "rust", dir: "axum", name: "Axum on Tokio (multi-thread runtime)", version: "0.8.4", base: 590000, cores: 6.8, failEndpoint: "headers"},
	{kind: "framework", lang: "rust", dir: "actix", name: "Actix Web", version: "4.11.0", base: 610000, cores: 6.9},
	{kind: "framework", lang: "node", dir: "fastify", name: "Fastify", version: "5.6.0", base: 148000, cores: 8.0},
	{kind: "framework", lang: "node", dir: "express", name: "Express", version: "5.1.0", base: 61000, cores: 8.0},
	{kind: "framework", lang: "node", dir: "hono", name: "Hono", version: "4.9.2", base: 119000, cores: 8.0},
	{kind: "framework", lang: "python", dir: "fastapi", name: "FastAPI (uvicorn, 8 workers)", version: "0.116.1", base: 24000, cores: 8.0},
	{kind: "framework", lang: "java", dir: "spring-webflux", name: "Spring Boot WebFlux on Netty", version: "3.5.4", base: 205000, cores: 7.7, failed: true},
}

var orms = []impl{
	{kind: "orm", lang: "go", dir: "pgx", name: "pgx (raw baseline)", version: "v5.7.5", base: 42000, cores: 3.1, raw: []string{"orm_single", "orm_multiple", "orm_complex", "orm_insert", "orm_bulk_insert", "orm_update", "orm_delete", "orm_relations"}},
	{kind: "orm", lang: "go", dir: "gorm", name: "GORM", version: "v1.30.1", base: 29500, cores: 3.4, raw: []string{"orm_complex"}, failEndpoint: "orm_relations"},
	{kind: "orm", lang: "node", dir: "pg", name: "node-postgres (raw baseline)", version: "8.16.3", base: 26500, cores: 3.9, raw: []string{"orm_single", "orm_multiple", "orm_complex", "orm_insert", "orm_bulk_insert", "orm_update", "orm_delete", "orm_relations"}},
	{kind: "orm", lang: "node", dir: "sequelize", name: "Sequelize", version: "6.37.7", base: 14200, cores: 4.2, raw: []string{"orm_complex"}},
}

// epFactor: how much slower than the fastest endpoint each endpoint is (invented).
var epFactor = map[string]float64{
	"plaintext": 1.0, "json": 0.82, "query": 0.55, "route": 0.74, "json_post": 0.38, "headers": 0.6,
	"cached_plaintext": 1.05, "cached_query": 0.62,
	"orm_single": 1.0, "orm_multiple": 0.46, "orm_complex": 0.12, "orm_insert": 0.62, "orm_bulk_insert": 0.18, "orm_update": 0.58, "orm_delete": 0.7, "orm_relations": 0.35,
}

func seedOf(parts ...string) int64 {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return int64(h.Sum64() >> 1)
}

func agg(key, source string, vals ...float64) model.Aggregated {
	s := stats.Summarize(vals)
	return model.Aggregated{Unit: model.Units[key], Available: true, Source: source, Rounds: len(vals), Summary: &s}
}

func three(r *rand.Rand, v, spread float64) []float64 {
	return []float64{v * (1 + spread*(r.Float64()-0.5)), v * (1 + spread*(r.Float64()-0.5)), v * (1 + spread*(r.Float64()-0.5))}
}

func main() {
	out := flag.String("out", "results-mock", "directory to write results.json into")
	power := flag.Bool("power", true, "pretend the benchmark machine has readable RAPL counters (energy columns)")
	shared := flag.Bool("shared-host", false, "pretend the load generator shared the measured CPU packages (shared_host_estimate)")
	flag.Parse()

	now := time.Now().UTC().Truncate(time.Second)
	quality := energy.QualityIsolatedDUT
	switch {
	case !*power:
		quality = energy.QualityUnavailable
	case *shared:
		quality = energy.QualitySharedHost
	}
	env := &model.Environment{Timestamp: now, CPUModel: "MOCK DATA - not a benchmark machine", LogicalCPUs: 16, MemTotalMB: 32768,
		HostOS: "mock linux", Kernel: "0.0-mock", Arch: "amd64", DockerVersion: "mock", CgroupVersion: "v2", DockerNCPU: 16, DockerMemMB: 32768,
		PostgresVersion: "17.x (mock)", ZrkVersion: "3.0.5", ZrkCommit: "0000000mock", SUTCPUs: "", SUTMemory: "2g", DBPoolSize: 32, PowerAvailable: *power,
		EnergyMethodology: energy.Name, EnergyQuality: quality, CgroupV2: true,
		LoadgenHost: "mock-loadgen", LoadgenIsolated: quality == energy.QualityIsolatedDUT}
	if *power {
		env.EnergyScope, env.EnergySource = model.ScopeDUTPackage, model.EnergySourceRAPL
		env.CPUPackages, env.RAPLDomains = 2, []string{"package-0", "package-0/dram", "package-1", "package-1/dram"}
		env.DUTHost, env.DUTCPUModel, env.DUTLogicalCPUs = "mock-dut", "MOCK DATA - not a benchmark machine", 16
		if quality == energy.QualityIsolatedDUT {
			env.DUTAgent = "remote DUT agent http://mock-dut:8100 (host mock-dut)"
		} else {
			env.DUTHost, env.DUTAgent = "mock-loadgen", "local counters on mock-loadgen"
		}
	} else {
		env.EnergyScope, env.EnergySource = model.ScopeNone, model.EnergySourceNone
		env.PowerReason = "RAPL counters are not readable here (virtual machine, Docker Desktop, macOS or Windows)"
	}
	run := &model.Run{ID: "mock-" + now.Format("20060102-150405"), Status: "completed", CreatedAt: now.Add(-3 * time.Hour), Environment: env}
	fin := now
	run.FinishedAt = &fin
	run.Config = model.RunConfig{}
	if err := run.Config.Normalize(); err != nil {
		fatal(err)
	}

	for _, set := range [][]impl{frameworks, orms} {
		eps := spec.BySuite(set[0].kind, nil)
		// reference = capacity of the slowest valid implementation per endpoint (as the real runner does)
		ref := map[string]float64{}
		capOf := func(im impl, ep string) float64 {
			r := rand.New(rand.NewSource(seedOf(im.kind, im.dir, ep)))
			return im.base * epFactor[ep] * (0.92 + 0.16*r.Float64())
		}
		for _, ep := range eps {
			ref[ep.ID] = math.MaxFloat64
			for _, im := range set {
				if im.failed || im.failEndpoint == ep.ID {
					continue
				}
				ref[ep.ID] = math.Min(ref[ep.ID], capOf(im, ep.ID))
			}
		}
		for _, im := range set {
			ir := &model.IntegrationResult{Kind: im.kind, ID: im.lang + "-" + im.dir, Language: im.lang, Name: im.name, Version: im.version,
				Website: "https://example.invalid/" + im.dir, RawSQL: im.raw, Runtime: im.lang + " (mock)", Status: "ok",
				SourceSHA256: fmt.Sprintf("%064x", seedOf(im.dir)), ImageID: fmt.Sprintf("sha256:%064x", seedOf("img", im.dir)),
				Lint: &model.LintResult{OK: true, Files: 3, Bytes: 4096}, EnvSig: env.Signature(im.kind == "orm"), EnergySig: env.EnergySignature()}
			t := now.Add(-2 * time.Hour)
			ir.MeasuredAt = &t
			au := &model.AuditResult{Ready: true, UnknownRoutes: model.Check{OK: true}, Conformance: map[string]*model.Conformance{}}
			if im.kind == "orm" {
				au.SQL = map[string]*model.SQLAudit{}
			}
			if im.failed {
				ir.Status, ir.Error = "failed", "container exited during start-up (mock failure)"
				ir.Audit = &model.AuditResult{Ready: false, UnknownRoutes: model.Check{OK: false, Detail: "not reachable"}, Conformance: map[string]*model.Conformance{}}
				run.Integrations = append(run.Integrations, ir)
				continue
			}
			for _, ep := range eps {
				bad := im.failEndpoint == ep.ID
				c := &model.Conformance{OK: !bad, Cases: 30}
				if bad {
					c.Failures, c.Examples = 4, []string{"mock: wrong answer for a randomised input"}
				}
				au.Conformance[ep.ID] = c
				if im.kind == "orm" {
					sa := &model.SQLAudit{Mode: "enforce", OK: !bad}
					if bad {
						sa.Problems = []string{"mock: 2 statements per request, canonical 1"}
					}
					au.SQL[ep.ID] = sa
				}
			}
			ir.Audit = au
			for _, ep := range eps {
				er := &model.EndpointResult{Endpoint: ep.ID, Method: ep.Method, Path: ep.Path, Connections: 64, Threads: 8, Valid: true, Levels: []*model.LevelResult{}}
				if im.failEndpoint == ep.ID {
					er.Valid = false
					er.InvalidReason = "conformance failed: 4 of 30 randomised cases wrong (mock)"
					if im.kind == "orm" {
						er.InvalidReason = "SQL audit failed: mock: 2 statements per request, canonical 1"
					}
					ir.Endpoints = append(ir.Endpoints, er)
					continue
				}
				r := rand.New(rand.NewSource(seedOf("lv", im.kind, im.dir, ep.ID)))
				cp := capOf(im, ep.ID)
				capLv := &model.LevelResult{Kind: "capacity", TargetRPS: 1_000_000, Rounds: []model.RoundResult{}, Aggregate: map[string]model.Aggregated{
					model.MThroughput: agg(model.MThroughput, "mock", three(r, cp, 0.03)...)}}
				capLv.LoadgenBound = im.loadgenBound
				er.Levels = append(er.Levels, capLv)
				target := float64(100+5000) / 2
				util := math.Min(target/cp, 0.98)
				lv := &model.LevelResult{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, TargetRPS: target, Rounds: []model.RoundResult{}, Aggregate: map[string]model.Aggregated{}}
				a := lv.Aggregate
				p50 := 0.18 + 1.6*util*util + 8/(cp/1000)
				a[model.MLatAvg] = agg(model.MLatAvg, "mock", three(r, p50*1.4, 0.06)...)
				a[model.MLatP50] = agg(model.MLatP50, "mock", three(r, p50, 0.06)...)
				a[model.MLatP90] = agg(model.MLatP90, "mock", three(r, p50*2.4, 0.08)...)
				a[model.MLatP95] = agg(model.MLatP95, "mock", three(r, p50*3.2, 0.1)...)
				a[model.MLatP99] = agg(model.MLatP99, "mock", three(r, p50*6.5*(1+2*util*util), 0.15)...)
				a[model.MLatP999] = agg(model.MLatP999, "mock", three(r, p50*12*(1+3*util*util), 0.2)...)
				a[model.MLatP999] = agg(model.MLatP999, "mock", three(r, p50*12*(1+3*util*util), 0.2)...)
				cores := math.Max(im.cores*util*(0.85+0.3*r.Float64()), 0.05)
				a[model.MCPUCores] = agg(model.MCPUCores, "mock", three(r, cores, 0.04)...)
				a[model.MCPUPercent] = agg(model.MCPUPercent, "mock", three(r, cores*100, 0.04)...)
				a[model.MCPUPerReq] = agg(model.MCPUPerReq, "mock", three(r, cores/target*1e6, 0.05)...)
				mem := map[string]float64{"go": 38, "rust": 21, "node": 210, "python": 330, "java": 520}[im.lang]
				a[model.MMemAvg] = agg(model.MMemAvg, "mock", three(r, mem, 0.05)...)
				a[model.MMemPeak] = agg(model.MMemPeak, "mock", three(r, mem*1.3, 0.05)...)
				if im.lang == "go" {
					a[model.MAllocs] = agg(model.MAllocs, "mock", three(r, 4+r.Float64()*10, 0.05)...)
					a[model.MAllocBytes] = agg(model.MAllocBytes, "mock", three(r, 400+r.Float64()*3000, 0.05)...)
				} else {
					a[model.MAllocs] = model.Aggregated{Unit: model.Units[model.MAllocs], Reason: "this runtime exposes no allocation counters"}
					a[model.MAllocBytes] = model.Aggregated{Unit: model.Units[model.MAllocBytes], Reason: "this runtime exposes no allocation counters"}
				}
				stmts := 1.0
				if ep.ID == "orm_relations" || ep.ID == "orm_complex" {
					stmts = 2.0
				}
				if im.kind == "orm" {
					a[model.MDBCalls] = agg(model.MDBCalls, "mock", stmts, stmts, stmts)
				} else {
					a[model.MDBCalls] = model.Aggregated{Unit: model.Units[model.MDBCalls], Reason: "framework suite has no database"}
				}
				a[model.MErrorRate] = agg(model.MErrorRate, "mock", 0, 0, 0)
				energyKeys := []string{model.MPackageJ, model.MPackageW, model.MPower, model.MEnergyJ, model.MEnergyWh,
					model.MEnergyPerReq, model.MIdlePowerBeforeW, model.MIdlePowerAfterW, model.MIdleEnergyJ,
					model.MDynPackageJ, model.MDynPackageW, model.MEnergyPerSuccess, model.MEnergyPer1M,
					model.MWallEnergyJ, model.MWallPowerW,
					model.MAttrPower, model.MAttrEnergyPerReq, model.MAttrEnergyPerOp}
				if *power {
					const idleW, window = 22.0, 20.0
					pw := idleW + 55*util*(cores/8)
					dynW := pw - idleW
					share := 0.5 + 0.4*r.Float64()
					attr := dynW * share
					energyAgg := func(key string, v, spread float64) model.Aggregated {
						x := agg(key, "mock", three(r, v, spread)...)
						x.Quality = string(quality)
						x.Kind = model.KindOf(key)
						return x
					}
					a[model.MPackageJ] = energyAgg(model.MPackageJ, pw*window, 0.03)
					a[model.MPackageW] = energyAgg(model.MPackageW, pw, 0.03)
					a[model.MPower] = energyAgg(model.MPower, pw, 0.03)
					a[model.MEnergyJ] = energyAgg(model.MEnergyJ, pw*window, 0.03)
					a[model.MEnergyWh] = energyAgg(model.MEnergyWh, pw*window/3600, 0.03)
					a[model.MEnergyPerReq] = energyAgg(model.MEnergyPerReq, pw/target, 0.04)
					a[model.MIdlePowerBeforeW] = energyAgg(model.MIdlePowerBeforeW, idleW, 0.01)
					a[model.MIdlePowerAfterW] = energyAgg(model.MIdlePowerAfterW, idleW, 0.01)
					a[model.MIdleEnergyJ] = energyAgg(model.MIdleEnergyJ, idleW*window, 0.01)
					a[model.MDynPackageJ] = energyAgg(model.MDynPackageJ, dynW*window, 0.04)
					a[model.MDynPackageW] = energyAgg(model.MDynPackageW, dynW, 0.04)
					a[model.MEnergyPerSuccess] = energyAgg(model.MEnergyPerSuccess, dynW/target, 0.04)
					a[model.MEnergyPer1M] = energyAgg(model.MEnergyPer1M, dynW/target*1e6, 0.04)
					a[model.MAttrPower] = energyAgg(model.MAttrPower, attr, 0.05)
					a[model.MAttrEnergyPerReq] = energyAgg(model.MAttrEnergyPerReq, attr/target, 0.05)
					for _, k := range []string{model.MWallEnergyJ, model.MWallPowerW} {
						a[k] = model.Aggregated{Unit: model.Units[k], Kind: model.KindOf(k),
							Reason: "no external AC power meter is attached; whole-server energy is never derived from CPU counters"}
					}
					if im.kind == "orm" {
						// the engine divides the per-request energy by the statements per request
						a[model.MAttrEnergyPerOp] = energyAgg(model.MAttrEnergyPerOp, attr/target/stmts, 0.05)
					} else {
						a[model.MAttrEnergyPerOp] = model.Aggregated{Unit: model.Units[model.MAttrEnergyPerOp],
							Kind: model.KindOf(model.MAttrEnergyPerOp), Reason: "framework suite has no database operations"}
					}
				} else {
					for _, k := range energyKeys {
						a[k] = model.Aggregated{Unit: model.Units[k], Kind: model.KindOf(k), Reason: env.PowerReason}
					}
				}
				lv.EnergyQuality = quality
				lv.EnergyCategory = model.EnergyCategoryMatched
				lv.Saturated = util >= 0.97
				er.Levels = append(er.Levels, lv)
				ir.Endpoints = append(ir.Endpoints, er)
			}
			run.Integrations = append(run.Integrations, ir)
		}
	}

	hist := []model.RunSummary{
		{ID: run.ID, Status: "completed", CreatedAt: run.CreatedAt, FinishedAt: &fin, Suites: []string{"framework", "orm"}, Count: len(run.Integrations), Mode: "full"},
		{ID: "mock-previous", Status: "completed", CreatedAt: now.Add(-48 * time.Hour), FinishedAt: &fin, Suites: []string{"framework"}, Count: 8, Mode: "partial", Reused: 6},
	}
	b, err := publish.Build(run, hist)
	if err != nil {
		fatal(err)
	}
	path, err := publish.Write(*out, b)
	if err != nil {
		fatal(err)
	}
	fmt.Println("wrote", path, "(SYNTHETIC mock data: never publish)")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "mockresults:", err)
	os.Exit(1)
}
