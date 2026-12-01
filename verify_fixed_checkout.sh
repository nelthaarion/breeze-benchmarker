#!/usr/bin/env sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
fail() { printf 'FAIL: %s\n' "$1" >&2; exit 1; }
contains() { grep -Fq -- "$2" "$ROOT/$1" || fail "$1 is missing expected marker: $2"; }
exists() { [ -e "$ROOT/$1" ] || fail "missing: $1"; }
contains frameworks/v/_platform/Dockerfile 'sha256sum -c -'
contains frameworks/nim/_platform/Dockerfile 'export NOSSL=1 NOREMOTEUPDATE=1'
contains frameworks/nim/caprese/server.nim 'addEchoIdHeader'
contains frameworks/dart/_platform/Dockerfile 'ARG DART_IMAGE=dart:3.14.1'
contains frameworks/dart/_platform/Dockerfile 'jet_server-0.3.0.tar.gz'
contains frameworks/node/_platform/Dockerfile '--legacy-peer-deps'
contains frameworks/rust/ruvel/main.rs 'app.serve(listener)'
contains frameworks/java/activej/Main.java 'RoutingServlet.builder(reactor)'
exists frameworks/nim/_disabled-hashi
exists frameworks/c/_disabled-apex
[ ! -e "$ROOT/frameworks/nim/hashi" ] || fail 'legacy active frameworks/nim/hashi directory still exists'
[ ! -e "$ROOT/frameworks/c/apex" ] || fail 'legacy active frameworks/c/apex directory still exists'
printf 'PASS: fixed benchmark checkout markers found in %s\n' "$ROOT"
