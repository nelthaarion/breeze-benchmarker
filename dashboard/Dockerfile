# Results dashboard: a Go app on the Breeze framework, using Breeze's SPA template engine
# (layout + views + components; link clicks swap #breeze-app without full page loads).
#
# STANDALONE: the only thing it needs at run time is a results.json (default /data/results.json), e.g.
#   docker run -p 3000:3000 -v "$PWD/results:/data:ro" dashboard
# It has no connection to the benchmark runner, Docker or a database.
ARG GO_IMAGE=golang:1.27.4-alpine
FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go mod tidy && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/dashboard .

# `docker build --target test ./dashboard` (CI): static checks on top of the build
FROM build AS test
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go vet ./...

FROM chainguard/static:latest

WORKDIR /app
COPY --from=build /out/dashboard /app/dashboard
# Breeze reads templates from disk, relative to the working directory
COPY views /app/views
COPY components /app/components
ENV DASHBOARD_DATA=/data/results.json
EXPOSE 3000
USER 65532:65532
ENTRYPOINT ["/app/dashboard"]
