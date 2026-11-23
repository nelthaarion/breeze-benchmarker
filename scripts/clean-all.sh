#!/usr/bin/env bash
# Destructive cleanup for this benchmark project only (no global docker prune).
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

case "${1:-}" in
  "" )
    echo "This removes this Compose project's containers, networks, images and named volumes."
    echo "The bench-data and bench-results volumes (history/results) will be deleted."
    read -r -p "Type DELETE to continue: " answer
    [[ "$answer" == "DELETE" ]] || { echo "Cancelled."; exit 1; }
    ;;
  -y|--yes) ;;
  *) echo "Usage: $0 [-y|--yes]" >&2; exit 2 ;;
esac

command -v docker >/dev/null 2>&1 || { echo "docker CLI not found" >&2; exit 1; }
docker info >/dev/null 2>&1 || { echo "Docker Engine is not reachable" >&2; exit 1; }

# Compose owns the fixed services, the named data/result volumes and its networks.
docker compose --profile bench --profile api down --remove-orphans --volumes --rmi all

# SUT and docker-create inspection containers are created by the engine through docker.sock,
# not by Compose. Remove only containers carrying the platform's labels.
for label in benchplatform.sut=1 benchplatform.temp=1; do
  ids="$(docker ps -aq --filter "label=benchplatform.project=framework-bench" --filter "label=$label")"
  if [[ -n "$ids" ]]; then
    # shellcheck disable=SC2086
    docker rm -f $ids >/dev/null
  fi
done

# Remove immutable SUT images by their project-specific tag prefixes. Do not prune unrelated images.
for pattern in 'bench-framework-*' 'bench-orm-*'; do
  ids="$(docker image ls -q --filter "reference=$pattern" --filter "label=benchplatform.project=framework-bench" | sort -u)"
  if [[ -n "$ids" ]]; then
    # shellcheck disable=SC2086
    docker image rm -f $ids >/dev/null
  fi
done

# The Compose down normally removes these. Ignore absence (for example after a partial setup).
docker network rm benchnet benchload >/dev/null 2>&1 || true

echo "Full cleanup complete. Named history/result volumes and benchmark images were removed."
