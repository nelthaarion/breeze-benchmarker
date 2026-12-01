# Build and startup repair — 2026-11-24

This report supersedes the earlier `FIXES-2026-11-24*` notes where they disagree. The input ZIP actually contained **both** disabled copies and active copies of Hashi and Apex. The log was consistent with the contents of that ZIP; it was not necessarily from a stale checkout.

| Implementation | Cause | Change |
|---|---|---|
| `v-vanilla-epoll`, `v-viltrum` | Checkout succeeded, then the shared V compiler bootstrap failed. The `isize` line is a warning; the supplied tail omits the first fatal diagnostic. The pinned GNUmakefile still bootstraps against moving `vc`/TCC dependencies. | Use upstream V 0.5.2 release archives verified by SHA-256, with a glibc Debian base and explicit GCC/liburing. Decode query values in both adapters; Viltrum now sends explicit JSON content types. |
| `rust-ruvel` | `with_routing` passes a `Routing` configurator, not the `Router` that owns `get`/`post`. | Register through `routing.web`, and use the pinned API's `Request::header`. |
| `dart-jet-server`, `dart-jet-server-vm` | Pub reported an authorization failure resolving a public package. The 0.3.0 archive was downloadable here; the logs do not establish why the original builder got an authorization error. Subsequent testing also found that the adapter consumed unused bytes from Jet's pooled buffer. | Bundle the official 0.3.0 archive, including its license, verify its digest, and resolve it via a local path. Use Jet's parsed offsets and body length. The build still fetches `crypto` and `ffi` from Pub. Both existing Dart entries use the shared **AOT** kit; the `-vm` name does not make it a distinct VM measurement. |
| `nim-caprese` | The server DSL needs a `uint16` port and consumes it as a compile-time literal internally. The adapter passed a runtime `int`; it also chained two response-header builders on its error path. Nimble can recurse into TLS submodules before the build hook runs. | Use the benchmark port `8080` as a literal, avoid the `strutils.count` collision in its DSL, match `/query?…` as a full request target, build each response's headers once, pin Caprese, and skip the four TLS-only submodules during the no-TLS build. |
| `go-web` | The old upstream request reader retained length/consumed state when it reused the request on keep-alive. It could return a negative count to `io.ReadAll`. | Pin an upstream revision that resets both fields. Read exactly the declared body length, with a size cap, and decode escaped query values. |
| `node-sifrr` | Its uWebSockets.js v17.1.0 dependency had no binary for the Node 25 ABI. | Pair the platform's glibc Node 24 image with uWebSockets.js v20.71.0. Keep the legacy peer override scoped to Sifrr; the upgraded combination passed the endpoint smoke check. |
| `node-morojs` | Multiple platform workers tried to bind independent native listeners on port 8080. | Use Moro's explicit Node HTTP backend, which shares the platform cluster listener. **This changes the backend being measured**; keep results separate from prior native-backend results. The separate `node-morojs-engine` implementation was not changed. |
| `nim-hashi` | `requires "hashi"` cannot resolve through Nimble; upstream Hashi targets Nimony. | Remove the active duplicate. Keep the adapter under `_disabled-hashi` pending a tested Nimony kit. |
| `c-apex` | Apex v1.3.1's public request API has no members/accessor used by this adapter for the query string and headers. | Remove the active duplicate. Keep the adapter under `_disabled-apex` rather than returning incorrect benchmark data. |

The runner now asks Docker for plain build progress and preserves substantially more of the build output, so trailing Dockerfile boilerplate is less likely to hide compiler diagnostics.

## Upstream references

- [V 0.5.2 release](https://github.com/vlang/v/releases/tag/0.5.2) and [GNUmakefile](https://github.com/vlang/v/blob/0.5.2/GNUmakefile)
- [Ruvel 0.12.1 routing configurator](https://docs.rs/ruvel/0.12.1/ruvel/configuration/routing/struct.Routing.html)
- [Jet Server 0.3.0](https://pub.dev/packages/jet_server/versions/0.3.0), [official source archive](https://pub.dev/api/archives/jet_server-0.3.0.tar.gz), [Dart Pub troubleshooting](https://dart.dev/tools/pub/troubleshoot)
- [Pinned Caprese source](https://github.com/zenywallet/caprese/tree/787fdc8c43d0420a4103acb7c6439f8522ca6533), [Go web revision](https://git.urbach.dev/go/web/src/commit/746a60133531d63fdb87493e060251cb225dccd9)
- [uWebSockets.js v20.71.0](https://github.com/uNetworking/uWebSockets.js/tree/v20.71.0), [MoroJS 1.9.1](https://www.npmjs.com/package/@morojs/moro/v/1.9.1), [Node cluster documentation](https://nodejs.org/docs/latest-v24.x/api/cluster.html)
- [Hashi](https://github.com/kaitakeradiology/hashi), [Apex v1.3.1](https://github.com/xdearboy/apex/tree/v1.3.1)

## Retry from a clean checkout

1. Extract into a **new** directory. Do not overlay the old tree: extracting cannot delete its active Hashi or Apex directories.
2. Copy `.env.example` to `.env` and set your usual local configuration. The archive omits `.git`, `.env`, and old test logs.
3. Run `sh verify_fixed_checkout.sh` (or `verify_fixed_checkout.bat`). This checks checkout markers, not image builds.
4. With Docker running, rerun one affected target first, e.g. `bash single_run.sh frameworks/go/web` or `single_run.bat frameworks\go\web`. Rerun other affected targets before starting the full suite. Do not merge performance numbers across changed runtimes/backends as if they were identical configurations.
5. For a locally accessible running adapter, run `python3 scripts/smoke-framework.py 8080` (substitute the exposed port). It checks all six endpoint contracts, including Content-Type, the echo header, and consecutive POST requests with different lengths.

## Verification

Docker was not available in the repair environment. No Docker build, full benchmark run, or performance result is claimed. Host-side checks compiled and exercised all six routes of both V adapters, Caprese (Nim 2.2.10), Ruvel, Go web, the common Dart Jet adapter, Sifrr on Node 24, and MoroJS through the platform launcher with two workers. The two Dart adapters have identical source and dependency manifests. The kept-alive POST checks used varying lengths to exercise request reuse. Checkout-marker and shell syntax checks passed.
