# Benchmark energy, workload coverage, and implementation audit notes

## Implemented

- Zrk is launched in a dedicated Docker container with host networking, the checkout mounted at `/workspace`, and `LOAD_CPUS` applied as the container cpuset.
- PowerJoular runs on the Debian host, not in Docker. It monitors the host PID reported by `docker top` using `sudo powerjoular -p PID -f system.csv`.
- PowerJoular's system and process CSV files are integrated only over the Zrk run's wall-clock interval.
- CPU package energy (RAPL), process-attributed CPU energy, and GPU energy are kept as separate metrics. Process-attributed energy is explicitly marked estimated.
- Repeated energy runs archive the previous workload directory instead of deleting it.
- `run.sh` preserves existing result directories.
- Default concurrency levels are `128,256,512`.
- 49 framework configurations across JavaScript (32), Clojure (5), C++ (2), and Crystal (10) now define all six dedicated workload aliases in both their v1 and v2 compatibility maps.
- Those 49 applications expose `/bench/plaintext`, `/bench/json`, `/bench/query`, `/bench/path/:id`, `/bench/cached/plaintext`, and `/bench/cached/query`. The cached-query values are held in process memory; no database or Redis is involved.
- Added a changing eight-digit path-parameter load script so the path workload exercises parameter extraction with varying IDs.
- Corrected confirmed framework-specific API/contract defects during the audit:
  - Coast app initialization and middleware usage, plus all six endpoints.
  - HyperExpress v7 asynchronous server startup.
  - Deno/Bun server adapters: Express-Deno now runs its Node-compatible listener with `deno run`; Oak-Deno exposes the Oak handler through the `deno serve` fetch contract; Oak-Bun awaits server startup. Both Oak variants disable framework error logging.
  - tinyhttp's cached-query miss status (a prior `res.send(404)` sent a normal response body instead of HTTP 404); Express-family misses now use an empty 404 response.
  - Missing six-workload route implementations in Athena, Grip, Marten, Lucky, router.cr, Spectre, and Spider-Gazelle.
  - Coast route-parameter string-key handling and matching its displayed framework version to the pinned `0.1.0-SNAPSHOT` dependency; Pedestal query/path key variants; and explicit Luminus text response types.
  - Spider-Gazelle JSON now consumes the raw request body as IO instead of trying to parse an object into a String.
  - Drogon cache misses now return an empty 404; Oatpp response content types are explicit.
  - Empty-body 404 behavior for cached-query misses in the affected Crystal implementations.
  - Athena's configured version to match its pinned shard version.
- README documentation now distinguishes the 49 migrated configs from the remaining repository archive; the six custom routes are not described as aliases of the old root/serialization endpoints.

## Validation status

- Static source and upstream API review was performed for the changed framework adapters and the benchmark workload/configuration path.
- RSpec coverage was added for all six compatibility mappings and for the JSON/path-parameter load scripts. The Ruby syntax of the new runner, workload helper, and load-script selection logic was checked; the full RSpec suite and runtime workload checks have **not yet been executed**.
- The framework applications changed in this audit have **not yet been compiled or run** in their respective runtimes. Treat the changes as code-reviewed, not runtime-verified.
- Full Docker + Zrk + PowerJoular integration has not been executed in this environment because it does not have the user's Docker daemon, installed Zrk binary, or host PowerJoular sensors.

## Coverage outside the migrated set

The full repository archive contains hundreds of framework configurations, including many that still use the global compatibility defaults. For those configurations, the global v1 map intentionally leaves `json`, `query`, and `cached-query` unavailable rather than mapping them to unrelated routes.

The 49 migrated configs keep their selected `specs: v1` correctness contract while overriding both compatibility maps to run the six new `/bench` measurements separately. This does not claim six-workload coverage for every framework in the archive. For example, `go/breeze/config.yaml` remains outside this migrated set and still does not expose the six dedicated `/bench` routes.
