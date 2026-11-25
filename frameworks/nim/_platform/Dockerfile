# PLATFORM-OWNED. Builds ANY Nim framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG ALPINE_IMAGE=alpine:3
FROM ${ALPINE_IMAGE} AS build
ARG NIMBLE_VERSION=0.26.2
RUN apk add --no-cache nim nimble gcc musl-dev git ca-certificates openssl-dev pcre-dev curl tar
# Caprese fetches BearSSL through an external Git HTTPS remote; HTTP/1.1 avoids HTTP/2 sideband issues on some proxies.
RUN git config --global http.version HTTP/1.1 \
 && git config --global http.maxRequests 1 \
 && git config --global http.lowSpeedLimit 0 \
 && git config --global http.lowSpeedTime 999999
RUN set -eu; \
    case "$(uname -m)" in \
      x86_64) nimble_asset="nimble-linux_x64.tar.gz"; nimble_sha="facaf75407ea8cc4bb6b862a3299efa90ac57e05faa9e498402d0950e9d5cd2a" ;; \
      aarch64) nimble_asset="nimble-linux_aarch64.tar.gz"; nimble_sha="d8e270ec9661feb5b2571160afec650e7c8f275ea423853e5255c3e4edf320be" ;; \
      *) echo "Unsupported Nimble build architecture: $(uname -m)" >&2; exit 1 ;; \
    esac; \
    curl -fsSL "https://github.com/nim-lang/nimble/releases/download/v${NIMBLE_VERSION}/${nimble_asset}" -o /tmp/nimble.tar.gz; \
    echo "${nimble_sha}  /tmp/nimble.tar.gz" | sha256sum -c -; \
    mkdir -p /tmp/nimble-release; tar -xzf /tmp/nimble.tar.gz -C /tmp/nimble-release; \
    find /tmp/nimble-release -type f -name nimble -exec install -m 0755 {} /usr/local/bin/nimble \;; \
    test -x /usr/local/bin/nimble; /usr/local/bin/nimble --version
WORKDIR /src
COPY app/ ./
RUN mkdir -p /out
# Caprese documents NOSSL=1 to skip the TLS backends (including BearSSL), and
# NOREMOTEUPDATE=1 to avoid moving submodule refs during dependency installation.
# Nimble may clone recursively before those build hooks run; skip the TLS submodules there too.
RUN --mount=type=cache,target=/root/.nimble \
    set -eu; \
    if grep -q "zenywallet/caprese" server.nimble 2>/dev/null; then \
      export NOSSL=1 NOREMOTEUPDATE=1; \
      export GIT_CONFIG_COUNT=4 \
        GIT_CONFIG_KEY_0=submodule.deps/bearssl.update GIT_CONFIG_VALUE_0=none \
        GIT_CONFIG_KEY_1=submodule.deps/openssl.update GIT_CONFIG_VALUE_1=none \
        GIT_CONFIG_KEY_2=submodule.deps/libressl.update GIT_CONFIG_VALUE_2=none \
        GIT_CONFIG_KEY_3=submodule.deps/boringssl.update GIT_CONFIG_VALUE_3=none; \
    fi; \
    nimble install -y --depsOnly \
 && nim c -d:release -d:danger --opt:speed --threads:on --mm:orc -o:/out/app server.nim \
 && mkdir -p /out/etc \
 && nim --version | head -n 1 > /out/etc/runtime.txt \
 && (nimble list -i > /out/etc/deps.txt 2>&1 || true)

FROM ${ALPINE_IMAGE}
RUN apk add --no-cache libgcc pcre
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
