#!/usr/bin/env bash
# Fetch the last published results.json from the network coordinator and save it for the dashboard.
set -Eeuo pipefail
: "${BENCH_API_TOKEN:?set BENCH_API_TOKEN to the coordinator token}"
COORD="${BENCH_COORDINATOR_URL:-http://127.0.0.1:8090}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/results/network-results.json}"
mkdir -p "$(dirname "$OUT")"
curl -fsS -H "Authorization: Bearer $BENCH_API_TOKEN" "$COORD/api/v1/results" > "$OUT"
echo "wrote $OUT"
