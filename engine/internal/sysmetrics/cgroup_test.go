package sysmetrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCgroupV2DetectionExplainsItself(t *testing.T) {
	root := t.TempDir()
	ok, why := CgroupV2Available(root)
	if ok || why == "" {
		t.Fatalf("an empty directory is not a cgroup v2 hierarchy: %v %q", ok, why)
	}
	if !strings.Contains(why, "cgroup v2") {
		t.Fatalf("unhelpful reason: %q", why)
	}
	writeFile(t, root, "cgroup.controllers", "cpu io memory pids\n")
	if ok, why := CgroupV2Available(root); !ok || why != "" {
		t.Fatalf("a unified hierarchy must be detected: %v %q", ok, why)
	}
}

func TestReadCPUStatIncludesThrottling(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "cpu.stat", strings.Join([]string{
		"usage_usec 123456789",
		"user_usec 100000000",
		"system_usec 23456789",
		"core_sched.force_idle_usec 0",
		"nr_periods 50000",
		"nr_throttled 37",
		"throttled_usec 2500000",
	}, "\n")+"\n")
	st, err := ReadCPUStat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.UsageUsec != 123456789 || st.UserUsec != 100000000 || st.SystemUsec != 23456789 {
		t.Fatalf("CPU time parsed wrong: %+v", st)
	}
	if st.NrPeriods != 50000 || st.NrThrottled != 37 || st.ThrottledUsec != 2500000 {
		t.Fatalf("throttling must be read; a throttled SUT invalidates an energy result: %+v", st)
	}
}

func TestReadCPUStatRejectsAFileWithoutUsage(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "cpu.stat", "nr_periods 10\n")
	if _, err := ReadCPUStat(dir); err == nil {
		t.Fatal("a cpu.stat without usage_usec cannot be used as CPU accounting")
	}
}

// A cgroup without the CPU controller has no throttling counters and cannot have been throttled.
func TestReadCPUStatAcceptsACgroupWithoutAThrottlingController(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "cpu.stat", "usage_usec 4000000\nuser_usec 3000000\nsystem_usec 1000000\n")
	st, err := ReadCPUStat(dir)
	if err != nil {
		t.Fatalf("a cgroup without the CPU controller must still report CPU time: %v", err)
	}
	if st.UsageUsec != 4000000 || st.NrThrottled != 0 || st.ThrottledUsec != 0 {
		t.Fatalf("CPU time read, throttling reported as zero: %+v", st)
	}
}

func TestReadCPUStatRejectsPartialThrottlingCounters(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "cpu.stat", "usage_usec 4000000\nnr_throttled 3\nthrottled_usec 900\n")
	if _, err := ReadCPUStat(dir); err == nil {
		t.Fatal("partial throttling counters are malformed, not a measurement of zero")
	}
}

func TestReadCgroupCollectsCPUMemoryAndProcesses(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "cpu.stat", "usage_usec 4000000\nuser_usec 3000000\nsystem_usec 1000000\nnr_periods 100000\nnr_throttled 0\nthrottled_usec 0\n")
	writeFile(t, dir, "memory.current", "209715200\n")
	writeFile(t, dir, "memory.stat", "anon 104857600\nfile 104857600\ninactive_file 52428800\n")
	writeFile(t, dir, "cgroup.procs", "101\n102\n103\n104\n")
	s, err := ReadCgroup(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.CPUSeconds() != 4 {
		t.Fatalf("cpu seconds %v, want 4", s.CPUSeconds())
	}
	if s.MemCurrent != 209715200 || s.MemAnon != 104857600 {
		t.Fatalf("memory parsed wrong: %+v", s)
	}
	// docker stats semantics: the reclaimable inactive page cache is not working set.
	if got := s.WorkingSetBytes(); got != 209715200-52428800 {
		t.Fatalf("working set %d", got)
	}
	if s.Procs != 4 {
		t.Fatalf("procs %d, want 4: descendants of the cgroup count", s.Procs)
	}
}

func TestWorkingSetNeverUnderflows(t *testing.T) {
	s := CgroupSample{MemCurrent: 100, MemFileInac: 500}
	if got := s.WorkingSetBytes(); got != 100 {
		t.Fatalf("working set %d: a larger inactive-file figure must not wrap around", got)
	}
}

func TestFindContainerCgroupCoversTheCommonLayouts(t *testing.T) {
	for _, layout := range []string{
		"system.slice/docker-%s.scope",
		"docker/%s",
		"system.slice/docker.service/kubepods/burstable/pod9/%s", // a nested, unexpected layout
	} {
		root := t.TempDir()
		dir := filepath.Join(root, strings.ReplaceAll(layout, "%s", "deadbeefcafe"))
		writeFile(t, dir, "cpu.stat", "usage_usec 1\n")
		got, err := FindContainerCgroup(root, "deadbeefcafe")
		if err != nil {
			t.Fatalf("layout %q: %v", layout, err)
		}
		if got != dir {
			t.Fatalf("layout %q: found %q, want %q", layout, got, dir)
		}
	}
}

func TestFindContainerCgroupReportsAMissingContainer(t *testing.T) {
	if _, err := FindContainerCgroup(t.TempDir(), "nope"); err == nil {
		t.Fatal("a container with no cgroup must be an error, not an empty path")
	}
	if _, err := FindContainerCgroup(t.TempDir(), ""); err == nil {
		t.Fatal("an empty container id must be refused")
	}
}

func TestNativeLinuxAlwaysExplainsItself(t *testing.T) {
	ok, why := NativeLinux()
	if why == "" {
		t.Fatal("the verdict must always come with an explanation")
	}
	if ok && !strings.Contains(why, "native Linux kernel") {
		t.Fatalf("unexpected explanation for a positive verdict: %q", why)
	}
}

func TestHostnameNeverEmpty(t *testing.T) {
	if Hostname() == "" {
		t.Fatal("the DUT/load-generator identity must never be empty")
	}
}
