package runner

import (
	"math"
	"testing"

	"benchplatform/internal/model"
)

func TestAttributeEnergyIsDynamicEnergyTimesCPUShare(t *testing.T) {
	// 20 s window used 1000 J; the machine idles at 20 W (400 J), so 600 J are dynamic.
	// The system under test used 8 of the 12 busy CPU seconds: it gets two thirds, 400 J = 20 W.
	power, joules, ok := attributeEnergy(1000, 20, 20, 8, 12)
	if !ok || math.Abs(joules-400) > 1e-9 || math.Abs(power-20) > 1e-9 {
		t.Fatalf("got %v W, %v J, ok=%v; want 20 W, 400 J", power, joules, ok)
	}
	if _, j, _ := attributeEnergy(1000, 20, 20, 30, 12); math.Abs(j-600) > 1e-9 {
		t.Fatalf("a share above 100%% is capped at the dynamic energy, got %v", j)
	}
	if _, _, ok := attributeEnergy(300, 20, 20, 8, 12); ok {
		t.Fatal("a window that used less than the idle baseline cannot be attributed")
	}
	if _, _, ok := attributeEnergy(1000, 20, 20, 8, 0); ok {
		t.Fatal("no host CPU activity, no attribution")
	}
	if _, _, ok := attributeEnergy(0, 20, 20, 8, 12); ok {
		t.Fatal("a RAPL counter that did not advance gives nothing")
	}
}

func TestLoadgenBoundNeedsNearlyAllThreadsBusy(t *testing.T) {
	if !loadgenBound(36, 10, 4) { // 3.6 cores busy of 4 threads
		t.Fatal("Zrk using 90% of its OS threads is the bottleneck")
	}
	if loadgenBound(20, 10, 4) { // 2 cores of 4: waiting for the server
		t.Fatal("a mostly idle load generator is not the bottleneck")
	}
	if loadgenBound(10, 0, 4) || loadgenBound(10, 10, 0) {
		t.Fatal("no wall time or no threads: no verdict")
	}
}

func TestLoadgenBoundUsesZrkProcessCPU(t *testing.T) {
	if !loadgenBound(36, 10, 4) {
		t.Fatal("3.6 busy cores of 4 is a load-generator bound")
	}
	if loadgenBound(20, 10, 4) {
		t.Fatal("2 busy cores of 4 is not a load-generator bound")
	}
}

func TestLevelRemembersALoadGeneratorBottleneck(t *testing.T) {
	rounds := []model.RoundResult{{Round: 1}, {Round: 2, LoadgenBound: true}}
	if !levelOf("capacity", 0, 1e6, rounds).LoadgenBound {
		t.Fatal("one bound round makes the capacity a floor")
	}
	if levelOf("capacity", 0, 1e6, rounds[:1]).LoadgenBound {
		t.Fatal("no bound round, no flag")
	}
}

func TestFixedRateClientBackpressureInvalidatesLatency(t *testing.T) {
	in := synthetic()
	in.threads = 4
	in.res.RateRatio = 0.91
	rr, _, _ := buildRound(in)
	if !rr.LoadgenBound {
		t.Fatal("a fixed-rate client that delivered less than 97% of its schedule must be flagged")
	}
	for _, key := range []string{model.MLatAvg, model.MLatP50, model.MLatP90, model.MLatP95, model.MLatP99} {
		if metric := rr.Metrics[key]; metric.Available || metric.Value != nil || metric.Reason == "" {
			t.Errorf("%s must be unavailable when Zrk misses the offered rate: %+v", key, metric)
		}
	}
	if metric := rr.Metrics[model.MThroughput]; !metric.Available || metric.Value == nil {
		t.Fatal("achieved throughput remains a useful lower bound")
	}
}

func TestClientLimitedFixedLevelIsNotMislabelledSUTSaturated(t *testing.T) {
	rounds := []model.RoundResult{{Round: 1, LoadgenBound: true}}
	if level := levelOf("fixed", 0.9, 1000, rounds); level.Saturated {
		t.Fatal("a client-limited run must not be labelled as SUT saturation")
	}
}
