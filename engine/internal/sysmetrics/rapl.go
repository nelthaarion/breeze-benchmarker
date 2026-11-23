package sysmetrics

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RAPL reads Intel/AMD package energy counters from the powercap sysfs interface.
// The counters cover the whole CPU package: they include the load generator, the database,
// the kernel and idle draw. They are NOT per-process and must never be presented as such.
type RAPL struct {
	paths []string
	max   []uint64
}

func readUint(path string) (uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
}

// OpenRAPL returns (nil, reason) when package energy counters are not readable.
func OpenRAPL(root string) (*RAPL, string) {
	matches, _ := filepath.Glob(filepath.Join(root, "intel-rapl:*"))
	reason := "no RAPL domains found under " + root + ": energy needs a native Linux host (not Docker Desktop, WSL2 or most VMs) with Intel or AMD RAPL"
	r := &RAPL{}
	for _, m := range matches {
		if strings.Count(filepath.Base(m), ":") != 1 { // skip sub-domains (core, uncore, dram)
			continue
		}
		if _, err := readUint(filepath.Join(m, "energy_uj")); err != nil {
			reason = fmt.Sprintf("RAPL counter not readable: %v (since Linux 5.10 it is root-only: the runner must run as root)", err)
			continue
		}
		max, _ := readUint(filepath.Join(m, "max_energy_range_uj"))
		r.paths = append(r.paths, filepath.Join(m, "energy_uj"))
		r.max = append(r.max, max)
	}
	if len(r.paths) == 0 {
		return nil, reason
	}
	return r, ""
}

// Read returns one cumulative micro-joule counter per package.
func (r *RAPL) Read() ([]uint64, error) {
	out := make([]uint64, len(r.paths))
	for i, p := range r.paths {
		v, err := readUint(p)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// Joules converts two readings into energy, handling counter wrap-around.
func (r *RAPL) Joules(before, after []uint64) float64 {
	var uj float64
	for i := range r.paths {
		if i >= len(before) || i >= len(after) {
			break
		}
		if after[i] >= before[i] {
			uj += float64(after[i] - before[i])
		} else if r.max[i] > 0 {
			uj += float64(r.max[i] - before[i] + after[i])
		}
	}
	return uj / 1e6
}
