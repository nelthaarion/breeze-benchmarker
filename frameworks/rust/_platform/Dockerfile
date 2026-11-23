# PLATFORM-OWNED. Builds ANY Rust framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG RUST_IMAGE=rust:alpine
FROM ${RUST_IMAGE} AS build
RUN apk add --no-cache musl-dev
# The release profile is platform-owned and identical for every Rust framework.
ENV CARGO_PROFILE_RELEASE_OPT_LEVEL=3 CARGO_PROFILE_RELEASE_LTO=true CARGO_PROFILE_RELEASE_CODEGEN_UNITS=1 \
    CARGO_PROFILE_RELEASE_PANIC=abort CARGO_PROFILE_RELEASE_DEBUG=false CARGO_PROFILE_RELEASE_STRIP=true \
    CARGO_TERM_COLOR=never
WORKDIR /src
COPY app/ ./
# Flat layout: the platform puts the sources where cargo expects them.
RUN mkdir -p src && mv ./*.rs src/
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/usr/local/cargo/git \
    cargo build --release \
 && mkdir -p /out/etc \
 && cp target/release/bench /out/app \
 && rustc --version > /out/etc/runtime.txt \
 && (cargo tree --depth 1 > /out/etc/deps.txt 2>&1 || true)

FROM chainguard/static:latest
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
