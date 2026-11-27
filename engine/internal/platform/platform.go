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
	Listen         string
	FrameworksDir  string
	ORMsDir        string
	QueriesPath    string
	DataDir        string
	DockerSock     string
	Network        string // internal (no internet) network shared by the SUTs, PostgreSQL and the engine
	DBURL          string // engine's own superuser connection (resets, audits)
	AppDBURL       string // unprivileged role handed to ORM applications
	AppRole        string
	ResetSQL       string
	DBPoolSize     int
	SUTCPUs        string // "" = no CPU quota: every implementation may use the whole machine
	SUTMemory      string
	SUTCPUSet      string // "" = not pinned to particular cores
	LoadgenCPUSet  string // "" = not pinned to particular cores
	RAPLPath       string
	ZrkBin         string
	ZrkCommitFile  string
	ZrkVersionFile string
	SQLAudit       string // default mode: enforce | report | off
	APIToken       string // bearer token; when set every API call except /health needs it
	PublishDir     string // results.json is written here for the (standalone) dashboard; "" disables publishing
	BuildParallel  int    // docker builds that may run at the same time (builds happen before any measurement)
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
		RAPLPath:       env("BENCH_RAPL_PATH", "/sys/class/powercap"),
		ZrkBin:         env("BENCH_ZRK", "/usr/local/bin/zrk"),
		ZrkCommitFile:  env("BENCH_ZRK_COMMIT_FILE", "/usr/local/share/zrk.commit"),
		ZrkVersionFile: env("BENCH_ZRK_VERSION_FILE", "/usr/local/share/zrk.version"),
		SQLAudit:       env("BENCH_SQL_AUDIT", "enforce"),
		APIToken:       env("BENCH_API_TOKEN", ""),
		PublishDir:     env("BENCH_PUBLISH_DIR", "/results"),
		BuildParallel:  envInt("BENCH_BUILD_PARALLEL", min(4, max(1, runtime.NumCPU()/2))),
	}
}
