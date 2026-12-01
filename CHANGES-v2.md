# Changes in this version

## Errors fixed
1. **Engine image did not build for anyone without a hand-copied file**: `engine/Dockerfile` did `COPY zig-x86_64-linux-0.17.1.tar.xz`
   (not part of the project) and rejected arm64. Zig 0.17.1 is now downloaded from ziglang.org and verified with its published SHA-256
   (amd64 and arm64).
2. **Stale tests**: `spec` expected the old endpoint count (the removed `/concurrent` was still counted), `api` expected 16 endpoints and a
   wrk-era rule (`connections >= threads`) that Zrk does not have (`model` has a test stating the opposite). Tests now match the contract.
3. **Flaky `energycheck` test**: it measures a CPU burner against a power model and failed whenever other test packages ran at the
   same time. `go test` now runs with `-p 1` in `engine/Dockerfile` (the CI target).
4. `libssl3` -> `libssl3t64` (renamed in Debian 13) in the engine runtime image.

## `/large-json` removed (benchmarker + frameworks)
* Engine: endpoint spec/validation, Zrk Lua script, `large_items` run option, result fingerprint, mock results, tests.
* Frameworks: the route (and its payload helper) in all 46 implementations that had it: go, node, bun, rust, java, csharp, dart, swift,
  zig, nim, v, c, cpp (incl. `payload.h`/`payload.nim`/`payload.v`/`payload.rs` helpers and spliffy's `www~large-json~index.rt.js`).
* Docs: the contract now has 6 routes.

## Why ORM runs sometimes went slow (found and fixed)
* `comments.user_id` (foreign key to `users`) had **no index**. Every user deleted by `db/reset.sql` caused a sequential scan of 300k
  comments. Measured: reset after 3,000 extra users **37 s -> 1.8 s**; the cost grew linearly with the rows an implementation inserted.
* Reloaded tables were only `ANALYZE`d: now `VACUUM (ANALYZE)` (hint bits, visibility map) so the measured window does not pay for it.
* No `CHECKPOINT` after a reset: now done at the end of `reset.sql` (when permitted) so checkpoint I/O is not inside the measurement.
* `pg` and Sequelize closed pooled connections after 10 s idle (a reset can take longer): the next measured window started with
  reconnects. Idle eviction is disabled in both stores.

## Images (checked against Docker Hub on 2026-11-24)
| image | before | now | note |
|---|---|---|---|
| Java build | `maven:3-eclipse-temurin-21-alpine` (199 MB) | `maven:3-eclipse-temurin-25-alpine` (126 MB) | LTS, -37%, `jdeps --multi-release 25`, bytecode target still 21 |
| C / C++ / engine | `debian:bookworm-slim` (28 MB) | `debian:trixie-slim` (30 MB) | current stable |
| Swift | `swift:6.2` / `6.2-slim` | `swift:6.4` / `6.4-slim` | latest |
| Go, Alpine, Node, Bun, Rust, Dart, V, static, docker:cli, .NET 10, PostgreSQL 18 | | unchanged | already the latest small variants |

Docker and the language toolchains were not available where this was prepared, so the Go engine/dashboard were verified with
`go vet` + `go test` and the reset script against a real PostgreSQL; the framework sources and the new base images could not be built
here. Run `make verify KIND=framework LANGUAGE=<lang> DIR=<dir>` for the languages you care about (at least java, swift, c, cpp)
before a full run. The first partial run measures all ORMs again because the database scripts are part of the fingerprint.
