"""Run after npm run build. All browser API responses are local fixtures."""
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

me = dict(name="ops", scopes=[dict(id=1, provider="baidu", name="测试", account="dev", region="bj")],
          permissions={"1": ["asset.read", "security.read", "security.packages.read",
                             "security.inspect.run", "automation.read", "automation.playbook.run",
                             "automation.schedule"]})
host = dict(Name="qa-node", Native="i-1", IP="10.0.0.2", Blocked="", ID="demo", Scope=1, Total=12)
submitted = []
errors = []


def serve(route):
    path = route.request.url.split("localhost/")[1].split("?")[0]
    if not path.startswith("api/v1/"):
        return route.fulfill(path=Path("dist") / (path or "index.html"))
    path = path[7:]
    if path == "security/plans" and route.request.method == "POST":
        submitted.append(route.request.post_data_json)
        return route.fulfill(status=202, json={"id": 1})
    route.fulfill(json={"auth/login": {"token": "test"}, "me/permissions": me,
                        "security/hosts": dict(total=1, items=[host]),
                        "security/hosts/demo/packages": dict(total=1, items=[dict(name="sample", version="1.0", arch="amd64")]),
                        "security/plans/preview": dict(commit="ab"*20, preview="dd"*32, hosts=[host]),
                        "security/plans": dict(plans=[], runs=[dict(ID=4, Scope=1, Total=1, Failed=1, Slot="2026-01-01T00:00:00Z")]),
                        "security/runs/4": dict(total=1, items=[dict(**host, State="failed", Message="主机不可达", Batch="demo")])
                        }.get(path, {"items": []}))


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path="/usr/bin/chromium")
    page = browser.new_page()
    page.set_default_timeout(5000)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("http://localhost/**", serve)
    page.goto("http://localhost/")
    page.fill("[name=username]", "ops")
    page.fill("[name=password]", "local-test-only")
    page.click(".login .primary")
    page.locator("aside").get_by_text("主机巡检").click()

    def click(name):
        page.get_by_role("button", name=name, exact=True).click()

    click("12 个 · 查看")
    expect(page.get_by_text("sample", exact=True)).to_be_visible()
    click("← 返回主机")
    click("按账号巡检与计划")
    click("逐机结果")
    expect(page.get_by_text("主机不可达")).to_be_visible()
    page.get_by_label("标签键").fill("team")
    page.get_by_label("标签值").fill("qa")
    page.get_by_label("执行方式").select_option(label="每天巡检")
    click("预览服务器")
    expect(page.get_by_role("button", name="确认创建每日计划")).to_be_disabled()
    page.get_by_role("checkbox").check()
    page.get_by_label("标签值").fill("qa2")
    expect(page.get_by_role("button", name="预览服务器")).to_be_visible()
    click("预览服务器")
    page.get_by_role("checkbox").check()
    click("确认创建每日计划")
    expect(page.get_by_role("status")).to_contain_text("已创建每日只读巡检计划")
    page.get_by_label("执行方式").select_option(label="立即巡检")
    click("预览服务器")
    click("确认开始只读巡检")
    expect(page.get_by_role("status")).to_contain_text("已提交巡检")
    assert len(submitted) == 2 and submitted[0]["TagValue"] == "qa2"
    assert submitted[0]["IncludeFuture"] and not submitted[1]["IncludeFuture"]
    assert not errors, errors
    browser.close()
    print("Security UI passed")
