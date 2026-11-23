# PLATFORM-OWNED. Builds ANY Bun framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
# Slim images only: small build base, minimal runtime stage.
ARG BUN_IMAGE=oven/bun:alpine
FROM ${BUN_IMAGE}
ENV NODE_ENV=production
WORKDIR /app
COPY app/ ./
# --ignore-scripts: dependency lifecycle scripts never run, so nothing can execute code at build time.
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --production --ignore-scripts \
 && mkdir -p /etc/bench \
 && bun --version > /etc/bench/runtime.txt \
 && (bun pm ls > /etc/bench/deps.txt 2>&1 || true)
# Platform file last: it always wins over anything in app/. It starts server.ts once per CPU
# (the servers bind with reusePort), so Bun uses the whole machine like every other language does.
COPY platform/launcher.ts ./zz_launcher.ts
USER bun
CMD ["bun", "zz_launcher.ts"]
