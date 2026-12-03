
# Engine image: Go engine + pinned Zrk HTTP load generator + docker CLI + psql.
# Linux runner; intended for Docker Desktop / WSL2 on Windows.

ARG GO_IMAGE=golang:1.27.4-alpine
ARG DEBIAN_IMAGE=debian:trixie-slim

# ---------------------------------------------------------
# Go build
# ---------------------------------------------------------

FROM ${GO_IMAGE} AS build

WORKDIR /src

COPY . .

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod tidy

# ---------------------------------------------------------
# Go tests
# ---------------------------------------------------------

FROM build AS test

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... \
    && go test -p 1 -count=1 ./...

# ---------------------------------------------------------
# Go compilation
# ---------------------------------------------------------

FROM build AS compile

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -o /out/benchd ./cmd/benchd

# ---------------------------------------------------------
# Zrk v3.0.5
# The Zig toolchain is downloaded from ziglang.org and verified against its published SHA-256.
# ---------------------------------------------------------

FROM ${DEBIAN_IMAGE} AS zrk

ARG TARGETARCH
ARG ZRK_REF=v3.0.5
ARG ZIG_VERSION=0.17.1
# SHA-256 of zig-<arch>-linux-${ZIG_VERSION}.tar.xz from https://ziglang.org/download/index.json (change together with ZIG_VERSION)
ARG ZIG_SHA256_AMD64=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
ARG ZIG_SHA256_ARM64=a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795

# Zig's native tests require a C compiler and libc development files.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        git \
        xz-utils \
        build-essential \
        libc6-dev \
        pkg-config \
        libssl-dev \
    && rm -rf /var/lib/apt/lists/*

# Install Zig (amd64 and arm64), verified against the published checksum.
RUN set -eux; \
    case "${TARGETARCH}" in \
        amd64) zarch=x86_64;  zsha="${ZIG_SHA256_AMD64}" ;; \
        arm64) zarch=aarch64; zsha="${ZIG_SHA256_ARM64}" ;; \
        *) echo "Unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/zig.tar.xz "https://ziglang.org/download/${ZIG_VERSION}/zig-${zarch}-linux-${ZIG_VERSION}.tar.xz"; \
    echo "${zsha}  /tmp/zig.tar.xz" | sha256sum -c -; \
    mkdir -p /opt/zig; \
    tar -xJf /tmp/zig.tar.xz -C /opt/zig --strip-components=1; \
    ln -s /opt/zig/zig /usr/local/bin/zig; \
    rm /tmp/zig.tar.xz; \
    test "$(zig version)" = "${ZIG_VERSION}"; \
    zig version; \
    gcc --version

# Clone, test and compile Zrk.
RUN git clone --depth=1 --branch "${ZRK_REF}" \
        https://github.com/zoxy-io/zrk.git /src/zrk \
    && cd /src/zrk \
    && zig build test \
    && zig build -Doptimize=ReleaseFast \
    && install -D -m 0755 zig-out/bin/zrk /usr/local/bin/zrk \
    && mkdir -p /usr/local/share \
    && git rev-parse HEAD > /usr/local/share/zrk.commit \
    && printf '%s\n' "${ZRK_REF#v}" > /usr/local/share/zrk.version \
    && /usr/local/bin/zrk --version

# ---------------------------------------------------------
# Docker CLI
# ---------------------------------------------------------

FROM docker:cli AS dockercli

# ---------------------------------------------------------
# Final runtime image
# ---------------------------------------------------------

FROM ${DEBIAN_IMAGE} AS runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        openssh-client \
        postgresql-client \
        libssl3t64 \
        util-linux \
    && rm -rf /var/lib/apt/lists/*

# Docker CLI and Buildx.
COPY --from=dockercli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=dockercli /usr/local/libexec/docker/cli-plugins/docker-buildx \
    /usr/local/libexec/docker/cli-plugins/docker-buildx

# Zrk executable and build metadata.
COPY --from=zrk /usr/local/bin/zrk /usr/local/bin/zrk
COPY --from=zrk /usr/local/share/zrk.commit /usr/local/share/zrk.commit
COPY --from=zrk /usr/local/share/zrk.version /usr/local/share/zrk.version

# Go benchmark engine.
COPY --from=compile /out/benchd /usr/local/bin/benchd

ENTRYPOINT ["benchd"]
CMD ["serve"]
