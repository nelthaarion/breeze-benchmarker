#!/usr/bin/env bash
# Show the network coordinator's status: active run, registered DUT, topology and result paths.
set -Eeuo pipefail
: "${BENCH_API_TOKEN:?set BENCH_API_TOKEN to the coordinator token}"
COORD="${BENCH_COORDINATOR_URL:-http://127.0.0.1:8090}"
curl -fsS -H "Authorization: Bearer $BENCH_API_TOKEN" "$COORD/api/v1/status" | python3 -m json.tool
