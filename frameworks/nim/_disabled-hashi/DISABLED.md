# Hashi adapter: deferred to a dedicated Nimony platform kit

Hashi is not a Nim 2 framework. Its upstream repository describes it as an HTTP/1.1 and WebSocket server for Nimony (the Nim 3 compiler toolchain), with no dependencies beyond Nimony's standard library. The upstream `hashi.nimble` file is package metadata only; it does **not** declare a Nimble dependency named `hashi`.

The failed adapter used `requires "hashi"`, which asks Nimble's public package registry to resolve a package name that does not exist. That is the direct cause of `Package hashi@any version not found`; changing the Nimble client version does not fix it.

Upstream CI documents a reproducible toolchain bootstrap:

- Nim 2.2.10 is used only to bootstrap Nimony.
- Nimony is pinned at commit `fc05fbac16f88f14e49c163cbf8675324966dc35` (`NIMONY_REF` in upstream CI).
- Hashi is then compiled with `nimony c`, not `nim c`.
- The source tree's `nimony.paths` adds `src` to the module path.

The existing shared `frameworks/nim/_platform` is explicitly a Nim 2 + Nimble build kit and cannot correctly compile Hashi. This directory stays reserved (`_disabled-...`) until a separate `frameworks/nimony/_platform` kit is added and tested. No false Nim 2 benchmark result is emitted.

Upstream sources:
- https://github.com/kaitakeradiology/hashi
- https://github.com/kaitakeradiology/hashi/blob/main/doc/building.md
- https://github.com/kaitakeradiology/hashi/blob/main/.github/workflows/test.yml
