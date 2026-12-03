package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"benchplatform/internal/energy"
)

func TestNormalizeDefaultsToPartialModeAndScalesThreads(t *testing.T) {
	var c RunConfig
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Mode != ModePartial {
		t.Fatalf("mode = %q, want partial", c.Mode)
	}
	if c.Threads < 2 || c.Threads > 16 {
		t.Fatalf("threads = %d, want 2..16", c.Threads)
	}
	if c.DurationSec != 10 {
		t.Fatalf("default duration = %d, want 10", c.DurationSec)
	}
	wantConnections := []int{128, 256, 512}
	if len(c.Connections) != len(wantConnections) {
		t.Fatalf("default connections = %v, want %v", c.Connections, wantConnections)
	}
	for i := range wantConnections {
		if c.Connections[i] != wantConnections[i] {
			t.Fatalf("default connections = %v, want %v", c.Connections, wantConnections)
		}
	}
	full := RunConfig{Mode: ModeFull}
	if err := full.Normalize(); err != nil || full.Mode != ModeFull {
		t.Fatalf("full mode: %v %q", err, full.Mode)
	}
	bad := RunConfig{Mode: "sometimes"}
	if bad.Normalize() == nil {
		t.Fatal("unknown mode must be rejected")
	}
}

func TestZrkThreadsAreIndependentFromConnectionCount(t *testing.T) {
	c := RunConfig{Connections: []int{2}}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Threads != AutoThreads() {
		t.Fatalf("threads = %d, want AutoThreads()=%d", c.Threads, AutoThreads())
	}
	explicit := RunConfig{Threads: 4, Connections: []int{2}}
	if err := explicit.Normalize(); err != nil {
		t.Fatalf("Zrk supports OS thread count independent of connection count: %v", err)
	}
}

func TestDurationIsBounded(t *testing.T) {
	for _, d := range []int{9, 601} {
		c := RunConfig{DurationSec: d}
		if c.Normalize() == nil {
			t.Errorf("duration %d must be rejected", d)
		}
	}
	minimum := RunConfig{DurationSec: 10}
	if err := minimum.Normalize(); err != nil {
		t.Fatalf("10-second measurement duration must be accepted: %v", err)
	}
}

func TestEnvironmentSignature(t *testing.T) {
	a := &Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, PostgresVersion: "18.0"}
	b := *a
	b.PostgresVersion = "18.1"
	b.Kernel = "6.1" // not part of the signature
	if a.Signature(false) != b.Signature(false) {
		t.Fatal("frameworks never touch PostgreSQL: its version must not matter")
	}
	if a.Signature(true) == b.Signature(true) {
		t.Fatal("ORM results depend on the PostgreSQL version")
	}
	b.LogicalCPUs = 16
	if a.Signature(false) == b.Signature(false) {
		t.Fatal("another core count is another machine")
	}
	var none *Environment
	if none.Signature(true) != "" {
		t.Fatal("unknown environment has no signature")
	}
}

// Energy topology changes must not invalidate performance metrics, but they do get
// a separate signature so selected implementations are remeasured for energy.
func TestEnergyTopologyHasSeparateSignature(t *testing.T) {
	isolated := &Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000,
		EnergyMethodology: energy.Name, EnergyQuality: energy.QualityIsolatedDUT,
		DUTHost: "dut-01", DUTCPUModel: "cpu", CPUPackages: 2, LoadgenIsolated: true, LoadgenHost: "loadgen-01"}
	shared := *isolated
	shared.EnergyQuality, shared.LoadgenIsolated = energy.QualitySharedHost, false
	if isolated.Signature(false) != shared.Signature(false) {
		t.Fatal("energy topology must not invalidate performance comparability")
	}
	if isolated.EnergySignature() == shared.EnergySignature() {
		t.Fatal("different energy topologies must have different energy signatures")
	}
	otherCPU := *isolated
	otherCPU.DUTCPUModel = "other cpu"
	if isolated.Signature(false) == otherCPU.Signature(false) {
		t.Fatal("a different DUT CPU must invalidate performance comparability")
	}
	otherDUT := *isolated
	otherDUT.DUTHost = "dut-02"
	if isolated.Signature(false) != otherDUT.Signature(false) {
		t.Fatal("a container hostname is not hardware: it must not invalidate performance comparability")
	}
	withDB := *isolated
	withDB.PostgresVersion = "18.1"
	if isolated.Signature(true) == withDB.Signature(true) {
		t.Fatal("ORM results depend on the PostgreSQL version")
	}
	if isolated.LegacySignature(false) == shared.LegacySignature(false) {
		t.Fatal("legacy signatures must reproduce the old energy-sensitive behavior")
	}
}

func TestPerformanceCompatibleMigratesLegacySignatures(t *testing.T) {
	old := &Environment{CPUModel: "cpu", LogicalCPUs: 8, EnergyQuality: energy.QualityUnavailable}
	current := *old
	current.EnergyQuality = energy.QualitySharedHost
	if !PerformanceCompatible(old.LegacySignature(false), old, &current, false) {
		t.Fatal("legacy snapshot should remain compatible when only energy topology changes")
	}
	current.CPUModel = "different cpu"
	if PerformanceCompatible(old.LegacySignature(false), old, &current, false) {
		t.Fatal("different performance hardware must not be merged")
	}
}

// A snapshot written before hostnames were removed from the performance signature must remain
// mergeable: its stored signature was computed with the old, hostname-inclusive algorithm. The
// migration recomputes that old form from the stored environment, so a container rename (which is
// what Docker does on every recreate) cannot wipe the dataset.
func TestPerformanceCompatibleMigratesHostnameInclusiveSignatures(t *testing.T) {
	old := &Environment{CPUModel: "cpu", LogicalCPUs: 8, DUTHost: "container-old"}
	current := *old
	current.DUTHost = "container-new"
	stored := old.LegacyPerformanceSignature(false)
	if stored == old.Signature(false) {
		t.Fatal("the legacy performance signature must differ from the current one")
	}
	if !PerformanceCompatible(stored, old, &current, false) {
		t.Fatal("a hostname-only change must not make the stored result incompatible")
	}
	current.CPUModel = "different cpu"
	if PerformanceCompatible(stored, old, &current, false) {
		t.Fatal("different performance hardware must not be merged")
	}
}

func TestEnergySettingsAreValidatedAndDefaulted(t *testing.T) {
	var c RunConfig
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.EnergyDurationSec != 30 || c.IdleWindows != 2 || c.IdleWindowSec != 8 {
		t.Fatalf("energy defaults: duration=%d idle_windows=%d idle_window=%d", c.EnergyDurationSec, c.IdleWindows, c.IdleWindowSec)
	}
	if c.Rounds != 2 || c.EnergyRoundCount() != c.Rounds {
		t.Fatalf("energy and latency must use the same two measured rounds: rounds=%d energy_rounds=%d", c.Rounds, c.EnergyRoundCount())
	}
	if c.EnergyDuration() != 30 {
		t.Fatalf("energy window %d", c.EnergyDuration())
	}
	if p := c.BaselinePolicy(); p.MinWindowsPerSide != 2 || p.MaxSpreadRatio <= 0 || p.MaxDriftRatio <= 0 {
		t.Fatalf("baseline policy %+v", p)
	}
	for _, bad := range []RunConfig{
		{EnergyDurationSec: 5}, {EnergyDurationSec: 99999}, {EnergyRounds: 500},
		{IdleWindows: 99}, {IdleWindowSec: 1}, {IdleMaxSpread: 2}, {IdleMaxDrift: -1},
	} {
		if err := bad.Normalize(); err == nil {
			t.Errorf("%+v should not validate", bad)
		}
	}
}

// A run that does not ask for energy settings must still fall back to the plain duration.
func TestEnergyDurationFallsBackToTheMeasurementDuration(t *testing.T) {
	c := RunConfig{DurationSec: 45}
	if c.EnergyDuration() != 45 {
		t.Fatalf("without an explicit energy duration the normal one is used, got %d", c.EnergyDuration())
	}
	if c.EnergyRoundCount() != 0 {
		t.Fatalf("rounds fall through too, got %d", c.EnergyRoundCount())
	}
}

func TestMetricKindsSeparateMeasurementsFromEstimates(t *testing.T) {
	if KindOf(MPackageJ) != KindMeasurement {
		t.Fatal("package energy is read from hardware")
	}
	if KindOf(MDynPackageJ) != KindDerived || KindOf(MEnergyPerSuccess) != KindDerived {
		t.Fatal("anything that subtracts the baseline is derived")
	}
	for _, k := range []string{MAttrPower, MAttrEnergyPerReq, MAttrEnergyPerOp} {
		if KindOf(k) != KindEstimate {
			t.Errorf("%s is the deprecated CPU-share estimate", k)
		}
	}
	if KindOf(MThroughput) != KindMeasurement {
		t.Fatal("non-energy metrics default to measurement")
	}
	if IsEnergyMetric(MThroughput) || !IsEnergyMetric(MEnergyPerSuccess) {
		t.Fatal("IsEnergyMetric must identify exactly the energy keys")
	}
}

func TestEveryEnergyMetricHasAUnitAndIsOrdered(t *testing.T) {
	for _, k := range []string{MPackageJ, MPackageW, MIdlePowerBeforeW, MIdlePowerAfterW, MIdleEnergyJ,
		MDynPackageJ, MDynPackageW, MEnergyPerSuccess, MEnergyPer1M, MWallEnergyJ, MWallPowerW} {
		if Units[k] == "" {
			t.Errorf("%s has no unit", k)
		}
		if !IsMetric(k) {
			t.Errorf("%s is not recognised as a metric", k)
		}
		found := false
		for _, o := range MetricOrder {
			found = found || o == k
		}
		if !found {
			t.Errorf("%s is missing from MetricOrder, so it would never be exported", k)
		}
	}
}

func TestUnmeasuredEnergyCarriesTheReasonAndNoValues(t *testing.T) {
	em := Unmeasured("no powercap", energy.QualityUnavailable)
	if em.Quality != energy.QualityUnavailable || em.Unavailable != "no powercap" {
		t.Fatalf("%+v", em)
	}
	if em.PackageEnergyJ != 0 || em.DynamicPackageJ != 0 || em.Source != EnergySourceNone {
		t.Fatalf("an unmeasured record must carry no numbers: %+v", em)
	}
	if em.Methodology != energy.Name {
		t.Fatalf("even an unavailable record states the methodology, got %q", em.Methodology)
	}
}

func TestConnectionCountsNeedNotDivideZrkThreads(t *testing.T) {
	c := RunConfig{Threads: 6, Connections: []int{64, 100, 257}}
	if err := c.Normalize(); err != nil {
		t.Fatalf("Zrk -t and -c are independent: %v", err)
	}
}

// LegacySignature must reproduce the pre-split algorithm byte for byte: an old snapshot stores that
// digest, and PerformanceCompatible uses it to decide whether the stored result may be merged.
func TestLegacySignatureMatchesThePreSplitAlgorithm(t *testing.T) {
	e := &Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, Arch: "amd64",
		ZrkCommit: "abc", ZrkVersion: "3.0.5", SUTCPUs: "", SUTMemory: "2g", SUTCPUSet: "", LoadgenCPUSet: "",
		PostgresVersion: "18", DBPoolSize: 10,
		EnergyMethodology: energy.Name, EnergyQuality: energy.QualitySharedHost, DUTHost: "dut-01",
		DUTCPUModel: "cpu", CPUPackages: 2, LoadgenIsolated: false, LoadgenHost: "loadgen-01", ExternalMeter: ""}
	h := sha256.New()
	fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|zrk=%s|zrk_version=%s|sutcpus=%s|sutmem=%s|sutset=%s|loadset=%s",
		e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.ZrkCommit, e.ZrkVersion, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet, e.LoadgenCPUSet)
	fmt.Fprintf(h, "|energy=%s|quality=%s|dut=%s|dutcpu=%s|pkgs=%d|isolated=%t|loadgen=%s|meter=%s",
		e.EnergyMethodology, e.EnergyQuality, e.DUTHost, e.DUTCPUModel, e.CPUPackages, e.LoadgenIsolated,
		e.LoadgenHost, e.ExternalMeter)
	want := hex.EncodeToString(h.Sum(nil))[:16]
	if got := e.LegacySignature(false); got != want {
		t.Fatalf("LegacySignature = %s, want the pre-split digest %s", got, want)
	}
}

func TestLegacyPerformanceSignatureMatchesTheHostnameInclusiveAlgorithm(t *testing.T) {
	e := &Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, Arch: "amd64",
		ZrkCommit: "abc", ZrkVersion: "3.0.5", SUTCPUs: "", SUTMemory: "2g", SUTCPUSet: "", LoadgenCPUSet: "",
		DUTHost: "container-old", DUTCPUModel: "cpu", DUTLogicalCPUs: 16}
	h := sha256.New()
	fmt.Fprintf(h, "cpu=%s|n=%d|mem=%d|arch=%s|zrk=%s|zrk_version=%s|sutcpus=%s|sutmem=%s|sutset=%s|loadset=%s",
		e.CPUModel, e.LogicalCPUs, e.MemTotalMB, e.Arch, e.ZrkCommit, e.ZrkVersion, e.SUTCPUs, e.SUTMemory, e.SUTCPUSet, e.LoadgenCPUSet)
	fmt.Fprintf(h, "|dut=%s|dutcpu=%s|dutn=%d", e.DUTHost, e.DUTCPUModel, e.DUTLogicalCPUs)
	want := hex.EncodeToString(h.Sum(nil))[:16]
	if got := e.LegacyPerformanceSignature(false); got != want {
		t.Fatalf("LegacyPerformanceSignature = %s, want the old hostname-inclusive digest %s", got, want)
	}
}
