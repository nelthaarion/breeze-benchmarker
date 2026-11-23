package sysmetrics

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// userHZ is the unit of /proc/stat (clock ticks per second); 100 on every mainstream Linux build.
const userHZ = 100.0

// HostBusySeconds returns the cumulative CPU time the host's CPUs have spent working, summed over all CPUs:
// user + nice + system + irq + softirq + steal (idle and iowait are not work). It is read from /proc/stat,
// which inside a container still shows the whole host. Energy is attributed to the system under test by
// its share of this number.
func HostBusySeconds() (float64, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, err
	}
	return parseProcStat(string(data))
}

func parseProcStat(s string) (float64, error) {
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		f := strings.Fields(line)[1:]
		if len(f) < 4 {
			return 0, fmt.Errorf("short cpu line in /proc/stat: %q", line)
		}
		var v [8]float64 // user nice system idle iowait irq softirq steal
		for i := 0; i < len(v) && i < len(f); i++ {
			n, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				return 0, err
			}
			v[i] = n
		}
		return (v[0] + v[1] + v[2] + v[5] + v[6] + v[7]) / userHZ, nil
	}
	return 0, errors.New("no aggregate cpu line in /proc/stat")
}

// ProcCPUSeconds returns the CPU time (user + system, all threads) a process has used, from /proc/<pid>/stat.
func ProcCPUSeconds(pid int) (float64, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	return parseProcPidStat(string(data))
}

// parseProcPidStat reads utime (field 14) and stime (field 15). The command name (field 2) is in parentheses
// and may itself contain spaces and parentheses, so the fields are counted from the LAST closing parenthesis.
func parseProcPidStat(s string) (float64, error) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, errors.New("malformed /proc/<pid>/stat: no command name")
	}
	f := strings.Fields(s[i+1:]) // f[0] is field 3 (state), so field n is f[n-3]
	if len(f) < 13 {
		return 0, fmt.Errorf("short /proc/<pid>/stat: %d fields after the command name", len(f))
	}
	ut, err1 := strconv.ParseFloat(f[11], 64)
	st, err2 := strconv.ParseFloat(f[12], 64)
	if err1 != nil || err2 != nil {
		return 0, errors.New("malformed utime/stime in /proc/<pid>/stat")
	}
	return (ut + st) / userHZ, nil
}
