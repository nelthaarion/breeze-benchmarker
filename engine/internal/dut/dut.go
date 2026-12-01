// Package dut reads the measurement signals of the device under test: hardware energy counters,
// host CPU activity and cgroup v2 accounting for the system under test and its database.
//
// It exists so the measured machine and the measuring machine can be different machines. The
// benchmark orchestrator and the Zrk load generator run on machine A; the framework, PostgreSQL and
// a small agent run on machine B, and the orchestrator reads B's counters through that agent. In
// that topology nothing of the benchmark harness executes on the packages being measured, which is
// the only way RAPL package energy can be attributed to the workload at all.
//
//      Source   what the runner samples (Local = this machine, Remote = the agent on the DUT)
//      Agent    the HTTP service that exposes a Local source to the orchestrator
package dut

import (
        "context"
        "errors"
        "fmt"
        "os"
        "sync"
        "time"

        "benchplatform/internal/energy"
        "benchplatform/internal/sysmetrics"
)

// APIVersion is the agent protocol version. Version 2 adds agent-side receive/send timestamps,
// which are required to align DUT samples with the load-generator clock.
const APIVersion = 2

// MaxClockUncertainty is the largest accepted uncertainty when mapping remote DUT samples to the
// orchestrator clock. Above this, the energy window cannot be aligned accurately enough to publish.
const MaxClockUncertainty = 20 * time.Millisecond

// HostInfo describes the machine whose energy is being measured.
type HostInfo struct {
        APIVersion     int                 `json:"api_version"`
        Methodology    string              `json:"methodology"`
        Host           string              `json:"host"`
        KernelBootID   string              `json:"kernel_boot_id"`
        CPUModel       string              `json:"cpu_model"`
        LogicalCPUs    int                 `json:"logical_cpus"`
        MemTotalMB     int                 `json:"mem_total_mb"`
        NativeLinux    bool                `json:"native_linux"`
        NativeLinuxWhy string              `json:"native_linux_detail"`
        RAPLAvailable  bool                `json:"rapl_available"`
        RAPLReason     string              `json:"rapl_reason,omitempty"`
        Packages       int                 `json:"cpu_packages"`
        Domains        []sysmetrics.Domain `json:"rapl_domains,omitempty"`
        CgroupV2       bool                `json:"cgroup_v2"`
        CgroupV2Reason string              `json:"cgroup_v2_reason,omitempty"`
        CgroupRoot     string              `json:"cgroup_root,omitempty"`
}

// Targets names the containers whose cgroup counters the sample should include.
type Targets struct {
        SUT string `json:"sut,omitempty"` // container name or id of the system under test
        DB  string `json:"db,omitempty"`  // container name or id of PostgreSQL ("" for framework runs)
}

// Sample is one simultaneous reading of every signal on the DUT.
type Sample struct {
        Wall   time.Time `json:"wall"`
        MonoNS int64     `json:"mono_ns"` // monotonic offset on the DUT, for exact durations
        // AgentRecvWall and AgentSendWall are stamped by the HTTP agent around Source.Sample. They let
        // the client estimate clock offset and network-delay uncertainty without assuming synchronized
        // wall clocks (NTP four-timestamp calculation).
        AgentRecvWall      time.Time                `json:"agent_recv_wall,omitempty"`
        AgentSendWall      time.Time                `json:"agent_send_wall,omitempty"`
        ClockOffsetNS      int64                    `json:"clock_offset_ns,omitempty"`      // DUT clock minus orchestrator clock
        ClockUncertaintyNS int64                    `json:"clock_uncertainty_ns,omitempty"` // estimated maximum alignment error
        Energy             *sysmetrics.Reading      `json:"energy,omitempty"`
        EnergyErr          string                   `json:"energy_error,omitempty"`
        HostBusySeconds    float64                  `json:"host_busy_cpu_seconds"`
        HostBusyErr        string                   `json:"host_busy_error,omitempty"`
        SUT                *sysmetrics.CgroupSample `json:"sut,omitempty"`
        SUTErr             string                   `json:"sut_error,omitempty"`
        DB                 *sysmetrics.CgroupSample `json:"db,omitempty"`
        DBErr              string                   `json:"db_error,omitempty"`
        WallPowerW         *float64                 `json:"wall_power_w,omitempty"`  // external AC meter, when one is attached
        WallEnergyJ        *float64                 `json:"wall_energy_j,omitempty"` // cumulative, from the same meter
}

// Mono is the sample's monotonic instant as a duration from the source's origin.
func (s Sample) Mono() time.Duration { return time.Duration(s.MonoNS) }

// Source is the measurement signal of one DUT.
type Source interface {
        // Host describes the measured machine. It is cached: the description cannot change during a run.
        Host(ctx context.Context) (HostInfo, error)
        // Sample reads every signal once, as close to simultaneously as the platform allows.
        Sample(ctx context.Context, t Targets) (Sample, error)
        // Isolated reports whether the load generator runs on a different machine than this source measures.
        Isolated() bool
        // Describe is a short identity used in logs and results, e.g. "remote agent http://dut:8100 (host dut-01)".
        Describe() string
        Close() error
}

// EnergyDelta is the package energy between two samples of the same source.
func EnergyDelta(info HostInfo, before, after Sample) (sysmetrics.Delta, error) {
        if before.Energy == nil || after.Energy == nil {
                return sysmetrics.Delta{}, errors.New("a sample carries no RAPL reading")
        }
        d, err := sysmetrics.DeltaOf(info.Domains, *before.Energy, *after.Energy)
        if err != nil {
                return sysmetrics.Delta{}, err
        }
        // Prefer the DUT's own monotonic clock: it is immune to the orchestrator's scheduling and to any
        // clock difference between the two machines.
        if s := time.Duration(after.MonoNS - before.MonoNS).Seconds(); s > 0 {
                d.Seconds = s
        }
        return d, nil
}

// ---------------------------------------------------------------- local source

// Local measures the machine it runs on.
type Local struct {
        RAPL       *sysmetrics.RAPL
        RAPLReason string
        CgroupRoot string
        // Resolve maps a container name to its cgroup v2 directory. Injected so the agent can use its
        // own Docker socket and tests can use a fixture tree.
        Resolve func(ctx context.Context, name string) (string, error)
        // HostBusy returns the machine's cumulative busy CPU seconds. Injected for the same reason:
        // production reads /proc/stat, a fixture simulates a machine.
        HostBusy func() (float64, error)
        // BootID returns this machine's kernel boot id. Injected for the same reason: a fixture on the
        // test host simulates a DIFFERENT device under test, whose boot id must differ from the host's.
        BootID func() string
        // Meter is an optional external AC power meter. Energy from it is reported separately and is
        // never mixed with the RAPL package counters.
        Meter Meter

        isolated bool
        once     sync.Once
        info     HostInfo
        paths    sync.Map // container name -> cgroup directory
}

// Meter is an independent whole-server power source (a wall-socket meter, a PDU, a BMC).
type Meter interface {
        Read(ctx context.Context) (powerW, cumulativeJ float64, err error)
        Describe() string
}

// NewLocal builds a source for this machine. isolated says whether the load generator runs elsewhere.
func NewLocal(raplRoot, cgroupRoot string, isolated bool) *Local {
        r, reason := sysmetrics.OpenRAPL(raplRoot)
        if cgroupRoot == "" {
                cgroupRoot = sysmetrics.DefaultCgroupRoot
        }
        return &Local{RAPL: r, RAPLReason: reason, CgroupRoot: cgroupRoot, isolated: isolated}
}

func (l *Local) Isolated() bool { return l.isolated }

func (l *Local) Describe() string {
        return fmt.Sprintf("local counters on %s", sysmetrics.Hostname())
}

func (l *Local) Close() error { return nil }

func (l *Local) Host(ctx context.Context) (HostInfo, error) {
        l.once.Do(func() {
                native, why := sysmetrics.NativeLinux()
                cg, cgWhy := sysmetrics.CgroupV2Available(l.CgroupRoot)
                bootID := sysmetrics.KernelBootID()
                if l.BootID != nil {
                        bootID = l.BootID()
                }
                i := HostInfo{APIVersion: APIVersion, Methodology: energy.Name, Host: sysmetrics.Hostname(),
                        KernelBootID: bootID, NativeLinux: native, NativeLinuxWhy: why,
                        CgroupV2: cg, CgroupV2Reason: cgWhy, CgroupRoot: l.CgroupRoot}
                i.CPUModel, i.LogicalCPUs = sysmetrics.CPUInfo()
                i.MemTotalMB = sysmetrics.MemTotalMB()
                if l.RAPL != nil {
                        i.RAPLAvailable, i.Packages, i.Domains = true, l.RAPL.Packages(), l.RAPL.Domains()
                } else {
                        i.RAPLReason = l.RAPLReason
                }
                l.info = i
        })
        return l.info, nil
}

// cgroupOf resolves and caches the cgroup directory of a container.
func (l *Local) cgroupOf(ctx context.Context, name string) (string, error) {
        if name == "" {
                return "", nil
        }
        if v, ok := l.paths.Load(name); ok {
                return v.(string), nil
        }
        id := name
        if l.Resolve != nil {
                resolved, err := l.Resolve(ctx, name)
                if err != nil {
                        return "", err
                }
                id = resolved
        }
        // Resolve may already return a directory.
        if _, err := os.Stat(id + "/cpu.stat"); err == nil {
                l.paths.Store(name, id)
                return id, nil
        }
        dir, err := sysmetrics.FindContainerCgroup(l.CgroupRoot, id)
        if err != nil {
                return "", err
        }
        l.paths.Store(name, dir)
        return dir, nil
}

// Forget drops the cached cgroup path of a container (it changes when the container is recreated).
func (l *Local) Forget(name string) { l.paths.Delete(name) }

func (l *Local) Sample(ctx context.Context, t Targets) (Sample, error) {
        info, _ := l.Host(ctx)
        s := Sample{Wall: time.Now()}
        // Energy first and host CPU immediately after: the two must describe the same instant.
        if l.RAPL != nil {
                rd, err := l.RAPL.Read()
                if err != nil {
                        s.EnergyErr = err.Error()
                } else {
                        s.Energy, s.MonoNS, s.Wall = &rd, int64(rd.Mono), rd.Wall
                }
        } else {
                s.EnergyErr = l.RAPLReason
        }
        busy := sysmetrics.HostBusySeconds
        if l.HostBusy != nil {
                busy = l.HostBusy
        }
        if b, err := busy(); err == nil {
                s.HostBusySeconds = b
        } else {
                s.HostBusyErr = err.Error()
        }
        if info.CgroupV2 {
                if t.SUT != "" {
                        if dir, err := l.cgroupOf(ctx, t.SUT); err != nil {
                                s.SUTErr = err.Error()
                        } else if cs, err := sysmetrics.ReadCgroup(dir); err != nil {
                                s.SUTErr = err.Error()
                                l.Forget(t.SUT)
                        } else {
                                s.SUT = &cs
                        }
                }
                if t.DB != "" {
                        if dir, err := l.cgroupOf(ctx, t.DB); err != nil {
                                s.DBErr = err.Error()
                        } else if cs, err := sysmetrics.ReadCgroup(dir); err != nil {
                                s.DBErr = err.Error()
                                l.Forget(t.DB)
                        } else {
                                s.DB = &cs
                        }
                }
        } else if t.SUT != "" {
                s.SUTErr = info.CgroupV2Reason
        }
        if l.Meter != nil {
                if w, j, err := l.Meter.Read(ctx); err == nil {
                        s.WallPowerW, s.WallEnergyJ = &w, &j
                }
        }
        return s, nil
}
