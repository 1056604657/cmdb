# v0.4 双云资产服务（历史版本）

以下命令限旧版 842548d。当前运行方式见 [v0.5](release-0.5.md)。

[首页](../README.md) · [交付计划](plan.md) · [接口依据](cloud-model.md) · [性能目标](capacity.md)

## 这次能用什么

百度智能云和火山引擎在同一版中接入。两套适配器用各自的请求、分页、字段和关联规则，交给同一套用户授权、入库、查询和页面。验证输入来自公开文档和自造数据，未向云厂商提交采集请求。所有默认入口均可在无云账号的环境运行。

| 资产链路 | 百度智能云 | 火山引擎 |
| --- | --- | --- |
| 云服务器 | BCC 清单与逐台详情，合并到期时间和系统规格 | ECS DescribeInstances，按原名保存规格与项目 |
| 存储 | CDS 列表和详情、快照、挂载 | EBS 全量盘和快照，保留独立盘和数据源 |
| 集群 | CCE 集群、节点池、节点和底层 BCC | VKE 集群、池和节点，虚拟节点不连 ECS |
| 网络 | VPC、子网、网卡清单及详情、EIP、NAT、SNAT、DNAT | VPC、子网、网卡、EIP、NAT、SNAT、DNAT |
| 策略 | 普通安全组清单、详情与双向规则 | 安全组清单、详情、动作、方向和优先级 |
| 负载均衡 | 应用型 BLB、监听、HTTP(S) 策略、服务器组与端口、IP 组与成员 | CLB、监听与默认组、HTTP(S) 转发和重定向、组属性、主机与网卡成员 |

以上共 45 项实际编码的读取操作，百度 25 项、火山 20 项。测试会用模拟值构造官方 SDK 签名请求，并将合成响应交给相同的解析、入库路径。采集记录展开每轮实际触发的接口、页数、记录数和文档地址。示例共 85 个对象，包含 12 台主机。两个账号使用相同的 `i-demo-01` 和 `10.20.1.11`。

**看一台主机**。搜索该 IP 并选择云服务器。进入百度主机，查看容器归属、挂载盘、子网、网卡、安全组及两个不同后端端口。沿安全组查看入站与出站规则，再回到台账进入火山主机，核对 VKE 与 ECS 的不同标识以及内存原始单位。拓扑页左侧展示引用者，右侧展示当前资源指向的对象。单击节点可继续追踪。箭头表达配置关系，不能单凭规则、组成员或私网 IP 判断公网可达。

## 在个人电脑上运行

使用 Python 3.12，在仓库目录执行以下命令。首次安装依赖需访问公开包索引。

```bash
python3 -m venv .venv
. .venv/bin/activate
python3 -m pip install -r requirements.txt
make offline
make demo
```

- `make offline` 在独立内存数据库中重新生成样本和接口视图，写入 `cmdb-offline.html`。可离线搜索、筛选、查看拓扑和批次。只有主动打开官方出处会离开本地页面。此文件不支持登录、编辑权限或采集真实账号。
- `make demo` 使用本地 SQLite 文件和只监听 127.0.0.1 的开发服务器。首次在终端为 ops 创建本机登录密码。打开 http://127.0.0.1:9361/ 。在管理后台创建普通用户、功能角色与授权，换用无痕窗口登录普通账号做对比。退出用 Ctrl+C。重启会重新生成会话密钥及回放样本，保留用户和本地配置。
- 演示数据库、会话密钥和开发服务器仅用于本机评审。业务库使用 PostgreSQL 16，应用迁移见 [inventory/migrations](https://github.com/1056604657/cmdb/tree/842548d/inventory/migrations)。独立的 [SQL 设计实验](../model/schema.sql) 不要导入应用库。

## PostgreSQL 集成环境

使用隔离测试库和本机用户，通过 PostgreSQL 标准连接环境变量或受控服务配置提供连接信息。测试库账号需能创建临时测试库。下面使用仅供本机回放的开关。

```bash
export CMDB_LOCAL=1 PGDATABASE=cmdb
export CMDB_SECRET_KEY="$(python3 -c 'import secrets;print(secrets.token_urlsafe(54))')"
python3 manage.py migrate
python3 manage.py collectstatic --noinput
python3 manage.py createsuperuser --username ops --email ops@example.invalid
python3 manage.py seed_demo --user ops
make test-app
gunicorn -b 127.0.0.1:9361 --workers 2 --threads 4 inventory.wsgi:application
```

[50 会话测试](https://github.com/1056604657/cmdb/blob/842548d/lab/http_smoke.py) 在共享上述环境的另一终端运行 `python3 lab/http_smoke.py`。仅使用本机固定地址、演示范围和临时用户。另有[无头浏览器测试](https://github.com/1056604657/cmdb/blob/842548d/lab/ui.py)，测试环境安装 Playwright 和 Chromium 后，设置 CHROMIUM 为可执行文件路径。运行 `python3 lab/ui.py cmdb-offline.html` 检查离线页面。运行 `python3 lab/ui.py` 会在本机服务验证登录、菜单、翻页、筛选、图、回放、权限后台和退出，使用测试用户 ops 和测试进程内注入的 DJANGO_SUPERUSER_PASSWORD。

## 角色和数据范围

- 后台仅限启用的站点超级管理员。Django 管理日志记录后台变更，审计事件记录同步发起和缺少动作的拒绝。超级管理员也需另行分配资产范围。当前管理员可信，可修改自身授权。普通用户无法自行写授权。
- 在管理后台建用户或组，建功能角色，勾选动作，再将主体、角色、具体云账号地域及可选到期时间绑定在一起。可通过显式拒绝覆盖用户或组允许。每个请求重新查询授权。没有资产读权限的范围不返回。
- 授权粒度为云、账号、地域。动作分别控制资产详情、拓扑及关联摘要、字段出处、历史、批次和本地回放。资产基本配置中包含厂商返回的原生引用 ID。需要细化到单资源或字段的团队，在细粒度过滤补齐前不应共用同一范围。

| 请求 | 检查 |
| --- | --- |
| GET /v1/me/permissions | 登录后返回当前可读范围与有效动作 |
| GET /v1/resources | asset.read，支持 scope、kind、q、page、limit，先过滤权限再聚合。分类统计为当前搜索及账号下全部类型的计数 |
| GET /v1/resources/{uuid} | asset.read，额外检查 asset.evidence.read 和 relation.read。摘要最多展示 60 条，更多可走关系查询 |
| GET /v1/resources/{uuid}/relations | relation.read，同范围验证两端，每次 100 条，offset 与 more 翻页 |
| GET /v1/resources/{uuid}/changes | asset.history.read，最近 50 笔变更，边差异另需 relation.read |
| GET /v1/runs | coverage.read，最近 100 次授权范围内的采集 |
| POST /v1/scopes/{id}/replay | cloud.sync.run 和 CSRF，限本地开关和演示范围，固定合成数据 |

## 采集和发布边界

1. [目录和分页](https://github.com/1056604657/cmdb/tree/842548d/inventory/cloud/catalog.py) 从上一版的 CSV 读操作、原始路径与分页契约。百度 marker 和 CCE 页码、火山 NextToken 和页码分开处理。检测游标重复、终止标记冲突、总数矛盾、缺列表和跨父级响应。文档示例存在占位符时，线上解析不做修补。
2. [适配器](https://github.com/1056604657/cmdb/tree/842548d/inventory/cloud/normalize.py) 提取白名单字段，保留原始状态和单位、来源接口及字段路径。不存原始整包、初始化脚本和任意标签。未能对应的引用留在资源详情。IP 端点不做主机归并。百度 BLB 的 IP 组分支含依据公开 SDK 的合成样本，待真实响应验证。
3. [发布](https://github.com/1056604657/cmdb/tree/842548d/inventory/publish.py) 在事务外采集，单范围整批提交。每轮保留状态和结果计数。任一必需操作失败均不发布本轮，当前实现要求该范围下整组操作可读。拒绝同范围重复运行，超过四小时的未结束批次在下次启动时失效。保留上轮有值但本轮缺失或为空值的可选属性并标识，边只用本轮证据。第一轮缺席标为待复核，连续两轮完整采集缺席才归档。再出现会产生新 UUID。变更记录保存字段差异与出边增减，暂不提供任意时点图回放。
4. [只读传输](https://github.com/1056604657/cmdb/tree/842548d/inventory/cloud/http.py) 固定厂商域名、TLS、超时和有限重试，使用百度及火山官方 SDK 的签名器。火山部分查询按文档使用 POST。Web 无真实采集路由、无密钥表单。独立的 collect_scope 管理命令仅供后续内网 Worker 使用，默认关闭，要求 PostgreSQL、非演示范围、显式开启和两次范围匹配。身份材料只能在公司内部由该进程临时取得。开发、回归和评审都无需提供公司凭据。当前范围校验依赖本地配置，尚未用云端身份接口核实所有者。

## 下一步

按双云配对补充镜像、路由、网络 ACL、企业安全组、其余负载均衡产品、托管数据库、缓存和对象存储。建立按产品隔离的发布分区，区分未开通、无权限和确认为空。接入企业 SSO、登录限速、二次认证、管理职责分离、行级安全与审计外送。业务认领、费用、作业、安全巡检仍在后续里程碑。生产发布前另行验证厂商账号身份、端点、权限、真实分页与空值、限流和长时间混合负载。
## 本次测试结果

PostgreSQL 集成测试与请求构造共 15 项通过。浏览器在本机服务与断网 HTML 两种模式下通过搜索、翻页、详情、关系图和跨页导航，覆盖 340 至 1440 像素宽度。本机服务还验证了登录、管理员角色表单、合成数据回放和退出。

平台最终代码使用 2 vCPU 共享环境、本机 Gunicorn、Docker 内存盘 PostgreSQL 16，压测端与服务共用 CPU。50 个独立测试用户各自持有 Django 会话，两个账号各授权 25 人。每人 12 次请求，每轮同时发起。每次运行的四类端点各 150 次。下表为客户端计时的 P95，单位为毫秒。

| 进程 × 线程 | 列表与搜索 | 主机详情 | 关系查询 | 越界读返回 404 | 符合预期 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 2 × 4 | 1272.1 | 879.2 | 1104.6 | 1027.7 | 600 / 600 |
| 3 × 2 第一轮 | 1097.9 | 1092.2 | 1170.4 | 1214.7 | 600 / 600 |
| 3 × 2 第二轮 | 978.5 | 998.6 | 1039.9 | 1003.7 | 600 / 600 |

**50 会话功能检查通过，P95 一秒目标尚未稳定达到。** 450 次跨范围查询均返回预期的 404。单轮约 10–12 秒，数据仅为 85 个合成对象，预建会话、不含登录耗时。该测试只验证当前 API 和账号隔离。下一轮把负载发生器与应用分机，分别记录数据库查询、应用耗时与队列等待，按[容量方案](capacity.md)引入大数据集和持续后台采集，继续测试稳态与故障恢复。
