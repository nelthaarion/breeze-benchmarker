#!/usr/bin/env bash
# Benchmark exactly one implementation directory and merge its data into the saved dashboard results.
set -Eeuo pipefail

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 <framework-or-orm-directory>" >&2
  echo "Example: $0 frameworks/go/breeze" >&2
  exit 2
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET_INPUT="$1"

# Load the power metrics override for host RAPL access.
COMPOSE=(
  -f "$ROOT/docker-compose.yml"
  -f "$ROOT/docker-compose.power.yml"
)

for file in "$ROOT/docker-compose.yml" "$ROOT/docker-compose.power.yml"; do
  if [[ ! -f "$file" ]]; then
    echo "Required Compose override file not found: $file" >&2
    exit 1
  fi
done

TARGET="$(cd "$TARGET_INPUT" 2>/dev/null && pwd)" || {
  echo "Implementation directory does not exist: $TARGET_INPUT" >&2
  exit 2
}

resolve_target() {
  local base="$1" suite="$2" relative language name

  case "$TARGET/" in
    "$base"/*)
      relative="${TARGET#"$base"/}"

      [[ "$relative" != */*/* && "$relative" == */* ]] || return 1

      language="${relative%%/*}"
      name="${relative#*/}"

      [[ "$language" != _* && "$name" != _* && -n "$language" && -n "$name" ]] || return 1
      [[ ! "$name" == */* ]] || return 1

      printf '%s|%s-%s\n' "$suite" "$language" "$name"
      return 0
      ;;
  esac

  return 1
}

TARGET_INFO="$(
  resolve_target "$ROOT/frameworks" framework ||
  resolve_target "$ROOT/orms" orm
)" || {
  echo "Target must be exactly frameworks/<language>/<implementation> or orms/<language>/<implementation>." >&2
  echo "Resolved path: $TARGET" >&2
  exit 2
}

IFS='|' read -r SUITE IMPLEMENTATION_ID <<< "$TARGET_INFO"

command -v docker >/dev/null 2>&1 || {
  echo "docker CLI not found" >&2
  exit 1
}

docker info >/dev/null 2>&1 || {
  echo "Docker Engine is not reachable" >&2
  exit 1
}

docker compose version >/dev/null 2>&1 || {
  echo "Docker Compose v2 is required" >&2
  exit 1
}

docker buildx version >/dev/null 2>&1 || {
  echo "Docker Buildx/BuildKit is required" >&2
  exit 1
}

docker compose "${COMPOSE[@]}" config --quiet || {
  echo "docker compose config failed; check .env and compose files" >&2
  exit 1
}

read -r docker_cpus docker_mem < <(
  docker info --format '{{.NCPU}} {{.MemTotal}}'
)

if [[ ! "$docker_cpus" =~ ^[0-9]+$ || ! "$docker_mem" =~ ^[0-9]+$ ]]; then
  echo "Could not read Docker Engine CPU/RAM values" >&2
  exit 1
fi

if (( docker_cpus < 8 || docker_mem < 17179869184 )); then
  printf 'Docker Engine exposes %s CPUs and %.1f GiB; need at least 8 CPUs and 16 GiB.\n' \
    "$docker_cpus" \
    "$(awk -v n="$docker_mem" 'BEGIN {print n / 1073741824}')" >&2

  echo "Increase the Docker Desktop/VM resource allocation and retry." >&2
  exit 1
fi

cleanup() {
  docker compose "${COMPOSE[@]}" --profile bench stop postgres >/dev/null 2>&1 || true
}

trap cleanup EXIT

cd "$ROOT"

echo "Selected target: $SUITE/$IMPLEMENTATION_ID"
echo "Power metrics override: enabled"
echo "Inspecting current saved endpoint data before the run..."

docker compose "${COMPOSE[@]}" --profile bench run -T \
  --no-deps --build --rm runner \
  plan -kind "$SUITE" -id "$IMPLEMENTATION_ID"

echo "Running only $IMPLEMENTATION_ID in partial mode; existing compatible endpoint measurements will be retained."

if [[ "$SUITE" == framework ]]; then
  docker compose "${COMPOSE[@]}" --profile bench run -T \
    --build --rm runner \
    run -mode partial -threads 4 -suites framework \
    -frameworks "$IMPLEMENTATION_ID"
else
  docker compose "${COMPOSE[@]}" --profile bench run -T \
    --build --rm runner \
    run -mode partial -threads 4 -suites orm \
    -orms "$IMPLEMENTATION_ID"
fi
