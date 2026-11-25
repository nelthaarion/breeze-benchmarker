# PLATFORM-OWNED. Builds ANY Go framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
ARG GO_IMAGE=golang:1.27.4-alpine
FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY app/ ./
COPY platform/benchstats.go ./zz_benchstats.go
RUN test -f go.mod || go mod init bench
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go mod tidy
RUN mkdir -p /out
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app . \
 && mkdir -p /out/etc \
 && go version > /out/etc/runtime.txt \
 && (go list -m all > /out/etc/deps.txt 2>&1 || true)

FROM chainguard/static:latest
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
