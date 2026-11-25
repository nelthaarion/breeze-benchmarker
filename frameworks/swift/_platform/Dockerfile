# PLATFORM-OWNED. Builds ANY Swift framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG SWIFT_IMAGE=swift:6.4
ARG SWIFT_RUNTIME_IMAGE=swift:6.4-slim
FROM ${SWIFT_IMAGE} AS build
WORKDIR /src
COPY app/ ./
# Flat layout: the platform puts the sources where SwiftPM expects them (Sources/bench).
RUN mkdir -p Sources/bench && for f in *.swift; do [ "$f" = Package.swift ] || mv "$f" Sources/bench/; done
RUN mkdir -p /out
RUN --mount=type=cache,target=/root/.cache --mount=type=cache,target=/src/.build/checkouts \
    swift build -c release --product bench \
 && mkdir -p /out/etc \
 && cp "$(swift build -c release --show-bin-path)/bench" /out/app \
 && swift --version 2>&1 | head -n 1 > /out/etc/runtime.txt \
 && (swift package show-dependencies > /out/etc/deps.txt 2>&1 || true)

FROM ${SWIFT_RUNTIME_IMAGE}
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
