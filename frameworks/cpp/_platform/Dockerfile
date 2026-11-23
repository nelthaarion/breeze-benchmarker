# PLATFORM-OWNED. Builds ANY C++ framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG DEBIAN_IMAGE=debian:bookworm-slim
FROM ${DEBIAN_IMAGE} AS build
RUN apt-get update \
 && apt-get install -y --no-install-recommends build-essential cmake pkg-config git ca-certificates zlib1g-dev \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY app/ ./
# Dependencies named in deps.txt ("<github url> <tag-or-commit> <directory>") are fetched pinned; nothing else runs.
RUN set -eu; \
    if [ -f deps.txt ]; then \
      grep -vE '^[[:space:]]*(#|$)' deps.txt | while read -r url ref dest _; do \
        git init -q "$dest"; git -C "$dest" fetch -q --depth 1 "$url" "$ref"; git -C "$dest" checkout -q FETCH_HEAD; \
        if [ -f "$dest/.gitmodules" ]; then git -C "$dest" submodule update -q --init --depth 1; fi; \
      done; \
    fi
RUN make app \
 && mkdir -p /out/etc \
 && cp app /out/app \
 && g++ --version | head -n 1 > /out/etc/runtime.txt \
 && (cat deps.txt > /out/etc/deps.txt 2>&1 || true)

FROM ${DEBIAN_IMAGE}
RUN apt-get update && apt-get install -y --no-install-recommends zlib1g && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
