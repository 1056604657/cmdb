"""Run against the frontend Vite dev server. No backend or credentials needed."""
import os

from playwright.sync_api import sync_playwright, expect

scopes = [
    dict(id=i, provider=p, account="prod", name="生产", region=r)
    for i, p, r in [(1, "baidu", "bj"), (2, "baidu", "gz"), (3, "volcengine", "cn-beijing")]
]
config = dict(users=[dict(Name="ops")], scopes=scopes, actions=["asset.read"],
              policy=dict(Version=1, Roles={"运维": ["asset.read"]}, Grants=[], Groups={"团队": []}))


def save(route):
    config["policy"] = route.request.post_data_json
    route.fulfill(status=204)


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium"))
    page = browser.new_page()
    page.set_default_timeout(5000)
    page.route("**/api/v1/iam", lambda r: r.fulfill(json=config))
    page.route("**/api/v1/iam/policy", save)
    page.goto(os.getenv("CMDB_UI_URL", "http://127.0.0.1:5173").rstrip("/") + "/tests/grants.html")
    page.get_by_text("账号授权", exact=True).click()
    field = page.get_by_label
    account = field("云账号", exact=True)
    region = field("授权地域")
    add = page.get_by_role("button", name="添加授权")
    field("授权对象").select_option("ops")
    field("角色", exact=True).select_option("运维")
    expect(add).to_be_disabled()
    account.select_option("baidu/prod")
    region.select_option("2")
    add.click()
    account.select_option(label="全部云账号")
    expect(region).to_be_disabled()
    expect(region).to_have_value("0")
    add.click()
    expect(page.get_by_role("status")).to_contain_text("跳过已有 1 条")
    add.click()
    expect(page.locator(".entry")).to_have_count(3)
    field("对象类型").select_option("用户组")
    field("授权对象").select_option("团队")
    field("拒绝").check()
    field("截止时间").fill("2099-01-01T00:00")
    add.click()
    page.get_by_text("保存角色与授权", exact=True).click()
    expect(page.get_by_role("status")).to_have_text("修改已保存")
    grants = config["policy"]["Grants"]
    assert [g["Scope"] for g in grants] == [2, 1, 3, 1, 2, 3]
    assert all(g["User"] == "ops" and not g["Deny"] for g in grants[:3])
    assert all(g["Group"] == "团队" and g["Deny"] and g["Expires"] for g in grants[3:])
    browser.close()
