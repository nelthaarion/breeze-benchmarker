package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/spec"
)

func TestORMControlProtocol(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/_bench/run" {
			t.Errorf("wrong control route")
		}
		var c ormCommand
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Error(err)
		}
		if c.Concurrency != 7 || c.Rate != 100 || c.Endpoint != "orm_single" {
			t.Errorf("wrong command: %+v", c)
		}
		_ = json.NewEncoder(w).Encode(ormSummary{Driver: "orm-direct-v1", StartNS: 1000000000, EndNS: 1100000000, DurationUS: 100000, Operations: 10, MeanUS: 10, P50: 8, P90: 12, P95: 13, P99: 14, RateRatio: 1})
	}))
	defer server.Close()
	result, _, err := requestORM(context.Background(), strings.TrimPrefix(server.URL, "http://"), ormCommand{Endpoint: "orm_single", Concurrency: 7, Rate: 100, DurationMS: 100})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.Operations != 10 {
		t.Fatal("control must make exactly one request, never HTTP per operation")
	}
}
func TestORMConcurrencyIndependentOfHTTPSweep(t *testing.T) {
	cfg := model.RunConfig{Connections: []int{64, 256}, ORMConcurrency: 7, Endpoints: []string{"orm_single"}}
	got := cfg.ConnectionsFor(model.SuiteORM)
	if len(got) != 1 || got[0] != 7 {
		t.Fatal(got)
	}
	if n := missingCount(&model.IntegrationResult{}, cfg, &config.Implementation{Kind: model.SuiteORM}); n != 1 {
		t.Fatalf("ORM must not sweep HTTP connections: %d", n)
	}
	if n := len(cfg.ConnectionsFor(model.SuiteFramework)); n != 2 {
		t.Fatalf("framework sweep lost: %d", n)
	}
}
func TestORMEnvironmentDoesNotDependOnZrk(t *testing.T) {
	a := model.Environment{CPUModel: "test", ZrkVersion: "old", ZrkCommit: "old", DBPoolSize: 10}
	b := a
	b.ZrkVersion = "new"
	b.ZrkCommit = "new"
	b.LoadgenCPUSet = "4"
	if a.Signature(true) != b.Signature(true) {
		t.Fatal("direct ORM signature depends on unused Zrk")
	}
	if a.Signature(false) == b.Signature(false) {
		t.Fatal("framework signature must include Zrk")
	}
	b.DBPoolSize = 20
	if a.Signature(true) == b.Signature(true) {
		t.Fatal("ORM signature must include database pool")
	}
}
func TestRejectMalformedORMResults(t *testing.T) {
	good := ormSummary{Driver: "orm-direct-v1", StartNS: 1000000000, EndNS: 1100000000, DurationUS: 100000, Operations: 10, P50: 8, P90: 12, P95: 13, P99: 14}
	if err := validateORMSummary(good, ormCommand{}); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Driver = "zrk"
	if validateORMSummary(bad, ormCommand{}) == nil {
		t.Fatal("wrong protocol accepted")
	}
	bad = good
	bad.P90 = 1
	if validateORMSummary(bad, ormCommand{}) == nil {
		t.Fatal("bad histogram accepted")
	}
	bad = good
	bad.DurationUS = 200000
	if validateORMSummary(bad, ormCommand{}) == nil {
		t.Fatal("bad window accepted")
	}
}

func TestORMInvokeBypassesZrk(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		if req.URL.Path != "/_bench/run" {
			t.Error(req.URL.Path)
		}
		http.Error(w, "sentinel direct control failure", 400)
	}))
	defer server.Close()
	r := &Runner{} // deliberately no Zrk executor, platform, Docker or DB: no framework path is usable
	s := &session{suite: model.SuiteORM, addr: strings.TrimPrefix(server.URL, "http://"), run: &model.Run{ID: "test", Config: model.RunConfig{DurationSec: 1}}}
	_, err := r.invoke(context.Background(), s, spec.Endpoint{ID: "orm_single"}, 10, 0)
	if calls != 1 || err == nil || !strings.Contains(err.Error(), "sentinel direct control failure") {
		t.Fatalf("did not use direct driver: calls=%d err=%v", calls, err)
	}
}
