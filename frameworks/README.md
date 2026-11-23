# Adding a framework

```
frameworks/<language>/<name>/
  benchmark.yaml        name, version (and optional website/description/notes)
  main.go | server.js   the 7 routes below, nothing else
  go.mod/go.sum | package.json/package-lock.json   dependencies only
```

That is the whole contribution. The Dockerfile, port (8080), start command, sandbox, lint rules and runtime settings come
from `frameworks/<language>/_platform/` and are the same for every framework of that language. Copy an existing sibling
(`go/gin`, `node/fastify`, ...) and change the handlers. A new framework is discovered automatically. Before opening a PR run
`make verify KIND=framework LANGUAGE=go DIR=<yourdir>`: it runs exactly what CI runs (static rules, build, audits and a short
measured run) and fails on the first thing that is not valid. A PR that adds or changes a framework must not touch
platform-owned files (`_platform/`, `engine/`, `db/`, workflows); those go in a separate PR.

## The contract: same routes, same parameters

Only these routes may exist (anything else must answer 404/405). Every request uses random values; each has exactly one
correct answer, which the engine checks before and during the benchmark.

| Route | Request | Response |
|---|---|---|
| `GET /plaintext` | none | `text/plain`: `Hello, World!` |
| `GET /json` | none | `{"message":"Hello, World!"}` |
| `GET /query` | `?name=<8-24 chars>&age=<int>` | `{"name":..,"age":<int>}` |
| `GET /route/:id` | `id` = integer up to 2^31-1 | `{"id":<int>}` |
| `POST /json` | `{"name":"..","values":[<ints>]}` (100 values) | `{"name":..,"count":N,"sum":Σ}` |
| `GET /headers` | headers `X-Bench-Id`, `X-Bench-Name` | body `{"id":"<X-Bench-Id>","name":"<X-Bench-Name>"}` **and** response header `X-Echo-Id` = id |
| `GET /large-json` | `?n=1000&seed=<int>` | array of n `{"id":i,"name":"item-i","value":seed+2i,"tags":["a","b","c"]}` |

JSON responses use `Content-Type: application/json`. No health route is needed: readiness is probed on `/plaintext`.

## Rules (enforced by lint, audits and the sandbox)

* Flat layout, allowed file types only; no Dockerfile, scripts, binaries or sub-directories.
* Read only `PORT`. No other environment variables, no dynamic environment access.
* No process spawning, syscalls, unsafe memory, raw sockets, native addons, `eval`, GC/runtime tuning, install scripts.
* Do not reference the load generator or inspect `User-Agent`.
* Use the framework's normal routing, parameter parsing and JSON serialization. Logging off, otherwise framework defaults.
* The container has no internet, a read-only filesystem and a fixed memory limit. It gets the whole machine's CPUs like every other implementation; Node.js servers are started by the platform with one worker per CPU (do not use `cluster`, it is rejected).

## Other languages (flat layout, platform-owned build)

Every language directory has a `_platform/` kit (Dockerfile + `language.yaml` lint rules); a framework only adds sources and
dependency declarations (`Cargo.toml`, `*.nimble`, `build.zig(.zon)`, `pom.xml`, `*.csproj`, `Package.swift`, `pubspec.yaml`, `package.json`).

* The kit places flat files where the toolchain wants them (`src/` for Rust, `Sources/bench` for Swift, `bin/` for Dart, `src/main/java`).
* Native libraries for `c`, `cpp` and `v` are named in `deps.txt`: `<https://github.com/owner/repo> <tag-or-commit> <directory>`; the
  kit fetches exactly those, pinned, and the `Makefile` (`app` target) only builds.
* Node route-directory frameworks (spliffy): a file name with `~` stands for a directory separator
  (`www~route~$id.rt.js` becomes `www/route/$id.rt.js`).
* Bun servers must bind with `reusePort: true`; the platform launcher starts one worker per CPU.
* Only the Go kit injects the runtime allocation counters (`:9100`); other languages report allocations as n/a.
