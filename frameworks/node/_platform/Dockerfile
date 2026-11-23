# PLATFORM-OWNED. Builds ANY Node.js framework identically; contributors cannot supply their own Dockerfile.
# Build context (assembled by the engine): platform/ = this directory, app/ = the framework's files.
ARG NODE_IMAGE=node:alpine
FROM ${NODE_IMAGE}
ENV NODE_ENV=production
# gcompat + libstdc++ (a few MB) let glibc-built prebuilt modules such as uWebSockets.js load on Alpine.
RUN apk add --no-cache gcompat libstdc++
WORKDIR /app
COPY app/ ./
# Flat layout, route-directory frameworks: a file name with '~' is placed in the directory tree it spells
# (www~user~$id.rt.js -> www/user/$id.rt.js). Plain names are untouched.
RUN for f in *'~'*; do [ -e "$f" ] || continue; t="$(printf '%s' "$f" | tr '~' '/')"; mkdir -p "$(dirname "$t")"; mv "$f" "$t"; done
# --ignore-scripts: dependency lifecycle scripts never run, so nothing can execute code at build time.
# The npm cache mount only speeds up repeated builds; it never ends up in the image.
RUN --mount=type=cache,target=/root/.npm \
    npm install --omit=dev --ignore-scripts --no-audit --no-fund \
 && mkdir -p /etc/bench \
 && node --version > /etc/bench/runtime.txt \
 && (npm ls --depth=0 > /etc/bench/deps.txt 2>&1 || true)
# Platform file last: it always wins over anything in app/. It starts server.js once per CPU (cluster),
# so Node.js can use the whole machine like every other language does.
COPY platform/launcher.js ./zz_launcher.js
USER node
CMD ["node", "zz_launcher.js"]
