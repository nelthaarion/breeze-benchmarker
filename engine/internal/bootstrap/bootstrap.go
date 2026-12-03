// Package bootstrap wires the long-lived parts of the benchmark engine: the data directory, the
// implementation registry, the Docker client, the device-under-test measurement source and the
// canonical SQL audit. It exists so both the one-shot commands (benchd run) and the network
// coordinator (benchd coordinate) build a runner from exactly the same code.
package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"benchplatform/internal/config"
	"benchplatform/internal/dut"
	"benchplatform/internal/platform"
	"benchplatform/internal/runner"
	"benchplatform/internal/sqlaudit"
	"benchplatform/internal/store"
	"benchplatform/internal/sysmetrics"
)

// Engine is the shared, long-lived state: configuration, store and registry. A Runner is built per
// run (or per process) from it, because the DUT can change between runs in the network topology.
type Engine struct {
	Cfg platform.Config
	Log *slog.Logger
	St  *store.Store
	Reg *config.Registry
}

// Open opens the data directory and discovers implementations. It does not connect to Docker or to
// the DUT; call Runner for that.
func Open(ctx context.Context, log *slog.Logger, cfg platform.Config) (*Engine, error) {
	st, err := store.New(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("cannot open data dir: %w", err)
	}
	reg := config.NewRegistry(cfg.FrameworksDir, cfg.ORMsDir)
	_ = reg.Scan()
	for _, i := range reg.List("") {
		log.Info("registered", "kind", i.Kind, "id", i.ID, "name", i.Manifest.Name)
	}
	for _, inv := range reg.Invalid() {
		log.Warn("rejected", "kind", inv.Kind, "path", inv.Path, "reason", inv.Error)
	}
	return &Engine{Cfg: cfg, Log: log, St: st, Reg: reg}, nil
}

// Runner builds a benchmark runner for cfg. The caller may pass a copy of Engine.Cfg with the DUT
// agent settings replaced (the network coordinator does this with the registered DUT).
func (e *Engine) Runner(ctx context.Context, cfg platform.Config) (*runner.Runner, error) {
	log := e.Log
	d := sysmetrics.NewDocker(cfg.DockerSock)
	d.Network, d.CPUs, d.Memory, d.CPUSet = cfg.Network, cfg.SUTCPUs, cfg.SUTMemory, cfg.SUTCPUSet
	d.PublishBind = cfg.SUTPublishBind
	if cfg.DUTAgentURL != "" && cfg.SUTHost == "" {
		log.Warn("an isolated DUT agent is configured but BENCH_SUT_HOST is not: the orchestrator will try to " +
			"reach the system under test by container name, which only works when it shares a Docker network with it")
	}

	src, info := OpenDUT(ctx, log, cfg)
	loadgen := cfg.LoadgenHost
	if loadgen == "" {
		loadgen = sysmetrics.Hostname()
	}
	meterName := ""
	if m := dut.NewHTTPMeter(cfg.PowerMeterURL, cfg.PowerMeterToken, cfg.PowerMeterName); m != nil {
		meterName = m.Describe()
	}

	rn := &runner.Runner{P: cfg, D: d, Reg: e.Reg, St: e.St, DUT: src, DUTInfo: info,
		LoadgenHost: loadgen, MeterName: meterName, Log: log,
		DB: sqlaudit.New(cfg.DBURL, cfg.AppRole)}
	if cfg.SQLAudit != "off" {
		// The canonical SQL is fingerprinted through PostgreSQL itself, so the database must be reachable.
		var perr error
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			f, lerr := sqlaudit.Load(cfg.QueriesPath)
			if lerr != nil {
				perr = lerr
				break
			}
			if perr = rn.DB.CheckServer(ctx); perr == nil {
				if perr = rn.DB.Prepare(ctx, f); perr == nil {
					rn.Canon = f
					break
				}
			}
			time.Sleep(3 * time.Second)
		}
		if rn.Canon == nil {
			rn.CanonErr = "canonical SQL not prepared"
			if perr != nil {
				rn.CanonErr = perr.Error()
			}
			log.Warn("SQL audit unavailable; ORM runs will be refused unless sql_audit=off", "err", rn.CanonErr)
		} else {
			log.Info("canonical SQL fingerprinted", "endpoints", len(rn.Canon.Endpoints))
		}
	}
	return rn, nil
}

// OpenDUT builds the measurement source of the device under test.
//
// With BENCH_DUT_AGENT_URL set, the DUT is another machine and this process only generates load and
// orchestrates: that is the isolated topology, and the only one whose energy numbers are hardware
// measurements of the workload. Without it the counters of THIS machine are read, Zrk runs on the
// same packages, and every energy figure is marked `shared_host_estimate`.
func OpenDUT(ctx context.Context, log *slog.Logger, cfg platform.Config) (dut.Source, dut.HostInfo) {
	if cfg.DUTAgentURL != "" {
		remote, err := dut.NewRemoteWithIsolation(cfg.DUTAgentURL, cfg.DUTAgentToken, cfg.ConfirmPhysicalDUTIsolation)
		if err != nil {
			log.Error("isolated DUT measurement disabled", "err", err)
			return nil, dut.HostInfo{}
		}
		hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		info, err := remote.Host(hctx)
		cancel()
		if err != nil {
			log.Error("cannot reach the DUT agent; energy will not be measured", "url", cfg.DUTAgentURL, "err", err)
			return nil, dut.HostInfo{}
		}
		log.Info("remote DUT measurement", "agent", remote.Describe(), "dut_host", info.Host,
			"physical_isolation_confirmed", remote.Isolated(), "cpu", info.CPUModel,
			"packages", info.Packages, "rapl", info.RAPLAvailable, "cgroup_v2", info.CgroupV2)
		if !remote.Isolated() {
			log.Warn("remote agent is not accepted as a physically isolated DUT: set BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1 only after verifying separate physical machines; a shared kernel boot ID is always rejected")
		}
		if !info.RAPLAvailable {
			log.Warn("the DUT agent cannot read hardware energy counters", "reason", info.RAPLReason)
		}
		return remote, info
	}
	local := dut.NewLocal(cfg.RAPLPath, cfg.CgroupRoot, false)
	local.Meter = MeterOrNil(cfg)
	local.Resolve = ContainerResolver(cfg)
	info, _ := local.Host(ctx)
	switch {
	case !info.RAPLAvailable:
		log.Info("power/energy metrics disabled", "reason", info.RAPLReason)
	default:
		log.Warn("energy will be measured on the machine that also runs the load generator: "+
			"results are marked shared_host_estimate and must not be compared with isolated-DUT results; "+
			"set BENCH_DUT_AGENT_URL to measure a separate machine",
			"packages", info.Packages, "cgroup_v2", info.CgroupV2)
	}
	return local, info
}

// Cleanup removes benchmark containers left behind by a previous process. It uses the same
// DOCKER_HOST-aware Docker client as the runner, so in the network topology it cleans the DUT.
func Cleanup(ctx context.Context, cfg platform.Config) error {
	d := sysmetrics.NewDocker(cfg.DockerSock)
	d.Network = cfg.Network
	return d.CleanupStale(ctx)
}

// MeterOrNil returns the configured external AC meter, or nil.
func MeterOrNil(cfg platform.Config) dut.Meter {
	if m := dut.NewHTTPMeter(cfg.PowerMeterURL, cfg.PowerMeterToken, cfg.PowerMeterName); m != nil {
		return m
	}
	return nil
}

// ContainerResolver maps a container name to its id through the local Docker daemon, so cgroup
// lookup works with names the orchestrator uses.
func ContainerResolver(cfg platform.Config) func(context.Context, string) (string, error) {
	d := sysmetrics.NewDocker(cfg.DockerSock)
	return func(ctx context.Context, name string) (string, error) {
		id, err := d.ContainerID(ctx, name)
		if err != nil {
			return name, nil // fall back to treating the name as an id; the cgroup search may still find it
		}
		return id, nil
	}
}
