# Framework & ORM Benchmark Platform

Benchmarks web **frameworks** with **Zrk v3.0.5** and **ORMs** with the **same SQL**, while making cheating hard.
Results are published as one `results.json` and shown by a standalone dashboard written with the Go **Breeze**
framework and its SPA templates.

```
frameworks/<language>/<framework>/   only the 6 contract routes (+ benchmark.yaml)
orms/<language>/<orm>/               only a data-access class (+ benchmark.yaml)
```

* **Frameworks** are driven by Zrk (closed-loop capacity discovery plus a coordinated-omission-corrected linear offered-rate ramp).
* **ORMs** must execute exactly the canonical queries in [`orms/queries.yaml`](orms/queries.yaml); PostgreSQL itself
  verifies it (see "Same queries").
* **Contributors write only handlers.** Dockerfile, ports, env, start command, lint rules and (for ORMs) the HTTP layer
  belong to the platform (`<language>/_platform/`).
* **Three roles, kept apart:** the **runner** (local, one-shot, benchmarks and writes `results.json`), the **dashboard**
  (public, standalone, only reads that file) and an **optional API** (127.0.0.1 only, token required).

## Quick start

```bash
make up            # dashboard on http://localhost:3000 (empty until results exist; needs nothing else)
make bench         # PARTIAL: benchmark only what is new or changed, publish results.json, exit
make bench-full    # FULL: measure everything from scratch
```

Needs Docker + Compose v2 with BuildKit; Linux strongly recommended (cgroup accounting, RAPL). The runner image builds the
pinned Zrk v3.0.5 release from source with Zig 0.17 for the target architecture (amd64 or arm64). Windows hosts run the
Linux runner through Docker Desktop/WSL2; Zrk no longer provides current native Windows binaries. Copy `.env.example` to
`.env` (`make setup` does) for optional settings.

### Two Linux machines (needed for an energy *measurement*)

A single machine cannot measure an implementation's energy: the CPU package counters also count the load generator
running on them. Put the load generator on its own machine and the framework, PostgreSQL and the measurement agent on
the device under test:

```sh
# machine B - the device under test
export BENCH_AGENT_TOKEN=$(openssl rand -hex 24)
docker compose -f docker-compose.dut.yml up -d --build

# machine A - orchestrator + Zrk
export BENCH_DUT_HOST=10.0.0.7 BENCH_DUT_AGENT_URL=http://10.0.0.7:8100
export BENCH_DUT_AGENT_TOKEN=<the same token>  DOCKER_HOST=ssh://bench@10.0.0.7
docker compose -f docker-compose.yml -f docker-compose.isolated.yml \
    --profile bench run --rm --no-deps runner run -mode full
```

Results are then marked `isolated_dut_hardware`. The full procedure, including what to verify, is in [Energy](#energy).

### Two execution modes: local and network

The benchmarker has two first-class modes, selected by the script you run. Neither changes the
measurement logic; both use the same engine, the same two-phase run and the same results.json.

| | local (`scripts/bench-local.sh`) | network (`scripts/bench-network.sh`) |
|---|---|---|
| Where Zrk runs | this machine | this machine (machine A) |
| Where frameworks/ORMs + PostgreSQL run | this machine | the DUT (machine B) |
| Energy quality | `shared_host_estimate` | `isolated_dut_hardware` |
| Backend | none (one-shot `benchd run`) | Breeze coordinator (`benchd coordinate`) |

```sh
# LOCAL: everything on one machine, energy is an estimate
scripts/bench-local.sh                       # partial
scripts/bench-local.sh full                  # everything from scratch
scripts/bench-local.sh single frameworks/go/breeze
# Windows: scripts\bench-local.bat [partial|full|single] [target]

# NETWORK: machine B runs the DUT agent + PostgreSQL and registers with machine A
# machine B
export BENCH_AGENT_TOKEN=$(openssl rand -hex 24)
export BENCH_COORDINATOR_URL=http://10.0.0.7:8090 BENCH_API_TOKEN=<coordinator token>
export BENCH_DUT_AGENT_URL=http://10.0.0.8:8100
export BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1   # only after verifying separate hardware
scripts/dut-up.sh                             # Windows: scripts\dut-up.bat

# machine A
export BENCH_API_TOKEN=<coordinator token>
export DOCKER_HOST=ssh://bench@10.0.0.8        # SUT containers are built and run on B
make network-up                               # docker-compose.coordinator.yml
scripts/bench-network.sh partial              # Windows: scripts\bench-network.bat partial
scripts/bench-network.sh single frameworks/go/breeze
scripts/network-status.sh                     # active run, DUT, topology
scripts/network-results.sh                    # fetch results.json
```

The network backend is `benchd coordinate`: a Breeze HTTP service on machine A. It exposes
`POST /api/v1/dut/register`, `POST /api/v1/runs`, `GET /api/v1/runs/{id}/status`,
`POST /api/v1/runs/{id}/cancel`, `GET /api/v1/results`, `GET /api/v1/coverage` and
`GET /api/v1/status`, all bearer-token protected except `/health`. The DUT registration is persisted
in `<data>/dut.json`, so the coordinator can be restarted without re-registering. A run builds a
runner for the registered DUT and executes the same two-phase benchmark as the local command; the
SUT address and the PostgreSQL address are derived from the agent URL when the operator did not set
them explicitly. Keep the coordinator on a private network: it can start benchmarks and read
results, and its token is a credential.

### On a native Linux host (single machine; energy becomes an estimate)

Only Docker is installed on the host: Engine with Compose v2 and BuildKit, plus `make` and `git`. PostgreSQL (the
`postgres:18-alpine` service) and every language toolchain (the kit image of each implementation) come as images, so
installing them on the host changes nothing. Get the repository with `git clone` **on the Linux machine**: a Windows checkout
copied over can carry CRLF line endings that break the Makefile and the shell scripts (`.gitattributes` keeps them LF).

```sh
scripts/linux-preflight.sh     # read-only: Docker, cgroup v2, RAPL on the host and as the runner container sees it, CPU governor, quiet host
make up                        # dashboard on :3000
make bench                     # partial run (only new/changed/missing measurements)
make bench-full                # remeasure everything
./single_run.sh frameworks/go/breeze  # benchmark one framework/ORM directory and merge results
docker compose --profile bench run --rm --no-deps runner energycheck   # self-test of the energy measurement, host otherwise idle
make export-file               # results/results.json, to serve on a dashboard on another machine (RESULTS_SOURCE=./results)
```

On one machine every energy figure is published as `shared_host_estimate` and the dashboard says so wherever it appears.

`scripts/linux-preflight.sh --require-energy` exits 1 unless the counters are readable from a container, and tells you when
`docker-compose.power.yml` is needed (then run `make bench COMPOSE="docker compose -f docker-compose.yml -f docker-compose.power.yml"`).

## Roles and security

```
 you ──make bench──▶  runner  (profile "bench": one-shot container, NO ports, NO listener)
                        │  docker.sock (builds + starts the implementations)      writes
                        ├──▶ benchnet (internal, no internet): PostgreSQL + every system under test
                        └──▶ results.json ─────────────────────────────────┐ (volume "bench-results")
 visitors ──▶ dashboard (public, read-only, no socket, no DB, not on benchnet) ◀┘ reads, reloads on change
```

* **The dashboard cannot reveal the runner.** It has no connection to it, and `results.json` contains finished results
  only: no queued/running/failed runs, progress, stages, containers or API. Anything the runner is doing stays inside it.
* **The runner is the only component that touches `docker.sock`** (root-equivalent), and nothing can reach it: `make bench`
  starts it on demand, it has no published port and no network listener, and it exits when the run is done. It runs on
  the internal `benchnet` network, so it has no route to the internet either.
* **Optional HTTP API** (`make api`) for scripts: published on `127.0.0.1:8000` only, and `benchd serve` refuses to start
  unless `BENCH_API_TOKEN` (>= 16 characters, `make setup` generates one) is set. With a token *every* call except
  `/health` needs it (reads too), and `/health` reveals nothing. Run bodies are validated (unknown fields rejected, bounded
  durations). Only one process may drive the benchmark machinery at a time (file lock): stop the API before `make bench`.
* **Standalone dashboard:** `docker compose up -d` (or `docker run -p 3000:3000 -v "$PWD/results:/data:ro" dashboard`, or
  `./dashboard results.json` without Docker). Put `results.json` anywhere: `make export-file` copies it to `./results/`,
  or set `RESULTS_SOURCE=./results` to keep it on the host. The file is re-read whenever it changes.

## Measurement defaults

* Frameworks use **128, 256 and 512 connections** by default. For every endpoint and connection count, Phase B runs **one complete linear rate ramp twice** (`rounds`, default 2; `100→5000 ops/s` by default). Each Zrk invocation returns all latency percentiles from one histogram; the two raw HdrHistograms are merged and the pooled P50/P90/P95/P99/P99.9 are recomputed from all samples. There is no invocation per percentile and no separate 50%/90% capacity-fraction load level.
* ORM benchmarks use one shared operation concurrency (default **10**, `orm_concurrency`) for every ORM, the same configured rate ramp twice, the same input sequence and schedule, and the same fixed PostgreSQL pool budget. They use the platform-owned direct Store harness, **never Zrk**. Their two geometric histograms are merged using the same pooled-percentile rule.
* Each measured round has a separate 5 s unsampled warm-up. Phase A capacity rounds are a separate measurement from the two Phase B rate-ramp rounds. The defaults can be overridden (`-rounds`, `-capacity-rounds`, `-duration`, `-rate-ramp-start`, `-rate-ramp-end`, `-orm-concurrency`); these settings enter the result fingerprint.
* The framework contract has **8 routes**: `/plaintext`, `/json` (GET and POST), `/query`, `/route/:id`, `/headers`,
  plus the two cached routes `/cached-plaintext` and `/cached-query` (see [`frameworks/README.md`](frameworks/README.md)).
  The former `/concurrent` and `/large-json` routes were removed from the engine (spec, Zrk scripts, `large_items` setting), the contract and every implementation.
* **Slim images everywhere**: Alpine / `-slim` build bases and a minimal runtime stage per language (`chainguard/static` for
  Go, Rust and Zig, `scratch` + the Dart runtime for Dart, a jlink-trimmed JRE on Alpine for Java, `alpine`/`debian-slim` otherwise).
* **Energy** has its own window length (`energy_duration_seconds`, default 30 s). Its measured-round count defaults to the same `rounds` value (2); `energy_rounds` can be explicitly overridden when a longer energy sample is required because the counters are coarse and a short window measures mostly noise.
  Each measured window is bracketed by **paired idle baselines** (`idle_windows=2` per side, `idle_window_seconds=8`).
  All of them are part of the fingerprint. Energy is measured honestly on one machine too, but only a **two-machine**
  setup produces a hardware measurement rather than an estimate — see [Energy](#energy).

## Languages and implementations

| language | kit (`frameworks/<id>/_platform`) | frameworks |
|---|---|---|
| go | static binary on `chainguard/static` | gin, nethttp, breeze, goFiber, fasthttp, web |
| node | `node:24-trixie-slim` + one worker per CPU | express, fastify, fulmine-js, morojs, morojs-engine, uwebsockets, sifrr, spliffy |
| bun | `oven/bun:alpine` + one worker per CPU (`reusePort`) | elysia-bun, nifra-bun |
| rust | `rust:alpine` build, `chainguard/static` run | actix, hyper, warp, ohkami-tokio, ohkami-nio, may-minihttp, khttp, tako, micro-web, argan, hyperlane, ruvel |
| nim | `alpine` + pinned Nimble | caprese, powpow, httpbeast (Hashi disabled: Nimony-based, not a Nimble Nim package) |
| zig | `alpine` + pinned Zig, static musl binary | httpz, dusty, anole |
| c / cpp | `debian:trixie-slim` | lwan / uwebsockets (Apex disabled: pinned API lacks query/header accessors) |
| v | checksum-pinned V 0.5.2 release on Debian slim | viltrum, vanilla-epoll |
| java | `maven:3-eclipse-temurin-25-alpine` build, jlink JRE on `alpine` | jooby, activej |
| csharp | `dotnet/sdk:10.0-alpine` build, `dotnet/runtime:10.0-alpine` run | callmejerry |
| swift | `swift:6.4` build, `swift:6.4-slim` run | garuda |
| dart | `dart:3.14.1` build (matches `jet_server` SDK constraint), `scratch` run | jet-server, jet-server-vm |

ORMs: `gorm`, `pgx` (raw baseline), **`breezeorm`** (BreezeORM on the native pgx driver through its own `pgxadapter`),
`sequelize`, `pg` (raw baseline).

## Benchmark modes

| | `make bench` (partial, default) | `make bench-full` |
|---|---|---|
| New framework/ORM | benchmarked | benchmarked |
| Unchanged implementation | **not measured again**: the stored result is carried over | measured again |
| Changed implementation | benchmarked | benchmarked |

An implementation counts as **unchanged** only if everything that can move its numbers is identical: contributor source
(SHA-256), the language's platform kit (Dockerfile, harness, lint rules), runtime and dependency versions reported by the
freshly built image, for ORMs the canonical SQL and the database scripts, the measurement settings (duration, rounds,
rate-ramp start/end, threads, ...), and the benchmark machine (CPU model/count, memory, Zrk version/commit, limits, PostgreSQL). That
fingerprint is stored with every result. Details that keep the comparison honest:

* Implementations are still **built** in a partial run (cached builds take seconds) so a moved base-image tag or a floating
  dependency is noticed and triggers a new measurement.
* All implementations of a suite are compared at **the same configured offered-rate ramp** (`rate_ramp_start→rate_ramp_end`), independent of each implementation's capacity. Capacity is measured separately and remains a prerequisite for a valid endpoint. A change to the ramp invalidates the old ramp result; unchanged ramp and method version: nothing is repeated.
* **Skipping works per endpoint.** When an implementation is unchanged, every endpoint that was measured completely is kept
  (audits included) and only missing or unfinished endpoints are measured, so one failed endpoint no longer costs a full
  re-measurement of the implementation.
* Only deterministic findings are carried over (conformance, route and SQL audits fail the same way for the same code).
  An endpoint excluded because of something that happened *during* a measurement (error rate, probe failures, a Zrk failure)
  is measured again, so a transient failure never becomes permanent. Failed implementations are always retried.
* A failed Zrk invocation is recorded as a failed measurement; it is not silently retried or converted into a zero/partial result.
* Nothing changed at all? The run finishes after the builds, with no load generated, and republishes the same numbers.
* Results of a different machine are never mixed in; removed implementations disappear from the dashboard.
* Filtered runs (`-frameworks`, `-orms`, `-languages`, or `-endpoints`) are published as a merge: selected measurements
  replace matching endpoint/connection pairs, compatible unselected implementations remain in the snapshot, and old
  endpoint pairs for the same unchanged implementation are retained. Fingerprint, benchmark-settings, and machine checks
  prevent combining measurements from different code or environments. A filtered run uses compatible saved capacity
  results from the rest of its suite for capacity eligibility; the offered-rate ramp itself is fixed by the run config and does not change with a filtered selection.
* `results.json` is a dashboard projection. `benchd plan` inspects the authoritative `/data/snapshot.json` (which contains
  full endpoint measurements, fingerprints and provenance) and reports whether `/results/results.json` is current. The
  runner republishes that JSON atomically after successful filtered or full runs. When the JSON exists but its canonical
  snapshot is missing, partial/single-target publishing is refused rather than silently replacing the old dashboard data;
  restore the matching `bench-data` volume or move the legacy JSON aside before starting a new full dataset.

### Single implementation runs

Pass exactly one implementation directory to the root-level script. The path is resolved relative to the directory from
which you invoke it, and must be exactly `frameworks/<language>/<implementation>` or
`orms/<language>/<implementation>`:

```bash
./single_run.sh frameworks/go/breeze
# From engine/ this equivalent relative path also works:
../single_run.sh ../frameworks/go/breeze
```

On Windows, run `single_run.bat frameworks\go\breeze` from the repository root, or `..\single_run.bat ..\frameworks\go\breeze` from `engine\`. The script discovers whether the
target is a framework or ORM, displays its saved coverage, benchmarks only that implementation in partial mode, and
publishes the merged dashboard JSON. It preserves other compatible implementations and endpoint results instead of
replacing the dataset with a one-implementation result. `benchd plan` can be run directly inside the runner container to
inspect all coverage, or just one target with `-kind framework -id go-breeze` / `-kind orm -id go-gorm`.

The script passes `-inherit-settings`, so the run measures under the **settings of the stored snapshot** (threads,
duration, rounds, ramp, cooldown, payload, error limit, probes, audit, energy settings, connections). That is what makes
the result compatible with the dataset: a single-implementation run with different settings would change the settings
signature, make every stored implementation incompatible, and publishing it would drop all of them from
`results.json`. On Windows the RAPL override is opt-in (`set BENCH_POWER_OVERRIDE=1`), because `/sys/class/powercap`
only exists on a Linux host.

Run options (`benchd run -h`, or `{"mode": "partial"}` in the API): `mode, suites, frameworks, orms, languages,
endpoints, connections, orm_concurrency, threads, duration_seconds, rounds, capacity_rounds, rate_ramp_start, rate_ramp_end, cooldown_seconds,
payload_values, max_error_rate, probe_rate, audit_cases, sql_audit, seed, shuffle_order, no_publish, inherit_settings`.
`make bench-dev ARGS="-frameworks go-gin -endpoints json"` is the quick, unpublished development run.

## Direct ORM benchmarking

ORMs **do not use Zrk**. The Go/Node platform kits invoke the existing Store methods in-process;
one HTTP control request starts a whole warm-up or measured window and returns its aggregate.
HTTP routing, per-operation body parsing and response serialization are not part of measured operations.
HTTP endpoints remain for pre-run conformance audits only. Framework benchmarks still use Zrk unchanged.

```sh
benchd run -suites orm -orms go-gorm -orm-concurrency 10
benchd plan -kind orm -orm-concurrency 10
```

`orm_concurrency` (JSON) / `-orm-concurrency` (CLI) is one number, default **10**; `connections`
and `threads` apply only to framework load generation. `BENCH_DB_POOL_SIZE` remains the fixed database
pool budget, independent of operation concurrency. Planning, progress, reuse and publication use the
single ORM concurrency, never the framework connection sweep.

* Phase A measures closed-loop operation capacity through the same direct Store driver. Phase B runs the same configured linear offered-rate ramp (default `100→5000 ops/s`) twice for every ORM, with at most the declared number of operations in flight. All ORMs therefore receive the same concurrency, duration, seed/input schedule, offered-rate schedule and PostgreSQL pool budget; no ORM path calls Zrk.
* Scheduled latency includes scheduler/pool queueing, the Store call and lightweight result checks.
  Input preparation is excluded from closed-loop latency. Driver overhead is included in throughput,
  CPU, allocation and energy costs; this is not pure database execution time.
* One bounded geometric histogram supplies p50/p90/p95/p99/p99.9 simultaneously (bucket upper-bound error
  at most 1%). The histogram is retained for each round; the two round histograms are merged before pooled percentiles
  are calculated. Closed-loop latency is not compared. If the driver delivers less than 97% of the offered schedule,
  the ramp is marked saturated and pooled latency is unavailable rather than ranked from a back-pressured sample.
* Both languages use the same uint32 input generator. Go uses goroutines; Node uses asynchronous
  workers in **one process**, owning one pool. This is explicitly a native-runtime comparison, not
  equal CPU parallelism; Node ORM mode no longer uses cluster workers.
* Mutation data resets before warm-up and again before measurement. DELETE ids are unique per window;
  exhausting reserved scratch rows fails the run rather than benchmarking already-deleted rows.
* Existing randomized HTTP audits remain preflight checks; they are not probes during direct load.
  Direct operations check lightweight return invariants; SQL snapshots bracket the drained measurement
  with no concurrent HTTP queries. Canonical SQL and rows/calls-per-operation checks remain enforced.
* Method version 12, kit hashes and direct-driver identity invalidate previous ORM measurements. The
  legacy JSON keys `connections`, `requests`, `throughput_rps` and `target_rps` remain for compatibility:
  for `kind=orm`, they mean operation concurrency, operations, operations/s and target operations/s.
  Endpoints report `method=DIRECT`, metrics carry direct-driver provenance and operation units.

## Whole-machine benchmarking

No implementation is limited to a number of CPU cores (`--cpus`) or pinned to particular cores by default, so each one
can use everything the machine has. To keep that comparison fair across runtimes:

* **Node.js framework** servers are started by the platform with one worker per CPU (`cluster`, platform-owned `zz_launcher.js`), so a
  single-threaded runtime is not compared with multi-core Go. Contributors may not use `cluster`/threads themselves.
* **ORM connection pools** stay equal: every ORM gets `BENCH_DB_POOL_SIZE` connections in its single Store-owned pool.
  Node direct mode uses async workers rather than cluster; see the methodology above.
* **Zrk threads** scale with the machine (half the logical CPUs, 2-16). Zrk `-t` controls OS-thread parallelism independently
  of `-c`, the total connection count; it does not divide connections or drop a remainder.
* Memory stays capped (default 2 GB) for every implementation. To deliberately emulate a smaller machine set
  `BENCH_SUT_CPUS`, `BENCH_SUT_CPUSET` or `BENCH_LOADGEN_CPUSET`; they are part of the result fingerprint.

## Repository layout

```
frameworks/
  go/    _platform/{language.yaml,Dockerfile,benchstats.go}                gin/  nethttp/
  node/  _platform/{language.yaml,Dockerfile,launcher.js}                  express/  fastify/
orms/
  queries.yaml                                                             canonical SQL (platform-owned)
  go/    _platform/{language.yaml,Dockerfile,main.go,harness/}             gorm/  pgx/ (raw baseline)
  node/  _platform/{language.yaml,Dockerfile,server.js,harness.js,launcher.js}   sequelize/  pg/ (raw baseline)
db/        schema, deterministic seed, unprivileged bench_app role, reset.sql
engine/    Go: discovery, lint, staging, Zrk runner, probes, SQL audit, storage, publishing, CLI/API;
           cmd/mockresults (synthetic results.json for dashboard work: every number invented)
dashboard/ Go + Breeze: views/ components/ (SPA templates), reads results.json; tests/ui_test.py (browser tests)
.github/   verify-contribution.yml (anti-cheat gate), ci.yml, scripts/ci.py, CODEOWNERS
```

Platform kits use language-specific bases. Go builds on `golang:1.27.4-alpine` and runs on `chainguard/static`; Node framework images and the V kit use Debian slim. The runner
image uses a separate Zig 0.17 build stage for Zrk; the final Debian runtime contains the Zrk binary, Docker CLI,
PostgreSQL client and `taskset` support.
Override with `--build-arg GO_IMAGE=` / `NODE_IMAGE=` to pin versions.

A new language = a new `<language>/_platform/` (maintainers only, see `.github/CODEOWNERS`). A new framework or ORM =
a new directory next to the others; the engine discovers it automatically. Guides: [`frameworks/`](frameworks/README.md),
[`orms/`](orms/README.md).

## Contribution gate (GitHub)

`.github/workflows/verify-contribution.yml` runs on every pull request and merges nothing it cannot prove honest:

1. **Scope** - finds the touched implementations; fails a PR that changes an implementation *and* platform-owned files
   (kits, `queries.yaml`, engine, `db/`, compose, Makefile, workflows): the code that must obey the rules cannot rewrite them.
2. **Hygiene** - no symlinks, executables, binaries, hidden files or oversized files in the implementation directory.
3. **Verify** (per implementation, `make verify`) - static rules, platform-owned sandboxed build, route and randomised
   conformance audits, for ORMs the PostgreSQL SQL audit, and a short measured run with probes under load. Any invalid
   endpoint fails the job.
4. **Verification passed** - one stable check name to require in branch protection.

It uses `pull_request` (read-only token, no secrets). `ci.yml` runs the engine's tests, builds the dashboard and lints every
implementation. Run the same check locally: `make verify KIND=framework LANGUAGE=go DIR=gin`.

## How a run works

Per suite, in two phases, so **every implementation is compared at the same offered load**:

1. **Prepare**: static lint, stage a build context (platform kit + the contributor's allow-listed files), build the image
   (up to `BENCH_BUILD_PARALLEL` builds at once; nothing is measured yet), read runtime and dependency versions *from the
   image*, and compute the fingerprint. In partial mode unchanged implementations skip the next phases.
2. **Phase A** (fresh sandboxed container per implementation): integrity audits, then **capacity** = achieved throughput in
   closed-loop mode at the configured connection count. Frameworks use Zrk `--closed`; ORMs use the direct Store driver
   with no offered-rate pacing. There is no guessed offered rate in this phase.
3. **Phase B** (fresh container again; skipped only when the configured ramp is already stored): for every framework
   endpoint/connection pair, exactly two measured Zrk invocations (`rounds=2`) each run the full linear ramp
   `-R 100:5000` by default. One invocation returns the full latency distribution, not one run per percentile. The two
   raw HdrHistograms are merged and P50/P90/P95/P99/P99.9 are recomputed from the combined requests. ORMs use the
   platform-owned direct Store harness for the same two-round ramp; no Zrk process is launched for ORM operations.

Each measured invocation has a separate 5 s unsampled warm-up before its measured window. Phase A capacity rounds are
separate from Phase B's two measured rate-ramp rounds. The engine starts probes and samples the container's cgroup
(250 ms), DUT energy counters, runtime allocation counters and `pg_stat_statements` (1 s) only for the measured invocation,
then cuts every series to that invocation's measurement window by interpolation.

| Metric | Source | Unavailable when |
|---|---|---|
| `throughput_rps` (capacity), `error_rate` | Zrk native JSON summary | - |
| `latency_avg/p50/p90/p95/p99/p99_9_ms` | Per-round Zrk JSON + HdrHistogram for frameworks; the two histograms are merged before pooled percentiles. ORM direct drivers use a shared geometric histogram. | a required histogram is missing/incompatible, or the offered ramp was not delivered |
| `cpu_percent`, `cpu_cores`, `cpu_time_per_request_us` | SUT cgroup via the Docker API | stats unreadable |
| `memory_avg_mb`, `memory_peak_mb` | SUT cgroup working set | no sample in the window |
| `allocs_per_request`, `alloc_bytes_per_request` | platform-injected stats port `:9100` | runtime without counters (Node) |
| `package_energy_j`, `package_power_w` (also `total_energy_j/wh`, `avg_power_w`, `energy_per_request_j`) | **measurement**: RAPL `package-N` counters of the device under test | RAPL unreadable (VMs, macOS/Windows), counter error |
| `idle_power_before_w`, `idle_power_after_w` | **measurement**: paired idle windows around the workload | fewer than the configured windows, or an unreadable counter |
| `idle_energy_j`, `dynamic_package_energy_j`, `dynamic_package_power_w` | **derived**: package energy minus the paired idle baseline | baseline unstable (spread/drift), window below the baseline |
| `energy_per_success_j`, `energy_per_1m_success_j` | **derived**: dynamic package energy / successful requests | no successes, or measurement quality `unavailable` |
| `wall_energy_j`, `wall_power_w` | **measurement**: an independent external AC meter | no meter attached (never derived from CPU counters) |
| `attributed_power_w`, `attributed_energy_per_request_j` | **estimate (deprecated)**: dynamic package energy × the SUT's share of DUT CPU time | no baseline, no cgroup CPU time, window too light |
| `attributed_energy_per_operation_j` (ORM suite) | **estimate (deprecated)**: `attributed_energy_per_request_j` / `db_statements_per_request` | either input unavailable |
| `db_statements_per_request` | `pg_stat_statements` (ORM suite) | audit off |

Unavailable metrics carry a reason, are blank in CSV, and are never estimated or ranked. Every energy metric carries
its **kind** (`measurement`, `derived`, `estimate`) and the **measurement quality** it was taken under; see
[Energy](#energy). The package rows cover entire CPU packages — framework, kernel, and colocated dependencies — and
are never a per-process figure. The `attributed_*` rows are an explicitly deprecated model of one, kept so earlier
results stay comparable.
Capacity and resource metrics retain their per-round summaries. Rate-ramp latency percentiles are pooled quantiles over all
request samples from both measured rounds; they are not the median/mean of the two per-round percentiles and do not carry
round-level CI/CV. The **overall score** is the geometric mean of capacity relative to the best, within one suite, for
implementations valid on every endpoint. Suites are never mixed.

### Capacity ceiling, `≥`, `saturated`, method version

* **Closed-loop capacity.** Phase A uses Zrk `--closed`: every connection sends its next request when the previous response
  completes. `achieved_rate` is the measured throughput ceiling, not the result of an offered rate or an adaptive target.
  `--closed` latency is uncorrected and is intentionally excluded from latency comparisons; the Phase A target is stored as 0.
* **`≥` before a throughput value** means the load generator limited that result: Zrk used at least 90 % of its OS-thread
  CPU budget, the Lua workload consumed at least 90 % of client-thread time, or a fixed-rate run delivered less than
  97 % of its offered schedule. The SUT can serve at least the displayed throughput (`loadgen_bound` in `results.json`).
* **Zrk threads.** `-threads N` maps to Zrk `-t` (default: half the logical CPUs, at least 2, at most 16). Zrk `-t` sets
  OS-thread parallelism; `-c` sets the total number of connections independently. No divisibility rule is needed.

  When `≥` shows up, Zrk is the limit: increase `-threads` or `-connections`, then re-run. The thread count is part of every
  result's fingerprint (`reuse.go`), so changing it re-measures everything; a new connection count is measured next to the
  stored ones. The threads share the machine with the implementation unless `BENCH_LOADGEN_CPUSET` / `BENCH_SUT_CPUSET`
  separate them (give Zrk dedicated physical cores when possible). More threads help only while the host has CPUs left for the SUT.
* **`saturated`** (row tag) means the scheduled ramp was not delivered at 97% or better. For Frameworks, a shortfall
  caused by Zrk's own CPU/thread/workload limit is marked `loadgen_bound`; its throughput is only a lower bound and latency
  is unavailable. For direct ORM runs there is no separate external load generator to attribute, so under-delivery is
  marked `saturated` (not `loadgen_bound`) and pooled latency is withheld.
* **`methodVersion`** (`engine/internal/runner/reuse.go`, per suite: frameworks 10, ORMs 12) is part of every result's fingerprint. Any change
  that can alter a result (audit rules, how windows are cut, how energy is measured, how closed-loop capacity is measured) must bump it:
  partial mode then measures everything again instead of carrying over numbers from older logic. The **energy methodology
  version** (`breeze-energy/3`, `engine/internal/energy`) is tracked separately and also enters the fingerprint, together
  with the energy window length, repetitions and idle-baseline settings.

## Energy

### What is measured

The primary quantity is **DUT CPU package energy**: the RAPL `package-N` counters
(`/sys/class/powercap/intel-rapl:N/energy_uj`, microjoules) of the machine running the system under test, summed over
every physical CPU package, read at the start and end of the measured window. It is a hardware counter, not a model.

It covers everything executing on those packages: the framework, the kernel's network and interrupt processing, and any
colocated dependency such as PostgreSQL. It is **not** per-process energy (RAPL has no notion of a process) and it is
**not** whole-server energy (disks, fans, NICs and PSU losses are outside the package domains).

Domain handling:

* every `package-N` domain is read and summed **exactly once**; multiple sockets are supported,
* sub-domains (`core`, `uncore`, `dram`) are read and reported separately but never added to their parent,
* `psys` is read and reported separately but never summed — it *contains* the packages,
* the same package seen through a second control type (`intel-rapl-mmio:N`) is detected and not counted twice,
* wrap-around is reconstructed per domain from `max_energy_range_uj`; a package whose wrap point is unknown is
  **refused at startup** rather than silently contributing 0 J across a wrap,
* a package that becomes unreadable mid-run is an error, not a silently dropped term.

### Idle baseline and dynamic energy

Around **every** measured window the platform measures idle windows immediately **before** and immediately **after** the
workload, with the service and the database up and warm but no offered load. Nothing is stopped in between.

```
idle_power_w             = mean(idle windows before, idle windows after)
idle_energy_j            = idle_power_w x window_seconds
dynamic_package_energy_j = package_energy_j - idle_energy_j
energy_per_success_j     = dynamic_package_energy_j / successful_requests
energy_per_1m_success_j  = energy_per_success_j x 1e6
```

The baseline is **rejected** — and the derived metrics reported `n/a` with the reason — when the windows spread more than
`idle_max_spread` (default 10 %), when the before and after sides drift apart by more than `idle_max_drift`
(default 7 %), when the machine is not actually idle (> 0.5 busy cores), or when either side is missing. An invalid
baseline is never silently replaced by zero. Raw package counters remain available: they are facts.

Defaults: `idle_windows=2` per side, `idle_window_seconds=8`, so a measured round costs ~32 s of extra idle measurement.
Idle measurement happens **outside** the measured window, so it cannot affect any performance number, and it is skipped
entirely when energy is unavailable.

### Measurement quality — the most important field

| quality | what it means |
|---|---|
| `isolated_dut_hardware` | the load generator ran on a **separate physical machine**; the DUT's counters were read through `benchd agent`; every validity check passed. The only topology whose figures are hardware measurements of the workload. |
| `shared_host_estimate` | Zrk and the system under test shared the measured CPU packages, so the counters include the load generator. Comparable within one run; **not** a measurement of an implementation's energy. |
| `unavailable` | no counters, an unstable baseline, no successful requests, a throttled SUT, a misaligned window, or a load-generator-limited level. |

Results of different quality are **never ranked against each other** and never pooled: the quality is part of the
environment signature, so a partial run cannot mix them either. The quality is decided by the *topology*, not by how good
the numbers look — flawless-looking numbers on a shared host are still an estimate.

### Validity checks

Each measured window records the outcome of: native Linux on the DUT, readable RAPL package counters, cgroup v2
availability, baseline stability, successful-request count, error rate, load-generator saturation, SUT cgroup throttling
(`cpu.stat` `nr_throttled` / `throttled_usec`), measurement-window alignment (the energy samples must cover the load
generator's window within 5 %), and background CPU activity on the DUT. They are stored under
`round.energy.validity` and the first failure becomes `round.energy.unavailable_reason`.

A **load-generator-limited** level never produces an efficiency figure: `energy_per_success_j` and the legacy
`attributed_*` aggregates are withheld with the reason, because they would measure Zrk.

### cgroup v2 accounting (diagnostics, not energy)

The agent reads `cpu.stat` (`usage_usec`, `user_usec`, `system_usec`, `nr_periods`, `nr_throttled`, `throttled_usec`),
`memory.current`, `memory.stat` and `cgroup.procs` for the SUT and, in the ORM suite, for PostgreSQL — all of which
already include every descendant process. They explain *where* the CPU time went and are reported next to the hardware
energy. They are **never** used as an energy measurement: equal CPU time is not equal energy. Kernel IRQ/softirq work and
host-side network processing stay inside the DUT package measurement where they belong.

### Deprecated: estimated process attribution

The pre-v3 figure is retained under its original keys, explicitly labelled an estimate:

```
attributed_energy_j = dynamic_package_energy_j x (SUT cgroup CPU time / DUT busy CPU time)   (capped at 1)
```

It is a model. CPU time is not energy, and on a shared host its denominator contains the load generator, so the value
depends on how busy Zrk happened to be. `benchd energycheck` quantifies that error (the `S3` check).

### Whole-server energy

Reported **only** when an independent external AC meter is attached and validated: a wall-socket meter, a smart PDU
outlet or a BMC sensor answering `GET` with `{"power_w": 142.5, "energy_j": 918273.4}` (or `energy_wh`). Configure with
`BENCH_POWER_METER_URL` (optionally `BENCH_POWER_METER_TOKEN`, `BENCH_POWER_METER_NAME`) on the device under test. A
cumulative counter is preferred over integrating sampled power, and the result records which was used. Whole-server
energy is **never** derived from the CPU counters.

### Running it on two machines (the accurate topology)

**Machine B — the device under test.** Framework, PostgreSQL, the measurement agent. No load generator, no orchestrator.

```sh
# on machine B, as a user who can run Docker; the agent itself runs as root to read the counters
git clone <this repository> && cd breeze-benchmarker
export BENCH_AGENT_TOKEN=$(openssl rand -hex 24)        # keep it: machine A needs the same value
docker compose -f docker-compose.dut.yml up -d --build
curl -fsS http://127.0.0.1:8100/health                  # {"status":"ok","api_version":1}
curl -fsS -H "Authorization: Bearer $BENCH_AGENT_TOKEN" http://127.0.0.1:8100/v1/host | head -c 400
```

The last call must report `"rapl_available": true` and one or more `package-N` domains. If it does not, read
`rapl_reason`: on most hosts the fix is that the counters are root-only (the compose file already runs the agent as
root) or that this is a VM without RAPL.

Allow machine A to reach `8100` (agent), `5432` (PostgreSQL) and `8080`/`9100` (the SUT containers the runner will
start here). Keep them on a private link — none of these ports belong on the internet.

**Machine A — orchestrator and load generator.** Zrk, the benchmark control plane, nothing else.

```sh
# on machine A
git clone <this repository> && cd breeze-benchmarker
export BENCH_DUT_HOST=10.0.0.7                              # machine B
export BENCH_DUT_AGENT_URL=http://10.0.0.7:8100
export BENCH_DUT_AGENT_TOKEN=<the token from machine B>
export DOCKER_HOST=ssh://bench@10.0.0.7                     # SUT containers are built and run on B
ssh bench@10.0.0.7 true                                     # key-based login must already work

docker compose -f docker-compose.yml -f docker-compose.isolated.yml \
    --profile bench run --rm --no-deps runner run -mode full
```

`--no-deps` matters: PostgreSQL runs on machine B, so machine A must not start one of its own.

At start-up the runner logs `isolated DUT measurement` with the agent URL, the DUT's hostname, CPU model and package
count. If it logs `energy will be measured on the machine that also runs the load generator` instead, the agent was not
reachable and the run will be marked `shared_host_estimate` — the performance numbers are still valid.

Verify afterwards:

```sh
docker compose run --rm --no-deps -T --entrypoint cat runner /results/results.json \
  | python3 -c 'import json,sys; e=json.load(sys.stdin)["energy"]; print(e["quality"], e["dut_host"], e["loadgen_host"], e["rapl_domains"])'
# isolated_dut_hardware dut-01 loadgen-01 ['package-0', 'package-0/dram', 'package-1']
```

**Energy-specific run settings** (all part of the result fingerprint, so changing one re-measures):

```sh
... runner run -mode full \
    -energy-duration 60 -energy-rounds 5 -idle-windows 3 -idle-window-seconds 10
```

**Single-machine fallback.** Everything still works on one machine — `make bench` as before. The energy figures are then
published as `shared_host_estimate` and the dashboard says so on every list that shows them.

### Requirements

Native Linux on the **device under test** (not Docker Desktop, WSL2, macOS or most VMs / cloud instances) with Intel or
AMD RAPL through `powercap`, cgroup v2, and the agent as root (since Linux 5.10 the counters are root-only). Where they
are missing, the energy metrics are *n/a* with the reason, the energy columns and metric tabs are left out of the tables
and the comparison, and everything else is measured normally. `results.json` records `environment.power_available`,
`power_reason` and the whole `energy` block.

On a single-machine run the counters are usually already visible inside the runner container; if the runner logs
`power/energy metrics disabled` although the host has RAPL, bind-mount them with `docker-compose.power.yml`:

```sh
docker compose -f docker-compose.yml -f docker-compose.power.yml --profile bench run --rm runner run
```

**Check before a long run** (on the device under test):

```sh
ls /sys/class/powercap/                                # one intel-rapl:N per CPU package
cat /sys/class/powercap/intel-rapl:0/name              # package-0
sudo cat /sys/class/powercap/intel-rapl:0/energy_uj    # a number; run it twice, it must grow
mount | grep cgroup2                                   # cgroup v2 must be mounted
```

### Self-test: `benchd energycheck`

About two minutes; needs the host otherwise idle and at least 2 logical CPUs for its last phase. It burns known CPU
loads and reports two separate groups of checks:

* **`D*` — isolated DUT, the hardware path.** The idle baseline is steady and the host is quiet; dynamic package energy
  rises with the number of busy threads; dynamic power per busy thread stays consistent; a zero-load window produces
  (almost) no dynamic energy.
* **`S*` — shared host, the legacy estimate.** The shares of two consumers add up to at most 1 and explain the busy time;
  what is billed to both never exceeds the dynamic power; and the check **reports the error** a neighbouring consumer
  (exactly what a colocated Zrk is) introduces into the estimate.

```sh
docker compose --profile bench run --rm --no-deps runner energycheck
# on the device under test with a built binary:  sudo benchd energycheck -seconds 8 -max-threads 4
```

Exit code 0 = every check passed, 1 = some `WARN` lines (do not trust energy figures from this machine until they are
understood), 2 = it cannot run (no RAPL: the reason is printed).

**Synthetic CPU load cannot establish absolute accuracy.** `energycheck` shows the plumbing is consistent, nothing more.

### Calibration against an external meter

If you have a wall-socket meter, a metered PDU outlet or a BMC power sensor, validate the counters like this:

1. Attach the meter to the **device under test** only and expose it at `BENCH_POWER_METER_URL`. Confirm one reading:
   `curl -fsS -H "Authorization: Bearer $BENCH_POWER_METER_TOKEN" "$BENCH_POWER_METER_URL"`.
2. With the machine idle and the services up, record 10 minutes of both: the meter's energy and `package_energy_j` from
   `benchd agent` (`/v1/idle?seconds=60` repeated). Note the difference — it is the non-CPU floor of the machine
   (disks, fans, PSU losses, DRAM outside the `dram` domain). It should be roughly constant.
3. Run the configured rate ramp long enough to move the meter well above its resolution (`-energy-duration 300`).
4. Compare **deltas, not absolutes**: `wall_energy_j - idle_wall_energy_j` against `dynamic_package_energy_j`. On a
   typical server the package should account for a large but clearly sub-unity fraction of the dynamic wall energy; a
   stable ratio across load levels means the counters track real work. A ratio above 1, or one that changes sign or
   drifts with load, means the package counters are not usable on that machine.
5. Record the ratio with the run. It is a property of the machine, not of an implementation, and it does **not** license
   scaling RAPL numbers into whole-system energy — report the meter's own figures for that.

Compare implementations of one run on one machine; do not compare absolute joules between machines.

## Same queries (ORMs)

`orms/queries.yaml` lists per endpoint the canonical statements, executions per request and rows per execution. An ORM
uses its native API where that yields exactly this SQL and its raw facility otherwise (declared under `raw_sql:`, shown
as a badge; `pgx` and `pg` are raw baselines that expose each ORM's overhead). The database is the witness:

* ORM containers connect as **`bench_app`**: DML on four tables; no DDL, temp tables or extensions.
* `pg_stat_statements` (that role only) reports every executed statement with calls and rows.
* Each statement is fingerprinted from `EXPLAIN (GENERIC_PLAN, FORMAT JSON)` with aliases, quoting and parameter numbers
  normalised; the canonical SQL goes through the same pipeline. Different tables, columns, predicates, ordering, joins or
  limits change the fingerprint; formatting does not.
  `pg_stat_statements` only knows a statement in the form it stores it (constants replaced by `$n`; since PostgreSQL 18 a
  list inside `IN (...)` squashed to its first element, shown `IN ($1 /*, ... */)`), so the canonical SQL is put into that
  form first (`sqlaudit.go`: `storedForm`). The length of an `IN` list is not part of the fingerprint; the rows per
  execution check covers it. Different shapes that PostgreSQL plans differently stay rejected: an extra column,
  `= ANY($1)` instead of `IN (...)`, `id` listed with `DEFAULT` in a multi-row insert, `SELECT *`.
* Transaction control and driver session chatter are allow-listed; anything else (for example
  `SET synchronous_commit = off`) is reported as unexpected.
* Calls and rows per request must match the canonical numbers before load **and inside the measured window**: fewer means
  cached or skipped work, more means N+1 queries.
  The window is cut with the **database server's clock** (`clock_timestamp()` stamped on every reading; the last reading is
  labelled with the end of the load): stamping a reading with the time the client started the call made the window
  miss 0.2-0.5 s of statements, a steady ~2 % shortfall that failed the audit as "cached or skipped?".

`BENCH_SQL_AUDIT=enforce|report|off` (or `sql_audit` per run). `enforce` excludes offending endpoints from rankings.

## Against cheating

| Attack | Countermeasure |
|---|---|
| Tuned Dockerfile, flags, extra processes, proxies | Dockerfile, port, env and command are platform-owned; contributors supply flat source files only; dependency install scripts never run |
| Runtime tuning (GC off, thread tricks) | forbidden imports/APIs by lint; identical CPU/memory limits set by the platform |
| Canned or cached answers | every request is random with exactly one correct answer; conformance and probes verify it |
| Special path for the benchmark tool | probes use raw HTTP with Zrk's HTTP/1.1 header set, run beside the load; one wrong answer invalidates the result |
| Hidden or catch-all routes | random paths, the other suite's routes, `/health`, `/metrics` and wrong methods must be 404/405 |
| Reading the environment to detect a benchmark | frameworks may read only `PORT`; ORMs get configuration through the harness; dynamic env access is rejected |
| Phoning home, offloading work | SUTs run on an internal Docker network (no internet), read-only FS, no capabilities |
| ORM caching, N+1, different SQL, DB tricks | DB-side verification, unprivileged role, per-request statement/row accounting |
| Tampered results | results come only from the engine; source SHA-256, image id, runtime, Zrk version/commit and environment are stored |

Lint is a tripwire; the runtime audits are the proof. `_platform/` and `queries.yaml` changes need maintainer review.

## Dashboard (Breeze)

`dashboard/` is a Breeze v2 application using its SPA template engine: `views/layout.html` wraps every view,
`views/*.html` define `content`, `components/*.html` are reusable parts. Links swap only `#breeze-app`. It is **read-only
and standalone**: its only input is `results.json` (`DASHBOARD_DATA`, default `/data/results.json`, or the first argument).

Pages: a **landing page** (live ranking, a capacity heat map, a donut of endpoint wins per language, the fastest
implementation per endpoint, why the numbers hold up), **frameworks / ORMs**, per-endpoint metric tables, a **comparison
page**, a searchable **integrity** record, publication history and "how it works". A warm light theme and a charcoal dark
theme (toggle in the header; the system setting applies until you choose).

* **Sortable tables** (idea from HttpArena): rows are ordered by overall score; click any column to sort by it, click again
  to reverse, or press the **p99** button of an endpoint to sort by latency. The sort state is in the URL (`#sort=3:-1`), so a
  link opens already sorted. Row numbers follow the sort. Every cell shows requests/s with the p99 latency underneath.
* **Medals** replace bars and strike-throughs, drawn with the rank badges in `dashboard/components/medals.html` (one
  inline SVG sprite, reused by every cell): rank 1, 2 and 3 of the implementations *currently shown* on that column, so
  filtering by language recalculates them. Hover a medal for the place and the column. A row's name shows its medal counts.
  An optional **Heat map** button shades the cells, off by default.
* **Metric selector** above the capacity table: requests/s, p50/p90/p95/p99 latency, CPU, memory, ... The **load** tabs change
  every load-dependent metric (capacity itself does not depend on the load level); the line under each value shows the
  other headline number (p99 under requests/s, requests/s under the others). Each row shows the implementation's version.
* Filter and tab links are normal page loads (not client-side swaps), so URLs with filters always render what they say.
* **Filters and search:** language, load level and connection tabs (pre-computed in `results.json`), plus a search box that
  filters live as you type and also works without scripts (it is a normal GET form).
* **Comparison** (`/compare/frameworks`, `/compare/orms`): a searchable multi-select dropdown adds contenders (up to 8; they
  appear as removable tokens), then choose an endpoint and a metric: a ranked bar chart with confidence whiskers, a profile
  radar, latency percentiles, the metric across every endpoint, and a values table. Everything is a plain link, so every state
  is in the URL and shareable. Charts are drawn in the browser (no libraries, no network), adapt to phones and the theme, and
  a table carries the same numbers without scripts. Excluded implementations show *n/a* with the reason, never compared.
* **Integrity:** a searchable dropdown picks one implementation; failing ones are listed for quick access, so the page stays
  short however many implementations there are.
* Columns that have no data on the benchmark machine (energy without power counters) are left out instead of showing n/a.
* The nav and charts keep working across Breeze's SPA page swaps.

`make export-file` writes `results/results.json`; `benchd export` re-renders it from the stored results (for example after
upgrading the dashboard). The file layout is versioned (`"schema": 4`); the dashboard refuses a file it does not
understand rather than rendering it wrongly.

## Runner CLI and API

`benchd run [flags]` (one-shot; what `make bench` runs) · `benchd export` · `benchd validate -all | -kind -language -dir` ·
`benchd plan` · `benchd energycheck` · `benchd serve` (the optional API) ·
`benchd agent` (**on the device under test**: serves that machine's RAPL, `/proc/stat` and cgroup v2 counters to the
orchestrator; needs `BENCH_AGENT_TOKEN` and root).

Agent routes (bearer token required except `/health`): `GET /health` · `GET /v1/host` (CPU, packages, RAPL domains,
cgroup v2 availability, methodology) · `GET /v1/sample?sut=NAME&db=NAME` · `GET /v1/idle?seconds=S&sut=NAME`.
The orchestrator refuses an agent whose protocol version or energy methodology differs from its own.

API (selection; token required for all but `/health`): `GET /api/v1/{health,endpoints,languages,frameworks,orms}` ·
`POST /validate` · `POST /rescan` · `POST /runs` · `GET /runs[?status=&limit=]` · `GET /runs/{id}[?suite=]` · `/status` ·
`POST /cancel` · `GET /runs/{id}/report?suite=&connections=&level=&language=` · `/overall` ·
`/export?format=json|csv&suite=` · `/raw`, `/raw/{path}` · `GET /compare?suite=&endpoint=&metric=&connections=&level=&languages=&run=`.
Unknown run fields are rejected. One run at a time.

## Tests

`make test` runs `go vet` and the engine's unit tests in the Go image: statistics, the contract and its checkers (random
inputs, canned answers rejected), Zrk JSON/HdrHistogram/NDJSON parsing and wrk Lua API-compatible workload generation, the probe client, lint, staging, discovery, plan
fingerprints and SQL cheating detection, sampler interpolation, window metric maths, ranking, export and the API.

**Energy tests** (`internal/sysmetrics`, `internal/energy`, `internal/dut`, `internal/runner`): RAPL counter wrap-around
per domain, multiple CPU packages, parent/child and `psys` double-count prevention, the same package seen through a
second control type, counter read errors and a missing wrap point, cgroup v2 `cpu.stat` parsing including throttling,
paired-baseline estimation and its stability gate, invalid and unstable baselines, zero successful requests,
load-generator-limited and throttled rounds, measurement-window alignment, energy metric serialisation, snapshot and
fingerprint invalidation, remote-versus-shared-host quality classification (a real `dut.Agent` over a real HTTP server
read by a real `dut.Remote`), external-meter handling, and the dashboard's labels and warnings.
`make lint` validates every implementation against its kit (no Docker socket or database needed).
`make verify KIND=... LANGUAGE=... DIR=...` is the full contribution check (see "Contribution gate").

**SQL audit against a real PostgreSQL** (`engine/internal/sqlaudit/pg_test.go`, skipped unless two URLs are set): runs
ORM-style statements as `bench_app` and checks which are accepted and which still rejected. The audit depends on what
`pg_stat_statements` writes, which differs between PostgreSQL versions, so it needs the real thing and psql 16+:

```sh
BENCH_TEST_DB_URL=postgres://bench:bench@localhost:5432/bench BENCH_TEST_APP_URL=postgres://bench_app:bench_app@localhost:5432/bench \
  go test ./internal/sqlaudit -run RealPostgres -v        # from engine/; any PostgreSQL 18 initialised with db/init/*.sql will do
```

**Dashboard behaviour tests** (`dashboard/tests/ui_test.py`, Playwright + Chromium) open the real pages in a phone-sized and a
desktop browser, in light and dark theme, and compare what is shown with `results.json`: no horizontal overflow on any page,
the podium (order, scores, endpoint wins, medal colours), the tabs (mouse and keyboard), the scatter plot (points, tooltips,
size when a hidden tab is opened), the donut, the count-up numbers (they start when seen, end on the exact value, stay still
with reduced motion), the theme toggle, language-filtered medals and the energy columns (mJ). They need a results file;
make a synthetic one so no benchmark has to run (**every number in it is invented; never publish it**):

```sh
cd engine && go run ./cmd/mockresults -out ../results-mock            # isolated DUT, hardware energy
#   add -shared-host to mimic a run whose load generator shared the measured packages (estimates)
#   add -power=false  to mimic a host without RAPL
cd ../dashboard && go run . ../results-mock/results.json              # serves on :3000
pip install playwright && playwright install chromium
RESULTS=results-mock/results.json MODE=power python dashboard/tests/ui_test.py     # MODE=nopower for the file without energy
```

## Limitations

* **Single-machine runs cannot measure an implementation's energy.** With the load generator on the SUT's machine the
  RAPL package counters include Zrk, so those results are published as `shared_host_estimate` and are never ranked
  against isolated-DUT measurements. Use the two-machine setup in [Energy](#energy) for a hardware measurement.
* In the isolated topology the SUT's ports must be **published on the device under test** so the orchestrator can reach
  them. `benchnet` on that machine is therefore not `internal`, which weakens the "benchmarked code has no network" part
  of the sandbox to "no network if the DUT has none". Firewall the DUT, or keep the single-machine topology when that
  guarantee matters more than energy accuracy.
* One host (single-machine mode): load generator, SUT and PostgreSQL share a machine and, by default, all of its cores; keep the host quiet
  (or pin cores with `BENCH_SUT_CPUSET` / `BENCH_LOADGEN_CPUSET` to separate them).
* This benchmark intentionally uses Zrk HTTP/1.1. Zrk supports HTTP/2 and HTTP/3, but HTTP/3 is experimental; protocol changes
  would change the benchmark contract. Lua request generation costs CPU on the load-generator side and is recorded in
  `workload.thread_share`.
* Energy needs native Linux with readable RAPL on the device under test and is only comparable within one run on one
  machine (see [Energy](#energy)); on Docker Desktop it is simply not available. Even an isolated-DUT measurement covers
  the **CPU packages**, not the whole server: whole-server figures require an external AC meter.
* The idle baseline assumes the machine's idle draw during the workload equals the mean of the windows measured just
  before and just after it. That is a model. It is the weakest remaining assumption in the derived metrics, which is
  why the raw package counters are always published next to them and why the stability gate is strict.
* Energy measurement adds roughly `2 x idle_windows x idle_window_seconds` (default ~32 s) per measured round. It runs
  outside the measured window and cannot affect a performance number, and it is skipped when energy is unavailable.
* `≥` on a capacity means Zrk was the bottleneck: the number is a floor. If it shows up often, give the load generator more
  CPU (`BENCH_LOADGEN_CPUSET`) or increase its thread count / connection count.
* Zrk records wire timeouts in the latency histogram by default as well as counting them as errors; failed HTTP status
  responses and socket errors are reported separately. Do not hide timeout tails when comparing latency.
* Lint cannot prove intent: a hand-written serializer inside an allowed API still passes, so code review of
  contributions remains part of the process.
* `docker.sock` is mounted into the runner (root-equivalent). That is why the runner is local, one-shot and unreachable, and why
  the dashboard and the API are separate things: keep it that way, and keep the API on 127.0.0.1.
* Go is pinned to 1.27.4; Node frameworks track the Node 24 line (`node:24-trixie-slim`). Trixie's glibc satisfies the current uWebSockets.js/Fulmine native binary requirement (glibc >= 2.38); a partial run notices a moved tag because it compares the runtime and
  dependency versions of the rebuilt image, but pin images and commit lockfiles for archival runs.

## Why ORM runs could be slow (and what was fixed)

ORM runs were sometimes much slower than the numbers suggested, because of the database state around them, not the ORMs:

* **Missing index on `comments.user_id`** (a foreign key to `users`). The reset after the insert endpoints runs
  `DELETE FROM users WHERE id > 10000`, and every deleted user triggered a sequential scan of all 300k comments to check the
  foreign key. Measured on a seeded database: 3,000 extra users took **37 s** to reset, the same reset now takes **1.8 s**
  (the cost was linear in the number of inserted rows, so fast implementations paid the most). `db/init/01-schema.sql` creates
  `comments_user_idx` and `db/reset.sql` creates it `IF NOT EXISTS` for databases that already exist.
* **Freshly reloaded tables were only `ANALYZE`d.** `reset.sql` now runs `VACUUM (ANALYZE)` on every table so hint bits and the
  visibility map are set before the measured window, instead of the first requests setting them (and dirtying every page).
* **No checkpoint after a reset.** The reload/scratch refill leaves a lot of dirty pages and WAL; `reset.sql` now ends with a
  `CHECKPOINT` (only when the role may run it) so checkpoint I/O does not land in the measured interval.
* **Idle connections were dropped during resets.** `pg` (`idleTimeoutMillis`, default 10 s) and Sequelize (`idle`, default 10 s)
  closed pooled connections that sat idle while a reset ran, so the next measured window began with reconnects and SCRAM
  authentication. Both stores now keep their connections.

Because the database scripts are part of the result fingerprint, the next partial run measures every ORM again once.


## Follow-up build fixes (2026-11-24)

The follow-up ZIP includes `FIXES-2026-11-24-SECOND-LOG.md`, which records the second batch of framework build diagnostics and distinguishes source fixes from registry/Git transport failures. **Extract the ZIP into a new, empty directory** before retrying: `nim-hashi` and `c-apex` are disabled in this source tree, and seeing them in the active build list indicates an old checkout or stale generated implementation list.

## Applying the November 24 framework build fixes

Use a **fresh extraction directory** for `dashboard-fixed-v3.zip`; do not overlay it on an earlier checkout. The latest error log still contains old build commands and active implementation IDs that this tree no longer contains (for example, the V Dockerfile without retry logic, `nim-hashi`, and `c-apex`). The engine scans implementation directories into its registry, so stop the old engine process, extract the new ZIP, then restart the engine so it scans the new tree.

Before rerunning, execute `verify_fixed_checkout.bat` (Windows) or `./verify_fixed_checkout.sh` (Linux/macOS). These preflight scripts verify the key revision markers and disabled directories. You can also verify these files in the extracted tree:

- `frameworks/v/_platform/Dockerfile` contains `Unable to fetch pinned V ... after 8 attempts`.
- `frameworks/nim/_platform/Dockerfile` exports `NOSSL=1 NOREMOTEUPDATE=1` when building Caprese.
- `frameworks/nim/_disabled-hashi/` is reserved and has no active `server.nimble`.
- `frameworks/c/_disabled-apex/` is reserved and excluded from discovery.
- `frameworks/rust/ruvel/main.rs` defines its routes inside the inferred `.with_routing(|router| ...)` closure and uses `app.serve(listener)`.
- `frameworks/java/activej/Main.java` calls `RoutingServlet.builder(reactor)`.

A log that shows the contrary is not a build of this revision. For V and Rust, compare the build context path and source contents before changing code again.


## Documentation-driven fixes (2026-11-24)

The third revision corrects the remaining confirmed adapter/build issues using the upstream project sources and documentation:

- Dart uses the pinned `dart:3.14.1` SDK required by `jet_server 0.3.0` (`sdk: ^3.14.0`) and removes stale Pub credentials from the current `$HOME/.config/dart` location plus the legacy cache location. The package itself remains pinned at `0.3.0`.
- Nim's Caprese build exports its documented `NOSSL=1` and `NOREMOTEUPDATE=1` options without comments inside a continued Docker `RUN` instruction. The `/headers` route now uses Caprese's documented status/content-type response builder and inserts `X-Echo-Id` into the generated HTTP header block; it no longer calls a nonexistent custom-header overload.
- V module clones now use HTTP/1.1 and bounded retries, in addition to the existing pinned V compiler checkout retries.
- The Node platform applies `--legacy-peer-deps` only to the legacy Sifrr/uWebSockets.js integration; the supplied log's npm command lacks that flag and therefore came from an older platform Dockerfile.
- Hashi and Apex remain deliberately excluded from active discovery: Hashi targets Nimony rather than the Nimble Nim 2 package ecosystem, and the current Apex API does not expose the request query/header functionality required by the benchmark contract.

The newest supplied log still shows the old V Dockerfile fetch command, the old Caprese BearSSL setup, old ActiveJ/Ruvel source signatures, and active `nim-hashi`/`c-apex` IDs. Those lines do not match the previous revision's source tree. Stop the old engine, extract this archive into a new directory, and make sure the engine's build context points to that directory before rebuilding. Zig Dusty/Anole diagnostics were truncated in the supplied log (only error counts were shown), so those two adapters are not marked as compiler-verified and were not changed speculatively.
