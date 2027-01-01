"""Exercise live demo navigation under delayed and failed responses."""
import os

from playwright.sync_api import sync_playwright


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium"))
    page = browser.new_page(viewport={"width": 1440, "height": 950})
    page.set_default_timeout(10000)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto(os.getenv("CMDB_UI_URL", "http://127.0.0.1:5173/"))
    page.fill("[name=username]", "ops")
    page.fill("[name=password]", os.environ["CMDB_BOOTSTRAP"])
    page.click(".login .primary")
    page.wait_for_selector("tr[data-open]")
    page.evaluate("""() => {
        const fetch = window.fetch;
        window.calls = [];
        window.titles = [];
        window.fetch = async (url, init) => {
            const path = url.split('?')[0].split('/').pop();
            calls.push(path);
            if (window.failNext && path === 'relations') {
                window.failNext = false;
                return new Response('', {status: 503});
            }
            await new Promise(resolve => setTimeout(resolve, 200));
            return fetch(url, init);
        };
        new MutationObserver(() => {
            const title = document.querySelector('h1')?.textContent;
            if (titles.at(-1) !== title) titles.push(title);
        }).observe(document.querySelector('main'),
            {childList:true, subtree:true, characterData:true});
    }""")
    kind = page.get_by_label("资源类型", exact=True)
    choices = {o.get_attribute("value"): o.inner_text() for o in kind.locator("option").all()}
    assert choices["compute.instance"] == "云服务器（BCC / ECS）"
    assert choices["storage.disk"] == "云盘（CDS / EBS）"
    assert choices["k8s.cluster"] == "容器集群（CCE / VKE）"
    assert all(any(c.isascii() and c.isalpha() for c in label)
               for key, label in choices.items() if key)
    host = "bj-api-gateway-01"
    row = page.locator("tr[data-open]").filter(has_text=host).first
    kind.select_option("compute.instance")
    page.wait_for_selector("main[aria-busy=false]")
    assert page.evaluate("calls") == ["resources"]
    # Clicking an existing row during another list read must supersede that read.
    kind.select_option("")
    row.click()
    page.get_by_role("heading", name=host, exact=True).first.wait_for()
    assert page.locator(".overview .metrics").is_visible()
    page.get_by_text("正在加载资源关联和拓扑节点…").wait_for(state="hidden")
    controls = page.get_by_role("group", name="关联配置")
    page.evaluate("calls=[]")
    controls.get_by_text("存储").click()
    disk = page.locator(".overview .block table button").first
    disk.wait_for()
    disk_name = disk.inner_text()
    assert page.evaluate("calls") == []
    disk.click()
    page.get_by_role("heading", name=disk_name, exact=True).first.wait_for()
    page.locator("button.back").first.click()
    controls.locator("[aria-pressed=true]").filter(has_text="存储").wait_for()
    assert disk.inner_text() == disk_name
    controls.get_by_text("网络与网卡").click()
    page.evaluate("titles=[];window.failNext=true;calls=[]")
    jump = page.locator("main button").filter(has_text="egress").first
    jump.click()
    page.wait_for_selector('h1:text-is("egress")')
    # A failed relations query leaves the new resource overview usable.
    retry = page.get_by_role("button", name="重试加载关联")
    retry.wait_for()
    retry.click()
    retry.wait_for(state="hidden")
    page.locator("button.back").first.click()
    page.wait_for_selector('h1:text-is("bj-api-gateway-01")')
    assert "permissions" not in page.evaluate("calls")
    assert "changes" not in page.evaluate("calls")
    page.get_by_text("正在加载资源关联和拓扑节点…").wait_for(state="hidden")
    page.evaluate("calls=[]")
    page.locator(".tabs").get_by_text("关系拓扑").click()
    page.wait_for_selector(".architecture .journey")
    vpc = page.locator('.journey .vpc > button').get_attribute('data-resource')
    lb = page.locator('.journey .in button').filter(has_text='负载均衡 LB').get_attribute('data-node')
    page.wait_for_timeout(400)
    assert vpc and lb
    # The host publication carries its peripheral resources.
    assert page.evaluate("calls") == []
    assert set(page.evaluate("titles")) == {host, "egress"}
    page.locator(".tabs").get_by_text("变更记录").click()
    page.locator(".tabs").get_by_text("资源详情").click()
    page.wait_for_selector(".overview .metrics")
    page.wait_for_timeout(400)
    assert "changes" in page.evaluate("calls")
    assert page.locator(".overview .metrics").is_visible()
    page.locator(".tabs").get_by_text("关系拓扑").click()
    page.locator(".switches").get_by_text("路由与出口").click()
    page.locator(".vertex").filter(has_text="egress").first.click()
    page.locator("dialog.resource-preview").get_by_text("完整详情", exact=True).click()
    page.wait_for_selector('h1:text-is("egress")')
    page.go_back()
    page.wait_for_selector(".map .switches .on")
    assert page.locator(".switches .on").inner_text() == "路由与出口"
    assert set(page.evaluate("titles")) == {host, "egress"}
    tabs = page.locator(".asset-tabs")
    page.evaluate("calls=[]")
    tabs.get_by_text("影响分析").click()
    page.wait_for_selector("main .impact-panel .services")
    assert page.evaluate("calls") == ["impact"]
    assert not page.locator("dialog[open]").count()
    target = page.locator("main .impact-panel .chain button:enabled").first
    original = page.evaluate("history.state.loc.id")
    target.click()
    # A related resource can have the same display name as the host.
    page.wait_for_function("id => history.state.loc.id !== id", arg=original)
    page.locator("button.back").first.click()
    page.wait_for_selector("main .impact-panel .services")
    assert page.locator("h1").inner_text() == host
    assert tabs.locator("[aria-pressed=true]").inner_text() == "影响分析"
    tabs.get_by_text("资源详情").click()
    tabs.get_by_text("影响分析").click()
    tabs.get_by_text("资源详情").click()
    page.wait_for_timeout(400)
    assert page.locator(".overview .metrics").is_visible()
    page.keyboard.press("Control+k")
    page.locator("dialog input").first.fill(host)
    result = page.locator("dialog .result").filter(has_text=host).first
    result.wait_for()
    page.evaluate("calls=[]")
    with page.expect_response(lambda response: "view=fields" in response.url) as preview:
        result.click()
    assert preview.value.ok
    data = preview.value.json()
    drawer = page.locator("dialog[open]")
    drawer.get_by_text("打开完整详情", exact=True).wait_for()
    assert drawer.locator(".facts").count() == sum(v is not None for v in data["fields"].values())
    assert drawer.locator(".preview-tab").inner_text() == "详情"
    assert drawer.get_by_text("关联资源", exact=True).count() == 0
    assert drawer.get_by_text("影响分析", exact=True).count() == 0
    assert drawer.locator("pre, .api-response").count() == 0
    assert "env=prod" in drawer.locator(".facts").filter(has_text="云标签").inner_text()
    assert drawer.get_by_text("打开拓扑", exact=True).is_visible()
    assert page.evaluate("calls") == [data["id"]]
    page.get_by_label("关闭侧栏").click()
    assert page.locator(".overview .metrics").is_visible()
    assert not errors, errors
    browser.close()
    print("Navigation, delayed requests, cancellation and failure recovery PASS")
