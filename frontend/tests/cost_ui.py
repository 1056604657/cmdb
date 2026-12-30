"""Run against a disposable demo with the managed billing simulation enabled."""
import os
from playwright.sync_api import sync_playwright, expect

with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium"))
    page = browser.new_page(viewport={"width": 1440, "height": 950})
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("response", lambda r: errors.append(r.url) if r.status >= 400 else None)
    page.goto(os.getenv("CMDB_UI_URL", "http://127.0.0.1:5173/"))
    page.fill("[name=username]", "ops")
    page.fill("[name=password]", os.environ["CMDB_BOOTSTRAP"])
    page.click(".login .primary")

    def click(label):
        page.get_by_role("button", name=label, exact=True).first.click()

    click("成本中心")
    expect(page.locator(".chart button")).to_have_count(12)
    expect(page.locator(".cards").first).not_to_contain_text("待核对", timeout=30000)
    assert page.locator(".positive div").first.bounding_box()["width"] > 5
    click("标签")
    for tag in ("env=prod", "service=api"):
        with page.expect_response(lambda r: "/cost?" in r.url and "tag=" in r.url):
            page.get_by_label("添加资源标签").select_option(label=tag)
    click("月度明细")
    expect(page.locator(".cost tbody")).to_contain_text("i-demo-01")
    with page.expect_download() as download:
        click("导出 Excel")
    assert download.value.suggested_filename.endswith(".xlsx")
    click("查看资产")
    click("返回 成本中心")
    expect(page.locator(".cost tbody")).to_contain_text("i-demo-01")
    expect(page.locator(".chip")).to_have_count(2)
    click("增减分析")
    expect(page.locator(".bar").first).to_be_visible()
    click("费用总览")
    click("重置")
    with page.expect_response(lambda r: "/cost?" in r.url and "metric=share" in r.url):
        page.get_by_label("费用口径").select_option("share")
    page.set_viewport_size({"width": 390, "height": 844})
    assert page.evaluate("document.body.scrollWidth") <= 390
    page.get_by_text("账单同步", exact=False).first.click()
    with page.expect_response(lambda r: r.url.endswith("/cost/sync")) as sync:
        click("重新采集")
    assert sync.value.status == 204
    assert not errors, errors
    browser.close()
