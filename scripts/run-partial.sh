#!/usr/bin/env bash
# Run only new/changed implementations and missing measurements.
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

command -v docker >/dev/null 2>&1 || { echo "docker CLI not found" >&2; exit 1; }
docker info >/dev/null 2>&1 || { echo "Docker Engine is not reachable" >&2; exit 1; }
docker compose version >/dev/null 2>&1 || { echo "Docker Compose v2 is required" >&2; exit 1; }
docker buildx version >/dev/null 2>&1 || { echo "Docker Buildx/BuildKit is required" >&2; exit 1; }
docker compose config --quiet || { echo "docker compose config failed; check .env and compose files" >&2; exit 1; }

read -r docker_cpus docker_mem < <(docker info --format '{{.NCPU}} {{.MemTotal}}')
if [[ ! "$docker_cpus" =~ ^[0-9]+$ || ! "$docker_mem" =~ ^[0-9]+$ ]]; then
  echo "Could not read Docker Engine CPU/RAM values" >&2
  exit 1
fi
if (( docker_cpus < 8 || docker_mem < 17179869184 )); then
  printf 'Docker Engine exposes %s CPUs and %.1f GiB; need at least 8 CPUs and 16 GiB.\n' \
    "$docker_cpus" "$(awk -v n="$docker_mem" 'BEGIN {print n / 1073741824}')" >&2
  echo "Increase the Docker Desktop/VM resource allocation and retry." >&2
  exit 1
fi

cleanup() { docker compose --profile bench stop postgres >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "Inspecting saved benchmark coverage (snapshot is authoritative; results.json is a dashboard projection)."
docker compose --profile bench run --no-deps --build --rm runner plan

echo "Starting PARTIAL benchmark (Zrk load generator; 4 runner threads on an 8-CPU Docker VM)."
docker compose --profile bench run --build --rm runner run -mode partial -threads 4 "$@"
