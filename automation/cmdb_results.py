"""Collect bounded, per-host command output alongside native Ansible stdout."""
import json
import os
from pathlib import Path

from ansible.plugins.callback import CallbackBase


class CallbackModule(CallbackBase):
    CALLBACK_VERSION = 2.0
    CALLBACK_TYPE = "aggregate"
    CALLBACK_NAME = "cmdb_results"
    CALLBACK_NEEDS_ENABLED = True

    def __init__(self):
        super().__init__()
        self.lines = {}

    def record(self, result):
        data = result._result
        if data.get("_ansible_no_log") or result._task.no_log:
            return
        host = result._host.get_name()
        text = self.lines.get(host, "")
        if len(text) > 8192:
            return
        text += result._task.get_name()[:256] + "\n"
        for key in ("stdout", "stderr", "msg", "rc"):
            if key in data:
                text += ("rc=" if key == "rc" else "") + str(data[key])[:8192] + "\n"
        self.lines[host] = text[:8192] + ("\n… 输出已截断" if len(text) > 8192 else "")

    def v2_runner_on_ok(self, result):
        self.record(result)

    def v2_runner_on_failed(self, result, ignore_errors=False):
        self.record(result)

    def v2_runner_on_unreachable(self, result):
        self.record(result)

    def v2_playbook_on_stats(self, stats):
        results = {}
        for host in stats.processed:
            counts = stats.summarize(host)
            failed = counts["failures"] or counts["unreachable"]
            results[host] = {
                "State": "failed" if failed else ("success" if counts["ok"] else "skipped"),
                "Message": "成功 {ok} · 变更 {changed} · 失败 {failures} · 不可达 {unreachable} · 跳过 {skipped}".format(**counts),
                "Output": self.lines.get(host, ""),
            }
        path = Path(os.environ["CMDB_REPORT_DIR"]) / "results.json"
        path.write_text(json.dumps(results, ensure_ascii=False), encoding="utf-8")
