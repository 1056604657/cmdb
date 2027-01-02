#!/usr/bin/env bash
# Local-only integration test with the actual Ansible -> play.py -> Go protocol.
set -euo pipefail
cd "$(dirname "$0")"
umask 077
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
export CMDB_REPORT_DIR="$work" ANSIBLE_HOME="$work/home" ANSIBLE_REMOTE_TEMP="$work/remote"
printf '[cmdb_targets]\nhost_test_a ansible_connection=local\n' > "$work/hosts"
ansible-playbook -i "$work/hosts" ansible/playbooks/system-inspection.yml -e '{"collect_packages":true}' > "$work/log"
python3 -B - <<'PY'
import json, os, pathlib
from play import emit_inventory
work = pathlib.Path(os.environ["CMDB_REPORT_DIR"])
with (work / "events").open("w") as stream:
    def emit(**event):
        line = json.dumps(event)
        assert len(line) < 256 * 1024
        print(line, file=stream)
    emit_inventory(work, "host_test_a", emit)
PY
cd ../backend
CMDB_TEST_EVENTS="$work/events" go test -tags=nomsgpack -count=1 -v -run '^TestLocalInspectionEvents$' .
