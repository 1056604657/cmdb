# 06 接口与权限合同

[返回目录](README.md) · [目标和数据](02-inventory.md) · [确认流程](05-remediation.md)

这是开发输入。当前 [OpenAPI](../../contracts/openapi.yaml) 尚未实现下列路径。D01 应先把结构、枚举、请求和错误样例写进现有 OpenAPI 3.0.3 文件，经合同测试再开发。所有路径相对 `/api/v1/security`，沿用 Bearer 会话。浏览器只访问 API，不直接读库、连接 GitLab、调用 SSH 或访问漏洞数据源。

## 授权矩阵

每个目标范围都要有 `asset.read` 和 `security.read`。下表额外权限取交集，不能将账号 A 的查看权和账号 B 的执行权拼成一份授权。新权限加入 `backend/auth.go` 的可配置 actions 及 `frontend/src/labels.ts`，不要加入默认 baseActions 或给既有角色批量增权。保留 deny 优先、有效期、用户组和账号地域授权规则。

| 能力 | 额外权限 |
| --- | --- |
| 看范围内 CVE、覆盖、受影响包版本及公告证据 | 无 |
| 读取完整已安装清单及公司软件分布 | security.packages.read |
| 看基线 | security.baseline.read |
| 手动巡检或复检 | security.inspect.run、automation.read、automation.playbook.run。包含基线还需 security.baseline.read |
| 创建、查看或停止本人只读日程 | 相应巡检权限及 automation.schedule，仅本人可管理 |
| 生成方案与只读预检 | security.fix.plan、security.packages.read、security.inspect.run、automation.read、automation.playbook.run |
| 核对方案、最终确认并执行 | 上一行全部权限和 security.fix.confirm。当前授权的运维用户可确认本人或同一范围内其他人的方案，不自动授予管理员 |
| 查看本人参与的修复记录或停止本人确认的批次 | 看记录需 security.fix.plan 或 security.fix.confirm。停止还需 security.fix.confirm 和本人确认身份 |
| 查看同一范围内其他人的修复审计 | security.fix.audit，不授予执行权 |
| 手动同步全局公共公告 | 平台管理员并有 security.feed.manage，接口只接受已配置公开源 ID，不返回其他账号统计。手动重算另需目标范围 security.inspect.run |
| 查看原始自动化输出 | 继续走原自动化本人和 automation.output.read 规则。安全接口只返回结构化、脱敏结论 |

资产放行、角色管理和执行授权是三个独立检查。范围列表由服务端求交集。按 ID 查看无权对象返回 404。跨多个 Scope 的方案详情、预检、确认和全量审计须完整覆盖所有目标，缺一即拒绝，不能返回其余部分假装是完整方案。失权后仍能在有权主机上看到该机的复检结果，不泄露其他主机。停用账号和权限变更须在 API 以及 Worker 领取、签发时重新查询生效。

拥有制订权限者可以查看授权内的方案并发起预检。只有创建人可修订或取消本人未确认的方案。已获权的运维确认人可审阅授权内其他人的 ready 方案。读取安全巡检任务必须具备相应范围内的读权限，返回基线内容和完整包清单前分别检查附加权限。没有 security.fix.audit 时不得从全局修复记录反查其他人的任务。

## 路径清单

| 方法与路径 | 参数或用途 | 成功响应 |
| --- | --- | --- |
| GET /overview | 范围和筛选条件 | 200 覆盖、风险计数、数据更新时间、有效范围版本 |
| GET /hosts | 分页主机及风险摘要 | 200 items、total、snapshot |
| GET /hosts/{resource_id} | scope_id、generation | 200 系统、包状态、内核、巡检时间和风险摘要 |
| GET /hosts/{resource_id}/packages | scope_id、generation、q、affected_only | 200 软件清单分页 |
| GET /packages | 按发行版、通道、包和架构汇总 | 200 分布及影响数量 |
| GET /cves | 按 CVE 汇总 | 200 去重统计、评级、公告依据 |
| GET /cves/{cve_id} | 漏洞说明及授权范围内的影响 | 200 发行版差异、引用和统计 |
| GET /findings | 通过 resource_id、generation、cve_id、package 等下钻 | 200 逐机逐包证据，含 assessment_id |
| GET /baseline/rules | 已发布规则说明、版本、系统适用性 | 200 可见规则 |
| GET /baseline/results | 按主机或规则筛选 | 200 状态、实测、期望、理由和建议 |
| GET /feeds | 当前授权资产涉及的公共数据覆盖 | 200 发布版本、时间、最近同步状态 |
| POST /feeds/sync | 已登记的 source_ids | 202 job_id |
| POST /assessments | 明确的 H 或已授权的范围 | 202 job_id，仅基于库存重算 |
| GET /jobs/{job_id} | 本人同步或重算任务 | 200 阶段、分区及错误摘要 |
| GET、POST /scans | 查询记录或手动触发只读巡检 | 200 分页或 202 scan_id |
| GET /scans/{scan_id} | 本次巡检详情 | 200 目标、完成数量、失败原因，逐机分页 |
| GET、POST /schedules | 本人每日只读计划 | 200 分页或 201 schedule_id |
| POST /schedules/{schedule_id}/stop | 停止后续只读巡检 | 204 |
| POST /fix-plans | 明确主机、发现项、评估版本和执行顺序 | 201 draft |
| GET /fix-plans/{plan_id} | 取指定 version 或当前版本 | 200 完整清单、阻断项、状态、摘要、时间、允许的下一操作 |
| POST /fix-plans/{plan_id}/precheck | version，发起只读预检 | 202 checking。轮询方案取得 ready 或 blocked |
| POST /fix-plans/{plan_id}/revise | 基于指定版本重新选机、改选包或顺序 | 201 新版 draft，旧版失效。已确认不可修改 |
| POST /fix-plans/{plan_id}/cancel | version，仅未确认方案 | 204 |
| POST /fix-plans/{plan_id}/challenge | 已核对的版本、摘要及本人身份复核 | 200 短时一次性确认凭据，禁止缓存 |
| POST /fix-plans/{plan_id}/confirm | 最终确认，唯一的升级入队入口 | 202 batch_id、plan_id、状态 |
| GET /fix-batches | 修复记录，支持按主机、CVE、状态过滤 | 200 授权范围内记录 |
| GET /fix-batches/{batch_id} | 执行、审计和复检 | 200 逐机差异、进度、状态、事件及时间 |
| POST /fix-batches/{batch_id}/stop | 停止未开始主机 | 202 stopping 或原状态 |
| POST /fix-batches/{batch_id}/verify | 明确选择本批已经执行或状态不明的 H | 202 scan_id，只能复检，禁止再次安装 |

### 通用规则

- 范围参数使用 provider、account、scope_id、region、tag、os_id、os_release。时间为 RFC 3339 UTC，前端按北京时间展示并标注。分页 page 从 1 开始，page_size 默认 20、最高 100。排序白名单并用稳定 ID 打破并列。所有筛选均参数化。
- 列表返回 items、total、page、page_size、snapshot、as_of。snapshot 绑定筛选、授权范围和评估版本，变化时返回 SNAPSHOT_CHANGED。权限收回优先于快照复用。危险操作不可使用前端缓存的权限。
- 所有 POST 要有 Idempotency-Key，使用 UUID。唯一键含用户、操作、请求 ID，保存规范化请求摘要。相同内容在仍有权时返回原结果，冲突返回 409。确认超时先查原方案，若已经入队只返回原批次。复核凭据不明文持久化，响应丢失时重新认证并使旧凭据失效。
- 只读巡检参数为 H 数组、packages、baseline、forks。定时计划另含 daily、mode、selector、include_future_hosts。拒绝任意命令、Playbook 路径、SSH 地址、修复标志和不认识的枚举。日程只能进入只读任务队列。
- 预检、确认与签发分别校验服务端状态。确认前使用当前本人凭据再次验证。本地登录走现有限流和密码校验，OIDC 要校验新鲜认证、issuer、audience、subject、nonce 和当前会话绑定。无法进行可靠复核的账号保持只读或仅可制订方案，不降级为只验证前端勾选。确认端点必须走 HTTPS 或受控本地隧道。
- 只读异步任务、修复及审计均返回稳定 ID。错误响应统一含 code、message、request_id、可选的授权范围内 blockers。区分 400 输入无效、401 未登录或会话失效、403 动作被拒、404 无此可见对象、409 状态冲突、410 计划过期、422 不可执行、429 限流和 503 执行器不可用。前端不得将确认凭据过期误当主登录过期，也不能在报错后自动批准新方案。

## 前后端联调样例

以下仅展示格式。所有 ID、包、摘要和凭据均为虚构占位值，不是可执行输入。正式 OpenAPI 给出字段类型、长度、枚举、是否必填、空值语义及禁止额外字段。

**GET /findings 的一条记录**

```json
{
  "id": "finding-7",
  "host": {"scope_id": 12, "resource_id": "11111111-1111-4111-8111-111111111111", "generation": 3},
  "assessment_id": "assessment-8",
  "cve_id": "CVE-2099-10001",
  "os_id": "rocky",
  "os_release": "9",
  "package": {"name": "example-lib", "arch": "x86_64", "installed": "1:2.0-9.el9"},
  "applicability": "affected",
  "patch": "available",
  "fixed_version": "1:2.0-10.el9",
  "candidate_version": null,
  "executability": "unchecked",
  "resolution": "open",
  "data_status": "fresh",
  "evidence": [{"advisory_id": "TEST-001", "revision": "2", "source": "rocky-updateinfo"}]
}
```

**POST /fix-plans**

```json
{
  "targets": [{
    "scope_id": 12, "resource_id": "11111111-1111-4111-8111-111111111111",
    "generation": 3, "assessment_id": "assessment-8", "finding_ids": ["finding-7"]
  }],
  "concurrency": 1,
  "stop_on_error": true
}
```

**GET /fix-plans/{plan_id} 的 ready 响应摘录**

```json
{
  "plan_id": "plan-104", "version": 2, "state": "ready",
  "digest": "sha256:example-placeholder", "expires_at": "2026-06-02T03:15:00Z",
  "host_count": 1, "item_count": 2, "concurrency": 1, "stop_on_error": true,
  "hosts": [{
    "scope_id": 12, "resource_id": "11111111-1111-4111-8111-111111111111",
    "generation": 3, "name": "web-01", "provider": "baidu", "account": "prod-a",
    "region": "bj", "native_id": "i-example-01", "vpc": "vpc-demo", "ip": "10.20.1.11",
    "items": [
      {"action": "upgrade", "name": "example-lib", "arch": "x86_64", "from": "1:2.0-9.el9", "to": "1:2.0-10.el9", "reason": "security_update"},
      {"action": "install", "name": "example-data", "arch": "x86_64", "from": null, "to": "2.0-10.el9", "reason": "required_dependency"}
    ],
    "service_impact": "可能影响依赖服务", "reboot_policy": "never"
  }],
  "blockers": []
}
```

正式 ready 响应还必须包含第 05 章要求的每台机器、来源、证据、任务版本、影响和执行顺序。用户界面不得从列表摘要拼凑最终确认清单。

**POST /fix-plans/{plan_id}/confirm**

```json
{
  "version": 2,
  "digest": "sha256:example-placeholder",
  "challenge": "single-use-placeholder",
  "reviewed_targets": true,
  "reviewed_changes": true
}
```

**提交时发现漂移**

```json
{
  "code": "PLAN_CHANGED",
  "message": "目标主机或软件包状态已经变化，请重新预检并核对变更。",
  "request_id": "example-request",
  "blockers": [{"resource_id": "11111111-1111-4111-8111-111111111111", "reason": "INSTALLED_VERSION_CHANGED"}]
}
```

其他稳定错误码至少覆盖 SNAPSHOT_CHANGED、FEED_STALE、INVENTORY_STALE、UNSUPPORTED_OS、NO_TRUSTED_SOURCE、DEPENDENCY_CHANGED、HOST_IDENTITY_CHANGED、HOST_BUSY、RUNNER_MISMATCH、APPROVAL_EXPIRED、APPROVAL_USED、PERMISSION_REVOKED、IDEMPOTENCY_CONFLICT、REVIEW_REQUIRED。服务端和测试使用错误码，避免依赖中文文案。
