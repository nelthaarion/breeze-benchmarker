# PLATFORM-OWNED. Builds ANY V framework identically; contributors cannot supply their own Dockerfile.
# Use the checksum-pinned release compiler instead of bootstrapping from moving vc/tcc heads.
ARG V_BASE=debian:trixie-slim
FROM ${V_BASE} AS build
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential ca-certificates curl git unzip libatomic1 libgc-dev liburing-dev \
 && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    case "$(uname -m)" in \
      x86_64) asset=v_linux.zip; sha=86caf9e70c3342d48ef19eb4f6c47b709f18c90ae86255520d5c29df6b482e23 ;; \
      aarch64) asset=v_linux_arm64.zip; sha=7e102f0ecc722bc59fea83ab1c99ae49c2f7be8f30abee9443220e452a439ed3 ;; \
      *) echo "Unsupported V release architecture: $(uname -m)" >&2; exit 1 ;; \
    esac; \
    curl -fsSL --retry 5 --retry-all-errors "https://github.com/vlang/v/releases/download/0.5.2/${asset}" -o /tmp/v.zip; \
    echo "${sha}  /tmp/v.zip" | sha256sum -c -; \
    unzip -q /tmp/v.zip -d /opt; rm /tmp/v.zip; \
    /opt/v/v version
ENV PATH="/opt/v:${PATH}"
WORKDIR /src
COPY app/ ./
# Pinned V modules named in deps.txt are cloned into ~/.vmodules/<directory>; nothing else runs.
RUN set -eu; \
    mkdir -p /root/.vmodules; \
    if [ -f deps.txt ]; then \
      grep -vE '^[[:space:]]*(#|$)' deps.txt | while read -r url ref dest _; do \
        repo="/root/.vmodules/$dest"; mkdir -p "$repo"; git -C "$repo" init -q; \
        git -C "$repo" config http.version HTTP/1.1; \
        git -C "$repo" config http.maxRequests 1; \
        attempt=1; \
        until GIT_TERMINAL_PROMPT=0 git -C "$repo" fetch -q --depth 1 "$url" "$ref"; do \
          if [ "$attempt" -ge 8 ]; then echo "Unable to fetch V module $dest ($url $ref) after 8 attempts" >&2; exit 1; fi; \
          echo "V module fetch failed for $dest (attempt ${attempt}/8); retrying" >&2; \
          rm -f "$repo/.git/FETCH_HEAD" "$repo/.git/shallow.lock"; sleep "$((attempt * 4))"; attempt=$((attempt + 1)); \
        done; \
        git -C "$repo" checkout -q FETCH_HEAD; \
      done; \
    fi
RUN mkdir -p /out
RUN v -cc gcc -prod -o /out/app . \
 && mkdir -p /out/etc \
 && v version > /out/etc/runtime.txt \
 && (ls /root/.vmodules > /out/etc/deps.txt 2>&1 || true)

FROM ${V_BASE}
RUN apt-get update && apt-get install -y --no-install-recommends libgcc-s1 libatomic1 libgc1 liburing2 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/app /app
COPY --from=build /out/etc /etc/bench
USER 65532:65532
ENTRYPOINT ["/app"]
