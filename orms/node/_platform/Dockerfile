# PLATFORM-OWNED. Builds ANY Node.js ORM identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the ORM's files,
# queries.json = canonical SQL converted from orms/queries.yaml.
ARG NODE_IMAGE=node:alpine
FROM ${NODE_IMAGE}
ENV NODE_ENV=production
WORKDIR /app
COPY app/ ./
RUN --mount=type=cache,target=/root/.npm \
    npm install --omit=dev --ignore-scripts --no-audit --no-fund \
 && mkdir -p /etc/bench \
 && node --version > /etc/bench/runtime.txt \
 && (npm ls --depth=0 > /etc/bench/deps.txt 2>&1 || true)
# Platform files last: one process owns the complete fixed pool. The direct driver
# schedules asynchronous Store calls up to the declared ORM concurrency.
COPY platform/harness.js platform/server.js platform/direct.js ./
COPY platform/launcher.js ./zz_launcher.js
COPY queries.json ./queries.json
USER node
CMD ["node", "zz_launcher.js"]
