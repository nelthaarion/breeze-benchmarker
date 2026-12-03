package runner

import (
	"strings"
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/store"
)

func TestInspectCoverageReportsMissingAndPartialImplementations(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	reg := config.NewRegistry("../../../frameworks", "../../../orms")
	if err := reg.Scan(); err != nil {
		t.Fatal(err)
	}
	// The fixture only needs one registered implementation to check that snapshot coverage is read.
	var chosen *config.Implementation
	for _, impl := range reg.List(config.KindFramework) {
		if impl.ID == "go-breeze" {
			chosen = impl
			break
		}
	}
	if chosen == nil {
		t.Skip("go-breeze fixture directory is not present")
	}
	env := &model.Environment{CPUModel: "test", LogicalCPUs: 8}
	old := &model.IntegrationResult{Kind: chosen.Kind, ID: chosen.ID, Status: "ok", EnvSig: env.Signature(false), Fingerprint: "fp"}
	old.Endpoints = []*model.EndpointResult{{Endpoint: "plaintext", Connections: 64, Valid: true, Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}},
		{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}}}}
	if err := st.SaveSnapshot(&model.Run{ID: "snapshot", Status: "completed", Environment: env, Integrations: []*model.IntegrationResult{old}}); err != nil {
		t.Fatal(err)
	}
	coverage, err := InspectCoverage(st, reg, config.KindFramework, chosen.ID, []int{64}, 100, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if len(coverage) != 1 {
		t.Fatalf("got %d coverage entries", len(coverage))
	}
	if coverage[0].State != "partial" || coverage[0].Present != 1 || coverage[0].Total <= 1 {
		t.Fatalf("coverage=%+v; expected one endpoint present and remaining endpoints missing", coverage[0])
	}
}

func TestFindEndpointAcceptsMissingIntegration(t *testing.T) {
	if findEndpoint(nil, "json", 64) != nil {
		t.Fatal("nil integration must be treated as missing")
	}
}

func TestInspectCoverageUsesEnergyRoundsOnlyWhenEnergyWasAvailable(t *testing.T) {
	reg := config.NewRegistry("../../../frameworks", "../../../orms")
	if err := reg.Scan(); err != nil {
		t.Fatal(err)
	}
	var chosen *config.Implementation
	for _, impl := range reg.List(config.KindFramework) {
		if impl.ID == "go-breeze" {
			chosen = impl
			break
		}
	}
	if chosen == nil {
		t.Skip("go-breeze fixture directory is not present")
	}
	cfg := model.RunConfig{Rounds: 2, EnergyRounds: 4, RateRampStart: 100, RateRampEnd: 5000}
	impl := &model.IntegrationResult{Kind: chosen.Kind, ID: chosen.ID, Status: "ok", Fingerprint: "fp",
		Endpoints: []*model.EndpointResult{{Endpoint: "plaintext", Connections: 64, Valid: true,
			Levels: []*model.LevelResult{{Kind: "capacity", Rounds: []model.RoundResult{{Round: 1}}},
				{Kind: "ramp", RateRampStart: 100, RateRampEnd: 5000, Rounds: []model.RoundResult{{Round: 1}, {Round: 2}}}}}}}

	for _, tc := range []struct {
		power bool
		state string
	}{
		{power: false, state: "complete"}, // no RAPL: the ramp uses the ordinary two rounds
		{power: true, state: "missing"},   // RAPL: the dataset promises four energy rounds
	} {
		st, err := store.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		snap := &model.Run{ID: "snapshot", Status: "completed", Config: cfg,
			Environment: &model.Environment{PowerAvailable: tc.power}, Integrations: []*model.IntegrationResult{impl}}
		if err := st.SaveSnapshot(snap); err != nil {
			t.Fatal(err)
		}
		cov, err := InspectCoverage(st, reg, config.KindFramework, chosen.ID, []int{64}, 100, 5000)
		if err != nil {
			t.Fatal(err)
		}
		if len(cov) != 1 {
			t.Fatalf("power=%v: coverage=%+v", tc.power, cov)
		}
		missing := strings.Join(cov[0].Missing, ",")
		hasPlaintext := false
		for _, m := range cov[0].Missing {
			hasPlaintext = hasPlaintext || m == "plaintext@64"
		}
		if tc.power == false && hasPlaintext {
			t.Fatalf("without RAPL a two-round ramp is complete; missing=%s", missing)
		}
		if tc.power == true && !hasPlaintext {
			t.Fatalf("with RAPL the four energy rounds are required; missing=%s", missing)
		}
	}
}
