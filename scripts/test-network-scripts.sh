#!/usr/bin/env bash
# Static and unit checks for the local/network execution scripts. No Docker is needed.
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "shell syntax ..."
for f in scripts/*.sh single_run.sh; do bash -n "$f"; done

echo "python syntax ..."
python3 -m py_compile scripts/run_config.py scripts/native_bench.py scripts/merge_bench.py

echo "compose YAML ..."
python3 - <<'PY'
import yaml
for path in ("docker-compose.yml", "docker-compose.dut.yml", "docker-compose.isolated.yml",
             "docker-compose.power.yml", "docker-compose.coordinator.yml"):
    with open(path, encoding="utf-8") as f:
        doc = yaml.safe_load(f)
    assert isinstance(doc, dict) and "services" in doc, path
    print("  ok", path)
coord = yaml.safe_load(open("docker-compose.coordinator.yml", encoding="utf-8"))
svc = coord["services"]["coordinator"]
assert svc["command"] == ["coordinate"]
assert any("8090" in str(p) for p in svc["ports"]), svc["ports"]
assert "BENCH_API_TOKEN" in svc["environment"]
print("  ok coordinator service shape")
PY

echo "run_config.py ..."
python3 - <<'PY'
import json, subprocess, sys, tempfile, os

SCRIPT = os.path.abspath("scripts/run_config.py")

def run(args, cwd=None):
    out = subprocess.check_output([sys.executable, SCRIPT, *args], cwd=cwd, text=True)
    return json.loads(out)

cfg = run(["partial", "threads=4", "rounds=1", "connections=[128,256]"])
assert cfg == {"mode": "partial", "threads": 4, "rounds": 1, "connections": [128, 256]}, cfg
cfg = run(["full"])
assert cfg == {"mode": "full"}, cfg

root = tempfile.mkdtemp()
os.makedirs(os.path.join(root, "frameworks", "go", "breeze"))
cfg = run(["single", "frameworks/go/breeze"], cwd=root)
assert cfg["mode"] == "partial" and cfg["suites"] == ["framework"] and cfg["frameworks"] == ["go-breeze"], cfg
assert cfg["inherit_settings"] is True, cfg

root2 = tempfile.mkdtemp()
os.makedirs(os.path.join(root2, "orms", "go", "gorm"))
cfg = run(["single", "orms/go/gorm"], cwd=root2)
assert cfg["suites"] == ["orm"] and cfg["orms"] == ["go-gorm"] and cfg["inherit_settings"] is True, cfg

try:
    run(["single", "nope"], cwd=root)
except subprocess.CalledProcessError:
    pass
else:
    raise SystemExit("an invalid target must fail")
print("  ok run_config.py")
PY

echo "network script surface ..."
grep -q '/api/v1/dut/register' scripts/bench-network.sh
grep -q '/api/v1/runs' scripts/bench-network.sh
grep -q '/api/v1/results' scripts/bench-network.sh
grep -q 'docker-compose.dut.yml' scripts/dut-up.sh
echo "  ok endpoints referenced"

echo "coordinator command ..."
export PATH="/home/z/my-project/go/go/bin:$PATH"
go -C engine run ./cmd/benchd help 2>/dev/null | grep -q 'benchd coordinate'
echo "  ok benchd coordinate documented"

echo "all script checks passed"
