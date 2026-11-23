package sysmetrics

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func fakeDomain(t *testing.T, root, name, energy, max string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "energy_uj"), []byte(energy+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "max_energy_range_uj"), []byte(max+"\n"), 0o644)
}

func TestOpenRAPLUnavailableGivesReason(t *testing.T) {
	r, reason := OpenRAPL(t.TempDir())
	if r != nil || reason == "" {
		t.Fatalf("expected unavailable with a reason, got %v %q", r, reason)
	}
}

func TestRAPLPackagesOnlyAndJoules(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl:1", "2000000", "100000000")
	fakeDomain(t, root, "intel-rapl:0:0", "5", "100") // sub-domain must be ignored
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	before, err := r.Read()
	if err != nil || len(before) != 2 {
		t.Fatalf("%v %v", before, err)
	}
	after := []uint64{before[0] + 3_000_000, before[1] + 1_500_000}
	if j := r.Joules(before, after); math.Abs(j-4.5) > 1e-9 {
		t.Fatalf("joules = %v, want 4.5", j)
	}
}

func TestRAPLWrapAround(t *testing.T) {
	r := &RAPL{paths: []string{"x"}, max: []uint64{1_000_000}}
	// counter wrapped: 900000 -> (max) -> 100000 means 200000 µJ elapsed
	if j := r.Joules([]uint64{900_000}, []uint64{100_000}); math.Abs(j-0.2) > 1e-9 {
		t.Fatalf("joules = %v, want 0.2", j)
	}
}
