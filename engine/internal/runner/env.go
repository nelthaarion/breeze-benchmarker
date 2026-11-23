package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"benchplatform/internal/model"
	"benchplatform/internal/sysmetrics"
)

// collectEnvironment records the hardware/software context a result was produced in.
func (r *Runner) collectEnvironment(ctx context.Context) *model.Environment {
	e := &model.Environment{
		Timestamp:      time.Now().UTC(),
		SUTCPUs:        r.P.SUTCPUs,
		SUTMemory:      r.P.SUTMemory,
		SUTCPUSet:      r.P.SUTCPUSet,
		LoadgenCPUSet:  r.P.LoadgenCPUSet,
		DBPoolSize:     r.P.DBPoolSize,
		PowerAvailable: r.RAPL != nil,
		PowerReason:    r.RAPLReason,
	}
	e.CPUModel, e.LogicalCPUs = sysmetrics.CPUInfo()
	e.MemTotalMB = sysmetrics.MemTotalMB()
	if info, err := r.D.Info(ctx); err == nil {
		e.HostOS, e.Kernel, e.Arch = info.OperatingSystem, info.KernelVersion, info.Architecture
		e.DockerVersion, e.CgroupVersion = info.ServerVersion, info.CgroupVersion
		e.DockerNCPU, e.DockerMemMB = info.NCPU, int(info.MemTotal>>20)
	}
	if out, err := exec.CommandContext(ctx, "psql", r.P.DBURL, "-X", "-tAc", "select version()").Output(); err == nil {
		e.PostgresVersion = strings.TrimSpace(string(out))
	}
	if b, err := os.ReadFile(r.P.ZrkCommitFile); err == nil {
		e.ZrkCommit = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(r.P.ZrkVersionFile); err == nil {
		e.ZrkVersion = strings.TrimSpace(string(b))
	}
	return e
}
