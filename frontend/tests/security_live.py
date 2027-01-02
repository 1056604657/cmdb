"""Invoked by TestPlatform with a temporary API and isolated PostgreSQL data."""
import os
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright, expect

origin = os.environ["TEST_SECURITY_ORIGIN"]
assert urlsplit(origin).hostname == "127.0.0.1"


def serve(route):
    if not route.request.url.startswith(origin + "/"):
        route.abort()
        return
    path = urlsplit(route.request.url).path.lstrip("/")
    if path.startswith("api/v1/"):
        route.continue_()
        return
    route.fulfill(path=Path("dist") / (path or "index.html"))


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path="/usr/bin/chromium")
    page = browser.new_page()
    page.set_default_timeout(8000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("response", lambda r: errors.append((r.url, r.status)) if r.status >= 400 else None)
    page.route("**/*", serve)
    page.goto(origin + "/")
    page.fill("[name=username]", "ops")
    page.fill("[name=password]", os.environ["CMDB_BOOTSTRAP"])
    page.click(".login .primary")
    page.locator("aside").get_by_text("主机巡检").click()

    def click(name):
        page.get_by_role("button", name=name, exact=True).click()

    page.get_by_placeholder("搜索主机名、实例 ID 或 IP").fill(os.environ["TEST_SECURITY_NATIVE"])
    click("查询")
    click("3500 个 · 查看")
    page.get_by_placeholder("搜索软件包名称").fill("libtest-1234")
    click("查询")
    expect(page.get_by_text("当前内核镜像所属包")).to_be_visible()
    click("← 返回主机")
    click("按账号巡检与计划")
    page.get_by_label("标签键").fill("team")
    page.get_by_label("标签值").fill("qa")
    page.get_by_label("执行方式").select_option(label="每天巡检")
    click("预览服务器")
    expect(page.get_by_text("同一范围内私网地址重复")).to_have_count(2)
    page.get_by_role("checkbox").check()
    click("确认创建每日计划")
    page.once("dialog", lambda dialog: dialog.accept())
    click("停止计划")
    expect(page.get_by_text("暂无动态计划", exact=False)).to_be_visible()
    page.get_by_role("button", name="逐机结果").first.click()
    expect(page.get_by_text("第 1 页 · 共 500 台", exact=False)).to_be_visible()
    click("下一页")
    expect(page.get_by_text("第 2 页 · 共 500 台", exact=False)).to_be_visible()
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 840})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth + 1"), width
    assert not errors, errors
    browser.close()
