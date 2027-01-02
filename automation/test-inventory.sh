#!/usr/bin/env bash
# Local-only integration test with the actual Ansible -> play.py -> Go protocol.
set -euo pipefail
cd "$(dirname "$0")"
umask 077
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
export CMDB_REPORT_DIR="$work" ANSIBLE_HOME="$work/home" ANSIBLE_REMOTE_TEMP="$work/remote"
python3 -B - <<'PYTHON'
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from unittest.mock import patch

import play

work = Path(os.environ["CMDB_REPORT_DIR"])
callbacks = work / "callbacks"
callbacks.mkdir()
shutil.copy("cmdb_results.py", callbacks)
popen = subprocess.Popen


def local_only(args, **kwargs):
    # Exercise the production materializer, callback and result stream, using
    # an isolated local inventory instead of opening an SSH control socket.
    assert args[0] == "ansible-playbook"
    assert args[-1] == "/opt/cmdb/playbooks/system-inspection.yml"
    args[-1] = str(Path("ansible/playbooks/system-inspection.yml").resolve())
    config = Path(args[2])
    inventory = json.loads(config.read_text())
    hosts = inventory["cmdb_targets"]["hosts"]
    assert list(hosts) == ["host_test_a"]
    hosts["host_test_a"].update(ansible_connection="local", ansible_python_interpreter=sys.executable)
    config.write_text(json.dumps(inventory))
    env = kwargs["env"]
    assert env["ANSIBLE_SSH_USETTY"] == "false"
    env.update(PATH=os.environ["PATH"], PYTHONPATH=os.environ.get("PYTHONPATH", ""),
               ANSIBLE_CALLBACK_PLUGINS=str(callbacks), ANSIBLE_REMOTE_TEMP=str(work / "remote"))
    return popen(args, **kwargs)


job = dict(Operation="security_inspect", Baseline=True, Hosts=["host_test_a"], Input={}, Memory=90, Disk=85, Forks=1)
results = []
with (work / "events").open("w") as stream:
    def emit(**event):
        line = json.dumps(event)
        assert len(line) < 256 * 1024
        assert "Error" not in event, event.get("Error")
        if "Inventory" in event:
            print(line, file=stream)
        else:
            assert "source_version" not in line and "source_rpm" not in line
            if "Result" in event:
                results.append(event["Result"]["State"])

    with patch.object(play.subprocess, "Popen", local_only):
        play.run(work, job, emit)

assert results == ["success"], results
PYTHON
cd ../backend
CMDB_TEST_EVENTS="$work/events" go test -tags=nomsgpack -count=1 -v -run '^TestLocalInspectionEvents$' .
