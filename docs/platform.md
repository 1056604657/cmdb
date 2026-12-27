# 平台架构与授权设计

[开发计划](plan.md) · [双云字段与采集](cloud-model.md) · [资产关系模型](relationships.md) · [50 并发与部署](capacity.md) · [网络模型](network.md) · [模块流程](modules.md)

## 1. 服务边界

[v0.4](release-0.4.md) 采用 Django 5.2 模块化单体、PostgreSQL 16、独立命令行采集器与原生 JavaScript / SVG 界面。选择依据是先复用用户、会话、管理后台、迁移和两家的 Python SDK，验证读权限和采集链路。最初的 Go + Vue 建议保留为后续评估选项。下图为目标部署，调度、OIDC、审计归档、Ansible Runner 等组件尚待集成。

```mermaid
flowchart LR
    U["浏览器 · 中文工作台"] --> LB["内网负载均衡"]
    LB --> API["Go API 多副本 · 身份、授权、审计"]
    IDP["企业 IdP / OIDC"] --> API
    API --> DB[("PostgreSQL · 资产与关系、权限、作业、成本、安全")]
    S["调度器 · 增量、补偿、日检"] --> DB
    W["采集 Worker · 限流与标准化"] --> DB
    W --> B["百度智能云 · 资源与账单只读 API"]
    W --> V["火山引擎 · 资源与账单只读 API"]
    W --> F["公开安全公告镜像"]
    W --> O[("加密对象存储 · 脱敏证据与归档")]
    API --> G["GitLab · 只读版本解析与归档"]
    API --> O
    R["隔离 Runner · 按网络域拉取作业"] -->|"mTLS 领取与回传"| API
    R --> H["仅授权目标主机"]
    K["密钥管理 · 短期凭据"] --> W
    K --> R
    K --> API
    API --> A["独立追加式审计存储"]
```

- **控制面**统一处理权限决策、目标冻结和审批。Runner 没有业务库和云账号访问权，Web 进程不能直接连主机。只读采集、账单、GitLab、巡检、变更使用独立身份，授权和轮换分别管理。
- **调度**按云、账号、地域、产品和窗口生成幂等键。事务写入任务与 outbox，Worker 以短租约、心跳和 `SKIP LOCKED` 领取。只读采集可退避重试，执行任务丢失回执进入待核实，禁止自动重复变更。
- **规模**按 [50 用户同时使用](capacity.md) 设计，资产试点和全平台分别验收。首轮全平台压测用 1,000 台主机、5 万资源、20 万关系和千万账单行。按账期分区、按天/月汇总。图默认展开 1–2 跳，分页返回边，超过 200 个节点聚类。先看执行计划和 P95，再评估独立消息队列或图存储。
- **界面**顶部展示当前数据范围和同步时间。左侧为总览、资产中心、自动化、成本、安全、系统管理。资产中心含账号全景、全局搜索、类型化资源档案、关系与影响分析、覆盖与异常。每类资源有独立字段和上下游入口，详见[字段清单](assets.md)。模块间跳转沿用资源 ID 和时间点，每次独立鉴权。

## 2. 账号、角色和数据范围

采用 RBAC 加数据范围。企业成员由 IdP 登录，同步用户、用户组、部门、禁用状态和会话。管理员可配置账号启停、组成员、角色模板与自定义角色、授权有效期、会话撤销和操作历史。特权动作要求二次认证。应急账号独立保管、限时启用并告警。测试账号不得随生产部署初始化。

授权记录是 **主体（用户或组）+ 角色 + 数据范围 + 有效期**。范围可限定组织、项目、云、账号、地域、环境、资源组和受管标签。同一绑定内不同维度取交集，同一维度多个值取并集。只有匹配当前动作的有效绑定可以合并。不能把 A 账号的执行权限与 B 账号的只读范围拼成 B 的执行权限。空范围不授权，全局范围需显式授予。禁用、显式拒绝及职责冲突优先。

| 模块 | 可分别授权的动作示例 | 范围和额外约束 |
| --- | --- | --- |
| 身份与平台 | `iam.user.manage`、`iam.role.edit`、`iam.binding.grant`、`audit.read` | 管理员只能委派获准的动作和范围，不能审批自身提权，编辑已绑定角色也需评估新增授权 |
| 接入管理 | `cloud.account.read`、`cloud.account.configure`、`cloud.sync.run`、`secret.bind` | 仅展示凭据引用和状态，凭据绑定按用途与账号限制 |
| 资产与拓扑 | `asset.read`、`asset.export`、`asset.owner.edit`、`topology.read`、`path.evaluate` | 归属标签受控，业务自填标签不能改变授权。拓扑需同时可读对应资产 |
| 资源治理 | `coverage.read`、`asset.evidence.read`、`relation.read`、`asset.history.read`、`ownership.approve` | 授权可看详情不自动获得原始证据、关系另一端、历史、费用或归属审批权限 |
| 自动化 | `job.preview`、`playbook.run`、`script.run`、`job.approve`、`job.cancel`、`job.log.read` | 校验每台主机、模板、环境、凭据用途和运行身份。生产执行与审批分离 |
| 成本 | `cost.summary.read`、`cost.line.read`、`cost.export`、`cost.allocate` | 按使用账号与业务归属过滤，付款方跨账号总额另行授权 |
| 安全 | `inventory.collect`、`package.read`、`finding.read`、`finding.assign`、`exception.approve` | 巡检只允许固定版本采集模板。安全角色默认无变更权限 |

**角色初始化建议**。平台管理员只管身份和配置，资产观察者只读台账和网络，作业操作员默认仅运行受信模板，生产审批人独立授权，财务分析员默认看汇总，安全工程师查看发现并派单，审计员只读脱敏记录。所有模板可复制调整。权限页按菜单、功能动作、数据范围展开，支持模拟某个用户的有效权限和授权来源。

### 服务端强制执行

1. 每个 API、导出、异步消费者和订阅事件登记权限码，未知动作默认拒绝。前端按授权生成菜单与按钮，直接调用 API 同样校验。CI 核对路由与权限目录。
2. 先过滤可见行，再排序、分页、聚合和计算总数。边的两端、依赖规则与证据要分别校验。隐藏对象不返回 ID、IP、名字、邻居数量或缓存结果，证据受限时显示“当前范围无法判定”。
3. 数据库业务角色使用受限权限，核心表增加行级安全策略作为第二道保护。连接池内按事务注入服务端校验后的身份，事务结束清空。缓存键含主体、权限版本和范围版本。关闭账号后吊销会话、下载链接与任务租约，下一批次必须重验。
4. 申请、审批、派发、每批开始、下载结果时重新检查。批量选中任一越权目标则整单拒绝，禁止静默跳过。定时任务用独立服务主体并记录创建人，授权过期自动暂停。
5. 审计记录事件 ID、时间、发起人、执行身份、动作、对象、授权来源、审批单、变更前后摘要、结果和请求 ID。敏感参数只保留脱敏摘要。高风险动作在持久化审计失败时停止。独立归档并定期验证可追溯性。

## 3. 数据模型草案

| 表组 | 核心字段与约束 |
| --- | --- |
| user / group / role / permission / binding | 身份源及 subject 唯一，角色版本化，授权记录保存主体、范围、有效期和审批信息 |
| cloud_account / capability / sync_run | 云账号外部 ID、支付关系、凭据引用、地域、产品、游标、页数、请求 ID、覆盖状态和错误类别 |
| resource / resource_version | 内部 UUID，业务键为云、所属账号、地域或 global、类型、云端 ID、必要父级命名空间。版本含有效时间区间、发现时间、摘要和来源 |
| relation / evidence | 起点、类型、终点、规则键、方向、协议、地址族、端口范围、有效区间、来源批次。两向建索引，约束重复有效边 |
| owner_history / change_event | 业务、责任人、环境、有效期、变更来源。费用按消费当时归属，权限按当前授权单独检查 |
| job / target_snapshot / approval / job_event | 目标清单、模板提交、参数摘要、审批有效期、批次、逐机状态、脱敏日志索引和幂等键 |
| bill_line_version / month_rollup / delta_reason | 付款方、使用方、产品、资源、账期、计费项、货币、数量、金额、冲正、来源行、归因证据 |
| inventory_run / installed_package / advisory / finding | 主机与采样批次、系统发行版、架构、源包与二进制包、版本、公告修订、修复版本、处置与复检 |
| audit_event / outbox | 关联请求、动作、决策、事件时间、投递状态，禁止应用角色修改审计记录 |

时间区间统一左闭右开，库内时间戳用 UTC。账期遵从厂商账单时区。资源删除后保留历史。无稳定子资源 ID 时结合父资源和厂商稳定字段生成键，识别冲突后隔离。主机 IP、名称、显示标签均不能作跨系统主键。IP 复用、新旧实例与共享成本分别处理。

## 4. 第一批接口契约

| 接口草案 | 最低要求 |
| --- | --- |
| `GET /v1/me/permissions`、`POST /v1/iam/bindings` | 返回有效动作和范围，授权变更需期望版本与审批证据 |
| `POST /v1/accounts/{id}/sync-runs`、`GET /v1/sync-runs/{id}` | 限定地域和产品，返回任务 ID、完成度、缺页与可重试原因 |
| `GET /v1/accounts/{id}/coverage`、`GET /v1/resource-types/{type}/schema` | 产品、子资源、字段、关系、范围与刷新缺口，返回当前身份可见的字段定义 |
| `GET /v1/resources/{id}`、`GET /v1/resources/{id}/relations` | 按类型返回详情，支持 relation_type、direction、as_of、release_id 和游标，可查反向引用及授权证据 |
| `GET /v1/resources/{id}/changes`、`POST /v1/ownership-requests` | 时间区间内的字段与关联差异，申请归属变更需理由和期望版本 |
| `GET /v1/resources`、`GET /v1/resources/{id}/graph` | 支持 as_of、过滤、方向、跳数和游标，返回来源版本、可见节点与边 |
| `POST /v1/network/evaluations` | 输入授权资源、方向、协议、端口、对端和时间，输出逐跳路径、结论、缺口与证据 ID |
| `POST /v1/jobs/preview`、`POST /v1/jobs`、`POST /v1/jobs/{id}/approvals` | 冻结目标与执行内容，提交幂等，审批绑定快照。取消与日志各有独立权限 |
| `GET /v1/costs/lines`、`GET /v1/costs/deltas` | 返回口径、币种、数据截止日、覆盖状态、贡献额与证据行 |
| `GET /v1/findings`、`POST /v1/findings/{id}/reviews` | 返回主机、包、CVE、修复依据和复核轨迹 |

统一游标分页、请求 ID、结构化错误与幂等键。跨范围对象返回与不存在一致的响应。导出任务使用短期受控下载并留审计。接口的 OpenAPI 说明和授权反例随代码一同交付。
