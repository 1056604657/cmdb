"""Run after npm run build. Simulate a delayed cloud request and recovery."""
from datetime import datetime, timedelta, timezone
from pathlib import Path
from playwright.sync_api import sync_playwright, expect


def stamp(seconds=0):
    return (datetime.now(timezone.utc) - timedelta(seconds=seconds)).isoformat()


run = dict(batch=72, scope=1, started=stamp(210), status="running", heartbeat=stamp(),
           progress=dict(stage="采集云资源", product="云盘", api="查询磁盘列表", page=2,
                         requests=4, pages=3, records=52, updated=stamp(140),
                         recent=[dict(at=stamp(150), key="BCC")]),
           results={"BCC": dict(status="ok", label="云服务器", count=8)})
me = dict(name="ops", scopes=[dict(id=1, provider="baidu", name="测试", account="dev", region="bj")],
          permissions={"1": ["asset.read", "coverage.read", "cloud.sync.run"]})


def serve(route):
    path = route.request.url.split("localhost/")[1].split("?")[0]
    if not path.startswith("api/v1/"):
        return route.fulfill(path=Path("dist") / (path or "index.html"))
    route.fulfill(json={"auth/login": {"token": "test"}, "me/permissions": me,
                        "runs": {"items": [run]}}.get(path[7:], {"items": []}))


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path="/usr/bin/chromium")
    page = browser.new_page()
    page.route("http://localhost/**", serve)
    page.goto("http://localhost/")
    page.fill("[name=username]", "ops")
    page.fill("[name=password]", "local-test-only")
    page.click(".login .primary")
    page.locator("aside").get_by_text("采集管理").click()
    page.get_by_text("查看进度", exact=True).click()
    dialog = page.locator("dialog[open]")
    expect(dialog).to_contain_text("查询磁盘列表 · 第 2 页")
    expect(dialog).to_contain_text("超过 2 分钟没有新进展")
    expect(dialog).to_contain_text("已读取 8 条")
    run["heartbeat"] = stamp(90)
    expect(dialog).to_contain_text("没有收到 Worker 心跳", timeout=10000)
    run.update(status="complete", finished=stamp())
    run["progress"].update(stage="发布完成", product="", api="", updated=stamp())
    expect(dialog).to_contain_text("发布完成", timeout=10000)
    expect(dialog).not_to_contain_text("没有收到 Worker 心跳")
    browser.close()
