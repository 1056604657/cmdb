#!/usr/bin/env bash
# All inventory entries are temporary aliases of the local test machine.
set -euo pipefail
cd "$(dirname "$0")/.."
python3 -B tests/test_packages.py
umask 077
test_dir="$(mktemp -d)"
trap 'rm -rf -- "$test_dir"' EXIT
export CMDB_REPORT_DIR="$test_dir/reports"
export ANSIBLE_HOME="$test_dir/ansible"
export ANSIBLE_LOCAL_TEMP="$test_dir/local"
export ANSIBLE_REMOTE_TEMP="$test_dir/remote"
export ANSIBLE_NOCOLOR=1
mkdir -p "$CMDB_REPORT_DIR"
cat > "$test_dir/hosts.yml" <<'INVENTORY'
cmdb_targets:
  vars:
    ansible_connection: local
    ansible_python_interpreter: "{{ ansible_playbook_python }}"
  hosts:
    host_test_a:
    host_test_b:
INVENTORY
job=(ansible-playbook -i "$test_dir/hosts.yml" playbooks/system-inspection.yml)
"${job[@]}" --syntax-check
if "${job[@]}" --limit host_test_b -e '{"ansible_user":"root"}' > "$test_dir/identity.log" 2>&1; then
    echo "Expected a remote user override to fail" >&2
    exit 1
fi
grep -q '禁止提权' "$test_dir/identity.log"
"${job[@]}" --check
test ! -e "$CMDB_REPORT_DIR/host_test_a.json"
"${job[@]}"
python3 - <<'PY'
import json, os, pathlib, stat
from datetime import datetime
reports = sorted(pathlib.Path(os.environ["CMDB_REPORT_DIR"]).glob("*.json"))
assert [p.stem for p in reports] == ["host_test_a", "host_test_b"]
for path in reports:
    assert stat.S_IMODE(path.stat().st_mode) == 0o600
    data = json.loads(path.read_text())
    assert data["schema"] == "cmdb.linux-inspection.v1"
    assert datetime.fromisoformat(data["observed_at"]).tzinfo
    summary = data["summary"]
    assert summary["package_status"] == "skipped" and "packages" not in data
    assert summary["thresholds"] == {"memory_pct": 90, "root_pct": 85}
    assert 0 <= summary["root_used_pct"] <= 100
    assert 0 <= summary["memory_used_pct"] <= 100
    assert summary["uptime_seconds"] >= 0 and len(summary["load_1_5_15"]) == 3
PY
"${job[@]}" --limit host_test_a -e '{"collect_packages":true,"disk_warn_pct":1}'
python3 - <<'PY'
import json, os, pathlib
reports = pathlib.Path(os.environ["CMDB_REPORT_DIR"])
data = json.loads((reports/"host_test_a.json").read_text())
s = data["summary"]
assert s["thresholds"]["root_pct"] == 1
assert ("root_usage" in s["alerts"]) == (s["root_used_pct"] >= 1)
if s["package_status"] == "ok":
    assert s["package_count"] == len(data["packages"]) > 0
    assert data["schema"] == "cmdb.linux-inspection.v2"
    assert all(set(p) >= {"name", "version", "arch"} for p in data["packages"])
else:
    assert s["package_status"] == "unknown" and s["package_count"] is None
    assert "packages" not in data
print("Package result:", s["package_status"], s["package_count"])
assert "packages" not in json.loads((reports/"host_test_b.json").read_text())
PY
if "${job[@]}" --limit host_test_b -e '{"memory_warn_pct":101}' > "$test_dir/invalid.log" 2>&1; then
    echo "Expected invalid threshold to fail" >&2
    exit 1
fi
grep -q '阈值必须在' "$test_dir/invalid.log"
echo 'Local inspection smoke test passed'
