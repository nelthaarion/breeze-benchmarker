package sysmetrics

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// Hostname is the DUT/load-generator identity recorded with every result ("unknown" if it cannot be read).
func Hostname() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "unknown"
	}
	return h
}

// KernelBootID identifies a Linux kernel boot. Containers on the same host kernel share this ID;
// it is a useful co-hosting check, but by itself does not prove physical-machine separation.
func KernelBootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// NativeLinux reports whether this is a native Linux kernel on real hardware, which is what RAPL
// needs. The second return value always explains the verdict.
//
// Virtualisation is reported but does not by itself flip the verdict: a hypervisor that passes the
// MSRs through (or bare metal that merely looks virtual to DMI) can still produce real counters,
// and the counter readability check is the authoritative gate for that.
func NativeLinux() (bool, string) {
	if runtime.GOOS != "linux" {
		return false, "energy measurement needs Linux; this host runs " + runtime.GOOS
	}
	version, _ := os.ReadFile("/proc/version")
	lower := strings.ToLower(string(version))
	if strings.Contains(lower, "microsoft") || strings.Contains(lower, "wsl") {
		return false, "running under WSL: the Windows host owns the CPU package counters, so RAPL readings here are not the machine's energy"
	}
	if v := virtualisation(); v != "" {
		return true, "native Linux kernel, but the platform reports " + v +
			"; confirm the RAPL counters advance before trusting absolute joules"
	}
	return true, "native Linux kernel on bare metal"
}

// virtualisation returns a hypervisor/vendor name when DMI suggests one, otherwise "".
func virtualisation() string {
	for _, p := range []string{
		"/sys/devices/virtual/dmi/id/product_name",
		"/sys/devices/virtual/dmi/id/sys_vendor",
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		v := strings.TrimSpace(string(b))
		for _, marker := range []string{"QEMU", "KVM", "VMware", "VirtualBox", "Xen", "Hyper-V",
			"Microsoft Corporation", "Amazon EC2", "Google Compute Engine", "Alibaba Cloud", "Bochs", "Parallels"} {
			if strings.Contains(v, marker) {
				return v
			}
		}
	}
	return ""
}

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
