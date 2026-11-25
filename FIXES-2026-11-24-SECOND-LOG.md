# Follow-up build-log fixes — 2026-11-24

This revision addresses the second Docker build log pasted on 2026-11-24. It retains the previous result-merge, coverage, and single-target-runner changes.

## Source and build-system corrections applied

| Implementation | Diagnostic in the new log | Applied correction |
|---|---|---|
| `v-vanilla-epoll` | V compiler lacks `ArrayFlags.noscan_data` and `ArrayFlags.managed`, used by the pinned Vanilla module. | Replaced the stale `thevlang/vlang:alpine` build image with a source build of V 0.5.2 pinned to commit `7647ce1c6fad63b5578bc07883139906de74b2f8`. V 0.5.2's `ArrayFlags` definition includes both values. |
| `v-viltrum` | `Ctx.raw_query()` returns no value; `Ctx.body()` returns `[]u8`, not `string`. | Use `Ctx.query()` and `Ctx.body_text()` to match the string-oriented payload helpers. |
| `node-sifrr` | npm reports uWebSockets.js as `undefined` during peer resolution against `@sifrr/server@0.0.9`. | Keep the dependency at the peer's `v17.1.0` Git tag and scope `--legacy-peer-deps` only to Sifrr builds. |
| `nim-powpow` | `HttpRequest.getHeader` is undeclared. | Use `getHeaderValue` and `getBodyString` from the pinned PowPow API. |
| `rust-micro-web` | `http::Uri` does not implement the framework's `FromRequest` extractor. | Use `RequestContext::uri()` rather than attempting to extract `Uri`. |
| `rust-argan` | `into_response_result` exists, but method resolution fails because its trait is not imported. | Import `IntoResponseResult`. |
| `rust-ruvel` | `Application::listen` is private; earlier response code passed `serde_json::Value` where `Response::json` expects a string and borrowed a non-static header value. | Bind `tokio::net::TcpListener`, call public `Application::serve`, stringify parsed JSON, and pass an owned echo-header value. |
| `java-activej` | `withHeader` was called on a completed `HttpResponse`, where it is not defined. | Construct the `/headers` response from the builder, add headers before `withBody`. |
| `swift-garuda` | The pasted log omits the actual leading Swift compiler diagnostics. | Explicitly import Foundation and use `ProcessInfo` for the `PORT` environment lookup. This remains unverified pending the untruncated compiler diagnostics. |

## Failures not represented as source-code fixes

| Implementation | What the log establishes | Status |
|---|---|---|
| `nim-hashi` | Nimble cannot resolve `hashi@any`; this integration is already moved to `frameworks/nim/_disabled-hashi` in this archive. | Do not run the old extracted checkout. Re-extract this updated ZIP into a clean directory; the disabled implementation must not appear in discovery. |
| `c-apex` | The checked-out adapter uses fields/functions not present in the pinned Apex API; it is already under `frameworks/c/_disabled-apex`. | Same clean-extraction requirement; keep disabled rather than publishing invalid measurements. |
| `dart-jet-server`, `dart-jet-server-vm` | `pub.dev` returns an authorization/permission error for `jet_server`; the log does not show a Dart source compile error. | Registry/network/authentication blocker. Check any `PUB_HOSTED_URL` override or configured pub credentials on the build host. No credentials are embedded in this project. |
| `nim-caprese` | Build fails while fetching the BearSSL Git submodule from bearssl.org (`unexpected disconnect`, `bad pack header`). | Set Git's HTTP transport to HTTP/1.1 in the Nim build image as a transport workaround. This can help with HTTP/2 sideband/proxy failures but cannot fix an unavailable BearSSL remote; retry is still required if the remote remains disconnected. |
| `zig-dusty`, `zig-anole` | The pasted log shows compile failure counts but omits the individual diagnostic messages (the relevant output is truncated). | Not patched speculatively. The exact compiler diagnostics are required to safely change either framework adapter or dependency pin. |
| `swift-garuda` | Only the end of Swift's build output is present; the root diagnostic itself is missing. | The Foundation/environment adjustment is applied, but a clean build is still required. |

## Important: re-extract before retrying

The second log still contains `nim-hashi` and `c-apex`, but those directories are disabled in this updated source tree. Seeing them as active `impl=...` entries is evidence that the tested checkout predates the disabled-directory changes (or that its generated implementation list/cache was not refreshed). Do not overlay this ZIP onto the old tree. Extract it into a new, empty directory and run the discovery/coverage command again before benchmarking.

## Verification limits

A Docker daemon, V, Nim, Zig, Rust/Cargo, Maven, and Dart are unavailable in this execution environment. Java/Javac, Swift, Go, and Node are present, but the Java dependencies and full Swift module build cannot be resolved here. The checks completed in this environment were: `go test ./internal/publish` (passed with the module `go` directive temporarily lowered to the installed host toolchain, then restored to `1.27.4`), `swiftc -frontend -parse frameworks/swift/garuda/main.swift` (syntax parse only), `bash -n single_run.sh scripts/run-partial.sh`, and a POSIX-shell syntax check of the Node install conditional. No Docker image build is claimed as passed. In particular, `zig-dusty`, `zig-anole`, and `swift-garuda` still need complete compiler diagnostics and a Docker rebuild before being marked verified.
