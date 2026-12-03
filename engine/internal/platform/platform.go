// Package platform holds engine-wide settings. They apply identically to every implementation,
// which is what keeps comparisons fair.
package platform

import (
	"os"
	"runtime"
	"strconv"
)

const RequiredZrkVersion = "3.0.5"

type Config struct {
	Listen        string
	FrameworksDir string
	ORMsDir       string
	QueriesPath   string
	DataDir       string
	DockerSock    string
	Network       string // internal (no internet) network shared by the SUTs, PostgreSQL and the engine
	DBURL         string // engine's own superuser connection (resets, audits)
	AppDBURL      string // unprivileged role handed to ORM applications
	AppRole       string
	ResetSQL      string
	DBPoolSize    int
	SUTCPUs       string // "" = no CPU quota: every implementation may use the whole machine
	SUTMemory     string
	SUTCPUSet     string // "" = not pinned to particular cores
	LoadgenCPUSet string // "" = not pinned to particular cores

	// Reaching the system under test.
	//
	// Same-host topology ("" / ""): the SUT is reached by its container name on the shared internal
	// Docker network, and no port is published anywhere.
	//
	// Isolated topology: the SUT container is created on the device under test (DOCKER_HOST points
	// there), so the orchestrator cannot resolve its container name. SUTHost is the address of that
	// machine and SUTPublishBind is the interface its ports are published on.
	SUTHost        string // e.g. "dut-01" or "10.0.0.7"; "" = reach the SUT by container name
	SUTPublishBind string // e.g. "10.0.0.7" or "0.0.0.0"; "" = publish nothing
	RAPLPath       string
	CgroupRoot     string
	ZrkBin         string
	ZrkCommitFile  string
	ZrkVersionFile string

	// Energy measurement topology.
	//
	// The accurate topology is two machines: the orchestrator and Zrk on machine A, the framework,
	// PostgreSQL and `benchd agent` on machine B. The orchestrator then reads B's hardware counters
	// through the agent and nothing of the harness runs on the packages being measured.
	//
	//      DUTAgentURL    ""  measure this machine (Zrk runs here too -> shared_host_estimate)
	//                     url the agent on the device under test  -> isolated_dut_hardware
	DUTAgentURL   string
	DUTAgentToken string
	// ConfirmPhysicalDUTIsolation is the operator's attestation that the DUT agent really runs on a
	// separate physical machine. A remote URL alone is not proof; a shared kernel boot ID is always
	// rejected automatically. It is a config field (not read from the environment inside dut) so
	// the network coordinator can set it per registered DUT.
	ConfirmPhysicalDUTIsolation bool
	LoadgenHost                 string // identity recorded with the result; defaults to this machine's hostname
	PowerMeterURL               string // optional independent AC power meter, read separately from RAPL
	PowerMeterToken             string
	PowerMeterName              string

	// Agent mode (`benchd agent`), i.e. what runs on the device under test.
	AgentListen   string
	AgentToken    string
	SQLAudit      string // default mode: enforce | report | off
	APIToken      string // bearer token; when set every API call except /health needs it
	PublishDir    string // results.json is written here for the (standalone) dashboard; "" disables publishing
	BuildParallel int    // docker builds that may run at the same time (builds happen before any measurement)
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}

func FromEnv() Config {
	return Config{
		Listen:         env("BENCH_LISTEN", ":8000"),
		FrameworksDir:  env("BENCH_FRAMEWORKS_DIR", "/frameworks"),
		ORMsDir:        env("BENCH_ORMS_DIR", "/orms"),
		QueriesPath:    env("BENCH_QUERIES", "/orms/queries.yaml"),
		DataDir:        env("BENCH_DATA_DIR", "/data"),
		DockerSock:     env("BENCH_DOCKER_SOCK", "/var/run/docker.sock"),
		Network:        env("BENCH_DOCKER_NETWORK", "benchnet"),
		DBURL:          env("BENCH_DB_URL", "postgres://bench:bench@postgres:5432/bench?sslmode=disable"),
		AppDBURL:       env("BENCH_APP_DB_URL", "postgres://bench_app:bench_app@postgres:5432/bench?sslmode=disable"),
		AppRole:        env("BENCH_APP_ROLE", "bench_app"),
		ResetSQL:       env("BENCH_DB_RESET_SQL", "/db/reset.sql"),
		DBPoolSize:     envInt("BENCH_DB_POOL_SIZE", 10),
		SUTCPUs:        env("BENCH_SUT_CPUS", ""),
		SUTMemory:      env("BENCH_SUT_MEMORY", "2g"),
		SUTCPUSet:      env("BENCH_SUT_CPUSET", ""),
		LoadgenCPUSet:  env("BENCH_LOADGEN_CPUSET", ""),
		SUTHost:        env("BENCH_SUT_HOST", ""),
		SUTPublishBind: env("BENCH_SUT_PUBLISH_BIND", ""),
		RAPLPath:       env("BENCH_RAPL_PATH", "/sys/class/powercap"),
		CgroupRoot:     env("BENCH_CGROUP_ROOT", "/sys/fs/cgroup"),
		ZrkBin:         env("BENCH_ZRK", "/usr/local/bin/zrk"),
		ZrkCommitFile:  env("BENCH_ZRK_COMMIT_FILE", "/usr/local/share/zrk.commit"),
		ZrkVersionFile: env("BENCH_ZRK_VERSION_FILE", "/usr/local/share/zrk.version"),

		DUTAgentURL:                 env("BENCH_DUT_AGENT_URL", ""),
		DUTAgentToken:               env("BENCH_DUT_AGENT_TOKEN", ""),
		ConfirmPhysicalDUTIsolation: env("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION", "") == "1",
		LoadgenHost:                 env("BENCH_LOADGEN_HOST", ""),
		PowerMeterURL:               env("BENCH_POWER_METER_URL", ""),
		PowerMeterToken:             env("BENCH_POWER_METER_TOKEN", ""),
		PowerMeterName:              env("BENCH_POWER_METER_NAME", ""),
		AgentListen:                 env("BENCH_AGENT_LISTEN", ":8100"),
		AgentToken:                  env("BENCH_AGENT_TOKEN", ""),
		SQLAudit:                    env("BENCH_SQL_AUDIT", "enforce"),
		APIToken:                    env("BENCH_API_TOKEN", ""),
		PublishDir:                  env("BENCH_PUBLISH_DIR", "/results"),
		BuildParallel:               envInt("BENCH_BUILD_PARALLEL", min(4, max(1, runtime.NumCPU()/2))),
	}
}
