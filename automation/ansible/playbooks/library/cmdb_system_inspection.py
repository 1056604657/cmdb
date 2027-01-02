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


def main():
    module = AnsibleModule(
        argument_spec={
            "memory_warn_pct": {"type": "int", "required": True},
            "disk_warn_pct": {"type": "int", "required": True},
            "collect_packages": {"type": "bool", "required": True},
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
    module.exit_json(changed=False, report=report)


if __name__ == "__main__":
    main()
