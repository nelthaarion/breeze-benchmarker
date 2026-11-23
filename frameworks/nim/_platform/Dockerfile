# PLATFORM-OWNED. Builds ANY Nim framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG ALPINE_IMAGE=alpine:3
FROM ${ALPINE_IMAGE} AS build
RUN apk add --no-cache nim nimble gcc musl-dev git ca-certificates openssl-dev pcre-dev
WORKDIR /src
COPY app/ ./
RUN --mount=type=cache,target=/root/.nimble \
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
