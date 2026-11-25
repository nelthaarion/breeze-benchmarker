# PLATFORM-OWNED. Builds ANY Dart framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG DART_IMAGE=dart:3.14.1
FROM ${DART_IMAGE} AS build
COPY platform/jet_server-0.3.0.tar.gz platform/crypto-3.0.8.tar.gz platform/ffi-2.2.0.tar.gz platform/vendor.sha256 platform/jet-pubspec-overrides.yaml /opt/bench-vendor/
RUN set -eu; cd /opt/bench-vendor; sha256sum -c vendor.sha256; \
    for archive in *.tar.gz; do \
      name="${archive%%-*}"; dest="/opt/bench-deps/$name"; \
      mkdir -p "$dest"; tar -xzf "$archive" -C "$dest"; \
    done
WORKDIR /src
COPY app/ ./
# Flat layout: the platform puts the entry point where the Dart tool expects it (bin/).
RUN mkdir -p bin && mv server.dart bin/server.dart && (mv ./*.dart bin/ 2>/dev/null || true)
RUN mkdir -p /out
# Jet and all its runtime dependencies are bundled; do not contact Pub for these builds.
RUN --mount=type=cache,target=/root/.pub-cache \
    if grep -Fq 'path: /opt/bench-deps/jet_server' pubspec.yaml; then \
      cp /opt/bench-vendor/jet-pubspec-overrides.yaml pubspec_overrides.yaml; \
      dart pub get --offline; \
    else \
      dart pub get; \
    fi \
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
