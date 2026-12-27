# CMDB v0.5 · 独立 API 和可替换前端

[首页](../README.md) · [OpenAPI 3](../contracts/openapi.yaml) · [双云模型](cloud-model.md) · [性能目标](capacity.md)

## 架构和边界

- [backend](../backend) 仅依赖 Go 模块。Gin 路由不提供 HTML、静态文件或登录跳转。GORM 读写 PostgreSQL，Casbin 每次请求按当前绑定计算动作与范围，Redis 可选用于登录限流。二进制有初始化、HTTP 服务和只读采集三种启动模式。未在 API 中开放真实云采集或上传凭据。
- [frontend](../frontend) 是独立 Vue 3、TypeScript、Vite 项目。构建后只有静态文件。开发环境用 Vite 代理，演示部署用 Nginx 将同源 /api/ 转发给 Go，前端和 API 可部署在不同机器。不开放任意来源跨域。
- [collector](../backend/collector) 与后端一起编译，可由专用机器单独启动。两家使用公开 SDK 签名。所有演示入口只读取合成响应。Python 不参与平台运行，原 Ansible 实验继续独立保留。
- [v0.4 代码](https://github.com/1056604657/cmdb/tree/842548d6c7f82b556376c4bb854746fbbc252ce7) 可用于历史回溯。本版使用新表、新会话和新资源 UUID，需独立空库。未编写 Django 账号、密码、授权或历史数据的自动迁移工具。保留旧数据库备份，不要覆盖原库。

## 独立开发

需要 Go 1.25.6 或以上、PostgreSQL 16 和 Node.js 22.12 或 24。前端和 API 可以各自构建。

```bash
cd backend
go build -tags=nomsgpack -o cmdb .
# 在本地环境配置 DATABASE_URL 指向空测试库
export CMDB_DEMO=1
read -rsp '本机 ops 初始密码（12 到 72 字节）' CMDB_BOOTSTRAP
export CMDB_BOOTSTRAP
./cmdb init
unset CMDB_BOOTSTRAP
./cmdb
```

API 默认只监听 127.0.0.1:9361。init 会迁移表，仅在首次初始化且明确开启演示时导入两个范围、两个角色和合成资产。关闭演示开关不会清除已有演示数据。非演示数据库的管理员没有默认资产授权。

```bash
cd frontend
npm ci
npm run dev
# 独立检查类型及生成 dist
npm run build
```

开发页面 http://127.0.0.1:5173/ 。登录后搜索 10.20.1.11，筛选云服务器。查看两家同 IP 主机各自的集群、云盘、安全组和后端成员。左侧节点引用中心，右侧节点被中心引用，箭头表示配置关系。未做公网可达性推断。

## 公司前端接入

1. 以 [OpenAPI](../contracts/openapi.yaml) 为交付边界。登录 POST /api/v1/auth/login，使用 Name 和 Password 换取 token。除登录外均传 Authorization 请求头，值为 Bearer 加空格和 token。演示前端仅在内存保存，刷新页面需重新登录。服务端仅存摘要，会话八小时有效，退出和禁用时撤销。
2. 通过 GET /api/v1/me/permissions 取可见范围和权限。范围是云厂商、所有者账号、地域的组合。admin 标识控制平台管理入口。角色、用户组、用户、范围、显式拒绝和有效期由服务端计算。动作限于 asset.read、asset.evidence.read、asset.history.read、relation.read、coverage.read、cloud.sync.run。范围内需有 asset.read。越界单对象统一返回 404。基本配置含厂商的原生引用 ID。
3. 资产分页使用 page、limit、q、kind、scope。counts 是当前范围与检索条件下按类型及范围分组的数量，选择 kind 后由前端汇总对应计数。资源导航只传内部 UUID。详情的 sources、summary、unresolved 受权控制。摘要最多 60 条路径，relations 按 offset 取 100 条，more 标记是否还有下一页。只用服务端关系，不按照 IP 推断主机。每个范围成功发布后，一次事务更新资产、双向可查的边和变更记录。缺少可选值保留上一有效值，来源标记 retained。首轮缺席待复核，连续两轮完整清单均缺席后移出当前表。尚不支持归档资产查询与历史拓扑重建。
4. 管理入口 GET /api/v1/iam。普通用户无管理权限。POST /iam/users 创建本地用户或绑定 OIDC 主体，PATCH /iam/users/{id} 控制普通用户启停。PUT /iam/policy 发送完整 Roles、Groups、Grants 及当前 Version，冲突返回 409。每条绑定只能指定 User 或 Group 中的一项，Expires 用 RFC3339 或 null。界面提供常用授权操作，用户组、授权期限和账号范围登记可通过 API 配置。可信管理员可分配自身范围，职责分离与双人审批尚未完成。
5. 配置 OIDC_ISSUER 和 OIDC_CLIENT_ID 后，后端校验企业客户端交来的 IDToken，按 issuer#sub 精确关联预先登记的 Subject。公司前端负责授权码、PKCE、state 和 nonce 流程。本版未对接实际 IdP。Redis 通过 REDIS_URL 启用，按 API 看到的来源地址每分钟最多 30 次登录尝试。经过代理时需按实际网络部署配置可信代理或网关限速。正式上线前需 HTTPS、密钥轮换、完整审计归档和生产安全评审。

## 双云兼容及验证

[接口目录](../backend/collector/operations.json) 是规划清单中已实现的 45 项白名单子集。百度 25 项、火山 20 项。覆盖 BCC/ECS、CDS/EBS、快照、CCE/VKE、网卡、VPC、子网、EIP、NAT 和转换规则、普通安全组、应用型 BLB 与 CLB 的监听和后端。规划中的 88 项不能等同于本次覆盖。独立 Worker 的 collect 子命令只接受非演示 scope ID，要求本地 WORKER_SCOPE 精确匹配 provider/account/region，使用公司内部注入的临时身份。未验证真实账户身份、权限、全部协议、地域或实际限流。不要外传任何凭据。

```bash
cd backend
go test -tags=nomsgpack ./collector
# 仅在隔离 PostgreSQL 测试数据库配置 TEST_DATABASE_URL，需能创建临时 schema
CMDB_MOCK_OUT="$PWD/../.local-fixtures.json" go test -tags=nomsgpack -count=1 -v ./...
cd ../frontend
npm ci
npm run build
node offline.mjs ../.local-fixtures.json ../cmdb-offline.html
```

未设置 TEST_DATABASE_URL 时跳过 PostgreSQL 集成测试。测试在独立 schema 初始化合成样本并自动清理，导出的是首次授权时的测试接口响应，不读取业务表。离线页面只用于演示阅读，不能管理用户或发起同步。

- 逐项对比 v0.4 与 Go 从合成响应解析的 43 个百度和 42 个火山对象的键及属性。测试分别覆盖四类翻页、缺页拒绝、虚拟节点、网卡目标、多端口成员和重定向。
- PostgreSQL 集成测试通过真实 HTTP 路由验证登录、创建用户、拒绝越界、版本冲突、撤权、注销、失败回滚及重复采集。一个本机测试进程内用 50 个独立用户和预建会话发起 12 轮并发请求，共 600 次，其中 150 次预期越界拒绝。一次实测列表、详情、关系查询 P95 分别为 723、509、705 毫秒。仅 85 个对象，无 TLS 和网关，未计登录时间，与 v0.4 Python 客户端的计时环境不同。仍需按[容量方案](capacity.md)单独验收大规模持续并发。
- 企业 SSO、实际云资源对账、长周期负载、Ansible Runner、费用和补丁管理仍需后续迭代。
