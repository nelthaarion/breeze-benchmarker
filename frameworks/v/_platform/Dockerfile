# PLATFORM-OWNED. Builds ANY V framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG V_IMAGE=thevlang/vlang:alpine
ARG ALPINE_IMAGE=alpine:3
FROM ${V_IMAGE} AS build
RUN apk add --no-cache git ca-certificates liburing-dev
WORKDIR /src
COPY app/ ./
# Pinned V modules named in deps.txt are cloned into ~/.vmodules/<directory>; nothing else runs.
RUN set -eu; \
    mkdir -p /root/.vmodules; \
    if [ -f deps.txt ]; then \
      grep -vE '^[[:space:]]*(#|$)' deps.txt | while read -r url ref dest _; do \
        git init -q "/root/.vmodules/$dest"; git -C "/root/.vmodules/$dest" fetch -q --depth 1 "$url" "$ref"; git -C "/root/.vmodules/$dest" checkout -q FETCH_HEAD; \
      done; \
    fi
RUN v -prod -o /out/app . \
 && mkdir -p /out/etc \
 && v version > /out/etc/runtime.txt \
 && (ls /root/.vmodules > /out/etc/deps.txt 2>&1 || true)

FROM ${ALPINE_IMAGE}
RUN apk add --no-cache libgcc liburing
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
