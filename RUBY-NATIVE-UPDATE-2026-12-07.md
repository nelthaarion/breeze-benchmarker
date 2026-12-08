# Ruby-native benchmark update — 2026-12-07

## Baseline and upstream review

The working tree in this archive was based on the user's supplied `web-frameworks-develop.zip`, not on a Go port. It contains 450 framework configuration directories, 484 total `config.yaml` files including language-level configs, the upstream application sources, and the bundled `powerjoular-glibc-2.35_2.0.0_amd64.deb`.

The current public README describes v2 as the default contract. The public `.tasks/workloads.rb` currently defines both V1 and V2 route lists but its `routes` method returns `V1_ROUTES` unconditionally. That makes v2 framework configs silently execute v1 workloads. This update fixes that selection bug while preserving the original V1 and V2 measured route lists.

There is also a source-version discrepancy worth retaining when merging: the public raw `.tasks/config.rake` page currently surfaced by GitHub uses the older `ROUTES=GET:/` / `CONCURRENCIES=10` command-generation path, while the supplied archive contains the newer `BenchmarkWorkloads.routes`-based task structure. This patch is deliberately applied to the supplied archive's structure; it is not a blind replacement of that file with the older public raw copy.

## Workload changes

- Fixed `BenchmarkWorkloads.routes`: explicit/default v2 now selects `V2_ROUTES`; explicit v1 still selects `V1_ROUTES`.
- Preserved the existing upstream measured v2 route list and the existing v1 route list.
- Added six named compatibility workload mappings in the root `config.yaml`; all reuse existing application routes, so no framework application route is renamed or replaced.
- V2 mappings:
  - `plaintext` → `GET /`
  - `json` → `POST /deserialization`
  - `query` → `GET /serialization?seed=abcdefgh`
  - `path-param` → `GET /user/00000042`
  - `cached-plaintext` → `GET /`
  - `cached-query` → `GET /serialization?seed=abcdefgh`
- V1 declares all six names, but JSON/query-related aliases are explicitly `null`; v1 has no matching contract route, so the runner does not fabricate those measurements.
- The original contract workloads remain enabled; compatibility aliases are appended with distinct result names so duplicate paths do not overwrite each other's output.
- Default concurrency levels are now `128,256,512` in Makefile generation and `run.sh` result-directory preparation.

Important semantic boundary: `cached-*` are route-only aliases because the request explicitly asked to reuse existing routes. They do not measure an actual in-memory cache. Likewise, the upstream `GET /` route returns an empty body, not a non-empty plaintext payload. These names are retained as requested compatibility labels and are documented so their results are not misrepresented.

## PowerJoular integration

- Added a dedicated monitor image using the bundled PowerJoular 2.0.0 DEB.
- Every measured workload is wrapped by `.tasks/powerjoular_measure.rb`: start monitor(s), run that workload's `zrk` command, stop monitor(s), parse CSV, and write `powerjoular.json` beside the workload's energy files.
- The monitor container shares the framework container's PID namespace and receives read-only host `/sys`; the monitor is not part of the server container's CPU cgroup.
- Process names are enumerated from the framework container and monitored with PowerJoular `-a`, which covers all matching PIDs/workers for each process name.
- System CPU-package energy from RAPL and process-attributed energy are recorded separately.
- PowerJoular process power is attributed from the process's share of CPU usage; it is not a direct per-process hardware sensor. The JSON marks process attribution as estimated and marks TDP fallback as unused. System CPU-package energy is the direct RAPL measurement.
- CSV energy is integrated from timestamped samples using the trapezoidal rule. Missing/negative samples are excluded; insufficient samples or unavailable RAPL causes the measurement to fail. There is no silent CPU-time × TDP fallback.
- `collect.rake` imports per-workload process-attributed and system CPU-package energy metrics.
- PowerJoular is enabled by default. `POWERJOULAR=off` is an explicit opt-out. The bundled DEB is amd64-only, so this monitor currently requires an x86_64 host.
- `run.sh` now exits on collection failure after stopping the framework container, rather than silently continuing a batch without required energy data.

## Files changed

- `README.md`
- `config.yaml`
- `.tasks/workloads.rb`
- `.tasks/config.rake`
- `.tasks/collect.rake`
- `.tasks/powerjoular.Dockerfile` (new)
- `.tasks/powerjoular_measure.rb` (new)
- `.tasks/powerjoular_csv.rb` (new)
- `.spec/workloads_spec.rb` (new)
- `.spec/powerjoular_csv_spec.rb` (new)
- `run.sh`

No framework application source files or individual framework `config.yaml` files were modified.

## Validation performed

- Ruby syntax checks: PASS for all changed Ruby files.
- Shell syntax: PASS for `run.sh`.
- YAML parsing: PASS for all 484 `config.yaml` files.
- Command-generation smoke test: PASS for 450 framework configs and 566 engine variants; v1/v2 workload counts and the 128/256/512 matrix were checked.
- Explicit `POWERJOULAR=off` override: PASS.
- PowerJoular CSV integration tests with synthetic samples: PASS (process-attributed 65 J; system CPU 155 J).
- Mock-Docker orchestration test: PASS; verified monitor start/stop, per-process CSV parsing, and JSON output.

## Runtime validation not performed here

This environment has no Docker executable and no exposed RAPL powercap sensor. The bundled PowerJoular binary reports `No supported sensor was found on this machine` here. Therefore the monitor image build, real Docker PID-namespace behavior, and real hardware energy collection have **not** been runtime-verified in this environment. RSpec and `bundle exec rake config` were also not run because the required Ruby gems (`rspec`, `active_support`, `mustache`) are not installed here. The command-generation smoke test used lightweight dependency stubs and does not replace those full repository tests.

## Regeneration and execution

```bash
bundle install
bundle exec rake config
./run.sh
```

The first measured workload builds the PowerJoular monitor image if it is not already present. The benchmark host must be x86_64 and Docker must be able to read host RAPL powercap sensors.
