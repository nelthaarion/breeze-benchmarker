# Documentation-driven framework build audit — 2026-11-24

This revision is based on the latest supplied Docker output and a comparison against the current checkout. The upstream APIs and the exact versions pinned by this project were checked before changing the adapters. It also adds a preflight script so an older project directory is detected before another long Docker build starts.

## Corrections applied

| Area | Documented / observed root cause | Change in this revision |
|---|---|---|
| Dart `jet_server` and `jet_server-vm` | Both package manifests require Dart SDK `^3.14.0`; the build used the floating `dart:stable` tag. Current Pub credentials on Linux are stored under `$XDG_CONFIG_HOME/dart/pub-credentials.json` or `$HOME/.config/dart/pub-credentials.json`; `PUB_CACHE/credentials.json` is the legacy location. | Pin the build image to `dart:3.14.1`; remove stale credentials at both current and legacy paths before the public `dart pub get` request. The package stays pinned to `jet_server 0.3.0`. If pub.dev still returns 403 after this, inspect `PUB_HOSTED_URL`, proxy configuration, and injected auth headers; this environment cannot prove the user's registry access. |
| Nim Caprese | The previous `server.nim` called an `addHeader` overload that does not exist for arbitrary custom headers. Caprese's documented response helper sets status and content type; request headers are declared as typed `httpHeader` IDs. Its build hook documents `NOSSL=1` and `NOREMOTEUPDATE=1` to avoid the BearSSL/TLS backend and remote submodule updates. | `/headers` now creates a normal `200 application/json` response and inserts `X-Echo-Id` before the HTTP header terminator, preserving Caprese's generated headers. The value is CR/LF-sanitized. The Nim Dockerfile exports the two documented variables when building Caprese. Comments were moved outside the continued `RUN` command so they cannot comment out later shell lines. |
| V platform | The latest log used a direct `git fetch` command and failed on a transient TLS/RPC EOF. That command is not the retry-enabled compiler-fetch command in the current V Dockerfile. Dependency modules were also fetched without retries. | V compiler checkout remains pinned to V `0.5.2` and its commit; module fetches now use HTTP/1.1 and bounded retries too. A final transport outage can still fail after the retry limit, but it will be clearly reported as a fetch failure, not a compile failure. |
| ActiveJ | The log calls `RoutingServlet.builder()` with no arguments. The pinned ActiveJ API requires the current `Reactor`. | Current source uses `RoutingServlet.builder(reactor)` and attaches response headers before producing the response. The pasted diagnostic does not match the current file. |
| Ruvel | The log passes a public `Router` where `with_routing` expects its inferred `Routing` registrar. The current Ruvel docs show `with_routing(|router| { ... })`, and `serve(listener)` is the public listener API. | Current source registers routes inside the inferred closure and binds a Tokio listener passed to `app.serve(listener)`. The pasted diagnostic does not match the current file. |
| Node Sifrr | The log's npm command lacks `--legacy-peer-deps`, while the current platform Dockerfile adds it only when the app manifest depends on `@sifrr/server`. | Kept the narrowly scoped legacy-peer flag; strict peer resolution remains enabled for all other Node implementations. The pasted command therefore came from an older platform Dockerfile. |
| Hashi and Apex | Hashi is a Nimony-targeted project, not a package published as `hashi` for the Nimble Nim 2 ecosystem. Apex's pinned public API lacks query/header accessors required by this benchmark contract. | Both remain under `_disabled-*` and are excluded from active discovery. The log showing `impl=nim-hashi` or `impl=c-apex` is evidence of an old checkout or stale discovery list. |

## Upstream sources checked

- Dart Pub troubleshooting: <https://dart.dev/tools/pub/troubleshoot>
- Dart Pub cache/auth layout: <https://dart.googlesource.com/pub.git/+/refs/heads/master/doc/cache_layout.md>
- `jet_server` package and SDK constraint: <https://pub.dev/packages/jet_server> and <https://github.com/Wdestroier/jet_server>
- Caprese README, DSL, and build hook: <https://github.com/zenywallet/caprese> and <https://github.com/zenywallet/caprese/blob/main/caprese.nimble>
- Caprese response helper implementation: <https://github.com/zenywallet/caprese/blob/main/src/caprese/contents.nim>
- V 0.5.2 source/release: <https://github.com/vlang/v/tree/0.5.2>
- Viltrum request API: <https://github.com/Tuntii/viltrum>
- Ruvel 0.12.1 docs: <https://docs.rs/ruvel/0.12.1/ruvel/>
- ActiveJ source and examples: <https://github.com/activej/activej>
- uWebSockets.js install notes: <https://github.com/uNetworking/uWebSockets.js/blob/master/misc/npm.md>
- Hashi upstream: <https://github.com/kaitakeradiology/hashi>

## Stale-checkout evidence in the supplied log

The log contains several source signatures that do not exist in this revision:

- V compiler build has a direct `git fetch` with no bounded retry loop.
- Caprese's `/headers` route calls `.addHeader("json", "X-Echo-Id: ...")` and its Docker build reaches the BearSSL fetch without the documented `NOSSL` path.
- ActiveJ calls `RoutingServlet.builder()` without a `Reactor`.
- Ruvel passes `&mut Router` to `with_routing` and calls the non-public `listen` method.
- Sifrr's npm install command omits `--legacy-peer-deps`.
- `nim-hashi` and `c-apex` appear as active implementation IDs even though this tree keeps them in reserved `_disabled-*` directories.

Stop the previous engine process, extract this ZIP into a new, empty directory, restart discovery from that new root, and run the preflight script before starting Docker. Do not overlay this archive on an old worktree.

## Not changed speculatively / verification limits

- The pasted Zig Dusty and Anole output reports three and five compiler errors, respectively, but omits the actual diagnostic messages and source locations. Their pinned APIs and the current adapters were reviewed; without the missing errors, modifying code would be guesswork. They remain **not compiler-verified**.
- Dart's `403` can also be caused by a proxy, a `PUB_HOSTED_URL` override, or an externally injected authorization header; removing local credentials is a targeted correction, not proof that every network path is fixed.
- V's retry loop cannot overcome a persistent GitHub transport outage.
- Docker is unavailable in this execution environment, as are Nim, Dart, V, Zig, Rust/Cargo, and Maven. No full container build is claimed as passed. `verify_fixed_checkout.sh`, shell syntax checks, ZIP integrity, and Go tests are the local checks available here.
