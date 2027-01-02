#!/usr/bin/python3 -I
"""Restricted host-side OS update helper. No shell, arbitrary options or repository changes."""
import base64
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import sys
import time

CONFIG = Path("/etc/cmdb-patch.json")
STATE = Path("/var/lib/cmdb-patch")


class Blocked(Exception):
    pass


def require(condition, reason):
    if not condition:
        raise Blocked(reason)


def authorize(envelope, config):
    if set(envelope) == {"Check"}:
        payload, apply = envelope["Check"], False
    else:
        require(set(envelope) == {"Data", "Signature"}, "signature")
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
        try:
            data = base64.b64decode(envelope["Data"], validate=True)
            sig = base64.b64decode(envelope["Signature"], validate=True)
            Ed25519PublicKey.from_public_bytes(bytes.fromhex(config["public_key"])).verify(sig, data)
            payload = json.loads(data)
        except Exception:
            raise Blocked("signature")
        apply = True
        require(config.get("enable_apply") is True, "unsupported")
        require(time.time() < payload["Deadline"] <= time.time()+65, "expired")
        require(re.fullmatch("[a-f0-9]{64}", payload["Hash"]), "signature")
    require(payload["Alias"] == config["alias"] and payload["Kernel"] == platform.release(), "identity")
    require(1 <= len(payload["Changes"]) <= 250, "transaction")
    seen = set()
    for row in payload["Changes"]:
        key = row["Name"], row["Arch"]
        require(key not in seen and re.fullmatch("[A-Za-z0-9][A-Za-z0-9+._-]*", key[0])
                and re.fullmatch("[A-Za-z0-9_]+", key[1]), "package")
        require(not key[0].startswith(("kernel", "linux-image", "linux-headers", "linux-modules",
                                       "linux-generic", "linux-firmware")), "unsupported")
        seen.add(key)
    return payload, apply


def approve(payload, changes, apply):
    if not apply:
        return
    require(changes == payload["Changes"], "drift")
    require(time.time() < payload["Deadline"], "expired")
    try:
        with (STATE / payload["Hash"]).open("x") as used:
            used.write(str(payload["Deadline"]))
            used.flush()
            os.fsync(used.fileno())
    except FileExistsError:
        raise Blocked("replay")


def debian(payload, config, apply):
    import apt
    import apt_pkg
    # Only use locally cached signed metadata. No apt update or source mutation.
    apt_pkg.init()
    apt_pkg.config.set("APT::Install-Recommends", "false")
    apt_pkg.config.set("APT::Get::AllowUnauthenticated", "false")
    apt_pkg.config.set("Dpkg::Options::", "--force-confold")
    if apply:
        with apt_pkg.SystemLock():
            return debian_transaction(payload, config, True)
    return debian_transaction(payload, config, False)


def debian_transaction(payload, config, apply):
    import apt
    import apt_pkg
    cache = apt.Cache(memonly=True)
    require(not cache.broken_count and not cache.get_changes(), "transaction")
    rows = []
    requested = set()
    for x in payload["Changes"]:
        arch = x["Arch"]
        name = x["Name"] if arch == "all" else x["Name"] + ":" + arch
        require(name in cache, "package")
        pkg = cache[name]
        require(pkg.is_installed and pkg.installed.version == x["Current"]
                and pkg.installed.architecture == arch, "drift")
        require(pkg._pkg.selected_state != apt_pkg.SELSTATE_HOLD, "locked")
        version = pkg.candidate
        require(version and version.architecture == arch and pkg.is_upgradable and
                apt_pkg.version_compare(version.version, x["Required"]) >= 0, "package")
        origins = [o for o in version.origins if o.site]
        require(origins and all(o.trusted and o.origin == "Ubuntu" and
                o.site in config["repos"] for o in origins), "untrusted")
        checksum = version.record.get("SHA256", "")
        require(re.fullmatch("[a-f0-9]{64}", checksum), "untrusted")
        pkg.mark_upgrade()
        requested.add((pkg.name, version.version, arch))
        rows.append(dict(x, Candidate=version.version, Repo=origins[0].site, SHA256=checksum))
    planned = cache.get_changes()
    require(not cache.broken_count and len(planned) == len(rows) and
            all(pkg.marked_upgrade and not pkg.marked_delete and
                (pkg.name, pkg.candidate.version, pkg.candidate.architecture) in requested
                for pkg in planned), "transaction")
    require(shutil.disk_usage("/var").free > cache.required_download +
            max(0, cache.required_space) + 512 * 1024**2, "storage")
    if apply:
        approve(payload, rows, True)
        require(cache.commit(allow_unauthenticated=False), "failed")
    return rows


def rocky(payload, config, apply):
    import dnf
    import hawkey
    with dnf.Base() as base:
        base.conf.cacheonly = True
        base.conf.install_weak_deps = False
        base.conf.assumeyes = False
        base.read_all_repos()
        for repo in list(base.repos.iter_enabled()):
            if repo.id not in config["repos"]:
                repo.disable()
            else:
                require(repo.gpgcheck, "untrusted")
        base.fill_sack()
        rows = []
        requested, previous = set(), set()
        for x in payload["Changes"]:
            q = base.sack.query().filter(name=x["Name"], arch=x["Arch"])
            old = list(q.installed())
            require(len(old) == 1 and old[0].evr.removeprefix("0:") ==
                    x["Current"].removeprefix("0:"), "drift")
            choices = list(q.available().upgrades().latest())
            require(len(choices) == 1, "package")
            pkg = choices[0]
            require(pkg.reponame in config["repos"] and pkg.chksum and
                    hawkey.chksum_name(pkg.chksum[0]) == "sha256", "untrusted")
            base.package_upgrade(pkg)
            requested.add(str(pkg))
            previous.add(str(old[0]))
            rows.append(dict(x, Candidate=pkg.evr, Repo=pkg.reponame, SHA256=pkg.chksum[1].hex()))
        base.resolve(allow_erasing=False)
        install = list(base.transaction.install_set)
        require({str(p) for p in install} == requested and
                {str(p) for p in base.transaction.remove_set} == previous, "transaction")
        require(shutil.disk_usage("/var").free > sum(p.downloadsize+p.installsize for p in install)
                + 512*1024**2, "storage")
        if apply:
            require(rows == payload["Changes"], "drift")
            base.download_packages(install)
            for pkg in install:
                require(base.package_signature_check(pkg)[0] == 0, "untrusted")
            approve(payload, rows, True)
            base.do_transaction()
        return rows


def run():
    os.environ.clear()
    os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LANG="C", HOME="/root",
                      DEBIAN_FRONTEND="noninteractive", NEEDRESTART_MODE="l")
    os.umask(0o077)
    os.chdir("/")
    require(os.geteuid() == 0 and len(sys.argv) == 1, "identity")
    for p in (STATE, CONFIG):
        require(not p.is_symlink() and p.stat().st_uid == 0 and not p.stat().st_mode & 0o022, "identity")
    config = json.loads(CONFIG.read_text())
    raw = sys.stdin.buffer.readline(1048577)
    require(len(raw) <= 1048576, "transaction")
    payload, apply = authorize(json.loads(raw), config)
    require(payload["Helper"] == hashlib.sha256(Path(__file__).read_bytes()).hexdigest(), "identity")
    system = {}
    for line in Path("/etc/os-release").read_text().splitlines():
        k, _, v = line.partition("=")
        system[k] = v.strip('"')
    require(system["VERSION_ID"] == payload["Version"], "drift")
    with (STATE/"transaction.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if system["ID"] == "ubuntu" and payload["Manager"] == "dpkg":
            return debian(payload, config, apply)
        if system["ID"] == "rocky" and payload["Manager"] == "rpm":
            return rocky(payload, config, apply)
    raise Blocked("unsupported")


if __name__ == "__main__":
    output = os.dup(1)
    with open(os.devnull, "w") as sink:
        os.dup2(sink.fileno(), 1)
        os.dup2(sink.fileno(), 2)
        try:
            result = {"Changes": run()}
        except Blocked as exc:
            result = {"Error": str(exc)}
        except Exception:
            result = {"Error": "failed"}
    with os.fdopen(output, "w") as pipe:
        print(json.dumps(result), file=pipe)
