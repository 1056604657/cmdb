"""Read-only Linux inspection. Return allowlisted fields, never raw command output."""

import datetime
import os
import platform
import re
import subprocess

from ansible.module_utils.basic import AnsibleModule


def read_numbers(path):
    with open(path, encoding="ascii") as stream:
        return stream.readline().split()


def metrics():
    release = platform.freedesktop_os_release() if hasattr(platform, "freedesktop_os_release") else {}
    if not release:
        # Python 3.9 does not provide freedesktop_os_release.
        with open("/etc/os-release", encoding="utf-8") as stream:
            for line in stream:
                key, _, value = line.strip().partition("=")
                if key in ("ID", "VERSION_ID", "VERSION_CODENAME"):
                    release[key] = value.strip('"')
    memory = {}
    with open("/proc/meminfo", encoding="ascii") as stream:
        for line in stream:
            name, value = line.split(":", 1)
            if name in ("MemAvailable", "MemTotal"):
                memory[name] = int(value.split()[0]) * 1024
    total, available = memory["MemTotal"], memory["MemAvailable"]
    fs = os.statvfs("/")
    used = fs.f_blocks - fs.f_bfree
    return {
        "os_id": release.get("ID", "unknown"),
        "os_version": release.get("VERSION_ID", "unknown"),
        "codename": release.get("VERSION_CODENAME", ""),
        "kernel": platform.release(),
        "architecture": platform.machine(),
        "logical_cpus": os.cpu_count(),
        "uptime_seconds": int(float(read_numbers("/proc/uptime")[0])),
        "load_1_5_15": [float(v) for v in read_numbers("/proc/loadavg")[:3]],
        "memory_total_bytes": total,
        "memory_available_bytes": available,
        "memory_used_pct": round(100 * (total - available) / total, 2),
        "root_total_bytes": fs.f_blocks * fs.f_frsize,
        "root_available_bytes": fs.f_bavail * fs.f_frsize,
        "root_used_pct": round(100 * used / (used + fs.f_bavail), 2),
    }


def kernel_owner(manager, kernel, packages):
    """Only link a kernel image if local package ownership is unambiguous."""
    if not re.fullmatch(r"[a-zA-Z0-9._+~-]+", kernel):
        return None
    image = "/boot/vmlinuz-" + kernel
    if not os.path.isfile(image):
        return None
    if manager == "rpm":
        command = ["/usr/bin/rpm", "-qf", image, "--qf",
                   r"%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n"]
    else:
        command = ["/usr/bin/dpkg-query", "-S", image]
    try:
        result = subprocess.run(command, capture_output=True, check=True, timeout=10,
                                encoding="utf-8", env={"LC_ALL": "C", "PATH": "/usr/bin:/bin"})
        line, = result.stdout.splitlines()
        if manager == "rpm":
            name, version, arch = line.split("\t")
            matches = [p for p in packages if p["name"] == name and p["arch"] == arch
                       and p["version"].split(":")[-1] == version]
        else:
            owner, path = line.split(": ", 1)
            if path != image:
                return None
            matches = [p for p in packages if owner in (p["name"], p["name"] + ":" + p["arch"])]
        if len(matches) == 1:
            return {k: matches[0][k] for k in ("name", "version", "arch")}
    except (OSError, ValueError, subprocess.SubprocessError):
        pass
    return None


def package_inventory():
    # Use the native database. Preserve the package epoch, release and architecture.
    if os.path.isfile("/usr/bin/dpkg-query") and os.path.isfile("/var/lib/dpkg/status"):
        manager = "dpkg"
        command = ["/usr/bin/dpkg-query", "-W",
                   r"-f=${db:Status-Abbrev}\t${Package}\t${Version}\t${Architecture}\t${source:Package}\t${source:Version}\n"]
    elif os.path.isfile("/usr/bin/rpm"):
        manager = "rpm"
        command = ["/usr/bin/rpm", "-qa", "--qf",
                   r"%{EPOCH}\t%{NAME}\t%{VERSION}\t%{ARCH}\t%{RELEASE}\t%{SOURCERPM}\t%{MODULARITYLABEL}\n"]
    else:
        return "unsupported", []
    result = subprocess.run(command, capture_output=True, check=True, timeout=30,
                            encoding="utf-8", env={"LC_ALL": "C", "PATH": "/usr/bin:/bin"})
    packages = []
    for line in result.stdout.splitlines():
        status, name, version, arch, extra, source, *module = line.split("\t")
        if manager == "dpkg":
            if status[1:2] != "i":
                continue
            fields = {"source_name": extra, "source_version": source}
        else:
            fields = {"epoch": status, "release": extra, "source_rpm": source}
            if module and module[0] != "(none)":
                fields["module"] = module[0]
            version += "-" + extra
            if status != "(none)":
                version = status + ":" + version
        packages.append(dict(fields, name=name, version=version, arch=arch))
    return manager, sorted(packages, key=lambda p: (p["name"], p["arch"], p["version"]))


def baseline(os_id):
    """Return only allowlisted states. Never include command output or identities."""
    result = {}
    def record(rule, predicate):
        result[rule] = ("unknown" if predicate is None else
                        "pass" if predicate else "fail")

    def query(argv):
        try:
            return subprocess.run(argv, capture_output=True, check=True, timeout=4,
                                  encoding="utf-8", env={"LC_ALL": "C", "PATH": "/usr/sbin:/usr/bin:/sbin:/bin"}).stdout.strip()
        except (OSError, ValueError, subprocess.SubprocessError):
            return ""

    for rule in ("SSH-01", "SSH-02", "ACC-01", "ACC-02", "FILE-01", "FILE-02",
                 "MAC-01", "MAC-02", "FW-01", "TIME-01", "AUDIT-01"):
        record(rule, None)
    # Only the global effective sshd configuration, not per-user Match contexts.
    config = query(["/usr/sbin/sshd", "-T"])
    for key, rule in (("permitrootlogin", "SSH-01"), ("passwordauthentication", "SSH-02")):
        values = [line.split()[1] for line in config.splitlines()
                  if line.startswith(key + " ") and len(line.split()) == 2]
        if len(values) == 1:
            record(rule, values[0] == "no")
    try:
        with open("/etc/passwd", encoding="utf-8") as f:
            users = [line.strip().split(":") for line in f]
        owners = [r[0] for r in users if int(r[2]) == 0]
        record("ACC-01", owners == ["root"])
    except (OSError, ValueError, IndexError):
        pass
    # Never read password hashes. Ordinary users may not verify empty passwords.
    try:
        files = [os.stat(p, follow_symlinks=False) for p in ("/etc/passwd", "/etc/group")]
        record("FILE-01", all(s.st_uid == 0 and not (s.st_mode & 0o022) for s in files))
        shadow = os.stat("/etc/shadow", follow_symlinks=False)
        ok = shadow.st_uid == 0 and not (shadow.st_mode & 0o137)
        if shadow.st_mode & 0o040:
            import grp
            ok = ok and os_id == "ubuntu" and grp.getgrgid(shadow.st_gid).gr_name == "shadow"
        record("FILE-02", ok)
    except (OSError, KeyError):
        pass
    if os_id == "rocky":
        result["MAC-02"] = "na"
        mode = query(["/usr/sbin/getenforce"])
        if mode in ("Enforcing", "Permissive", "Disabled"):
            record("MAC-01", mode == "Enforcing")
    if os_id == "ubuntu":
        result["MAC-01"] = "na"
        try:
            with open("/sys/module/apparmor/parameters/enabled", encoding="ascii") as f:
                enabled = f.read().strip()
            if enabled == "N":
                record("MAC-02", False)
            elif enabled == "Y":
                with open("/sys/kernel/security/apparmor/profiles", encoding="utf-8") as f:
                    record("MAC-02", bool(f.readline()))
        except (OSError, ValueError):
            pass
    sync = query(["/usr/bin/timedatectl", "show", "-p", "NTPSynchronized", "--value"])
    if sync in ("yes", "no"):
        record("TIME-01", sync == "yes")
    if (query(["/usr/bin/firewall-cmd", "--state"]) == "running" or
            query(["/usr/sbin/ufw", "status"]).startswith("Status: active")):
        record("FW-01", True)
    if (query(["/usr/bin/systemctl", "is-active", "auditd"]) == "active" and
            re.search(r"(?m)^enabled\s+[12]$", query(["/usr/sbin/auditctl", "-s"]))):
        record("AUDIT-01", True)
    return result


def main():
    module = AnsibleModule(
        argument_spec={
            "memory_warn_pct": {"type": "int", "required": True},
            "disk_warn_pct": {"type": "int", "required": True},
            "collect_packages": {"type": "bool", "required": True},
            "collect_baseline": {"type": "bool", "default": False},
        },
        supports_check_mode=True,
    )
    args = module.params
    if platform.system() != "Linux":
        module.fail_json(msg="仅支持 Linux")
    if any(not 1 <= args[k] <= 100 for k in ("memory_warn_pct", "disk_warn_pct")):
        module.fail_json(msg="阈值必须在 1 到 100 之间")
    try:
        data = metrics()
    except (OSError, ValueError, KeyError, IndexError, ZeroDivisionError):
        module.fail_json(msg="无法读取 Linux 内存、根分区或运行指标")
    alerts = []
    if data["root_used_pct"] >= args["disk_warn_pct"]:
        alerts.append("root_usage")
    if data["memory_used_pct"] >= args["memory_warn_pct"]:
        alerts.append("memory_usage")
    packages, manager, state = [], None, "skipped"
    if args["collect_packages"]:
        try:
            manager, packages = package_inventory()
            state = "ok" if packages else "unknown"
        except (OSError, ValueError, subprocess.SubprocessError):
            state = "unknown"
    data.update({
        "health": "warning" if alerts else "ok",
        "alerts": alerts,
        "thresholds": {"root_pct": args["disk_warn_pct"], "memory_pct": args["memory_warn_pct"]},
        "package_status": state,
        "package_manager": manager,
        "package_count": len(packages) if state == "ok" else None,
    })
    report = {
        "schema": "cmdb.linux-inspection.v1",
        "observed_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "summary": data,
    }
    if state == "ok":
        report["schema"] = "cmdb.linux-inspection.v2"
        report["packages"] = packages
        report["kernel_owner"] = kernel_owner(manager, data["kernel"], packages)
    if args["collect_baseline"]:
        report["baseline"] = baseline(data["os_id"])
    module.exit_json(changed=False, report=report)


if __name__ == "__main__":
    main()
