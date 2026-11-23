# PLATFORM-OWNED. Builds ANY Dart framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG DART_IMAGE=dart:stable
FROM ${DART_IMAGE} AS build
WORKDIR /src
COPY app/ ./
# Flat layout: the platform puts the entry point where the Dart tool expects it (bin/).
RUN mkdir -p bin && mv server.dart bin/server.dart && (mv ./*.dart bin/ 2>/dev/null || true)
RUN --mount=type=cache,target=/root/.pub-cache \
    dart pub get \
 && dart compile exe bin/server.dart -o /out/app \
 && mkdir -p /out/etc \
 && dart --version > /out/etc/runtime.txt 2>&1 \
 && (dart pub deps --no-dev > /out/etc/deps.txt 2>&1 || true)

# AOT executable on the smallest possible base: only the runtime libraries Dart ships for this purpose.
FROM scratch
COPY --from=build /runtime/ /
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
