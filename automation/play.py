"""Single-use Ansible process. This container has no network or credentials."""
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import socket
import threading
import subprocess
import tarfile
import tempfile
import time

BRIDGE = Path("/opt/cmdb/jobs")


def connect():
    while True:
        conn = socket.socket(socket.AF_UNIX)
        try:
            conn.connect(str(BRIDGE / "dispatch"))
            return conn
        except (FileNotFoundError, ConnectionRefusedError):
            conn.close()
            time.sleep(0.5)


def materialize(work, job):
    project = work / "project"
    project.mkdir()
    content = job["Input"]
    if job["Operation"] == "playbook":
        # The API already normalized the archive. Check again at extraction.
        archive = base64.b64decode(job["Archive"], validate=True)
        with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as tar:
            for member in tar:
                if not member.isfile():
                    raise ValueError("unexpected archive member")
                tar.extract(member, project, filter="data")
        play = (project / content["Path"]).resolve()
        if not play.is_relative_to(project) or not play.is_file():
            raise ValueError("entry outside repository")
        return project, play, content["Params"] or {}
    if job["Operation"] in ("inspect", "security_inspect"):
        return project, Path("/opt/cmdb/playbooks/system-inspection.yml"), {
            "collect_packages": job["Operation"] == "security_inspect",
            "collect_baseline": job["Operation"] == "security_inspect" and job.get("Baseline", False),
            "memory_warn_pct": job["Memory"], "disk_warn_pct": job["Disk"]
        }
    if job["Operation"] == "shell":
        # The script is copied verbatim, never interpreted by Jinja or the controller.
        script = work / "task.sh"
        script.write_text(content["Script"], encoding="utf-8")
        task = {"name": "Bash", "ansible.builtin.script": {
            "cmd": str(script), "executable": "/bin/bash"}}
    elif job["Operation"] == "ping":
        task = {"name": "SSH / Python", "ansible.builtin.ping": {}}
    else:
        raise ValueError("unknown operation")
    play = project / "task.yml"
    play.write_text(json.dumps([{"hosts": "cmdb_targets", "gather_facts": False,
                                 "become": False, "tasks": [task]}]))
    return project, play, {}


def run(work, job, emit):
    project, play, params = materialize(work, job)
    inventory = work / "inventory.json"
    hosts = {h: {"ansible_host": h, "ansible_user": "ansible"} for h in job["Hosts"]}
    inventory.write_text(json.dumps({"cmdb_targets": {"hosts": hosts}}))
    variables = work / "vars.json"
    variables.write_text(json.dumps(params, ensure_ascii=False))
    config = work / "ansible.cfg"
    config.write_text("[defaults]\n", encoding="utf-8")
    env = {
        "PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": str(work), "LANG": "C.UTF-8",
        "ANSIBLE_HOME": str(work / "home"), "ANSIBLE_CONFIG": str(config),
        # Managed login keys prohibit interactive terminals (OpenSSH restrict).
        "ANSIBLE_SSH_USETTY": "false",
        "ANSIBLE_SSH_ARGS": "-F /dev/null -o BatchMode=yes -o ControlMaster=no "
                            "-o ControlPath=/opt/cmdb/jobs/%h -o StrictHostKeyChecking=yes",
        "ANSIBLE_CALLBACK_PLUGINS": "/opt/cmdb/callbacks",
        "ANSIBLE_CALLBACKS_ENABLED": "cmdb_results",
        "ANSIBLE_ROLES_PATH": str(project / "roles"),
        "ANSIBLE_COLLECTIONS_PATH": str(project / "collections"),
        "ANSIBLE_NOCOLOR": "1", "PYTHONUNBUFFERED": "1", "CMDB_REPORT_DIR": str(work),
    }
    args = ["ansible-playbook", "-i", str(inventory), "--limit", "cmdb_targets",
            "--forks", str(job["Forks"]), "-e", "@" + str(variables), str(play)]
    with subprocess.Popen(args, cwd=project, env=env, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT) as proc:
        while chunk := proc.stdout.readline(8192):
            emit(Line=chunk.decode(errors="replace").rstrip())
        rc = proc.wait()
    report = work / "results.json"
    if not report.exists() or report.stat().st_size > 8 << 20:
        emit(Error=f"Ansible 未生成执行统计，退出码 {rc}")
        return
    results = json.loads(report.read_bytes())
    for alias in hosts:
        item = results.get(alias)
        if item is None:
            item = {"State": "failed" if rc else "skipped",
                    "Message": f"未执行此主机，Ansible 退出码 {rc}" if rc else "Playbook 未匹配此主机"}
        if job["Operation"] == "inspect" and item["State"] == "success":
            path = work / (alias + ".json")
            if path.exists() and path.stat().st_size < 32768:
                detail = json.loads(path.read_bytes())
                if detail.get("schema") == "cmdb.linux-inspection.v1":
                    s = item["Summary"] = detail["summary"]
                    item["Message"] = f"根分区 {s['root_used_pct']}% · 内存 {s['memory_used_pct']}%"
        if job["Operation"] == "security_inspect" and item["State"] == "success":
            try:
                emit_inventory(work, alias, emit)
            except (OSError, ValueError):
                item = {"State": "failed", "Message": "巡检报告缺失或超过 16 MiB"}
        emit(Host=alias, Result=item)
    emit(Done=True)


def emit_inventory(work, alias, emit):
    path = work / (alias + ".json")
    if path.parent != work or path.is_symlink() or not path.is_file():
        raise ValueError("invalid report")
    with path.open("rb") as stream:
        raw = stream.read((16 << 20) + 1)
    if not raw or len(raw) > 16 << 20:
        raise ValueError("invalid size")
    digest = hashlib.sha256(raw).hexdigest()
    size = 96 * 1024
    for offset in range(0, len(raw), size):
        emit(Host=alias, Inventory={
            "Offset": offset, "Size": len(raw), "Digest": digest,
            "Data": base64.b64encode(raw[offset:offset+size]).decode("ascii"),
        })


def watch_worker(sock):
    # After delivery the only possible next event from the worker is EOF.
    # Bound a stuck controller even when it produces no stdout.
    try:
        sock.recv(1)
    finally:
        os._exit(0)


def greeting(root):
    files = ("system-inspection.yml", "library/cmdb_system_inspection.py")
    bundle = ".".join(hashlib.sha256((root / f).read_bytes()).hexdigest() for f in files)
    return ("native-v2 " + bundle + "\n").encode("ascii")


def main():
    os.umask(0o077)
    with connect() as sock, sock.makefile("rb") as stream:
        if stream.readline(32) != b"CMDB-HELLO\n":
            return
        sock.sendall(greeting(Path("/opt/cmdb/playbooks")))

        def emit(**event):
            sock.sendall(json.dumps(event, ensure_ascii=False).encode() + b"\n")

        for line in stream:
            if not line.strip():
                continue
            threading.Thread(target=watch_worker, args=(sock,), daemon=True).start()
            try:
                with tempfile.TemporaryDirectory() as tmp:
                    run(Path(tmp), json.loads(line), emit)
            except Exception as exc:
                emit(Error="执行环境出错 · " + type(exc).__name__)
            return  # Compose restarts with a clean tmpfs before accepting another project.


if __name__ == "__main__":
    main()
