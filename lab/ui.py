"""Browser acceptance against localhost with synthetic accounts or a standalone demo."""

import os
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

offline = len(sys.argv) > 1
with sync_playwright() as runner:
    browser = runner.chromium.launch(
        executable_path=os.getenv("CHROMIUM"), headless=True
    )
    errors = []
    p = browser.new_page(viewport={"width": 1440, "height": 960}, locale="zh-CN")
    p.set_default_timeout(6000)
    p.on("pageerror", lambda error: errors.append(str(error)))
    p.on(
        "response",
        lambda r: (
            errors.append(str(r.status) + " " + r.url) if r.status >= 400 else None
        ),
    )

    def shot(label):
        if folder := os.getenv("SCREENSHOTS"):
            p.screenshot(path=f"{folder}/{label}.png")

    if offline:
        p.context.set_offline(True)
        p.set_content(Path(sys.argv[1]).read_text(encoding="utf-8"))
    else:
        p.goto("http://127.0.0.1:9361/")
        p.fill("[name=username]", "ops")
        p.fill("[name=password]", os.environ["DJANGO_SUPERUSER_PASSWORD"])
        p.click("button.primary")
    try:
        p.wait_for_selector("tr[data-open]")
        assert p.locator(".stat b").first.inner_text() == "85"
        shot("inventory")
        p.click("button[data-page='2']")
        p.wait_for_selector('button.selected[data-page="2"]')
        p.fill("#query", "10.20.1.11")
        p.wait_for_function("document.querySelector('.stat b').textContent==='8'")
        p.select_option("#kind", "compute.instance")
        p.wait_for_function("document.querySelectorAll('[data-open]').length===2")
        assert (
            "百度智能云" in p.locator("tbody").inner_text()
            and "火山引擎" in p.locator("tbody").inner_text()
        )
        p.locator("tr[data-open]").first.click()
        p.wait_for_selector("dl")
        assert "Ubuntu" in p.locator("dl").inner_text()
        assert "prod-web" in p.locator("#section").inner_text()
        shot("details")
        p.click(".tabs a[href^='#graph']")
        p.wait_for_selector("#wires > path", state="attached")
        shot("relations")
        p.locator("a.node", has_text="集群节点").first.click()
        p.wait_for_selector("a.node", state="visible")
        p.locator("a.node", has_text="所属集群").first.click()
        p.wait_for_selector(".detail h1:text('prod-web')")
        p.click(".tabs a[href^='#changes']")
        p.wait_for_selector("#section p")
        p.click('aside [href="#runs"]')
        p.click("details:first-of-type summary")
        p.wait_for_selector("details[open] tr")
        if not offline:
            p.locator("[data-replay]").last.click()
            p.wait_for_selector(".toast")
            p.goto("http://127.0.0.1:9361/admin/inventory/role/add/")
            assert p.locator("input[name=actions]").count() == 6
            p.goto("http://127.0.0.1:9361/")
        p.click("aside a[href='#access']")
        p.wait_for_selector(".chips")
        p.click("aside a[href='#list']")
        p.click("[data-reset]")
        p.wait_for_function("document.querySelector('.stat b').textContent==='85'")
        for w in (1280, 1024, 820, 390, 340):
            p.set_viewport_size({"width": w, "height": 850})
            assert p.evaluate("document.documentElement.scrollWidth <= innerWidth")
            if w == 390:
                shot("mobile")
        p.click("[data-menu].mobile")
        p.locator("aside .cloud").last.click()
        p.wait_for_function("document.querySelector('.stat b').textContent==='42'")
        assert "火山引擎" in p.locator("tbody").inner_text()
        if not offline:
            p.click("[form=logout]")
            p.wait_for_selector("[name=password]")
        assert not errors, errors
        print(
            "PASS login or offline startup, pagination, search, graph, history, runs, permissions, responsive layouts"
        )
    except Exception:
        print(errors, p.locator("body").inner_text()[:550])
        shot("failed")
        raise
    finally:
        browser.close()
