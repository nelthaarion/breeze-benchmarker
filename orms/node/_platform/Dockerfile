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
# platform files last: they always win over anything in app/. The launcher starts the harness once per
# CPU (cluster) and splits DB_POOL_SIZE between the workers, so the total number of connections is the
# same for every ORM in every language.
COPY platform/harness.js platform/server.js ./
COPY platform/launcher.js ./zz_launcher.js
COPY queries.json ./queries.json
USER node
CMD ["node", "zz_launcher.js"]
