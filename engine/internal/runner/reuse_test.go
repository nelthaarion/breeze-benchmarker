package runner

import (
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
)

func partialCfg() model.RunConfig {
	return model.RunConfig{Mode: model.ModePartial, Endpoints: []string{"json"}, Connections: []int{64}, LoadLevels: []float64{0.5, 0.9}}
}

// stored builds the result of a finished, fully valid measurement of the json endpoint.
func stored(fp string) *model.IntegrationResult {
	er := &model.EndpointResult{Endpoint: "json", Connections: 64, Valid: true, Levels: []*model.LevelResult{
		levelOf("capacity", 0, 1e6, lvl(1000, 1)),
		levelOf("fixed", 0.5, 500, lvl(500, 1)),
		levelOf("fixed", 0.9, 900, lvl(900, 1)),
	}}
	return &model.IntegrationResult{Kind: "framework", ID: "go-gin", Status: "ok", Fingerprint: fp,
		Audit: &model.AuditResult{}, Endpoints: []*model.EndpointResult{er}}
}

func TestReusableOnlyWhenNothingChanged(t *testing.T) {
	impl := &config.Implementation{Kind: "framework", ID: "go-gin"}
	fresh := &model.IntegrationResult{Fingerprint: "same"}
	cfg := partialCfg()
	if !reusable(cfg, impl, fresh, stored("same")) {
		t.Fatal("identical fingerprint and complete result must be carried over")
	}
	if reusable(cfg, impl, &model.IntegrationResult{Fingerprint: "other"}, stored("same")) {
		t.Fatal("a changed fingerprint (source, kit, runtime, settings, machine) must trigger a new measurement")
	}
	if reusable(cfg, impl, fresh, nil) {
		t.Fatal("a new implementation has nothing to carry over")
	}
	full := cfg
	full.Mode = model.ModeFull
	if reusable(full, impl, fresh, stored("same")) {
		t.Fatal("full mode measures everything")
	}
	failed := stored("same")
	failed.Status = "failed"
	if reusable(cfg, impl, fresh, failed) {
		t.Fatal("a failed implementation is always retried")
	}
}

func TestOnlyMissingEndpointsAreMeasured(t *testing.T) {
	impl := &config.Implementation{Kind: "framework", ID: "go-gin"}
	fresh := &model.IntegrationResult{Fingerprint: "same"}
	cfg := partialCfg()
	cfg.Connections = []int{64, 256}
	cfg.Endpoints = []string{"json", "query"}
	if !reusable(cfg, impl, fresh, stored("same")) {
		t.Fatal("an unchanged implementation is carried over even when this run asks for more than it has")
	}
	ru := reuseOf(stored("same"), cfg)
	if len(ru.Endpoints) != 1 {
		t.Fatalf("the finished json@64 result must be kept: %+v", ru.Endpoints)
	}
	if got := missingCount(ru, cfg, impl); got != 3 { // json@256, query@64, query@256
		t.Fatalf("missing = %d, want 3", got)
	}
	if got := missingCount(reuseOf(stored("same"), partialCfg()), partialCfg(), impl); got != 0 {
		t.Fatalf("nothing to measure when everything asked for is stored, got %d", got)
	}
	more := partialCfg()
	more.LoadLevels = []float64{0.5, 0.75}
	if got := reuseOf(stored("same"), more); len(got.Endpoints) != 0 {
		t.Fatal("a result without the 75% level is unfinished for this run and must be measured again")
	}
}

func TestTransientFailuresAreRetriedButAuditFindingsAreKept(t *testing.T) {
	cfg := partialCfg()
	flaky := stored("same")
	flaky.Endpoints[0].Valid, flaky.Endpoints[0].InvalidReason = false, "Zrk failed: exit status 1"
	if got := reuseOf(flaky, cfg); len(got.Endpoints) != 0 {
		t.Fatal("a crashed or failed measurement is not a property of the code: measure that endpoint again")
	}
	cheat := stored("same")
	cheat.Endpoints[0].Valid, cheat.Endpoints[0].InvalidReason = false, "conformance failed: 3 of 30 randomised cases wrong"
	cheat.Endpoints[0].Levels = nil
	if got := reuseOf(cheat, cfg); len(got.Endpoints) != 1 {
		t.Fatal("identical code fails the same audit: no need to repeat it")
	}
}

func TestFixedLevelsAreOnlyValidAtTheSameOfferedLoad(t *testing.T) {
	er := stored("x").Endpoints[0]
	levels := []float64{0.5, 0.9}
	if !ratesMatch(er, 1000, levels) {
		t.Fatal("500 and 900 req/s are 50% and 90% of 1000")
	}
	if ratesMatch(er, 2000, levels) {
		t.Fatal("a new reference of 2000 means these levels were driven at the wrong load")
	}
	if ratesMatch(er, 0, levels) {
		t.Fatal("no reference, no match")
	}
	ir := stored("x")
	if needsPhaseB(model.RunConfig{LoadLevels: levels}, ir, map[string]float64{"json|64": 1000}) {
		t.Fatal("nothing to repeat at an unchanged reference")
	}
	if !needsPhaseB(model.RunConfig{LoadLevels: levels}, ir, map[string]float64{"json|64": 800}) {
		t.Fatal("a slower new implementation lowers the reference: fixed-rate runs must be repeated")
	}
	if got := capacityOnly(er.Levels); len(got) != 1 || got[0].Kind != "capacity" {
		t.Fatalf("stale fixed levels must be dropped, capacity kept: %+v", got)
	}
}

func TestReuseOfCopiesAndNarrowsTheStoredResult(t *testing.T) {
	prev := stored("same")
	prev.MeasuredRun = "old-run"
	other := *prev.Endpoints[0]
	other.Connections = 256
	prev.Endpoints = append(prev.Endpoints, &other)

	ru := reuseOf(prev, partialCfg()) // asks for c=64 only
	if ru == nil || !ru.Reused || ru.MeasuredRun != "old-run" {
		t.Fatalf("provenance must point to the run that measured it: %+v", ru)
	}
	if len(ru.Endpoints) != 1 || ru.Endpoints[0].Connections != 64 {
		t.Fatalf("result must be narrowed to the requested connection counts: %+v", ru.Endpoints)
	}
	ru.Endpoints[0].Valid = false
	if !prev.Endpoints[0].Valid || prev.Reused {
		t.Fatal("the stored result must not be modified by a copy")
	}
}

func TestFingerprintAndSettingsSignature(t *testing.T) {
	if fingerprint("ab", "") == fingerprint("a", "b") {
		t.Fatal("parts must be delimited")
	}
	one, two := 3, 3
	a := model.RunConfig{Threads: 4, DurationSec: 20, Rounds: 3, CapacityRounds: 2, LoadLevels: []float64{0.5}, CooldownSec: &one, ProbeRate: &two}
	b := a
	if settingsSignature(a, "enforce", "orm") != settingsSignature(b, "enforce", "orm") {
		t.Fatal("same settings, same signature")
	}
	b.DurationSec = 30
	if settingsSignature(a, "enforce", "orm") == settingsSignature(b, "enforce", "orm") {
		t.Fatal("a longer measurement window is a different measurement")
	}
	if settingsSignature(a, "enforce", "orm") == settingsSignature(a, "off", "orm") {
		t.Fatal("the SQL audit mode decides whether an ORM endpoint is valid")
	}
	if settingsSignature(a, "enforce", "framework") != settingsSignature(a, "off", "framework") {
		t.Fatal("frameworks have no SQL audit")
	}
}

// Energy settings decide what an energy number means, so changing any of them must stop a stored
// result from standing in for a fresh measurement.
func TestEnergySettingsAreInTheMeasurementSignature(t *testing.T) {
	cool, probe := 3, 10
	base := model.RunConfig{Threads: 4, DurationSec: 20, Rounds: 3, CapacityRounds: 2,
		LoadLevels: []float64{0.5}, CooldownSec: &cool, ProbeRate: &probe}
	if err := base.Normalize(); err != nil {
		t.Fatal(err)
	}
	sig := func(c model.RunConfig) string { return settingsSignature(c, "enforce", "framework") }
	for _, tc := range []struct {
		name  string
		patch func(*model.RunConfig)
	}{
		{"energy window length", func(c *model.RunConfig) { c.EnergyDurationSec = 60 }},
		{"energy repetitions", func(c *model.RunConfig) { c.EnergyRounds = 7 }},
		{"idle windows per side", func(c *model.RunConfig) { c.IdleWindows = 4 }},
		{"idle window length", func(c *model.RunConfig) { c.IdleWindowSec = 15 }},
		{"baseline spread limit", func(c *model.RunConfig) { c.IdleMaxSpread = 0.2 }},
		{"baseline drift limit", func(c *model.RunConfig) { c.IdleMaxDrift = 0.2 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.patch(&changed)
			if sig(base) == sig(changed) {
				t.Fatalf("changing the %s must invalidate stored measurements", tc.name)
			}
		})
	}
}

// The redesign changed what every stored energy number means, so no pre-v3 result may be carried over.
func TestMethodVersionBumpInvalidatesPreV3Results(t *testing.T) {
	if frameworkMethodVersion < 7 {
		t.Fatalf("the framework method version must be bumped past 6, got %d", frameworkMethodVersion)
	}
	if ormMethodVersion < 9 {
		t.Fatalf("the ORM method version must be bumped past 8, got %d", ormMethodVersion)
	}
	if methodVersionOf(config.KindORM) == methodVersionOf(config.KindFramework) {
		t.Fatal("the two suites keep independent method versions")
	}
	// A fingerprint built with the old method version cannot match one built with the new one.
	old := fingerprint("6", "framework", "go-gin", "src", "kit")
	current := fingerprint(itoa(frameworkMethodVersion), "framework", "go-gin", "src", "kit")
	if old == current {
		t.Fatal("the method version must be part of the fingerprint")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// The scenario "a contributor added one framework and a measurement of another one failed", planned the way a
// partial run plans it (reusable, reuseOf, missingCount, references, needsPhaseB, ratesMatch).
func TestPartialRunNewFrameworkAndOneBrokenEndpoint(t *testing.T) {
	eps := []string{"json", "query", "route"}
	cfg := model.RunConfig{Mode: model.ModePartial, Endpoints: eps, Connections: []int{64}, LoadLevels: []float64{0.5, 0.9}}
	implOf := func(id string) *config.Implementation { return &config.Implementation{Kind: "framework", ID: id} }

	// Three implementations measured earlier. The reference of an endpoint is the capacity of the slowest valid
	// one: json 1000, query 800, route 900. Their fixed levels were driven at 50 % and 90 % of it.
	caps := map[string]map[string]float64{
		"go-a": {"json": 1000, "query": 800, "route": 900},
		"go-b": {"json": 1200, "query": 900, "route": 1000},
		"go-c": {"json": 1500, "query": 950, "route": 1100},
	}
	ref0 := map[string]float64{"json": 1000, "query": 800, "route": 900}
	build := func(id, fp string, c, ref map[string]float64) *model.IntegrationResult {
		ir := &model.IntegrationResult{Kind: "framework", ID: id, Status: "ok", Fingerprint: fp, Audit: &model.AuditResult{}}
		for _, ep := range eps {
			ir.Endpoints = append(ir.Endpoints, &model.EndpointResult{Endpoint: ep, Connections: 64, Valid: true, Levels: []*model.LevelResult{
				levelOf("capacity", 0, 1e6, lvl(c[ep], 1)),
				levelOf("fixed", 0.5, float64(targetRate(0.5, ref[ep])), lvl(0.5*ref[ep], 1)),
				levelOf("fixed", 0.9, float64(targetRate(0.9, ref[ep])), lvl(0.9*ref[ep], 1)),
			}})
		}
		return ir
	}
	stored := map[string]*model.IntegrationResult{}
	for id, c := range caps {
		stored[id] = build(id, "fp-"+id, c, ref0)
	}

	// carried returns what a partial run keeps of an unchanged implementation.
	carried := func(id string) *model.IntegrationResult {
		fresh := &model.IntegrationResult{Fingerprint: "fp-" + id}
		if !reusable(cfg, implOf(id), fresh, stored[id]) {
			t.Fatalf("%s is unchanged and must be carried over", id)
		}
		return reuseOf(stored[id], cfg)
	}

	// 1. The new framework has nothing stored: everything of it is measured. The unchanged ones measure nothing
	//    in phase A, and nothing in phase B either while the new one is not the slowest on any endpoint.
	newFresh := &model.IntegrationResult{Fingerprint: "fp-go-n"}
	if reusable(cfg, implOf("go-n"), newFresh, nil) {
		t.Fatal("a new framework has no stored result to carry over")
	}
	if got := missingCount(&model.IntegrationResult{}, cfg, implOf("go-n")); got != 3 {
		t.Fatalf("a new framework is measured on all %d endpoints, got %d", 3, got)
	}
	fast := build("go-n", "fp-go-n", map[string]float64{"json": 2000, "query": 1000, "route": 1200}, ref0)
	for _, id := range []string{"go-a", "go-b", "go-c"} {
		ru := carried(id)
		if len(ru.Endpoints) != 3 || missingCount(ru, cfg, implOf(id)) != 0 {
			t.Fatalf("%s: all endpoints are kept and none is missing: %d kept, %d missing", id, len(ru.Endpoints), missingCount(ru, cfg, implOf(id)))
		}
		refs := references([]*model.IntegrationResult{carried("go-a"), carried("go-b"), carried("go-c"), fast})
		if needsPhaseB(cfg, ru, refs) {
			t.Fatalf("%s: a faster newcomer leaves the reference alone, so only the newcomer runs", id)
		}
	}

	// 2. A newcomer slower than the others on one endpoint lowers that endpoint's reference. The others keep every
	//    capacity run, and repeat only the fixed-rate levels of that single endpoint.
	slow := build("go-n", "fp-go-n", map[string]float64{"json": 2000, "query": 500, "route": 1200}, ref0)
	refs := references([]*model.IntegrationResult{carried("go-a"), carried("go-b"), carried("go-c"), slow})
	for _, id := range []string{"go-a", "go-b", "go-c"} {
		ru := carried(id)
		if !needsPhaseB(cfg, ru, refs) {
			t.Fatalf("%s: a lower reference for query means its fixed levels were driven at the wrong load", id)
		}
		var again []string
		for _, er := range ru.Endpoints {
			if !ratesMatch(er, refs[refKey(er)], cfg.LoadLevels) {
				again = append(again, er.Endpoint)
			}
		}
		if len(again) != 1 || again[0] != "query" {
			t.Fatalf("%s: only the fixed levels of query are repeated, got %v", id, again)
		}
		if got := capacityOnly(findEndpoint(ru, "query", 64).Levels); len(got) != 1 || got[0].Kind != "capacity" {
			t.Fatalf("%s: the capacity run of query is kept", id)
		}
	}

	// 3. The measurement of one endpoint of an unchanged framework failed (Zrk failed, a timeout): that endpoint,
	//    and only that one, is measured again.
	flaky := build("go-b", "fp-go-b", caps["go-b"], ref0)
	flaky.Endpoints[2].Valid, flaky.Endpoints[2].InvalidReason, flaky.Endpoints[2].Levels = false, "Zrk failed: exit status 1", nil
	stored["go-b"] = flaky
	ru := carried("go-b")
	if len(ru.Endpoints) != 2 || missingCount(ru, cfg, implOf("go-b")) != 1 || findEndpoint(ru, "route", 64) != nil {
		t.Fatalf("only route is measured again: kept %d, missing %d", len(ru.Endpoints), missingCount(ru, cfg, implOf("go-b")))
	}

	// 4. Changing the source of a framework changes its fingerprint (the source hash is part of it): the whole
	//    framework is measured again, because a change in one handler can move every other endpoint.
	if reusable(cfg, implOf("go-b"), &model.IntegrationResult{Fingerprint: "fp-go-b-edited"}, stored["go-b"]) {
		t.Fatal("an edited framework is never carried over")
	}
}
