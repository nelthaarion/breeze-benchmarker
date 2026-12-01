package runner

import (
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
	old.Endpoints = []*model.EndpointResult{{Endpoint: "plaintext", Connections: 64, Valid: true, Levels: []*model.LevelResult{{Kind: "capacity"},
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
