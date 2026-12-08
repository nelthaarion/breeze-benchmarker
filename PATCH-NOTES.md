# Benchmark energy / load-generator patch notes

## Implemented

- Zrk is launched in a dedicated Docker container with host networking, the checkout mounted at `/workspace`, and `LOAD_CPUS` applied as the container cpuset.
- PowerJoular runs on the Debian host, not in Docker. It monitors the host PID reported by `docker top` using `sudo powerjoular -p PID -f system.csv`.
- PowerJoular's system and process CSV files are integrated only over the Zrk run's wall-clock interval.
- CPU package energy (RAPL), process-attributed CPU energy, and GPU energy are kept as separate metrics. Process-attributed energy is explicitly marked estimated.
- Repeated energy runs archive the previous workload directory instead of deleting it.
- `run.sh` no longer deletes the framework's entire `.results` directory.
- Default concurrency levels are now `128,256,512`.

## Validation performed

- Ruby syntax checks passed for the changed Ruby scripts and Rake files.
- CSV integration was tested with synthetic system/process samples; CPU, GPU and process energy integrations returned expected values.
- Full Docker + Zrk + PowerJoular integration could not be executed in this build environment because it does not have the user's Docker daemon, installed Zrk binary, or host PowerJoular sensors.

## Six workload coverage: important source limitation

The uploaded archive contains 450 framework configs: 430 select `specs: v1`, and only 20 select `specs: v2`. The six named compatibility classes are mapped for v2. In the v1 compatibility map, `json`, `query`, and `cached-query` are explicitly `null`; only `plaintext`, `path-param`, and `cached-plaintext` have mappings.

The Breeze config specifically selects v1, and its `main.go` currently exposes only the original root/user/path handlers. It does not implement the v2 serialization/deserialization routes. This patch deliberately does not fake six workload types by relabelling unrelated v1 routes, and does not rewrite framework application code. Therefore the energy pipeline and 128/256/512 matrix are prepared, but six semantically valid workload classes cannot be claimed for v1 frameworks from this archive. Full six-class coverage requires adding the missing handlers to those framework applications (or changing the benchmark contract with explicit approval).
