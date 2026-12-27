"""Render the four local contract tables as a standalone, searchable HTML file."""

import csv
import json
import sys
from pathlib import Path


def main():
    root = Path(__file__).resolve().parent
    tables = {}
    for name in ("sources", "collection-plan", "response-fields", "field-map"):
        with (root / f"{name}.csv").open(encoding="utf-8", newline="") as stream:
            tables[name] = list(csv.DictReader(stream))
    for source in tables["sources"]:
        if not source["official_url"].startswith(
            ("https://cloud.baidu.com/doc/", "https://docs.volcengine.com/docs/")
        ):
            raise ValueError(f"Unexpected documentation host for {source['source_id']}")
    template = (root / "explorer.html").read_text(encoding="utf-8")
    data = json.dumps(tables, ensure_ascii=False, separators=(",", ":")).replace("<", r"\u003c")
    sys.stdout.buffer.write(template.replace("/*CONTRACT_DATA*/{}", data).encode("utf-8"))


if __name__ == "__main__":
    main()
