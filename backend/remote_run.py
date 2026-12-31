"""Run one reviewed batch item on the managed Linux host, never on the controller."""
import base64
import json
import os
import selectors
import signal
import subprocess
import sys
import time

limit = 8192
deadline = time.monotonic() + 65
result = bytearray()


def run(argv, script=None):
    """Drain both streams while retaining only the first 8 KiB per host."""
    data = script.encode() if script is not None else None
    with subprocess.Popen(
        argv,
        stdin=subprocess.PIPE if data else subprocess.DEVNULL,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    ) as proc, selectors.DefaultSelector() as selector:
        selector.register(proc.stdout, selectors.EVENT_READ)
        if data:
            selector.register(proc.stdin, selectors.EVENT_WRITE)
        try:
            while selector.get_map():
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise subprocess.TimeoutExpired(argv, 65)
                for key, _ in selector.select(remaining):
                    if key.fileobj == proc.stdin:
                        try:
                            data = data[os.write(key.fd, data[:4096]):]
                        except BrokenPipeError:
                            data = b""
                        if not data:
                            selector.unregister(key.fileobj)
                            key.fileobj.close()
                    else:
                        part = os.read(key.fd, 8192)
                        result.extend(part[:max(0, limit + 1 - len(result))])
                        if not part:
                            selector.unregister(key.fileobj)
            return proc.wait(timeout=max(0, deadline - time.monotonic()))
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            raise


def main():
    job = json.loads(base64.b64decode(sys.stdin.buffer.read()))
    timed_out = False
    step = 1
    try:
        if job.get("Script"):
            bash = ["/bin/bash", "--noprofile", "--norc"]
            rc = run(bash + ["-n", "-s"], job["Script"])
            if not rc:
                rc = run(bash + ["-s"], job["Script"])
        else:
            for step, argv in enumerate(job["Commands"], 1):
                result.extend(("--- #%d ---\n" % step).encode())
                rc = run(argv)
                if rc:
                    break
    except subprocess.TimeoutExpired:
        timed_out = True
        rc = 124
    except OSError as err:
        result.extend(str(err).encode())
        rc = 126
    print(base64.b64encode(json.dumps(dict(
        rc=rc, step=step, timeout=timed_out,
        truncated=len(result) > limit,
        output=result[:limit].decode("utf-8", "replace")
    )).encode()).decode())


if __name__ == "__main__":
    main()
