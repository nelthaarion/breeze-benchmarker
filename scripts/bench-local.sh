#!/usr/bin/env bash
# LOCAL mode: the orchestrator, Zrk and every framework/ORM run on ONE machine. Energy is published
# as shared_host_estimate because Zrk shares the measured CPU packages with the system under test.
#
# Usage:
#   scripts/bench-local.sh                     # partial run (only new/changed implementations)
#   scripts/bench-local.sh full                # measure everything from scratch
#   scripts/bench-local.sh single frameworks/go/breeze
#   scripts/bench-local.sh partial -threads 4 -rounds 1
#
# This is a thin, documented wrapper over the existing one-shot runner; it changes no measurement
# logic. For the two-machine hardware energy measurement use scripts/bench-network.sh.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

MODE="${1:-partial}"
if [[ $# -gt 0 ]]; then shift; fi

case "$MODE" in
  single)
    exec "$ROOT/single_run.sh" "$@"
    ;;
  partial|full)
    ;;
  *)
    echo "Usage: $0 [partial|full|single] [target] [run flags...]" >&2
    exit 2
    ;;
esac

command -v docker >/dev/null 2>&1 || { echo "docker CLI not found" >&2; exit 1; }
docker info >/dev/null 2>&1 || { echo "Docker Engine is not reachable" >&2; exit 1; }
docker compose version >/dev/null 2>&1 || { echo "Docker Compose v2 is required" >&2; exit 1; }
docker buildx version >/dev/null 2>&1 || { echo "Docker Buildx/BuildKit is required" >&2; exit 1; }

read -r docker_cpus docker_mem < <(docker info --format '{{.NCPU}} {{.MemTotal}}')
if [[ ! "$docker_cpus" =~ ^[0-9]+$ || ! "$docker_mem" =~ ^[0-9]+$ ]] ||
   (( docker_cpus < 8 || docker_mem < 17179869184 )); then
  printf 'Docker Engine exposes %s CPUs and %.1f GiB; need at least 8 CPUs and 16 GiB.\n' \
    "$docker_cpus" "$(awk -v n="$docker_mem" 'BEGIN {print n / 1073741824}')" >&2
  exit 1
fi

COMPOSE=(-f "$ROOT/docker-compose.yml")
# The power override bind-mounts /sys/class/powercap for host RAPL access. On a native Linux host
# the counters are usually already visible; set BENCH_POWER_OVERRIDE=1 when the runner reports that
# they are not.
if [[ "${BENCH_POWER_OVERRIDE:-0}" == "1" && -f "$ROOT/docker-compose.power.yml" ]]; then
  COMPOSE+=(-f "$ROOT/docker-compose.power.yml")
fi

docker compose "${COMPOSE[@]}" config --quiet || {
  echo "docker compose config failed; check .env and compose files" >&2
  exit 1
}

cleanup() { docker compose "${COMPOSE[@]}" --profile bench stop postgres >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "LOCAL mode: orchestrator, Zrk and every implementation share this machine."
echo "Energy will be published as shared_host_estimate; use scripts/bench-network.sh for a hardware measurement."
docker compose "${COMPOSE[@]}" --profile bench run -T --build --rm runner run -mode "$MODE" "$@"
