package sysmetrics

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDomain writes one powercap domain. max == "" omits max_energy_range_uj entirely.
func fakeDomain(t *testing.T, root, id, name, energy, max string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "name"), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "energy_uj"), []byte(energy+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if max != "" {
		if err := os.WriteFile(filepath.Join(dir, "max_energy_range_uj"), []byte(max+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// bump returns a reading with every counter advanced by the given micro-joules.
func bump(r Reading, by ...uint64) Reading {
	out := Reading{Wall: r.Wall.Add(0), Mono: r.Mono, UJ: append([]uint64(nil), r.UJ...), Missing: r.Missing}
	for i := range out.UJ {
		if i < len(by) {
			out.UJ[i] += by[i]
		}
	}
	return out
}

func domainByKey(r *RAPL, key string) (Domain, bool) {
	for _, d := range r.Domains() {
		if d.Key == key {
			return d, true
		}
	}
	return Domain{}, false
}

func TestOpenRAPLUnavailableGivesReason(t *testing.T) {
	r, reason := OpenRAPL(t.TempDir())
	if r != nil || reason == "" {
		t.Fatalf("expected unavailable with a reason, got %v %q", r, reason)
	}
	if !strings.Contains(reason, "no RAPL domains") {
		t.Fatalf("the reason must say what is missing, got %q", reason)
	}
}

func TestRAPLSumsEveryPhysicalPackageExactlyOnce(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl:1", "package-1", "2000000", "100000000")
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	if r.Packages() != 2 {
		t.Fatalf("packages = %d, want 2", r.Packages())
	}
	before, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	after := bump(before, 3_000_000, 1_500_000)
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-4.5) > 1e-9 {
		t.Fatalf("package energy = %v J, want 4.5 (3.0 + 1.5 over two packages)", d.PackageJ)
	}
	if d.Packages != 2 {
		t.Fatalf("delta reports %d packages, want 2", d.Packages)
	}
	// Individual domain readings must survive for diagnostics.
	if math.Abs(d.PerDomainJ["package-0"]-3) > 1e-9 || math.Abs(d.PerDomainJ["package-1"]-1.5) > 1e-9 {
		t.Fatalf("per-domain readings lost: %v", d.PerDomainJ)
	}
}

func TestRAPLNeverAddsASubdomainToItsParent(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl:0:0", "core", "500000", "100000000")
	fakeDomain(t, root, "intel-rapl:0:1", "dram", "300000", "100000000")
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	if r.Packages() != 1 {
		t.Fatalf("a package with two sub-domains is one package, got %d", r.Packages())
	}
	before, _ := r.Read()
	after := bump(before, 2_000_000, 1_000_000, 400_000)
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-2) > 1e-9 {
		t.Fatalf("package energy = %v J, want 2.0: core and dram are INSIDE package-0 and must not be added", d.PackageJ)
	}
	if math.Abs(d.PerDomainJ["package-0/core"]-1) > 1e-9 || math.Abs(d.PerDomainJ["package-0/dram"]-0.4) > 1e-9 {
		t.Fatalf("sub-domain readings must be preserved separately: %v", d.PerDomainJ)
	}
}

func TestRAPLNeverAddsPsysToThePackages(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl:1", "psys", "9000000", "100000000") // a SUPERSET of package-0
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	if r.Packages() != 1 {
		t.Fatalf("psys is not a CPU package: packages = %d, want 1", r.Packages())
	}
	before, _ := r.Read()
	after := bump(before, 2_000_000, 7_000_000)
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-2) > 1e-9 {
		t.Fatalf("package energy = %v J, want 2.0: psys contains the package and must not be summed with it", d.PackageJ)
	}
	if !d.HasPlatform || math.Abs(d.PlatformJ-7) > 1e-9 {
		t.Fatalf("psys must still be reported separately, got %v / %v", d.HasPlatform, d.PlatformJ)
	}
}

func TestRAPLIgnoresTheSamePackageSeenThroughASecondControlType(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl-mmio:0", "package-0", "1000000", "100000000")
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	if r.Packages() != 1 {
		t.Fatalf("intel-rapl:0 and intel-rapl-mmio:0 are one physical package, got %d", r.Packages())
	}
	d, _ := domainByKey(r, "package-0#intel-rapl-mmio")
	if d.Counted {
		t.Fatal("the MMIO view of a package must never be counted")
	}
	before, _ := r.Read()
	after := bump(before, 2_000_000, 2_000_000)
	delta, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(delta.PackageJ-2) > 1e-9 {
		t.Fatalf("package energy = %v J, want 2.0: the same counter was read twice", delta.PackageJ)
	}
}

func TestRAPLWrapAroundUsesTheCounterRange(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "900000", "1000000")
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	before, _ := r.Read()
	after := Reading{Wall: before.Wall, Mono: before.Mono, UJ: []uint64{100_000}}
	// 900000 -> wraps at 1000000 -> 100000 means 200000 µJ elapsed.
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-0.2) > 1e-9 {
		t.Fatalf("package energy = %v J, want 0.2 across the wrap", d.PackageJ)
	}
	if len(d.Wrapped) != 1 || d.Wrapped[0] != "package-0" {
		t.Fatalf("the wrap must be recorded, got %v", d.Wrapped)
	}
}

func TestRAPLWrapAroundOnEveryPackageIndependently(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "900000", "1000000")
	fakeDomain(t, root, "intel-rapl:1", "package-1", "100000", "1000000")
	r, _ := OpenRAPL(root)
	before, _ := r.Read()
	// package-0 wraps (0.2 J), package-1 does not (0.3 J).
	after := Reading{Wall: before.Wall, Mono: before.Mono, UJ: []uint64{100_000, 400_000}}
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.PackageJ-0.5) > 1e-9 {
		t.Fatalf("package energy = %v J, want 0.5 (0.2 wrapped + 0.3 plain)", d.PackageJ)
	}
	if len(d.Wrapped) != 1 || d.Wrapped[0] != "package-0" {
		t.Fatalf("only package-0 wrapped, got %v", d.Wrapped)
	}
}

func TestRAPLRefusesAPackageWithoutItsWrapPoint(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "") // no max_energy_range_uj
	r, reason := OpenRAPL(root)
	if r != nil {
		t.Fatal("a package whose wrap point is unknown cannot be measured: a wrap would silently read as 0 J")
	}
	if !strings.Contains(reason, "max_energy_range_uj") {
		t.Fatalf("the reason must name the missing file, got %q", reason)
	}
}

func TestRAPLReadErrorOnAPackageIsFatalNotSilent(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	fakeDomain(t, root, "intel-rapl:1", "package-1", "2000000", "100000000")
	r, reason := OpenRAPL(root)
	if r == nil {
		t.Fatal(reason)
	}
	// The second package becomes unreadable mid-run (hot-unplug, permissions change).
	if err := os.Remove(filepath.Join(root, "intel-rapl:1", "energy_uj")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(); err == nil {
		t.Fatal("losing a package must be an error: silently dropping it looks like the CPU used less energy")
	}
}

func TestRAPLUnreadableAtOpenIsReported(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "intel-rapl:0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "name"), []byte("package-0\n"), 0o644)
	// energy_uj is missing entirely.
	r, reason := OpenRAPL(root)
	if r != nil {
		t.Fatal("a package whose counter cannot be read must not be opened")
	}
	if !strings.Contains(reason, "no readable physical CPU package domain") {
		t.Fatalf("unhelpful reason: %q", reason)
	}
}

func TestRAPLDeltaRejectsMismatchedReadings(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "1000000", "100000000")
	r, _ := OpenRAPL(root)
	before, _ := r.Read()
	if _, err := r.Delta(before, Reading{UJ: []uint64{1, 2, 3}}); err == nil {
		t.Fatal("a reading of the wrong shape must be refused, not silently truncated")
	}
}

func TestRAPLDeltaUsesTheMonotonicClock(t *testing.T) {
	root := t.TempDir()
	fakeDomain(t, root, "intel-rapl:0", "package-0", "0", "100000000")
	r, _ := OpenRAPL(root)
	before, _ := r.Read()
	after := before
	after.UJ = []uint64{5_000_000}
	after.Mono = before.Mono + 2_500_000_000 // 2.5 s later
	d, err := r.Delta(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(d.Seconds-2.5) > 1e-9 {
		t.Fatalf("duration = %v s, want 2.5 from the monotonic reading", d.Seconds)
	}
	if math.Abs(d.PackageJ/d.Seconds-2) > 1e-9 {
		t.Fatalf("power = %v W, want 2", d.PackageJ/d.Seconds)
	}
}

func TestElapsedUJWithoutARangeIsAnErrorNotZero(t *testing.T) {
	if _, _, err := elapsedUJ(900, 100, 0); err == nil {
		t.Fatal("a backwards counter with no known range must be an error, never 0 J")
	}
	v, wrapped, err := elapsedUJ(900, 100, 1000)
	if err != nil || !wrapped || v != 200 {
		t.Fatalf("got %d %v %v, want 200 wrapped", v, wrapped, err)
	}
	v, wrapped, err = elapsedUJ(100, 900, 1000)
	if err != nil || wrapped || v != 800 {
		t.Fatalf("got %d %v %v, want 800 not wrapped", v, wrapped, err)
	}
}
