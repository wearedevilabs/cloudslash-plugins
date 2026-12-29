#!/usr/bin/env bash
# Runs every example script plugin under examples/ against synthetic offline
# fixtures and validates output JSON against the runtime/script contract.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# Create a deterministic synthetic stale file (>5 MB, 120 days old) for stale-files.
STALE_ROOT="$TMP_DIR/stale-root"
mkdir -p "$STALE_ROOT"
python3 - "$STALE_ROOT/old-backup.bin" <<'PY'
import os, sys, time
path = sys.argv[1]
with open(path, "wb") as fh:
    fh.truncate(5_500_000)
old = time.time() - 120 * 86400
os.utime(path, (old, old))
PY

run_and_validate() {
  local name="$1"
  shift
  local ex_dir="$ROOT_DIR/examples/$name"
  local script="$ex_dir/scan.py"
  local manifest="$ex_dir/manifest.yaml"

  if [ ! -f "$manifest" ]; then
    echo "FAIL [$name]: missing manifest.yaml" >&2
    exit 1
  fi
  if [ ! -x "$script" ]; then
    echo "FAIL [$name]: scan.py is not executable" >&2
    exit 1
  fi

  local out_file="$TMP_DIR/${name}.json"
  if ! env "$@" python3 "$script" >"$out_file"; then
    echo "FAIL [$name]: scan.py exited non-zero" >&2
    exit 1
  fi

  python3 - "$name" "$manifest" "$out_file" <<'PY'
import json, sys

name = sys.argv[1]
manifest_path = sys.argv[2]
out_path = sys.argv[3]
with open(out_path, "r", encoding="utf-8") as fh:
    raw = fh.read()

try:
    data = json.loads(raw)
except json.JSONDecodeError as exc:
    print(f"FAIL [{name}]: invalid JSON output: {exc}", file=sys.stderr)
    sys.exit(1)

if not isinstance(data, dict):
    print(f"FAIL [{name}]: top-level JSON must be an object", file=sys.stderr)
    sys.exit(1)

for key in ("provider", "account"):
    val = data.get(key)
    if not isinstance(val, str) or not val.strip():
        print(f"FAIL [{name}]: '{key}' must be a non-empty string", file=sys.stderr)
        sys.exit(1)

resources = data.get("resources")
if not isinstance(resources, list):
    print(f"FAIL [{name}]: 'resources' must be a list", file=sys.stderr)
    sys.exit(1)
if len(resources) == 0:
    print(f"FAIL [{name}]: fixture produced 0 resources", file=sys.stderr)
    sys.exit(1)

for idx, res in enumerate(resources):
    if not isinstance(res, dict):
        print(f"FAIL [{name}]: resources[{idx}] must be an object", file=sys.stderr)
        sys.exit(1)
    for req in ("id", "type"):
        val = res.get(req)
        if not isinstance(val, str) or not val.strip():
            print(f"FAIL [{name}]: resources[{idx}].{req} must be a non-empty string", file=sys.stderr)
            sys.exit(1)
    if "cost_monthly" in res:
        cost = res["cost_monthly"]
        if isinstance(cost, bool) or not isinstance(cost, (int, float)) or cost < 0:
            print(f"FAIL [{name}]: resources[{idx}].cost_monthly must be a non-negative number", file=sys.stderr)
            sys.exit(1)
    if "tags" in res and not isinstance(res["tags"], dict):
        print(f"FAIL [{name}]: resources[{idx}].tags must be an object", file=sys.stderr)
        sys.exit(1)
    if "properties" in res and not isinstance(res["properties"], dict):
        print(f"FAIL [{name}]: resources[{idx}].properties must be an object", file=sys.stderr)
        sys.exit(1)
    if "is_waste" in res and not isinstance(res["is_waste"], bool):
        print(f"FAIL [{name}]: resources[{idx}].is_waste must be a boolean", file=sys.stderr)
        sys.exit(1)
    if "waste_reason" in res and not isinstance(res["waste_reason"], str):
        print(f"FAIL [{name}]: resources[{idx}].waste_reason must be a string", file=sys.stderr)
        sys.exit(1)
    if "risk_score" in res:
        rs = res["risk_score"]
        if isinstance(rs, bool) or not isinstance(rs, int) or rs < 0 or rs > 100:
            print(f"FAIL [{name}]: resources[{idx}].risk_score must be an integer 0..100", file=sys.stderr)
            sys.exit(1)
    if "suggested_action" in res and not isinstance(res["suggested_action"], str):
        print(f"FAIL [{name}]: resources[{idx}].suggested_action must be a string", file=sys.stderr)
        sys.exit(1)
    if "projected_savings_usd" in res:
        ps = res["projected_savings_usd"]
        if isinstance(ps, bool) or not isinstance(ps, (int, float)) or ps < 0:
            print(f"FAIL [{name}]: resources[{idx}].projected_savings_usd must be a non-negative number", file=sys.stderr)
            sys.exit(1)

findings = data.get("findings")
if findings is not None:
    if not isinstance(findings, list):
        print(f"FAIL [{name}]: 'findings' must be a list", file=sys.stderr)
        sys.exit(1)
    for idx, f in enumerate(findings):
        if not isinstance(f, dict) or (not f.get("resource_id") and not f.get("crn")):
            print(f"FAIL [{name}]: findings[{idx}] must specify resource_id or crn", file=sys.stderr)
            sys.exit(1)

waste_count = sum(1 for r in resources if r.get("is_waste") is True) + sum(
    1 for f in (findings or []) if f.get("is_waste") is True
)
if name in ("saas-seats-csv", "idle-gpus", "stale-files") and waste_count == 0:
    print(f"FAIL [{name}]: expected at least one waste finding", file=sys.stderr)
    sys.exit(1)

# Basic manifest sanity check using stdlib only (no PyYAML required).
with open(manifest_path, "r", encoding="utf-8") as fh:
    text = fh.read()
for field in ("name:", "version:", "description:", "provider:", "capabilities:"):
    if field not in text:
        print(f"FAIL [{name}]: manifest.yaml missing '{field}'", file=sys.stderr)
        sys.exit(1)

print(f"PASS [{name}]: provider={data['provider']} account={data['account']} resources={len(resources)} waste={waste_count}")
PY
}

run_and_validate "openai-usage" \
  "CLOUDSLASH_FIXTURE_PATH=$ROOT_DIR/examples/openai-usage/fixture.json"

run_and_validate "anthropic-usage" \
  "CLOUDSLASH_FIXTURE_PATH=$ROOT_DIR/examples/anthropic-usage/fixture.json"

run_and_validate "github-actions" \
  "CLOUDSLASH_FIXTURE_PATH=$ROOT_DIR/examples/github-actions/fixture.json"

run_and_validate "saas-seats-csv" \
  "CLOUDSLASH_CSV_PATH=$ROOT_DIR/examples/saas-seats-csv/fixture.csv" \
  "CLOUDSLASH_AS_OF=2026-12-01" \
  "CLOUDSLASH_INACTIVE_DAYS=30"

run_and_validate "idle-gpus" \
  "CLOUDSLASH_FIXTURE_PATH=$ROOT_DIR/examples/idle-gpus/fixture.json"

# Also check idle-gpus respects optional CLOUDSLASH_GPU_HOURLY_COST and defaults to 0.
python3 - "$ROOT_DIR/examples/idle-gpus/scan.py" "$ROOT_DIR/examples/idle-gpus/fixture.json" <<'PY'
import json, os, subprocess, sys
script, fixture = sys.argv[1], sys.argv[2]

env0 = {**os.environ, "CLOUDSLASH_FIXTURE_PATH": fixture}
env0.pop("CLOUDSLASH_GPU_HOURLY_COST", None)
out0 = json.loads(subprocess.check_output(["python3", script], env=env0, text=True))
assert all(r["cost_monthly"] == 0 for r in out0["resources"]), "expected cost_monthly == 0 when hourly cost unset"

env1 = {**env0, "CLOUDSLASH_GPU_HOURLY_COST": "2.5"}
out1 = json.loads(subprocess.check_output(["python3", script], env=env1, text=True))
assert all(r["cost_monthly"] == 1825.0 for r in out1["resources"]), "expected cost_monthly == 1825.0 when hourly cost is 2.5"
print("PASS [idle-gpus cost check]: unset=0, $2.50/hr=$1825.00/mo")
PY

run_and_validate "stale-files" \
  "CLOUDSLASH_ROOT=$STALE_ROOT"

echo "All examples passed schema validation."
