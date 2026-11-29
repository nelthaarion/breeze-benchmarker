package runner

import (
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
)

func partialCfg() model.RunConfig {
	return model.RunConfig{Mode: model.ModePartial, Endpoints: []string{"json"}, Connections: []int{64}, RateRampStart: 100, RateRampEnd: 5000}
}

func stored(fp string) *model.IntegrationResult {
	ramp := &model.LevelResult{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}
	return &model.IntegrationResult{Kind: model.SuiteFramework, ID: "go-gin", Status: "ok", Fingerprint: fp,
		Audit: &model.AuditResult{}, Endpoints: []*model.EndpointResult{{Endpoint: "json", Connections: 64, Valid: true,
			Levels: []*model.LevelResult{{Kind: "capacity"}, ramp}}}}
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
	ru := reuseOf(stored("same"), cfg)
	if len(ru.Endpoints) != 1 {
		t.Fatalf("finished json@64 must be kept: %+v", ru.Endpoints)
	}
	if got := missingCount(ru, cfg, impl); got != 3 {
		t.Fatalf("missing=%d, want 3", got)
	}
	changed := partialCfg()
	changed.RateRampEnd = 6000
	if got := reuseOf(stored("same"), changed); len(got.Endpoints) != 0 {
		t.Fatal("a result from another ramp must not be reused")
	}
}

func TestTransientFailuresAreRetriedButAuditFindingsAreKept(t *testing.T) {
	cfg := partialCfg()
	flaky := stored("same")
	flaky.Endpoints[0].Valid = false
	flaky.Endpoints[0].InvalidReason = "Zrk failed: exit status 1"
	if got := reuseOf(flaky, cfg); len(got.Endpoints) != 0 {
		t.Fatal("transient measurement failure must be retried")
	}
	cheat := stored("same")
	cheat.Endpoints[0].Valid = false
	cheat.Endpoints[0].InvalidReason = "conformance failed: 3 of 30 randomised cases wrong"
	cheat.Endpoints[0].Levels = nil
	if got := reuseOf(cheat, cfg); len(got.Endpoints) != 1 {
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
	if needsPhaseB(cfg, ir, nil) {
		t.Fatal("complete ramp should not need phase B")
	}
	cfg.RateRampStart = 200
	if !needsPhaseB(cfg, ir, nil) {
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
	return &model.EndpointResult{Valid: true, Levels: []*model.LevelResult{{Kind: "capacity"}, {Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: rounds}}}
}
