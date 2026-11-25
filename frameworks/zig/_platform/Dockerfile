# PLATFORM-OWNED. Builds ANY Zig framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG ALPINE_IMAGE=alpine:3
ARG ZIG_VERSION=0.17.1
FROM ${ALPINE_IMAGE} AS build
ARG ZIG_VERSION
RUN apk add --no-cache curl xz git ca-certificates
RUN set -eu; arch="$(uname -m)"; \
    curl -fsSL "https://ziglang.org/download/${ZIG_VERSION}/zig-${arch}-linux-${ZIG_VERSION}.tar.xz" | tar -xJ -C /opt; \
    ln -s "/opt/zig-${arch}-linux-${ZIG_VERSION}/zig" /usr/local/bin/zig
WORKDIR /src
COPY app/ ./
# Flat layout: build.zig refers to main.zig at the project root. Static musl binary, platform-owned optimisation mode.
RUN mkdir -p /out
RUN --mount=type=cache,target=/root/.cache/zig \
    zig build -Doptimize=ReleaseFast -Dtarget="$(uname -m)-linux-musl" --prefix /out \
 && mv /out/bin/bench /out/app \
 && mkdir -p /out/etc \
 && zig version > /out/etc/runtime.txt \
 && (cat build.zig.zon > /out/etc/deps.txt 2>&1 || true)

FROM chainguard/static:latest
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
