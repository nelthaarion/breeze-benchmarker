package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"benchplatform/internal/energy"
	"benchplatform/internal/model"
	"benchplatform/internal/sysmetrics"
)

// collectEnvironment records the hardware/software context a result was produced in, including the
// energy measurement topology: which machine generated load, which machine was measured, how it was
// reached and what its counters cover. Two results whose topology differs are never pooled, because
// the environment signature covers all of it.
func (r *Runner) collectEnvironment(ctx context.Context) *model.Environment {
	e := &model.Environment{
		Timestamp:      time.Now().UTC(),
		SUTCPUs:        r.P.SUTCPUs,
		SUTMemory:      r.P.SUTMemory,
		SUTCPUSet:      r.P.SUTCPUSet,
		LoadgenCPUSet:  r.P.LoadgenCPUSet,
		DBPoolSize:     r.P.DBPoolSize,
		PowerAvailable: r.energyAvailable(),
		PowerReason:    r.energyReason(),

		EnergyMethodology: energy.Name,
		EnergyQuality:     r.bestQuality(),
		LoadgenHost:       r.LoadgenHost,
		LoadgenIsolated:   r.isolated(),
		ExternalMeter:     r.MeterName,
	}
	e.CPUModel, e.LogicalCPUs = sysmetrics.CPUInfo()
	e.MemTotalMB = sysmetrics.MemTotalMB()
	if r.DUT != nil {
		info := r.DUTInfo
		e.DUTHost, e.DUTCPUModel, e.DUTLogicalCPUs = info.Host, info.CPUModel, info.LogicalCPUs
		e.CPUPackages, e.CgroupV2, e.CgroupV2Reason = info.Packages, info.CgroupV2, info.CgroupV2Reason
		e.DUTAgent = r.DUT.Describe()
		for _, d := range info.Domains {
			e.RAPLDomains = append(e.RAPLDomains, d.Key)
		}
	}
	switch {
	case e.EnergyQuality == energy.QualityUnavailable:
		e.EnergyScope, e.EnergySource = model.ScopeNone, model.EnergySourceNone
	default:
		e.EnergyScope, e.EnergySource = model.ScopeDUTPackage, model.EnergySourceRAPL
	}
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
