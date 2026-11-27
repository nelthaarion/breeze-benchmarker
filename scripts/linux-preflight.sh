#!/usr/bin/env bash
# Preflight for a benchmark run on a native Linux host. READ-ONLY: it checks and reports, it changes nothing.
#
#   scripts/linux-preflight.sh                   check everything
#   scripts/linux-preflight.sh --require-energy  exit 1 unless energy (RAPL) is readable the way the runner sees it
#   scripts/linux-preflight.sh --skip-container  do not start a throwaway container (offline / image not pulled)
#
# The platform needs only Docker (Compose v2 with BuildKit) on the host. PostgreSQL (the postgres:18-alpine service) and
# every language toolchain (inside each implementation's kit image) come as images: do not install them on the host.
#
# Exit status: 0 = the benchmark can run (warnings are advice), 1 = something required is missing, or with
# --require-energy energy is not ready, 2 = bad option.

set -u
cd "$(dirname "$0")/.." || exit 2

POWERCAP_ROOT="${POWERCAP_ROOT:-/sys/class/powercap}"
PREFLIGHT_IMAGE="${PREFLIGHT_IMAGE:-alpine:3}"
require_energy=0
skip_container=0
for a in "$@"; do
  case "$a" in
    --require-energy) require_energy=1 ;;
    --skip-container) skip_container=1 ;;
    -h | --help) sed -n '2,13p' "$0"; exit 0 ;;
    *) echo "unknown option: $a (try --help)" >&2; exit 2 ;;
  esac
done

fails=0
warns=0
energy_ready=0
energy_why=""
use_override=0
ok()   { printf '  [ ok ] %s\n' "$*"; }
warn() { printf '  [warn] %s\n' "$*"; warns=$((warns + 1)); }
fail() { printf '  [FAIL] %s\n' "$*"; fails=$((fails + 1)); }
info() { printf '         %s\n' "$*"; }
is_num() { [[ "${1:-}" =~ ^[0-9]+$ ]]; }

# ---------------------------------------------------------------- system
echo "System"
if [ "$(uname -s)" = Linux ]; then
  ok "Linux $(uname -r)"
else
  fail "this is $(uname -s): energy needs a native Linux host (the benchmark itself can still run in Docker Desktop)"
fi
ncpu="$(nproc 2>/dev/null || echo '?')"
cpu_model="$(awk -F: '/^model name/ {gsub(/^ +/, "", $2); print $2; exit}' /proc/cpuinfo 2>/dev/null)"
mem_gb="$(awk '/^MemTotal:/ {printf "%.0f", $2 / 1048576}' /proc/meminfo 2>/dev/null)"
info "${cpu_model:-unknown CPU}, ${ncpu} logical CPUs, ${mem_gb:-?} GB RAM"
if [ "$(stat -fc %T /sys/fs/cgroup 2>/dev/null)" = cgroup2fs ]; then
  ok "cgroup v2"
else
  warn "cgroup v2 not detected ($(stat -fc %T /sys/fs/cgroup 2>/dev/null || echo unknown)); the container CPU accounting the platform uses is only tested with v2"
fi

# ---------------------------------------------------------------- docker
echo "Docker"
docker_ok=0
if ! command -v docker > /dev/null 2>&1; then
  fail "docker not found: install Docker Engine with the Compose plugin (https://docs.docker.com/engine/install/)"
elif ! docker info > /dev/null 2>&1; then
  fail "the docker daemon is not reachable by $(id -un): start it, add the user to the docker group (then log in again) or run this with sudo"
else
  docker_ok=1
  server_os="$(docker info --format '{{.OperatingSystem}}' 2>/dev/null)"
  ok "docker $(docker info --format '{{.ServerVersion}}' 2>/dev/null) on ${server_os:-unknown}, $(docker info --format '{{.NCPU}}' 2>/dev/null) CPUs"
  case "$server_os" in
    *"Docker Desktop"*)
      warn "Docker Desktop runs the engine in a VM: RAPL is not visible there, energy will be n/a (the rest still works)"
      energy_why="Docker Desktop (virtual machine)"
      ;;
  esac
  if docker compose version > /dev/null 2>&1; then
    ok "$(docker compose version 2>/dev/null | head -1)"
  else
    fail "docker compose v2 not found (the 'docker compose' plugin; 'docker-compose' v1 is not supported)"
  fi
  if docker buildx version > /dev/null 2>&1; then
    ok "BuildKit (buildx) available"
  else
    fail "BuildKit/buildx not found: the Dockerfiles use RUN --mount=type=cache (install docker-buildx-plugin)"
  fi
fi
if command -v make > /dev/null 2>&1; then
  ok "make"
else
  warn "make not found: install it, or use the docker compose commands of the README instead of 'make bench'"
fi

# ---------------------------------------------------------------- a quiet host
echo "Quiet host"
load1="$(awk '{print $1}' /proc/loadavg 2>/dev/null)"
if [ -n "$load1" ] && awk -v l="$load1" -v n="${ncpu:-1}" 'BEGIN {exit !(l > 0.25 * n)}'; then
  warn "load average ${load1} on ${ncpu} CPUs: the host is not idle; whatever else runs is billed to the baseline and shares the CPU with the benchmark"
else
  ok "load average ${load1:-?} on ${ncpu} CPUs"
fi
if [ "$docker_ok" = 1 ]; then
  running="$(docker ps --format '{{.Names}}' 2>/dev/null | tr '\n' ' ')"
  if [ -n "${running// /}" ]; then
    warn "containers are running: ${running}(they share the CPU with the benchmark; a leftover postgres of an earlier run is the usual one: 'docker compose --profile bench stop postgres')"
  else
    ok "no other containers running"
  fi
fi
governors="$(sort -u /sys/devices/system/cpu/cpu*/cpufreq/scaling_governor 2> /dev/null | tr '\n' ' ')"
if [ -z "$governors" ]; then
  info "no cpufreq governor exposed (virtual machine or no scaling driver)"
elif [ "${governors// /}" = performance ]; then
  ok "CPU governor: performance"
else
  warn "CPU governor: ${governors}. Frequency scaling moves results and energy from run to run; for repeatable numbers use 'performance' during the run (sudo cpupower frequency-set -g performance) and put it back afterwards. This script changes nothing."
fi

# ---------------------------------------------------------------- energy (RAPL)
echo "Energy (RAPL)"
domains=()
for d in "$POWERCAP_ROOT"/intel-rapl:*; do
  [ -e "$d" ] || continue
  [[ "${d##*/}" =~ ^intel-rapl:[0-9]+$ ]] || continue # package domains; intel-rapl:0:0 and friends are sub-domains
  domains+=("$d")
done
if [ "${#domains[@]}" -eq 0 ]; then
  [ -n "$energy_why" ] || energy_why="no RAPL package domain under ${POWERCAP_ROOT} (needs bare-metal Linux with Intel or AMD RAPL; virtual machines, WSL2 and Docker Desktop do not expose it)"
  warn "energy will be n/a: ${energy_why}"
else
  names=""
  for d in "${domains[@]}"; do names="${names}${d##*/} "; done
  ok "${#domains[@]} RAPL package domain(s) on the host: ${names}"
  for d in "${domains[@]}"; do
    if ! cat "$d/energy_uj" > /dev/null 2>&1; then
      info "${d##*/}: not readable as $(id -un) (root-only since Linux 5.10); the runner container runs as root, that is what counts below"
      break
    fi
  done
fi

# what the runner container sees: two reads one second apart, inside a throwaway container
# single quotes on purpose: the loop runs inside the container, the host must not expand $@, $d or $(...)
# shellcheck disable=SC2016
probe='set -- /sys/class/powercap/intel-rapl:*
for d in "$@"; do case "${d##*/}" in intel-rapl:*:*) continue;; esac; [ -e "$d/energy_uj" ] || continue; echo "A ${d##*/} $(cat "$d/energy_uj" 2>&1)"; done
sleep 1
for d in "$@"; do case "${d##*/}" in intel-rapl:*:*) continue;; esac; [ -e "$d/energy_uj" ] || continue; echo "B ${d##*/} $(cat "$d/energy_uj" 2>&1)"; done'

# check_container PRINT_LABEL [docker run options...]: returns 0 when every package domain advances
check_container() {
  local label="$1"
  shift
  local out kind name val good=0 bad=0 diff
  local -A a b
  out="$(docker run --rm "$@" --entrypoint sh "$PREFLIGHT_IMAGE" -c "$probe" 2>&1)" || {
    info "could not run ${PREFLIGHT_IMAGE} (offline, image not pullable?): ${out##*$'\n'}"
    return 2
  }
  while read -r kind name val; do
    case "$kind" in A) a[$name]="$val" ;; B) b[$name]="$val" ;; esac
  done <<< "$out"
  for name in "${!a[@]}"; do
    if is_num "${a[$name]}" && is_num "${b[$name]:-}"; then
      diff=$((b[$name] - a[$name]))
      if [ "$diff" -gt 0 ]; then
        ok "${label}: ${name} advances, about $(awk -v d="$diff" 'BEGIN {printf "%.1f", d / 1000000}') W over the last second"
        good=$((good + 1))
      elif [ "$diff" -eq 0 ]; then
        info "${label}: ${name} did not advance in one second"
        bad=$((bad + 1))
      else
        info "${label}: ${name} went backwards (counter wrap-around; the engine handles it, run the check again)"
        bad=$((bad + 1))
      fi
    else
      info "${label}: ${name}: ${a[$name]}"
      bad=$((bad + 1))
    fi
  done
  [ "$good" -gt 0 ] && [ "$bad" -eq 0 ]
}

if [ "${#domains[@]}" -gt 0 ] && [ "$docker_ok" = 1 ] && [ "$skip_container" = 0 ]; then
  if check_container "runner view"; then
    energy_ready=1
  else
    rc=$?
    if [ "$rc" = 1 ]; then
      info "the container does not see working counters by default; trying with the powercap directories mounted (docker-compose.power.yml does the same)"
      if check_container "runner view with docker-compose.power.yml mounts" \
        -v "${POWERCAP_ROOT}:/sys/class/powercap:ro" -v /sys/devices/virtual/powercap:/sys/devices/virtual/powercap:ro; then
        energy_ready=1
        use_override=1
        warn "use the override file for every run: docker compose -f docker-compose.yml -f docker-compose.power.yml ..."
      else
        energy_why="RAPL exists on the host but is not readable from a container"
        warn "energy will be n/a: ${energy_why}"
      fi
    else
      energy_why="could not test from a container"
    fi
  fi
elif [ "${#domains[@]}" -gt 0 ] && [ "$skip_container" = 1 ]; then
  energy_why="container check skipped"
  info "container check skipped (--skip-container): not known whether the runner sees the counters"
fi

# ---------------------------------------------------------------- project
echo "Project"
if [ -f .env ]; then ok ".env present"; else info ".env missing: 'make setup' creates it (only the optional HTTP API needs it)"; fi
for d in frameworks orms db; do
  [ -d "$d" ] || fail "run this from the repository: ./${d} not found"
done

# ---------------------------------------------------------------- verdict
echo
if [ "$fails" -gt 0 ]; then
  echo "NOT READY: ${fails} required check(s) failed, ${warns} warning(s)."
elif [ "$energy_ready" = 1 ]; then
  echo "READY, energy included (${warns} warning(s))."
elif [ "$skip_container" = 1 ] && [ "${#domains[@]}" -gt 0 ]; then
  echo "READY for the benchmark; whether the runner can read energy is not known, the container check was skipped (${warns} warning(s))."
else
  echo "READY for the benchmark, energy will be n/a: ${energy_why:-not checked} (${warns} warning(s))."
fi
compose="docker compose"
[ "$use_override" = 1 ] && compose="docker compose -f docker-compose.yml -f docker-compose.power.yml"
cat << EOF

Next:
  make up                       # dashboard on http://localhost:3000
  make bench                    # partial run: only what is new or changed   (make bench-full: everything)
EOF
if [ "$energy_ready" = 1 ]; then
  cat << EOF
  ${compose} --profile bench run --rm --no-deps runner energycheck   # self-test of the energy measurement, host otherwise idle

Energy measurement quality
  Running the load generator on THIS machine makes every energy figure a 'shared_host_estimate':
  the RAPL package counters include Zrk itself. For a hardware measurement of the workload, run
  this machine as the device under test and drive it from a second machine:

    here (the DUT):   export BENCH_AGENT_TOKEN=\$(openssl rand -hex 24)
                      docker compose -f docker-compose.dut.yml up -d
    on machine A:     export BENCH_DUT_HOST=<this machine>  BENCH_DUT_AGENT_URL=http://<this machine>:8100
                      export BENCH_DUT_AGENT_TOKEN=<the same token>  DOCKER_HOST=ssh://user@<this machine>
                      docker compose -f docker-compose.yml -f docker-compose.isolated.yml \\
                          --profile bench run --rm --no-deps runner run -mode full

  See README, "Energy", for the full procedure.
EOF
  [ "$use_override" = 1 ] && echo "  (with the override, 'make bench' needs COMPOSE=\"${compose}\":  make bench COMPOSE=\"${compose}\")"
fi

[ "$fails" -gt 0 ] && exit 1
[ "$require_energy" = 1 ] && [ "$energy_ready" != 1 ] && exit 1
exit 0
