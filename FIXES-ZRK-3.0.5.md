# Upgrade framework load generator to Zrk 3.0.5

- Docker build default: `ZRK_REF=v3.0.5`.
- Runtime required version: `3.0.5`.
- Metric provenance derives its version from the runtime requirement, avoiding a separate stale literal.
- Mock environment, parser fixture, README and dashboard methodology updated.
- New regression test keeps the Docker default tag and required runtime version aligned.
- Historical percentile audit and archived patches retain their original version references; the audit now links to this upgrade note.
- ORM direct mode remains independent of Zrk. Framework environment signatures already include Zrk version/commit, preventing reuse of old-version measurements on the upgraded runner.

## Upstream compatibility review

Fetched upstream `v3.0.5`, commit `3df28766faf13818882f927d62006681f7512a6c`, from https://github.com/zoxy-io/zrk.git.

Compared v3.0.1 to v3.0.5:
- `src/report.zig` unchanged: JSON output consumed by the parser retains its schema.
- `src/cli.zig` changes only comments: existing command-line invocation remains compatible.
- `build.zig.zon` minimum Zig version remains 0.17.0; the existing pinned Zig 0.17.1 toolchain satisfies it.
- Upstream statistics and transport internals did change. This upgrade is not represented as identical benchmark behavior or a verified performance improvement.

## Verification

PASS: engine `go vet ./...`; `go test -p 1 -count=1 ./...`; dashboard `go vet ./...`; `go test -count=1 ./...`; `git diff --check`.

Log: `/home/user/zrk-3.0.5-verification.log`.

No Docker or Zig executable is available in this workspace. The new Zrk binary was not built or executed locally. The runner Dockerfile retains its upstream `zig build test` and release-build steps; rebuild the runner image before benchmarking. The source compatibility review and Go tests do not replace that native build/run verification.
