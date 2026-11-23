package sysmetrics

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// CPUInfo returns the CPU model and logical CPU count of the host as seen from /proc.
func CPUInfo() (model string, logical int) {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return "unknown", 0
	}
	defer f.Close()
	model = "unknown"
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "processor":
			logical++
		case (k == "model name" || k == "Hardware" || k == "Model") && model == "unknown":
			model = v
		}
	}
	return model, logical
}

func MemTotalMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				kb, _ := strconv.Atoi(fields[0])
				return kb / 1024
			}
		}
	}
	return 0
}
