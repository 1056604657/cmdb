"""Browser checks against the generated synthetic snapshot or the local demo stack."""
from playwright.sync_api import sync_playwright
from pathlib import Path
import os
import sys
if sys.argv[1:] not in ([], ['live']):
    raise SystemExit('Use without arguments for offline checks, or live for the local demo')
live = sys.argv[1:] == ['live']

with sync_playwright() as p:
    b = p.chromium.launch(executable_path=os.getenv('CHROMIUM', '/usr/bin/chromium'), headless=True)
    page = b.new_page(viewport={'width': 1440, 'height': 950})
    page.set_default_timeout(4500)
    errors = []
    page.on("response", lambda r: errors.append(f"{r.status} {r.url}") if r.status >= 400 else None)
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.on('console', lambda e: errors.append((e.location, e.text[:200])) if e.type == 'error' else None)
    if live:
        page.goto(os.getenv('CMDB_UI_URL','http://127.0.0.1:5173/'))
        page.fill('[name=username]', 'ops')
        page.fill('[name=password]', os.environ['CMDB_BOOTSTRAP'])
        page.click('.primary')
    else:
        page.context.set_offline(True)
        snapshot = Path(os.getenv('CMDB_UI_FIXTURE', 'cmdb-offline.html'))
        if not snapshot.is_file():
            raise SystemExit('Provide a generated CMDB_UI_FIXTURE or use live for the demo stack')
        page.set_content(snapshot.read_text())
    page.wait_for_selector('tbody tr')

    def openname(name):
        if page.locator('button.back').count():
            page.get_by_text('返回资产台账', exact=True).first.click()
            page.wait_for_selector('tr[data-open]')
        page.keyboard.press('Control+k')
        page.locator('dialog input').first.fill(name)
        page.locator('dialog .result').filter(has_text=name).first.click()
        page.locator('dialog').get_by_text('打开完整详情').click()
        page.wait_for_selector("h1:text('" + name + "')")
        page.wait_for_selector('.overview .metrics')
        page.wait_for_timeout(180)
        assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
        assert not errors, errors

    def block(name):
        return page.locator('.overview .block').filter(has=page.locator('h3').filter(has_text=name)).first

    controls = page.get_by_role('group', name='关联配置')
    def select_group(label):
        controls.get_by_role('button', name=label, exact=True).click()
        assert controls.locator('[aria-pressed=true]').inner_text() == label

    def graph():
        page.locator('.tabs').get_by_text('关系拓扑').click()
        page.wait_for_selector('.map')
        page.wait_for_timeout(250)
    for name, port in [('bj-orders-mysql', '3306'), ('cn-orders-postgres', '5432'), ('cn-orders-redis', '6379')]:
        openname(name)
        assert port in block('连接端点').inner_text()
        assert block('连接端点').get_by_label('复制域名').first.is_visible()
        assert not controls.get_by_text('其他配置').count()
        if live and name == 'bj-orders-mysql':
            assert 'MySQL 8.0' in page.locator('.overview .metrics').inner_text()
            assert 'mysql-02' in block('实例节点').inner_text()
            select_group('备份与参数')
            assert block('实例参数').is_visible()
        graph()
        assert port in page.locator('.map').inner_text()
    openname('bj-orders-redis')
    assert 'orders-node-4' in block('服务节点').inner_text()
    openname('db.example.com')
    graph()
    assert 'bj-orders-mysql' in page.locator('.map').inner_text()
    assert page.locator('.map .inferred').count() > 0
    print('Managed service views PASS')
    for name in ['cds-data-07', 'ebs-data-07']:
        openname(name)
        assert '未挂载' in page.locator('.intro').inner_text()
        assert '暂无已确认' in page.locator('.overview').inner_text()
        graph()
        assert '没有已确认' in page.locator('.map').inner_text()
    openname('web-access')
    assert block('入站规则').is_visible() and block('出站规则').is_visible()
    if live:
        select_group('绑定与引用')
        bound = block('绑定对象')
        if bound.locator('button.expand').count():
            bound.locator('button.expand').click()
        assert 'bj-thumbnail' in bound.inner_text() and 'bj-events' in bound.inner_text()
        assert not block('入站规则').count()
        bound.get_by_text('bj-thumbnail', exact=True).click()
        block('函数依赖').wait_for()
        page.go_back()
        bound.locator('button.expand[aria-expanded=true]').wait_for()
        assert bound.locator('tbody tr').count() > 5
    openname('gateway-public')
    txt = block('负载均衡与入口').inner_text()
    assert '8443' in txt and '9443' not in txt and ('api.example.com' in txt), txt
    if live:
        select_group('后端与健康')
        assert 'IP 组' in block('后端组').inner_text() and '服务器组' in block('后端组').inner_text()
        assert block('健康检查').is_visible()
        page.locator('.intro').get_by_role('button', name='eip-1', exact=True).click()
        assert 'gateway-public' in block('绑定资源').inner_text()
        assert '192.0.2.20' in page.locator('.overview .metrics').inner_text()
        page.go_back()
        block('后端组').wait_for()
        assert controls.locator('[aria-pressed=true]').inner_text() == '后端与健康'
        openname('data-network')
        assert 'compute-zone' in block('子网清单').inner_text()
        assert '10.20.0.0/16' in page.locator('.overview .metrics').inner_text()
        select_group('应用与数据')
        assert 'cn-orders-mysql' in block('应用与数据服务').inner_text()
        select_group('网络服务')
        assert 'data-egress' in block('网关与负载均衡').inner_text()
        select_group('子网与路由')
        block('子网清单').get_by_text('compute-zone', exact=True).click()
        block('云服务器').wait_for()
        assert '204' in page.locator('.overview .metrics').inner_text()
        assert all(page.locator('.intro').get_by_role('button', name=value, exact=True).is_visible()
                   for value in ('app-acl', 'data-network', 'core-routes'))
        for width in [320, 390]:
            page.set_viewport_size(dict(width=width,height=844))
            assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
            assert block('云服务器').locator('.scroll').evaluate('el=>el.scrollWidth<=el.clientWidth')
        page.set_viewport_size(dict(width=1440,height=950))
        print('Network, access, binding and load balancer views PASS')
    openname('prod-web')
    assert 'web-workers' in block('集群节点').inner_text()
    openname('data-egress')
    assert '未获取云标签' in page.locator('.overview .tagbox').inner_text()
    assert '198.51.100.40' in block('DNAT 规则').inner_text()
    if live:
        assert block('SNAT 规则').is_visible()
        assert not block('NAT 候选路径').count()
        block('DNAT 规则').locator('button').first.click()
        page.get_by_label('复制转换目标').wait_for()
        assert '10.20.1.11:8443' in page.locator('.overview .metrics').inner_text()
        page.go_back()
        block('DNAT 规则').wait_for()
        select_group('候选路径')
        assert '仅供核查' in block('NAT 候选路径').inner_text()
        assert not block('DNAT 规则').count()
        openname('border')
        fw=page.locator('.overview .advice')
        assert '允许' in fw.locator('.in').inner_text() and '443' in fw.locator('.in').inner_text()
        assert '方向未明确' not in fw.inner_text()
        fw.get_by_role('button', name='查看配置').click()
        page.locator('.overview .metrics').get_by_text('入站', exact=True).wait_for()
        openname('core-routes')
        assert 'NAT 网关' in page.locator('.overview .advice .out').inner_text()
        assert block('路由与下一跳').locator('tbody tr').count() <= 2
        openname('data-public')
        lb=page.locator('.overview .advice .in')
        assert 'cn-api-gateway-01' in lb.inner_text() and '8443' in lb.inner_text()
        lb.locator('.rule').filter(has_text='cn-api-gateway-01').first.get_by_role('button',name='查看后端主机').click()
        page.get_by_role('heading', name='cn-api-gateway-01', exact=True).first.wait_for()
        page.locator('.overview .advice .in').wait_for()
        notes=page.locator(".overview .advice")
        assert "10.20.0.0/16" in notes.locator(".in").inner_text()
        assert "拒绝" in notes.locator(".out").inner_text()
        assert "任意 IPv4 地址" in notes.locator(".out").inner_text()
        assert "8443" in notes.locator(".in").inner_text()
        filters = notes.get_by_role("group", name="按网络产品筛选")
        filters.get_by_role("button", name="NAT", exact=True).click()
        assert "DNAT" in notes.locator(".in").inner_text()
        assert "SNAT" in notes.locator(".out").inner_text()
        assert "拒绝" not in notes.locator(".out").inner_text()
        filters.get_by_role("button", name="全部配置").click()
        assert "拒绝" in notes.locator(".out").inner_text()
        notes.get_by_role('button', name='查看网络架构').click()
        journey = page.locator('.journey')
        journey.get_by_text('media.example.com', exact=True).wait_for()
        journey.get_by_text('enterprise', exact=True).wait_for()
        assert '8443' in journey.locator('.in .chain').inner_text()
        assert journey.locator('.connections path').count() == journey.locator('.branch').count() == 3
        assert journey.locator('.in .chain button').filter(has_text='data-public').count()==1
        assert journey.locator('.in .options').filter(has_text='默认转发').count()==1
        assert journey.locator(".out .chain button").filter(has_text="data-egress").count() == 1
        assert journey.locator(".out .translation").filter(has_text="出口待核实").is_visible()
        assert journey.locator(".out .chain button").filter(has_text="198.51.100.40").is_visible()
        journey.locator('.out .chain button').filter(has_text='data-egress').first.click()
        drawer = page.locator('dialog.resource-preview')
        drawer.locator('.metrics').wait_for()
        assert 'data-egress' in drawer.inner_text()
        drawer.get_by_label('关闭资源预览').click()
        for direction, label, rule in [('in','入口','DNAT'),('out','出口','SNAT')]:
            select = journey.get_by_label('选择访问' + label)
            select.select_option(select.locator('option').filter(has_text=rule).first.get_attribute('value'))
            assert rule in journey.locator('.' + direction + ' .candidate').inner_text()
        # Changing the flow filter must not hide other surrounding resources.
        assert journey.get_by_text('media.example.com', exact=True).is_visible()
        page.set_viewport_size(dict(width=390,height=844))
        assert journey.evaluate('j=>j.scrollWidth<=j.clientWidth+1')
        page.set_viewport_size(dict(width=1440,height=950))
        for name in ['cn-analytics-04', 'bj-analytics-04']:
            openname(name)
            graph()
            architecture = page.locator('.architecture')
            architecture.locator('.journey').wait_for()
            architecture.get_by_role('button', name='技术架构', exact=True).click()
            assert architecture.locator('[data-zone="net.vpc"]').count() == 1
            subnet = architecture.locator('[data-zone="net.vpc"] [data-zone="net.subnet"]')
            assert subnet.count() == 1
            assert subnet.locator('[data-zone="compute.instance"]').inner_text().find(name) >= 0
            assert subnet.locator('[data-zone="net.eni"]').count() == 1
            assert architecture.evaluate("""a => {
                const ids = [...a.querySelectorAll('[data-resource]')].map(b => b.dataset.resource);
                return new Set(ids).size === ids.length;
            }""")
            assert architecture.locator('.security').count()
            assert architecture.locator('.exit button').filter(has_text='NAT 网关').count() == 1
            page.set_viewport_size(dict(width=390, height=844))
            assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
            page.set_viewport_size(dict(width=1440, height=950))
            drawer = page.locator('dialog.resource-preview')
            subnet.locator('[data-zone="compute.instance"] button').click()
            drawer.locator('.metrics').wait_for()
            assert name in drawer.inner_text()
            assert not drawer.get_by_text('以此资源为中心').count()
            drawer.get_by_label('关闭资源预览').click()
        nat = architecture.locator('.exit button.candidate').filter(has_text='NAT 网关')
        page.set_viewport_size(dict(width=390, height=844))
        nat.scroll_into_view_if_needed()
        position = page.evaluate('scrollY')
        nat.click()
        drawer.locator('.metrics').wait_for()
        assert 'SNAT 规则' in drawer.inner_text() and 'DNAT 规则' in drawer.inner_text()
        assert drawer.bounding_box()['width'] == 390
        assert drawer.evaluate('d=>d.scrollWidth<=d.clientWidth')
        assert architecture.locator('button[data-highlight=linked]').filter(has_text='eni-4').count()
        assert architecture.locator('.security button[data-highlight=muted]').count()
        page.keyboard.press('Escape')
        drawer.wait_for(state='detached')
        assert page.evaluate('scrollY') == position
        assert not architecture.locator('[data-highlight]').count()
        page.set_viewport_size(dict(width=1440, height=950))
        nat.click()
        drawer.get_by_text('只看高亮').click()
        assert nat.get_attribute('data-highlight') == 'selected'
        page.locator('.unpin').click()
        assert not architecture.locator('[data-highlight]').count()
        nat.click()
        drawer.get_by_text('以此资源为中心').click()
        page.wait_for_selector('h1:text("egress")')
        page.go_back()
        page.wait_for_selector('h1:text("bj-analytics-04")')
        architecture.wait_for()
    def default_projects(route):
        response = route.fetch()
        host = response.json()
        host['fields']['tags'].update({'所属项目': '默认项目', '默认项目': '', '项目': '默认项目组'})
        route.fulfill(response=response, json=host)

    openname('cn-api-gateway-01')
    assert '32768 MiB' in page.locator('.metrics').inner_text()
    assert '火山引擎' in page.locator('.host-summary').inner_text()
    if live:
        page.route('**/resources/*?view=overview', default_projects, times=1)
    openname('bj-api-gateway-01')
    tags = page.get_by_role('region', name='资源标签')
    expected_tags = ['env=prod', 'service=api-gateway']
    if live:
        expected_tags.append('项目=默认项目组')
    assert sorted(tags.locator('button').all_inner_texts()) == expected_tags
    assert '业务归属' not in page.locator('.overview').inner_text()
    assert '32 GB' in page.locator('.metrics').inner_text()
    assert not page.locator('.heading p').count()
    metrics = page.locator('.overview .metrics')
    assert metrics.locator('dt').all_inner_texts() == ['实例状态', '私网地址', 'CPU / 内存', '操作系统']
    assert metrics.locator('dd').all_inner_texts()[:2] == ['运行中', '10.20.1.11']
    info = page.locator('.overview .identity')
    assert info.locator('div').filter(has_text='云账号').locator('dd').inner_text() == '业务中台'
    assert info.locator('div').filter(has_text='地域').locator('dd').inner_text() == 'bj'
    assert info.locator('div').filter(has_text='主机名').locator('dd').inner_text() == 'bj-api-gateway-01'
    assert page.locator('.host-summary h2').all_inner_texts() == ['实例信息', '系统配置', '计费与生命周期']
    assert len({int(d.bounding_box()['y']) for d in info.all()}) == 1
    assert page.get_by_role('button', name='复制私网地址').is_visible()
    assert page.get_by_role('button', name='复制实例 ID').is_visible()
    assert '10.20.1.11' in block('网卡').inner_text()
    controls.get_by_text('安全规则').click()
    assert block('入站规则').is_visible() and block('出站规则').is_visible()
    assert not block('网卡').count()
    for width in [320, 390]:
        page.set_viewport_size({'width': width, 'height': 844})
        assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
        assert len({int(d.bounding_box()['y']) for d in info.all()}) == 3
        assert metrics.locator('dd span').nth(1).evaluate('s => s.clientHeight <= parseFloat(getComputedStyle(s).lineHeight) + 1')
        assert block('入站规则').locator('.scroll').evaluate('el => el.scrollWidth <= el.clientWidth')
    controls.get_by_text('网络与网卡').click()
    page.set_viewport_size({'width': 1440, 'height': 950})
    assert 'prod-web' in page.locator('.intro').inner_text()
    assert '10.20.1.11' in page.locator('.intro').inner_text()
    page.locator('.technical').filter(has_text='完整字段与来源').locator('summary').click()
    assert page.locator('.technical').filter(has_text='完整字段与来源').locator('dt').count() >= 22
    if live:
        assert '所属项目=默认项目' in page.locator('.technical').filter(has_text='完整字段与来源').inner_text()
    page.locator('.technical').filter(has_text='完整字段与来源').locator('summary').click()
    page.evaluate('window.scrollTo(0,0)')
    page.set_viewport_size(dict(width=390, height=844))
    assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
    page.set_viewport_size(dict(width=1440, height=950))
    assert not errors, errors
    print('Details PASS', live)

    def view(label):
        page.locator('.switches').get_by_text(label, exact=True).click()
        page.wait_for_timeout(210)

    def graphblock(title):
        return page.locator('.map section').filter(has=page.locator('.caption b').filter(has_text=title)).first
    graph()
    if live and os.getenv('CMDB_AUDIT_UI') == '1':
        architecture = page.locator('.architecture')
        architecture.get_by_role('button', name='技术架构', exact=True).click()
        assert 'border' in architecture.locator('.guard').inner_text()
        assert '尚未采集' not in architecture.inner_text()
        assert '入口 443 → 目标 8443' in architecture.locator('.checks summary').inner_text()
        assert '未见同端口规则' in architecture.locator('.checks summary').inner_text()
        assert '8443' in architecture.locator('.flowboard').inner_text()
        page.set_viewport_size(dict(width=390,height=844))
        lane = architecture.locator('.lane').first
        assert not lane.locator('.flow').first.is_visible()
        lane.locator('.brief').click()
        lane.locator('.point').first.wait_for()
        assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
        lane.locator('.brief').click()
        page.set_viewport_size(dict(width=1440,height=950))
        print('Firewall, port review and compact mobile paths PASS')
    view('入口与转发')
    assert '8443' in graphblock('负载转发').inner_text()
    assert '9443' not in graphblock('负载转发').inner_text()
    view('路由与出口')
    assert '路由候选' in page.locator('.map').inner_text()
    assert graphblock('SNAT 候选').locator('.inferred').count() == 1
    graphblock('SNAT 候选').locator('.vertex').filter(has_text='egress').click()
    page.locator('dialog.resource-preview').get_by_text('完整详情', exact=True).click()
    page.wait_for_selector('h1:text("egress")')
    page.wait_for_timeout(350)
    page.go_back()
    page.wait_for_selector('h1:text("bj-api-gateway-01")')
    page.wait_for_selector('.map')
    assert page.locator('.switches .on').inner_text() == '路由与出口'
    view('安全策略')
    assert '子网策略' in page.locator('.map').inner_text()
    page.set_viewport_size(dict(width=390, height=844))
    assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
    page.set_viewport_size(dict(width=1440, height=950))
    openname('data-egress')
    graph()
    view('业务依赖')
    page.wait_for_selector('.services summary')
    assert 'api-gateway' in page.locator('.services').inner_text()
    tabs = page.locator('.asset-tabs')
    expected = ['资源详情', '关系拓扑', '影响分析', '变更记录']
    tabs.get_by_text('影响分析').click()
    page.wait_for_selector('main .impact-panel .services')
    assert 'api-gateway' in page.locator('main .impact-panel .services').inner_text()
    assert not page.locator('dialog[open]').count()
    assert tabs.locator('button').all_inner_texts() == expected
    assert tabs.locator('[aria-pressed=true]').inner_text() == '影响分析'
    page.set_viewport_size(dict(width=390, height=844))
    assert tabs.evaluate('t=>t.scrollWidth<=t.clientWidth')
    assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
    tabs.get_by_text('变更记录').click()
    page.get_by_text('原始变更记录（含升级前）').wait_for()
    tabs.get_by_text('资源详情').click()
    page.locator('.overview .metrics').wait_for()
    assert page.locator('h1').inner_text() == 'data-egress'
    assert tabs.locator('button').all_inner_texts() == expected
    page.set_viewport_size(dict(width=1440, height=950))
    print('Stable impact, history and full asset tabs PASS')
    openname('web-access')
    graph()
    view('安全策略')
    page.locator('.map .next').first.click()
    page.wait_for_selector('.map .next', state='hidden')
    assert '16 条' in page.locator('.caption').first.inner_text()
    page.locator('.collapse').first.click()
    assert page.locator('.collapse[aria-expanded=false]').count() > 0
    assert not errors, errors
    print('Topology PASS', live)
    if live and os.getenv('CMDB_AUDIT_UI') == '1':
        openname('bj-api-gateway-01')
        proof = page.locator('.technical').filter(has_text='关系来源')
        proof.locator('summary').click()
        assert 'volume.attachments[].instanceId' in proof.inner_text()
        assert '两端一致' in proof.inner_text()
        for prefix in ['bj', 'cn']:
            openname(prefix+'-web-autoscale')
            assert 'api-gateway-01' in block('伸缩组与主机').inner_text()
            graph()
            assert '伸缩成员' in page.locator('.map').inner_text()
            assert '伸缩接入' in page.locator('.map').inner_text()
            openname(prefix+'-catalog-mongo')
            assert 'member-1' in block('服务节点').inner_text()
            graph()
            assert 'member-1' in page.locator('.map').inner_text()
        print('Scaling and MongoDB detail and topology PASS')
        openname('bj-thumbnail')
        for name in ('bj-shared-files','bj-function-logs','bj-observability'):
            assert name in block('函数依赖').inner_text()
        graph()
        assert '函数依赖' in page.locator('.map').inner_text()
        for name in ('bj-shared-files','cn-nas-shared','cn-efs-shared'):
            openname(name)
            assert ('app-zone-a' if name.startswith('bj') else 'compute-zone') in block('文件挂载').inner_text()
        for name,topic in [('bj-observability','bj-function-logs'),('cn-observability','cn-order-events')]:
            openname(name)
            assert topic in block('日志归属').inner_text()
        for name,key in [('cn-orders-rabbit','heartbeat'),('cn-orders-mysql','max_connections'),('bj-orders-redis','maxmemory-policy')]:
            openname(name)
            if key != 'heartbeat':
                select_group('备份与参数')
            assert key in block('实例参数').inner_text()
            if key!='heartbeat':
                assert '0' in block('备份计划').inner_text()
        print('File mounts, functions, logs, RabbitMQ, parameters and backup PASS')
        openname('cn-office-link')
        assert 'corp-gateway' in page.locator('.overview').inner_text()
        graph()
        view('专线互联')
        assert 'corp-gateway' in page.locator('.map').inner_text()
        openname('bj-events')
        assert 'core-network' in page.locator('.overview').inner_text()
        page.locator('aside').get_by_text('账号全景', exact=True).click()
        boards=page.locator('.overview-board .flowboard')
        boards.nth(1).wait_for()
        for i,board in enumerate(boards.all()):
            assert '共用出口核查' in board.inner_text()
            assert ('border' if i==0 else 'gateway-protection') in board.inner_text()
            assert ('data-egress' if i==0 else 'bj-api-gateway-01') not in board.inner_text()
            assert '8443' in board.inner_text()
            board.locator('.point').first.click()
            page.get_by_label('关闭侧栏').click()
            assert board.locator('.picked').count()
            board.get_by_text('清除高亮 ×').click()
        print('Account network overview and scope isolation PASS')
        page.get_by_text('架构导览', exact=True).click()
        page.locator('.guide').nth(1).wait_for()
        for i, guide in enumerate(page.locator('.guide').all()):
            guide.locator('.canvas .vertex').first.wait_for()
            assert '负载转发' in guide.locator('.tabs [aria-pressed=true]').inner_text()
            frame=guide.locator('.viewport')
            page.wait_for_timeout(250)
            assert frame.evaluate('el=> el.scrollWidth<=el.clientWidth+1 && el.clientWidth>0')
            guide.get_by_label('放大',exact=True).click()
            page.wait_for_timeout(150)
            assert frame.evaluate('el=> el.scrollWidth>el.clientWidth')
            guide.get_by_text('适应宽度',exact=True).click()
            guide.get_by_text('全屏',exact=True).click()
            page.locator('.diagram.expanded .vertex').first.wait_for()
            page.keyboard.press('Escape')
            guide.locator('.canvas .vertex').first.wait_for()
            guide.locator('.canvas .vertex').last.click()
            page.get_by_label('关闭侧栏').click()
            assert guide.locator('[data-highlight=linked]').count()
            guide.get_by_text('清除高亮 ×').click()
            guide.locator('.questions button').nth(1).click()
            guide.locator('.host').wait_for()
            assert guide.locator('.boundary:not(.subnet-box)').count() == 1
            assert guide.locator('.subnet-box').count() == 1
            assert ('BCC' if i == 0 else 'ECS') in guide.locator('.host').inner_text()
            guide.locator('.host').click()
            page.get_by_label('关闭侧栏').click()
            guide.locator('.questions button').nth(2).click()
            guide.locator('.tabs button').filter(has_text='DNAT 候选').click()
            guide.locator('.via.inferred').first.wait_for()
            assert '候选关系' in guide.inner_text()
            page.set_viewport_size(dict(width=390,height=844))
            assert guide.evaluate('g => g.scrollWidth <= g.clientWidth + 1')
            page.set_viewport_size(dict(width=1440,height=950))
            for j, label in [(3,'边界防护'),(4,'容器归属'), (5,'伸缩成员'), (6,'实例与节点'), (7,'文件挂载'), (8,'函数依赖'), (9,'日志归属'), (10,'实例配置')]:
                if j in (8,10) and guide.locator('.questions button').nth(j).is_disabled():
                    continue
                guide.locator('.questions button').nth(j).click()
                guide.locator('.tabs [aria-pressed=true]').filter(has_text=label).wait_for()
            assert not guide.locator('[role=alert]').count()
        print('Dual cloud architecture guide PASS')
        page.get_by_text('采集核查', exact=True).click()
        page.wait_for_selector('.coverage-grid')
        page.locator('.account').nth(1).locator('.coverage-grid').first.wait_for()
        assert 'cn-shanghai' in page.locator('main').inner_text()
        assert 'gz' in page.locator('main').inner_text()
        page.get_by_text('独立清单对账', exact=False).first.click()
        field = page.get_by_label('云端清单').first
        field.fill('i-demo-01\ni-demo-01\ncustom-id')
        result = field.locator('..').inner_text()
        assert '仅云端 1 项' in result and '仅本批次 5 项' in result, result
        assert 'custom-id' in result and 'i-demo-06' in result
        isolated = page.locator('summary').filter(has_text='未关联资源')
        assert isolated.count() == 2
        for i, disk in enumerate(['cds-data-07','ebs-data-07']):
            assert disk in isolated.nth(i).locator('..').inner_text()
        assert not errors, errors
        print('Evidence, regions, reconciliation and isolated resources PASS')
        # Synthetic partial publication followed by a failed job.
        def stale_inventory(route):
            original = route.fetch()
            data = original.json()
            data['coverage'].update(published_failures=['云服务器'],last=999998,status='failed')
            vm = next(n for n in data['nodes'] if n['kind']=='compute.instance')
            data['nodes'].extend([
                dict(vm,id='old',native_id='old-id',paused=True,observed_batch=21),
                dict(vm,id='lost',native_id='missing-id',missing=1,observed_batch=22),
                dict(vm,id='duplicate')])
            route.fulfill(response=original,json=data)
        page.locator('aside').get_by_text('资产台账',exact=True).click()
        page.route('**/scopes/1/atlas',stale_inventory)
        page.locator('aside').get_by_text('账号全景',exact=True).click()
        warning = page.locator('.freshness').first
        warning.locator('summary').filter(has_text='未计入架构').click()
        text = warning.inner_text()
        assert '999998' in text and '项未更新' in text and '上次采到 #21' in text and '上次采到 #22' in text,text
        warning.get_by_text('查看采集核查 ›',exact=True).click()
        page.get_by_text('独立清单对账',exact=False).first.click()
        field=page.get_by_label('云端清单').first
        field.fill('old-id\nmissing-id\nunknown-id')
        text=field.locator('..').inner_text()
        assert '仅云端 1 项' in text and '云端存在但本批次未确认 2 项' in text and '需按产品或父资源核查 1 项' in text,text
        page.unroute('**/scopes/1/atlas',stale_inventory)
        print('Retained inventory and ambiguous IDs PASS')
        page.locator('aside').get_by_text('采集管理', exact=True).click()
        page.get_by_text('定时采集日报',exact=True).wait_for()
        with page.expect_response('**/scopes/*/sync') as submitted:
            page.locator('.sync .primary').first.click()
        scope = int(submitted.value.url.split('/')[-2])
        dialog = page.locator('.sync dialog[open]')
        dialog.get_by_text('对象存储',exact=False).first.wait_for(timeout=18000)
        assert '已完成' in dialog.inner_text()
        dialog.get_by_text('关闭',exact=True).click()
        # Synthetic responses exercise partial failure rendering in a local demo.
        sample = dict(scope=scope, batch=999999, status='partial', trigger='scheduled', error='部分采集失败，未更新的产品保留上次数据',
                      started='2026-01-01T16:00:00Z', results=dict(
                          cdn=dict(status='failed',label='CDN 加速',reason='接口限流',api='ListDomains'),
                          rds=dict(status='ok',label='RDS 数据库',count=0)))
        page.route('**/runs', lambda route: route.fulfill(json={'items':[sample]}))
        page.route('**/scopes/*/sync', lambda route: route.fulfill(status=202,json={'batch':999999}))
        polls = []
        def slow_request(route):
            polls.append(True)
            row = dict(sample, trigger='manual')
            if len(polls) == 1:
                row.update(status='running', error='', results={}, progress=dict(
                    stage='采集云资源', product='私有网络', api='查询VPC列表', page=1, pages=0,
                    records=0, requests=1, awaiting=True, updated=sample['started'],
                    recent=[dict(at=sample['started'], message="请求 #1 · 私有网络")]))
            route.fulfill(json={'items':[row]})
        page.route('**/runs?batch=999999',slow_request)
        page.locator('.sync .primary').first.click()
        dialog.get_by_role('log').get_by_text("请求 #1 · 私有网络").wait_for()
        assert "等待接口返回" in dialog.inner_text()
        dialog.get_by_text('采集结果 #999999 · 已完成').wait_for()
        assert len(polls) == 2
        record = page.locator('summary').filter(has_text='#999999')
        record.wait_for()
        assert '已完成' in record.inner_text() and '部分采集失败' not in record.inner_text()
        assert '部分采集失败' not in dialog.inner_text()
        assert 'ListDomains' in dialog.inner_text() and '接口限流' in dialog.inner_text()
        dialog.get_by_text('关闭',exact=True).click()
        page.route('**/runs?day=*',lambda route: route.fulfill(json={'items':[sample]}))
        page.get_by_text('昨天',exact=True).click()
        page.locator('.daily').get_by_text('查看结果',exact=True).first.click()
        assert '已完成' in dialog.inner_text() and '部分采集失败' not in dialog.inner_text()
        assert '接口限流' in dialog.inner_text() and '0 条' in dialog.inner_text()
        page.set_viewport_size({'width':390,'height':844})
        assert dialog.evaluate('e => e.scrollWidth <= e.clientWidth')
        dialog.get_by_text('关闭',exact=True).click()
        assert not errors,errors
        print('Manual collection and daily report PASS')
    b.close()
