#!/usr/bin/env bash
# Run this ON THE DEVICE UNDER TEST (machine B): start the measurement agent and PostgreSQL, wait
# until the agent is healthy, and (when the coordinator URL is known) register the DUT with it.
#
#   export BENCH_AGENT_TOKEN=$(openssl rand -hex 24)       # the orchestrator needs the same value
#   export BENCH_COORDINATOR_URL=http://10.0.0.7:8090      # machine A's coordinator
#   export BENCH_API_TOKEN=<the coordinator token>
#   export BENCH_DUT_AGENT_URL=http://10.0.0.8:8100        # how machine A reaches this agent
#   export BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION=1          # only after verifying separate hardware
#   scripts/dut-up.sh
#
# Nothing of the load generator or the orchestrator runs here: the measured CPU packages run the
# frameworks/ORMs, PostgreSQL and the tiny read-only agent only.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

: "${BENCH_AGENT_TOKEN:?set BENCH_AGENT_TOKEN to a random secret of at least 16 characters}"
command -v docker >/dev/null 2>&1 || { echo "docker CLI not found" >&2; exit 1; }
docker info >/dev/null 2>&1 || { echo "Docker Engine is not reachable" >&2; exit 1; }
docker compose version >/dev/null 2>&1 || { echo "Docker Compose v2 is required" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo "curl is required" >&2; exit 1; }

echo "Starting the DUT measurement agent and PostgreSQL ..."
docker compose -f "$ROOT/docker-compose.dut.yml" up -d --build

echo "Waiting for the agent to become healthy ..."
for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:8100/health >/dev/null 2>&1; then
    echo "agent is healthy."
    break
  fi
  sleep 2
done
curl -fsS http://127.0.0.1:8100/health >/dev/null || {
  echo "agent did not become healthy; check: docker compose -f docker-compose.dut.yml logs agent" >&2
  exit 1
}

if [[ -n "${BENCH_COORDINATOR_URL:-}" ]]; then
  : "${BENCH_API_TOKEN:?registering the DUT needs the coordinator token in BENCH_API_TOKEN}"
  if [[ -z "${BENCH_DUT_AGENT_URL:-}" ]]; then
    # Best effort: the first non-loopback IPv4 address of this machine. Override when the coordinator
    # reaches this host through a different address (NAT, VPN, container network).
    ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
    if [[ -z "$ip" ]]; then
      echo "set BENCH_DUT_AGENT_URL to the address machine A uses for this agent" >&2
      exit 1
    fi
    BENCH_DUT_AGENT_URL="http://$ip:8100"
  fi
  confirm="${BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION:-0}"
  [[ "$confirm" == "1" ]] && confirm=true || confirm=false
  echo "Registering $BENCH_DUT_AGENT_URL with $BENCH_COORDINATOR_URL ..."
  REG_JSON="$(python3 -c 'import json,os; print(json.dumps({"url":os.environ["BENCH_DUT_AGENT_URL"],"token":os.environ["BENCH_AGENT_TOKEN"],"confirm_isolation":os.environ.get("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION")=="1"}))')"
  REG_RESPONSE="$(curl -fsS -X POST \
    -H "Authorization: Bearer $BENCH_API_TOKEN" \
    -H "Content-Type: application/json" \
    -d "$REG_JSON" \
    "$BENCH_COORDINATOR_URL/api/v1/dut/register")"
  printf '%s' "$REG_RESPONSE" | python3 -c 'import json,sys; d=json.load(sys.stdin); print("DUT registered:", d.get("host") or d.get("url"), "| isolated:", d.get("isolated"), "| RAPL:", d.get("rapl_available"))'
else
  echo "BENCH_COORDINATOR_URL is not set: the agent is running, register it from machine A with"
  echo "  curl -X POST -H \"Authorization: Bearer \$BENCH_API_TOKEN\" -H 'Content-Type: application/json' \\"
  echo "    -d '{\"url\":\"http://<this-machine>:8100\",\"token\":\"$BENCH_AGENT_TOKEN\"}' \\"
  echo "    \$BENCH_COORDINATOR_URL/api/v1/dut/register"
fi
