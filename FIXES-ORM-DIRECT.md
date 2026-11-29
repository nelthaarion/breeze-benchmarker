# ORM benchmark redesign: direct Store operations

## Decision and implementation

The ORM suite previously executed its shared HTTP harness with Zrk and swept the framework HTTP connection counts. That measured a combined HTTP/JSON/ORM stack and conflated operation concurrency with HTTP connections.

ORM mode now branches before invoking the framework load generator. A single POST control command asks the platform-owned Go or Node driver to run in-process Store operations for a complete window. There is no HTTP request, route lookup, request JSON parse or response serialization for individual measured operations. Adapters keep their existing Store APIs. Framework mode retains Zrk.

### Configuration and orchestration

- `-orm-concurrency N` / JSON `orm_concurrency`: one operation concurrency, default 10, range 1–1024. This is independent of the fixed database pool budget.
- HTTP `connections` sweeps remain framework-only; execution, progress counts, partial reuse, publication and coverage use the single ORM concurrency.
- `benchd plan -kind orm -orm-concurrency N` inspects that ORM concurrency and does not accept old HTTP ORM endpoints as direct coverage.
- Zrk executable/version validation is deferred until a run actually selects a framework. ORM-only runs do not require a working Zrk binary or its version file. The distributed runner image may still include Zrk for framework support.
- Method version 8, kit digests and direct-driver identity prevent reuse of old HTTP ORM measurements. ORM signatures no longer depend on unused Zrk version/CPU placement. Framework environment signature formatting is preserved.

### Workload and measurements

- Phase A: closed-loop operation capacity at the single declared concurrency. Its latency remains unavailable for comparison.
- Phase B: common fixed offered operations/s at configured fractions of the slowest valid capacity, with bounded in-flight operations. Latency starts at the scheduled time, includes scheduling/pool queueing, Store work and lightweight return checks, and ends after completion. Under-delivery below 97% makes fixed-rate latency unavailable.
- Both drivers use the same uint32 xorshift/mixing and endpoint distributions. A shared test vector verifies the generator in both languages.
- A bounded geometric histogram reports p50/p90/p95/p99 from the same window, with bucket upper-bound error at most 1%. This is not Zrk's HDR histogram and is labeled accordingly.
- Input construction and aggregation still cost CPU/throughput but are outside closed-loop operation latency. Direct-driver work is inside the SUT process, so resource and allocation measurements include it.
- One Node process owns one complete fixed database pool and asynchronous worker set; Go owns one Store/pool and goroutines. This deliberately replaces Node ORM clustering. It is a native-runtime comparison, **not equal CPU parallelism**. Framework Node clustering is untouched.
- The existing HTTP audit routes remain available for randomized preflight conformance and SQL audits. They are not concurrent probes in the direct measurement. Direct operations perform lightweight result/affected-row checks rather than pretending HTTP probes ran during direct load.

### Correctness, mutation and SQL

- Mutating endpoints reset before warm-up and again before measurement. Failed mutation warm-up leaves the session dirty for the next reset.
- DELETE uses unique scratch ids per window. Exhaustion is an explicit failure; drivers never wrap ids and benchmark already-deleted rows.
- Warm-up errors fail the round. Measured errors are recorded for validity/error-rate checks.
- When SQL audit is enabled, exact application-role pg_stat_statements snapshots bracket the entire drained measured invocation. There are no concurrent HTTP probes to estimate/subtract. Canonical query, statement-count and rows-per-statement checks remain active.
- CPU/memory/energy sampling uses the driver-reported measurement timestamps; raw direct summaries are retained through the existing artifact path.

### Reporting compatibility

For `kind=orm`, legacy JSON keys retain their shape but have operation semantics:

| Existing key | Direct ORM meaning |
|---|---|
| `connections` | operation concurrency |
| `requests` | completed/failed operation attempts |
| `throughput_rps` | successful operations/s |
| `target_rps` | offered operations/s |

ORM endpoint method is `DIRECT`; paths identify Store operations. Direct metric provenance and operation units propagate into aggregates. Dashboard capacity/concurrency labeling and methodology explain the difference. This avoids breaking existing consumers while explicitly identifying the new measurement method.

## Verification performed

- Full engine `go vet ./...` and `go test -p 1 -count=1 ./...`: PASS.
- Engine runner/publish/model race tests: PASS.
- Dashboard `go vet ./...` and `go test -count=1 ./...`: PASS.
- Isolated Go harness module, `go test -race -count=1 ./...`: PASS (all eight operations, monotonic percentiles, scratch exhaustion, cancellation, shared RNG vector).
- Node direct-driver tests: 12/12 PASS (all eight operations, RNG vector, bad result counting, scratch exhaustion, cancellation).
- Node harness/launcher syntax checks: PASS.
- Runner regression tests verify one HTTP control request per window, direct dispatch without a configured Zrk/platform executor, independent ORM concurrency, suite-specific signatures and malformed-summary rejection.
- `git diff --check`: PASS.

Full verification log: `/home/user/orm-verification.log`.

## Limits

No Docker CLI/daemon is available in this workspace. Real database/container integration, pg_stat_statements behavior against live ORM adapters, sustained scratch sizing, end-to-end resource alignment and performance numbers have **not** been validated here. Driver tests use fake Stores; the engine control-plane test uses an HTTP fixture. No actual ORM speedup or ranking is claimed. Run the ORM suite on the intended Docker/PostgreSQL host before publishing benchmark numbers.
