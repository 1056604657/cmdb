"""The same reviewed catalog drives transport, mapping, and UI provenance."""

import csv
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / "model"


def read(file):
    with (ROOT / file).open(encoding="utf-8") as f:
        return list(csv.DictReader(f))


SOURCES = {x["source_id"]: x for x in read("sources.csv")}
FIELDS = read("field-map.csv")
KEYS = {r["source_id"]: r["example_key_path"] for r in read("collection-plan.csv")}


class Incomplete(Exception):
    """Short internal code only. Never persist vendor payloads or HTTP exceptions."""


def require(ok, code="invalid_shape"):
    if not ok:
        raise Incomplete(code)


def get(data, path, default=None):
    if not path:
        return data
    for part in path.split("."):
        if not isinstance(data, dict) or part not in data:
            return default
        data = data[part]
    return data


def root(source):
    key = KEYS[source]
    if "[]" in key:
        return key.split("[]", 1)[0]
    return key.rpartition(".")[0]


class Reader:
    def __init__(self, provider, transport):
        self.provider = provider
        self.fetch = transport
        self.counts = {}
        self.current = ""

    def rows(self, source, **args):
        self.current = source
        meta = SOURCES[source]
        require(meta["provider"] == self.provider, "wrong_provider")
        mode = meta["paging"]
        key = root(source)
        log = self.counts.setdefault(source, {"pages": 0, "records": 0})
        previous = set()
        seen = 0
        total = None
        cursor = {}
        for page in range(1, 10001):
            params = dict(args)
            if mode == "marker/maxKeys":
                params["maxKeys"] = 50
            elif mode == "NextToken/MaxResults":
                params["MaxResults"] = 50
            elif mode == "PageNumber/PageSize":
                params.update(PageNumber=page, PageSize=50)
            elif mode == "pageNo/pageSize":
                params.update(pageNo=page, pageSize=50)
            else:
                require(mode == "single")
            data = self.fetch(source, params | cursor)
            require(
                isinstance(data, dict) and not get(data, "ResponseMetadata.Error"),
                "cloud_error",
            )
            items = get(data, key)
            if mode == "single" and "[]" not in KEYS[source]:
                items = [items]
            require(
                isinstance(items, list) and all(isinstance(x, dict) for x in items),
                "missing_list",
            )
            log["pages"] += 1
            log["records"] += len(items)
            seen += len(items)
            yield from items
            if mode == "single":
                return
            if mode == "marker/maxKeys":
                flags = [data[k] for k in ("isTruncated", "truncated") if k in data]
                require(
                    flags and all(isinstance(f, bool) and f == flags[0] for f in flags),
                    "invalid_marker",
                )
                if not flags[0]:
                    return
                token = data.get("nextMarker")
                cursor = {"marker": token}
            elif mode == "NextToken/MaxResults":
                token = get(data, "Result.NextToken")
                if token in ("", None):
                    count = get(data, "Result.TotalCount")
                    require(count is None or count == seen, "token_count")
                    return
                cursor = {"NextToken": token}
            else:
                bce = mode == "pageNo/pageSize"
                prefix = key.rpartition(".")[0]
                info = get(data, prefix)
                n = info.get("totalCount" if bce else "TotalCount")
                require(
                    type(n) is int and seen <= n and (total is None or total == n),
                    "count_changed",
                )
                total = n
                require(
                    info.get("pageNo" if bce else "PageNumber") == page, "wrong_page"
                )
                if seen == total:
                    return
                require(items, "short_page")
                continue
            require(
                items and isinstance(token, str) and token and token not in previous,
                "invalid_cursor",
            )
            previous.add(token)
        raise Incomplete("page_limit")

    def detail(self, source, expected, **args):
        (data,) = self.rows(source, **args)
        path = KEYS[source].removeprefix(root(source) + ".")
        require(get(data, path) == expected, "detail_mismatch")
        return data
