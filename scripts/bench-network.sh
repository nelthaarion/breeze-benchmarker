#!/usr/bin/env bash
# NETWORK mode: the coordinator + Zrk run on THIS machine (machine A), the frameworks/ORMs and the
# measurement agent run on the DEVICE UNDER TEST (machine B). Only B's CPU packages are measured, so
# energy is a hardware measurement (isolated_dut_hardware) instead of a shared-host estimate.
#
# Prerequisites:
#   1. Machine B: BENCH_AGENT_TOKEN=$(openssl rand -hex 24) scripts/dut-up.sh
#   2. Machine A: export BENCH_API_TOKEN=<coordinator token>
#                 export DOCKER_HOST=ssh://user@machine-B     # SUT containers run on B
#                 export BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1
#                 docker compose -f docker-compose.yml -f docker-compose.coordinator.yml \
#                     --profile coordinator up -d --build
#   3. Machine A: scripts/bench-network.sh [partial|full|single] [target] [key=value ...]
#
# The script registers the DUT when BENCH_DUT_AGENT_URL and BENCH_DUT_AGENT_TOKEN are set, starts a
# run through the coordinator's Breeze API, prints progress, and exits non-zero if the run failed.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

COORD="${BENCH_COORDINATOR_URL:-http://127.0.0.1:8090}"
: "${BENCH_API_TOKEN:?set BENCH_API_TOKEN to the coordinator token (at least 16 characters)}"
MODE="${1:-partial}"
if [[ $# -gt 0 ]]; then shift; fi

case "$MODE" in
  partial|full) ;;
  single) ;;
  *)
    echo "Usage: $0 [partial|full|single] [target] [key=value ...]" >&2
    exit 2
    ;;
esac

command -v curl >/dev/null 2>&1 || { echo "curl is required" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "python3 is required to build the run JSON" >&2; exit 1; }

auth=(-H "Authorization: Bearer $BENCH_API_TOKEN")
json_headers=(-H "Content-Type: application/json" -H "Accept: application/json")

echo "NETWORK mode coordinator: $COORD"
curl -fsS "${auth[@]}" "$COORD/api/v1/status" >/dev/null || {
  echo "coordinator is not reachable at $COORD (start it with docker-compose.coordinator.yml)" >&2
  exit 1
}

# Register the DUT when the operator supplied the agent coordinates. scripts/dut-up.sh can also do
# this from machine B; doing it here makes a one-command run possible.
if [[ -n "${BENCH_DUT_AGENT_URL:-}" && -n "${BENCH_DUT_AGENT_TOKEN:-}" ]]; then
  confirm="${BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION:-0}"
  [[ "$confirm" == "1" ]] && confirm=true || confirm=false
  echo "Registering DUT agent $BENCH_DUT_AGENT_URL (confirm isolation: $confirm) ..."
  REG_JSON="$(python3 -c 'import json,os,sys; print(json.dumps({"url":os.environ["BENCH_DUT_AGENT_URL"],"token":os.environ["BENCH_DUT_AGENT_TOKEN"],"confirm_isolation":os.environ.get("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION")=="1"}))')"
  REG_RESPONSE="$(curl -fsS -X POST "${auth[@]}" "${json_headers[@]}" \
    -d "$REG_JSON" \
    "$COORD/api/v1/dut/register")"
  printf '%s' "$REG_RESPONSE" | python3 -c 'import json,sys; d=json.load(sys.stdin); print("DUT registered:", d.get("host") or d.get("url"), "| isolated:", d.get("isolated"), "| RAPL:", d.get("rapl_available"))'
fi

CONFIG_JSON="$(python3 "$ROOT/scripts/run_config.py" "$MODE" "$@")"
echo "Starting $MODE run ..."
RUN_JSON="$(curl -fsS -X POST "${auth[@]}" "${json_headers[@]}" -d "$CONFIG_JSON" "$COORD/api/v1/runs")"
RUN_ID="$(printf '%s' "$RUN_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
if [[ -z "${RUN_ID:-}" ]]; then
  echo "the coordinator did not return a run id: $RUN_JSON" >&2
  exit 1
fi
echo "Run $RUN_ID started. Polling status every 10 s ..."

while :; do
  STATUS_JSON="$(curl -fsS "${auth[@]}" "$COORD/api/v1/runs/$RUN_ID/status")"
  read -r STATUS PROGRESS < <(printf '%s' "$STATUS_JSON" | python3 -c '
import json, sys
d = json.load(sys.stdin)
p = d.get("progress") or {}
print(d.get("status", "unknown"), f"{p.get(\"done\", 0)}/{p.get(\"total\", 0)} {p.get(\"current\", \"\")}".strip())
')
  if [[ -z "${STATUS:-}" ]]; then
    echo "cannot parse the run status response: $STATUS_JSON" >&2
    exit 1
  fi
  printf '\r  %-10s %s' "$STATUS" "$PROGRESS"
  case "$STATUS" in
    completed)
      printf '\n'
      break
      ;;
    failed|canceled|interrupted)
      printf '\n'
      printf '%s' "$STATUS_JSON" | python3 -c 'import json,sys; d=json.load(sys.stdin); print("run error:", d.get("error", "(none)"))' >&2
      exit 1
      ;;
  esac
  sleep 10
done

echo "Fetching results.json ..."
mkdir -p "$ROOT/results"
curl -fsS "${auth[@]}" "$COORD/api/v1/results" > "$ROOT/results/network-results.json"
echo "Wrote results/network-results.json"
