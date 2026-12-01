package sysmetrics

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Cgroup v2 accounting for the system under test and its colocated dependencies.
//
// These numbers are DIAGNOSTIC. They say how much CPU time a container's cgroup (and every process
// in its sub-tree) consumed, whether it was throttled, and how much memory it held. They are NOT an
// energy measurement: two cgroups that consume the same CPU time do not necessarily consume the same
// energy, because instructions per cycle, frequency, vector unit use and memory traffic all differ.
// The platform therefore reports cgroup CPU next to the hardware energy, never instead of it.

// DefaultCgroupRoot is where a cgroup v2 hierarchy is normally mounted.
const DefaultCgroupRoot = "/sys/fs/cgroup"

// CPUStat is the content of a cgroup v2 cpu.stat file, in microseconds (and counts).
type CPUStat struct {
	UsageUsec     uint64 `json:"usage_usec"`
	UserUsec      uint64 `json:"user_usec"`
	SystemUsec    uint64 `json:"system_usec"`
	NrPeriods     uint64 `json:"nr_periods"`
	NrThrottled   uint64 `json:"nr_throttled"`
	ThrottledUsec uint64 `json:"throttled_usec"`
}

// CgroupSample is one reading of a container's cgroup v2 counters.
type CgroupSample struct {
	Path        string  `json:"path"`
	CPU         CPUStat `json:"cpu"`
	MemCurrent  uint64  `json:"memory_current_bytes"`
	MemAnon     uint64  `json:"memory_anon_bytes"`
	MemFileInac uint64  `json:"memory_inactive_file_bytes"`
	Procs       int     `json:"procs"` // processes in the cgroup sub-tree
}

// WorkingSetBytes matches `docker stats`: everything held except the reclaimable inactive page cache.
func (c CgroupSample) WorkingSetBytes() uint64 {
	if c.MemFileInac < c.MemCurrent {
		return c.MemCurrent - c.MemFileInac
	}
	return c.MemCurrent
}

// CPUSeconds is the cumulative CPU time of the cgroup sub-tree.
func (c CgroupSample) CPUSeconds() float64 { return float64(c.CPU.UsageUsec) / 1e6 }

// CgroupV2Available reports whether root is a cgroup v2 unified hierarchy.
func CgroupV2Available(root string) (bool, string) {
	if root == "" {
		root = DefaultCgroupRoot
	}
	if _, err := os.Stat(filepath.Join(root, "cgroup.controllers")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, root + " is not a cgroup v2 unified hierarchy (cgroup.controllers is missing): " +
				"CPU, memory and throttling diagnostics need cgroup v2"
		}
		return false, fmt.Sprintf("cannot inspect %s: %v", root, err)
	}
	return true, ""
}

func parseKV(path string) (map[string]uint64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]uint64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		out[k] = n
	}
	return out, sc.Err()
}

// ReadCPUStat reads cpu.stat of one cgroup directory. The counters already include every descendant
// process of the cgroup, which is what makes them the right diagnostic for a container that forks
// workers (PostgreSQL, pre-forking runtimes).
//
// `usage_usec` is mandatory. The throttling counters (`nr_periods`, `nr_throttled`, `throttled_usec`)
// exist only when the cpu controller is enabled for the cgroup: a container started without a CPU
// quota - the platform default - has no quota to exceed, so "no throttling" is a fact there and not a
// guess. They are therefore accepted as an all-or-nothing group: all three present (used as measured),
// none present (reported as zero, because nothing could have been throttled), or an error when the file
// is malformed and only some are present.
func ReadCPUStat(dir string) (CPUStat, error) {
	path := filepath.Join(dir, "cpu.stat")
	kv, err := parseKV(path)
	if err != nil {
		return CPUStat{}, err
	}
	if _, ok := kv["usage_usec"]; !ok {
		return CPUStat{}, fmt.Errorf("%s is missing usage_usec; CPU time is unavailable", path)
	}
	throttling := []string{"nr_periods", "nr_throttled", "throttled_usec"}
	present := 0
	for _, key := range throttling {
		if _, ok := kv[key]; ok {
			present++
		}
	}
	switch present {
	case 0:
		// No cpu controller for this cgroup: there is no quota, so no throttling can have happened.
	case len(throttling):
	default:
		return CPUStat{}, fmt.Errorf("%s has only %d of its %d throttling counters; refusing to treat partial throttling data as zero",
			path, present, len(throttling))
	}
	return CPUStat{UsageUsec: kv["usage_usec"], UserUsec: kv["user_usec"], SystemUsec: kv["system_usec"],
		NrPeriods: kv["nr_periods"], NrThrottled: kv["nr_throttled"], ThrottledUsec: kv["throttled_usec"]}, nil
}

// ReadCgroup reads the CPU, memory and process counters of one cgroup directory.
func ReadCgroup(dir string) (CgroupSample, error) {
	cpu, err := ReadCPUStat(dir)
	if err != nil {
		return CgroupSample{}, err
	}
	s := CgroupSample{Path: dir, CPU: cpu}
	if v, err := readUint(filepath.Join(dir, "memory.current")); err == nil {
		s.MemCurrent = v
	}
	if kv, err := parseKV(filepath.Join(dir, "memory.stat")); err == nil {
		s.MemAnon, s.MemFileInac = kv["anon"], kv["inactive_file"]
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cgroup.procs")); err == nil {
		s.Procs = len(strings.Fields(string(b)))
	}
	return s, nil
}

// FindContainerCgroup locates the cgroup v2 directory of a container id under root. It covers the
// layouts Docker produces with and without systemd cgroup driver, and nested (Docker-in-Docker) ones.
func FindContainerCgroup(root, containerID string) (string, error) {
	if root == "" {
		root = DefaultCgroupRoot
	}
	if containerID == "" {
		return "", errors.New("no container id")
	}
	candidates := []string{
		filepath.Join(root, "system.slice", "docker-"+containerID+".scope"),
		filepath.Join(root, "docker", containerID),
		filepath.Join(root, "kubepods", "besteffort", "pod"+containerID),
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "cpu.stat")); err == nil {
			return c, nil
		}
	}
	// Fall back to a bounded walk: the id appears in the directory name whichever driver is used.
	var found string
	depth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil //nolint:nilerr // an unreadable sub-tree is not fatal for the search
		}
		if !d.IsDir() {
			return nil
		}
		if strings.Count(path, string(os.PathSeparator))-depth > 6 {
			return filepath.SkipDir
		}
		if strings.Contains(d.Name(), containerID) {
			if _, serr := os.Stat(filepath.Join(path, "cpu.stat")); serr == nil {
				found = path
			}
		}
		return nil
	})
	if found != "" {
		return found, nil
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("no cgroup v2 directory for container %s under %s", containerID, root)
}
