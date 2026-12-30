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
    click("成本优化")
    click("主机监控")
    expect(page.locator(".opt tbody")).to_contain_text("数据完整", timeout=25000)
    click("历史趋势")
    expect(page.locator(".trend svg")).to_be_visible()
    page.get_by_label("监控指标").select_option("memory")
    click("7 天")
    expect(page.locator(".trend")).to_contain_text("168 / 168")
    assert page.evaluate("document.body.scrollWidth") <= 390
    page.set_viewport_size({"width": 1440, "height": 950})
    page.get_by_text("监控设置",exact=False).first.click()
    with page.expect_response(lambda r:r.url.endswith("/cost/monitor")) as updated:
        page.get_by_role("button",name="立即更新",exact=True).first.click()
    assert updated.value.status == 204
    click("闲置资源")
    expect(page.locator(".opt")).to_contain_text("连续观察")
    click("规格建议与节省追踪")
    expect(page.locator(".advice tbody")).to_contain_text("i-demo-01", timeout=20000)
    click("查看依据")
    page.get_by_placeholder("按合同报价，可留空").fill("500")
    page.get_by_label("处理依据").fill("演示报价")
    with page.expect_response(lambda r:r.url.endswith("/cost/decision")) as saved:
        click("开始处理")
    assert saved.value.status==204
    expect(page.locator(".advice tbody")).to_contain_text("处理中")
    click("查看依据")
    click("恢复待评估")
    expect(page.locator(".advice tbody")).to_contain_text("待处理")
    click("预算与预警")
    click("设置预算")
    page.get_by_label("月预算（元）").fill("2000")
    with page.expect_response(lambda r:r.url.endswith("/cost/budgets") and r.request.method=="PUT") as saved:
        click("保存预算")
    assert saved.value.status == 204
    expect(page.locator(".budget tbody")).to_contain_text("已达预算")
    page.set_viewport_size({"width":390,"height":844})
    assert page.evaluate("document.body.scrollWidth") <= 390
    assert not errors, errors
    browser.close()
