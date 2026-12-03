package runner

import (
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/store"
)

func partialCfg() model.RunConfig {
	// A normalized run always has rounds >= 1; the fixture reflects that (rampMatches requires it).
	return model.RunConfig{Mode: model.ModePartial, Endpoints: []string{"json"}, Connections: []int{64},
		RateRampStart: 100, RateRampEnd: 5000, Rounds: 2}
}

func stored(fp string) *model.IntegrationResult {
	ramp := &model.LevelResult{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}
	return &model.IntegrationResult{Kind: model.SuiteFramework, ID: "go-gin", Status: "ok", Fingerprint: fp,
		Audit: &model.AuditResult{}, Endpoints: []*model.EndpointResult{{Endpoint: "json", Connections: 64, Valid: true,
			Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}}, ramp}}}}
}

func TestReusableOnlyWhenNothingChanged(t *testing.T) {
	impl := &config.Implementation{Kind: model.SuiteFramework, ID: "go-gin"}
	fresh := &model.IntegrationResult{Fingerprint: "same"}
	cfg := partialCfg()
	if !reusable(cfg, impl, fresh, stored("same")) {
		t.Fatal("identical fingerprint and complete ramp must be carried over")
	}
	if reusable(cfg, impl, &model.IntegrationResult{Fingerprint: "other"}, stored("same")) {
		t.Fatal("changed fingerprint must trigger a new measurement")
	}
	if reusable(cfg, impl, fresh, nil) {
		t.Fatal("new implementation has nothing to carry over")
	}
	full := cfg
	full.Mode = model.ModeFull
	if reusable(full, impl, fresh, stored("same")) {
		t.Fatal("full mode measures everything")
	}
	failed := stored("same")
	failed.Status = "failed"
	if reusable(cfg, impl, fresh, failed) {
		t.Fatal("failed implementation is always retried")
	}
}

func TestOnlyMissingEndpointConnectionPairsAreMeasured(t *testing.T) {
	impl := &config.Implementation{Kind: model.SuiteFramework, ID: "go-gin"}
	cfg := partialCfg()
	cfg.Connections = []int{64, 256}
	cfg.Endpoints = []string{"json", "query"}
	ru := reuseOf(stored("same"), cfg, 2)
	if len(ru.Endpoints) != 1 {
		t.Fatalf("finished json@64 must be kept: %+v", ru.Endpoints)
	}
	if got := missingCount(ru, cfg, impl); got != 3 {
		t.Fatalf("missing=%d, want 3", got)
	}
	changed := partialCfg()
	changed.RateRampEnd = 6000
	if got := reuseOf(stored("same"), changed, 2); len(got.Endpoints) != 0 {
		t.Fatal("a result from another ramp must not be reused")
	}
}

func TestTransientFailuresAreRetriedButAuditFindingsAreKept(t *testing.T) {
	cfg := partialCfg()
	flaky := stored("same")
	flaky.Endpoints[0].Valid = false
	flaky.Endpoints[0].InvalidReason = "Zrk failed: exit status 1"
	if got := reuseOf(flaky, cfg, 2); len(got.Endpoints) != 0 {
		t.Fatal("transient measurement failure must be retried")
	}
	cheat := stored("same")
	cheat.Endpoints[0].Valid = false
	cheat.Endpoints[0].InvalidReason = "conformance failed: 3 of 30 randomised cases wrong"
	cheat.Endpoints[0].Levels = nil
	if got := reuseOf(cheat, cfg, 2); len(got.Endpoints) != 1 {
		t.Fatal("deterministic audit finding should be retained")
	}
}

func TestRampMatchingAndPhaseBPlanning(t *testing.T) {
	ir := stored("x")
	if !rampMatches(ir.Endpoints[0], 100, 5000, 2) {
		t.Fatal("configured ramp should match")
	}
	if rampMatches(ir.Endpoints[0], 100, 6000, 2) {
		t.Fatal("different end rate must not match")
	}
	cfg := partialCfg()
	if needsPhaseB(cfg, ir, nil, 2) {
		t.Fatal("complete ramp should not need phase B")
	}
	cfg.RateRampStart = 200
	if !needsPhaseB(cfg, ir, nil, 2) {
		t.Fatal("changed ramp start must need phase B")
	}
	if got := capacityOnly(ir.Endpoints[0].Levels); len(got) != 1 || got[0].Kind != "capacity" {
		t.Fatalf("capacity should be retained alone: %+v", got)
	}
}

func TestFingerprintAndSettingsSignature(t *testing.T) {
	if fingerprint("ab", "") == fingerprint("a", "b") {
		t.Fatal("parts must be delimited")
	}
	cooldown, probe := 3, 10
	a := model.RunConfig{Threads: 4, DurationSec: 20, Rounds: 2, CapacityRounds: 2, RateRampStart: 100, RateRampEnd: 5000, CooldownSec: &cooldown, ProbeRate: &probe}
	b := a
	if settingsSignature(a, "enforce", model.SuiteORM) != settingsSignature(b, "enforce", model.SuiteORM) {
		t.Fatal("same settings should have same signature")
	}
	b.DurationSec = 30
	if settingsSignature(a, "enforce", model.SuiteORM) == settingsSignature(b, "enforce", model.SuiteORM) {
		t.Fatal("duration change must invalidate results")
	}
	b = a
	b.RateRampEnd = 6000
	if settingsSignature(a, "enforce", model.SuiteFramework) == settingsSignature(b, "enforce", model.SuiteFramework) {
		t.Fatal("rate schedule must be part of signature")
	}
	if settingsSignature(a, "enforce", model.SuiteORM) == settingsSignature(a, "off", model.SuiteORM) {
		t.Fatal("SQL audit mode decides ORM validity")
	}
	if settingsSignature(a, "enforce", model.SuiteFramework) != settingsSignature(a, "off", model.SuiteFramework) {
		t.Fatal("frameworks have no SQL audit")
	}
}

func TestEnergySettingsAreInMeasurementSignature(t *testing.T) {
	cool, probe := 3, 10
	base := model.RunConfig{Threads: 4, DurationSec: 20, Rounds: 2, CapacityRounds: 2, RateRampStart: 100, RateRampEnd: 5000, CooldownSec: &cool, ProbeRate: &probe}
	if err := base.Normalize(); err != nil {
		t.Fatal(err)
	}
	sig := func(c model.RunConfig) string { return settingsSignature(c, "enforce", model.SuiteFramework) }
	tests := []struct {
		name  string
		patch func(*model.RunConfig)
	}{
		{"energy window length", func(c *model.RunConfig) { c.EnergyDurationSec = 60 }},
		{"energy repetitions", func(c *model.RunConfig) { c.EnergyRounds = 7 }},
		{"idle windows per side", func(c *model.RunConfig) { c.IdleWindows = 4 }},
		{"idle window length", func(c *model.RunConfig) { c.IdleWindowSec = 15 }},
		{"baseline spread limit", func(c *model.RunConfig) { c.IdleMaxSpread = .2 }},
		{"baseline drift limit", func(c *model.RunConfig) { c.IdleMaxDrift = .2 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.patch(&changed)
			if sig(base) == sig(changed) {
				t.Fatalf("changing %s must invalidate measurements", tc.name)
			}
		})
	}
}

func TestMethodVersionBumpInvalidatesPreviousResults(t *testing.T) {
	if frameworkMethodVersion < 10 || ormMethodVersion < 12 {
		t.Fatalf("method versions not bumped: framework=%d orm=%d", frameworkMethodVersion, ormMethodVersion)
	}
	if methodVersionOf(model.SuiteORM) == methodVersionOf(model.SuiteFramework) {
		t.Fatal("suite method versions remain independent")
	}
	old := fingerprint("9", model.SuiteFramework, "go-gin", "src", "kit")
	current := fingerprint(itoa(frameworkMethodVersion), model.SuiteFramework, "go-gin", "src", "kit")
	if old == current {
		t.Fatal("method version must be part of fingerprint")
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

func TestRampRequiresEveryConfiguredRound(t *testing.T) {
	ir := endpointWithRamp(1)
	if rampMatches(ir, 100, 5000, 2) {
		t.Fatal("one round must not satisfy a two-round benchmark")
	}
	if !rampMatches(endpointWithRamp(2), 100, 5000, 2) {
		t.Fatal("two complete rounds should match")
	}
}

func endpointWithRamp(n int) *model.EndpointResult {
	rounds := make([]model.RoundResult, n)
	for i := range rounds {
		rounds[i].Round = i + 1
	}
	return &model.EndpointResult{Valid: true, Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}}, {Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: rounds}}}
}

func TestInheritSettingsCopiesTheMeasurementSettings(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := model.RunConfig{Mode: model.ModePartial, Threads: 4, DurationSec: 20, Rounds: 3, CapacityRounds: 1,
		RateRampStart: 200, RateRampEnd: 8000, PayloadValues: 50, MaxErrorRate: 0.02, AuditCases: 40,
		SQLAudit: "report", Seed: 99, ORMConcurrency: 32, Connections: []int{64, 512},
		EnergyDurationSec: 45, EnergyRounds: 4, IdleWindows: 3, IdleWindowSec: 5, IdleMaxSpread: 0.2, IdleMaxDrift: 0.1}
	if err := st.SaveSnapshot(&model.Run{ID: "snapshot", Status: "completed", Config: old}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{St: st}
	got, err := r.InheritSettings(model.RunConfig{Mode: model.ModePartial, Suites: []string{model.SuiteFramework},
		Frameworks: []string{"go-breeze"}, Threads: 16, DurationSec: 10, Rounds: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got.Threads != 4 || got.DurationSec != 20 || got.Rounds != 3 || got.CapacityRounds != 1 ||
		got.RateRampStart != 200 || got.RateRampEnd != 8000 || got.PayloadValues != 50 || got.MaxErrorRate != 0.02 ||
		got.AuditCases != 40 || got.SQLAudit != "report" || got.Seed != 99 || got.ORMConcurrency != 32 ||
		got.EnergyDurationSec != 45 || got.EnergyRounds != 4 || got.IdleWindows != 3 || got.IdleWindowSec != 5 ||
		got.IdleMaxSpread != 0.2 || got.IdleMaxDrift != 0.1 {
		t.Fatalf("the dataset's measurement settings were not inherited: %+v", got)
	}
	if len(got.Connections) != 2 || got.Connections[0] != 64 || got.Connections[1] != 512 {
		t.Fatalf("connections must be inherited too: %v", got.Connections)
	}
	// The selection is the caller's business and must not be overwritten.
	if len(got.Suites) != 1 || got.Suites[0] != model.SuiteFramework || len(got.Frameworks) != 1 || got.Frameworks[0] != "go-breeze" {
		t.Fatalf("the selection was overwritten: %+v", got)
	}
	// The point of inheriting: the settings signature matches the dataset's, so publishing this filtered run
	// keeps every other stored implementation instead of dropping it as incompatible.
	for _, kind := range []string{model.SuiteFramework, model.SuiteORM} {
		if settingsSignature(old, "report", kind) != settingsSignature(got, "report", kind) {
			t.Fatalf("the %s settings signature must match the dataset's after inheriting", kind)
		}
	}
	// Inheriting must not alias the stored slice: a later change to the run config may not mutate the snapshot.
	got.Connections[0] = 999
	again, err := r.InheritSettings(model.RunConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Connections[0] != 64 {
		t.Fatalf("the stored connections were mutated through the inherited config: %v", again.Connections)
	}
}

func TestInheritSettingsIsANoOpWithoutASnapshot(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{St: st}
	got, err := r.InheritSettings(model.RunConfig{Threads: 8, DurationSec: 12})
	if err != nil {
		t.Fatal(err)
	}
	if got.Threads != 8 || got.DurationSec != 12 {
		t.Fatalf("the first run of a dataset has nothing to inherit: %+v", got)
	}
}

func TestReuseOfDropsEndpointsRemovedFromTheContract(t *testing.T) {
	prev := &model.IntegrationResult{Kind: model.SuiteFramework, ID: "go-example", Status: "ok",
		Endpoints: []*model.EndpointResult{{
			Endpoint: "large-json", Connections: 128, Valid: true,
			Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}}, {Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000,
				Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}},
		}}}
	cfg := model.RunConfig{Mode: model.ModePartial, Connections: []int{128}, RateRampStart: 100, RateRampEnd: 5000}
	if ru := reuseOf(prev, cfg, 2); ru == nil || len(ru.Endpoints) != 0 {
		t.Fatalf("a route that is no longer in the contract must not be carried over: %+v", ru)
	}
}

func TestSettledRejectsAnEmptyCapacityLevel(t *testing.T) {
	er := &model.EndpointResult{Valid: true, Levels: []*model.LevelResult{
		{Kind: "capacity"}, // no rounds and no aggregate: a failed capacity run
		{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}},
	}}
	if settled(er, 100, 5000, 2) {
		t.Fatal("an endpoint whose capacity level has no rounds and no aggregate must be measured again")
	}
}
