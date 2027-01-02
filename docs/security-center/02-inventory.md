# 02 巡检、存储与任务边界

[返回目录](README.md) · [公告匹配](03-advisories.md) · [验收](08-acceptance.md)

## 数据流

```mermaid
flowchart LR
  U[授权用户或已授权日程] --> API[Go API]
  API --> DB[(外部 PostgreSQL)]
  DB --> AW[automation-worker]
  AW -->|批次及已核验 SSH 会话| P[隔离的 play]
  P -->|通过控制套接字只读巡检| VM[选定的 Linux 云服务器]
  VM -->|逐机报告| P
  P -->|分块结果| AW
  AW -->|校验并发布| DB
  F[发行版官方数据或受信镜像] --> M[managed-worker 安全任务循环]
  DB --> M
  M -->|公告版本和评估结果| DB
  DB --> API
  API --> V[独立前端]
```

发行版数据由中心统一下载，禁止把内网 IP、主机名、账号、标签或软件包清单发往公共站点。目标机仅需已有 SSH 链路和公司允许的软件仓库。只读清单只查本地数据库，不依赖目标机访问公网。执行器和 API 不需要云 AK/SK 来进行安全巡检。

## 调度和身份

- 主键语义统一为 H = `(scope_id, resource_id, generation)`。Scope 包含云厂商、账号和地域。名称、IP、标签只用于查询和展示。每次任务另存 native_id、SSH 别名、指纹、IP、VPC、执行器能力和脚本版本快照。
- 仅选择授权范围内的 `compute.instance`。复用 `autoTargets`、`targetFromResource`、`matchesSnapshot`。DEMO、资产暂停、缺失、待核实、过期 IP、非运行中、地址歧义、未登记指纹不能执行。不可巡检的资产仍在覆盖页面说明原因。
- 手动巡检只接受明确主机集合。每日巡检默认建议北京时间 02:00，可配置。由 automation-worker 在既有 dispatchSchedule 旁领取安全日程，复用既有调度时区与超过 30 分钟不追跑的行为，保留错过原因。每日任务仅允许只读操作。
- 兼容原自动化中的固定目标日程。安全中心可另建只读日程，创建人须确认账号地域、标签条件、自动包含后续新增匹配主机、频率和只读内容。每次执行先核权限、范围、GitLab 版本和执行器，再解析当前目标并记录当次不可变名单。若未选择动态范围，新增机器只列为待接入。修复永远不能使用动态范围。
- 超过 50 台的日程拆成每批最多 50 台，父任务保留总数、分批、排队和失败进度。各批建立新的 AutoBatch，沿用现有单执行区和批内并发限制，默认 5。不得为提速私自并行领取两个批次。单机正在升级时巡检延后，超窗记录跳过。相同日程、时间槽、主机只生成一次任务。
- 自动化原有 inspect 默认行为保持兼容。安全巡检新增固定能力 `security_inspect`，显式决定采包和基线开关，普通 inspect、任意脚本和自定义 Playbook 的输出不得写入可信清单。使用安全日程独立 ID，勿将其当作固定目标 AutoSchedule 的 ID。

## 巡检报告协议

在 `automation/ansible/playbooks/` 扩展现有只读模块和入口，更新 catalog、版本校验和 GitLab 内置文件摘要。新增 v2 必须与 v1 摘要兼容或在协商后独立选择。仅 v2 完整报告可发布软件包。报告样例如下，包与版本均为测试值。

```json
{
  "schema": "cmdb.linux-inspection.v2",
  "observed_at": "2026-06-01T18:01:02Z",
  "os": {"id":"ubuntu","version_id":"24.04","codename":"noble","arch":"x86_64","kernel_running":"6.8.0-example"},
  "summary": {"package_status":"ok","package_manager":"dpkg","package_count":1,"baseline_status":"ok"},
  "packages": [
    {"name":"example-bin","arch":"amd64","version":"1:2.3-4ubuntu1","source_name":"example-src","source_version":"1:2.3-4ubuntu1","origin":"ubuntu","channel":"noble-security"}
  ],
  "baseline": [
    {"rule_id":"SSH-01","rule_version":1,"state":"unknown","reason":"insufficient_privilege"}
  ]
}
```

| 数据 | 采集要求 |
| --- | --- |
| 系统 | /etc/os-release 中 ID、VERSION_ID、VERSION_CODENAME，原始架构和规范化架构，运行内核、已安装内核及可验证的包对应关系。不得只从云端 os_name 推断 |
| RPM | 本机 RPM 数据库中的 name、epoch、version、release、arch，另存完整 EVR 和可用的源码包、模块流与仓库证据。缺省 epoch 和明确 0 在比较层等价，保留原值 |
| DEB | 仅已安装的包。保存二进制名、完整版本、架构、源包名及源包版本。正确处理 multiarch、all 和版本含 epoch、波浪号的包 |
| 来源 | 已安装包来源与当前可用更新来源分开。安装记录不含仓库时记 unknown，不能拿仓库中同名包充当来源证明 |
| 基线 | 结果按规则分别回报，可与采包部分独立成功。敏感证据在目标机先归一和脱敏，见[第 04 章](04-baseline.md) |

报告不接受自报目标身份。automation-worker 用已认证批次、任务、SSH 别名映射到 H。远端时间仅作证据，调度顺序使用服务端分配的单机递增序号。

### 传输与发布

1. play 在本批独立临时目录读每台机器的报告，保留 `no_log`，不经 stdout 或普通自动化日志传递包明细。拒绝非普通文件、路径越界、非本批别名和未知 schema。普通任务保持现有输出限制。
2. 通过现有 Unix 套接字增加独立事件 `security_begin`、`security_chunk`、`security_end`。字段包括 task_id、alias、report_id、序号、总字节、条数、整份报告 SHA-256。每块最多 96 KiB 原始字节，Base64 后带元数据的整行必须小于 256 KiB。默认每台上限 16 MiB 和 50000 个包，超出明确报错，禁止截断后报成功。
3. Worker 按报告 ID 限量接收，顺序校验、校验摘要、长度、条数、字段类型、版本格式和重复包身份。分块失败不计入成功。禁止无界内存缓冲，使用有界缓冲或受限临时空间。任务完结、断线和重启后清理残留。
4. 单机单事务分批写入完整快照，锁定当前 H，核对代次、最新已发布序号和主机状态后切换指针。旧报告晚到只保留任务结论。只有成功提交才能把该主机采包任务标为成功。重复投递同 ID 同摘要返回原结果，不同摘要隔离。
5. `unsupported / skipped / unknown / failed / partial` 和异常空清单不得清空上次成功结果。记录最新尝试与最近可信结果两个时间。上次结果可读但标为历史，停止生成可执行方案。外层报告损坏时两个子结果均不发布。外层完整、某一子项明确失败时可独立发布另一子项。
6. 成功发布新内容后投递匹配任务。没有软件包变化也要更新采集时间、当前内核、基线和复检证据。新公告可直接使用已有有效快照重算，不再连接所有主机。

## PostgreSQL 逻辑模型

以下为建议表名和关键列。采用独立 GORM 模型与显式表名，迁移放入 `backend/store.go` 的初始化路径。通用时间用 timestamptz，API 返回 UTC。业务 ID 对外用字符串，内部任务沿用现有 uint。表中 H 应展开成三列并建联合索引，不能只使用 IP、JSON 字段或无范围的资源 ID。

| 表 | 核心列与唯一约束 |
| --- | --- |
| security_schedules | id、owner_id、scope_ids、mode、selector、inspection_options、commit、revision、daily、next_at、enabled、stop_reason。只读操作白名单 |
| security_scans / security_scan_hosts | 父任务、触发人、日程和时间槽、触发方式。子项唯一 (scan_id,H)，另存 seq、task_id、目标快照、包状态、基线状态、原因和时间 |
| security_hosts | H 唯一，last_attempt_id、last_good_scan_id、inventory_id、assessment_id、baseline_scan_id、last_success_at、last_attempt_at、running_kernel、最新失败原因 |
| security_inventories | id、H、schema_version、os_id、os_release、codename、arch、manager、包集合摘要、行数。唯一 (H,规范化系统与包集合摘要)。多次相同清单复用同一份内容 |
| security_packages | inventory_id、name、arch、完整版本、RPM 分列、source_name、source_version、origin、channel、module_stream。唯一 (inventory_id,规范化包身份)，含版本及架构，不覆盖并存内核 |
| security_feed_runs / security_feed_releases | 数据源、系统、通道、架构、下载时间、上游时间、校验结果、内容摘要、状态、最近成功发布 ID。按来源分区原子发布 |
| security_advisories / security_rules | 发布 ID、公告 ID、修订号、CVE、包类型、匹配键、适用系统、流、架构、版本条件、官方状态、评级、依据 URL、原始规则摘要。一个公告允许多个 CVE 和包 |
| security_assessments / security_findings | 单机评估绑定 H、scan_id、inventory_id、内核、数据发布集合、引擎版本、时间、覆盖率。发现项唯一 (assessment_id,包身份,CVE)，多个公告以证据关联表保留，含状态、修复门槛、原因 |
| security_baseline_results | scan_host_id、H、rule_id、rule_version、state、actual、expected、reason、observed_at。唯一 (scan_host_id,rule_id) |
| security_jobs | type、dedup_key、lease_owner、lease_until、attempt、next_at、status、last_error。只允许同步、匹配、只读调度等可安全重跑任务，严禁经此队列升级 |
| security_fix_plans / security_fix_hosts / security_fix_items | 见[第 05 章](05-remediation.md)。计划、主机和包差异规范化存储，不依赖可变的资产记录还原审批 |
| security_fix_events / security_fix_requests | 追加式事件、确认及幂等记录。关联已有 Audit、AutoBatch 和 AutoTask，支持按用户、主机、批次追溯 |

### 规模和一致性

- 初始容量测试按 500 台 × 1500 包 = 75 万当前包记录。用 (inventory_id,name,arch)、(name,arch,inventory_id)、(发行版,版本,源包名)、(assessment_id,cve)、(cve,assessment_id)、(scope_id,resource_id,generation) 等索引支撑两向查询。批量装载，按唯一版本组合求值，再关联主机。禁止为每个包请求一次外部 API 或为列表每行单独查库。
- 同一 H 的包集合规范化排序后计算摘要，包含影响判定的全部维度。运行内核和扫描时间随每次扫描独立记录。重复内容不能把重新巡检误判为未执行。
- 匹配完成切换 assessment_id 前复核 H、清单、运行内核和公告版本，过期计算不得覆盖新结果。覆盖率与列表共享有效评估口径。任务通过 PostgreSQL 行锁、租约和唯一键避免重复领取，网络和 SSH 操作不持有长事务。
- 建议清单最新有效期 36 小时，公告同步成功有效期 48 小时，均可配置。上游明确返回内容未变且验证成功可刷新检查时间，记录与公告发布日期分开。主机无法评估时不自动关闭旧发现。
- 保留当前快照和所有被未结束修复引用的快照。建议已结束扫描、评估和基线明细保留 90 天，修复确认、操作证据与复检结论至少 365 天，最终按公司制度调整。历史修复需自含可还原差异。仅清理无引用旧数据，先预估再分批删除。禁止套用云采集“最近两次”清理逻辑。
