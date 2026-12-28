# v0.14 开发版 · 双云托管服务与公网域名

公司离线包固定在 v0.13.1，本页仅适用于 feat/cloud-services-014。开发版需先以同版 init 迁移数据库，新字段 resources.paused 记录产品暂停。

## 采集范围

真实 Worker 通过 WORKER_PRODUCTS 显式增加产品，用逗号分隔。未配置时继续使用原有 44 个读取操作。演示使用全部产品。开发版独立编译运行方法见 [Go 与 Vue 说明](release-0.5.md)。v0.13.1 的离线镜像不支持新增配置。

| 产品开关 | 百度云 | 火山引擎 |
| --- | --- | --- |
| rds | RDS 实例列表、详情、备份策略、主从标识和连接地址 | MySQL 实例列表、详情、节点和端点 |
| postgres | 使用百度 RDS 的返回信息，无此单独开关 | PostgreSQL 列表、详情、节点和端点 |
| redis | SCS 列表、详情、分片、节点和地址 | Redis 列表、详情、分片、容量、访问地址 |
| dns | 公网域名与记录 | 公网域名与记录 |

百度可用 `WORKER_PRODUCTS=rds,redis,dns`，火山可用 `WORKER_PRODUCTS=rds,postgres,redis,dns`。DNS 是账号级产品，当前按采集范围授权和存储，请在每个账号选一个地域启用，其他地域去掉 dns。不会跨范围搜索解析目标。每个操作的 SDK 依据及请求版本见 [operations.json](../backend/collector/operations.json)。百度依据 bce-sdk-go v0.9.281，火山依据 volcengine-go-sdk v1.2.77。

## 判断与边界

- 新产品按列表、详情和子对象组织。节点与连接端点使用所属实例命名空间，避免不同引擎下同 ID 错连。保留云端容量原值，未确认单位不换算。
- 公网 DNS 记录仅存储有效的 A、AAAA、CNAME 目标，TXT 等记录不落值。仅在同批次同范围中唯一匹配的 EIP、负载均衡域名、服务端点显示候选虚线。未验证生效、可达、访问白名单或应用使用情况。
- 任一已启用操作失败会阻止整批发布。产品关闭后保留上次清单并标记暂停，暂停期间不累加缺席次数，不沿用旧拓扑。重新打开后按本批次结果构图。
- 合成环境下总计 102 个读取操作、142 个对象。运行集成测试时将 CMDB_MOCK_OUT 设为隔离测试导出路径，构建前端后通过 frontend/offline.mjs 生成单文件，并通过 CMDB_UI_FIXTURE 指向该 HTML 运行 frontend/tests/asset_ui.py。浏览器和数据库均通过模拟数据回归，真实云区域、权限、单位及分页还需内网验证。
