# 多云 CMDB

[查看演示截图及离线版下载说明](docs/demo/README.md)

公司内部的资产、网络、自动化、成本和补丁管理平台。百度智能云与火山引擎在同一迭代交付适配器、模型、资产界面和回归用例。平台代码放在 [1056604657/cmdb](https://github.com/1056604657/cmdb)，业务 Playbook 继续保存在公司 GitLab。

**v0.13 使用 Go + Gin + GORM + PostgreSQL，Vue 3 + TypeScript 独立构建。** 核心 API 和采集器无需 Python 或前端文件。当前实现账号权限、双云资产、关系拓扑、采集和变更记录。仅在公开文档与合成数据上验证，未使用公司云凭据。

[v0.11 至 v0.13 双云关系修复、资源详情与拓扑升级](docs/asset-0.13.md) · [v0.10 云账号筛选与管理员权限](docs/account-iam.md) · [v0.9 账号全景、业务归属与采集核查](docs/release-0.9.md) · [v0.8 全局搜索、侧栏预览与影响分析](docs/asset-explorer.md) · [v0.7 手动采集、定时计划和跨资产返回](docs/asset-sync.md) · [v0.6 资产关系图与标签](docs/asset-paths.md) · [OpenAPI](contracts/openapi.yaml)

从旧版升级时先运行新版 `./cmdb init`，再对每个账号和地域重新采集一次。详见[升级与验证](docs/asset-0.13.md#从-v010-升级)。

在资产台账的标签框输入 `service=api-gateway` 并回车，打开一台服务器，切换到「关系拓扑」标签。点击负载均衡节点可以切到整个入口，比较不同转发分支。

## 公司内网试部署与镜像打包

**请使用 [compose.company.yaml](compose.company.yaml)**。根目录默认 `compose.yaml` 仅供演示，会导入合成数据。公司配置独立命名、独立数据库卷、关闭演示模式。首次登录没有资产，需要登记账号地域、授权并启动对应的采集器。下面在仓库根目录用 Bash 执行，要求 Docker Engine、BuildKit 和 Docker Compose v2.24+。

### 1. 构建并交付镜像

前端使用 Nginx 托管 Vue 静态文件并代理同源 `/api/`。Go 镜像复用于数据库初始化、API 和每个地域的 Worker。构建和传输都不需要云密钥。构建机和部署机应使用相同 CPU 架构。

```bash
docker build -t cmdb-backend:v0.14.0 ./backend
docker build -t cmdb-frontend:v0.14.0 ./frontend
docker pull postgres:16-alpine
docker pull redis:7-alpine
# 在同一台机器部署可以跳过以下导出、传输和导入
set -o pipefail
docker image save cmdb-backend:v0.14.0 cmdb-frontend:v0.14.0 postgres:16-alpine redis:7-alpine | gzip > cmdb-v0.14.0.tar.gz
sha256sum cmdb-v0.14.0.tar.gz compose.company.yaml > SHA256SUMS
```

将压缩包、`compose.company.yaml`、`SHA256SUMS` 和本说明通过公司认可的渠道送到内网。目标机在同一目录运行 `sha256sum -c SHA256SUMS && docker image load -i cmdb-v0.14.0.tar.gz`。也可将应用镜像推到内网镜像库，设置 `CMDB_BACKEND_IMAGE` 和 `CMDB_FRONTEND_IMAGE` 为完整镜像名。若构建机需要企业 CA，在两条 build 命令中加入 `--secret id=build_ca,src=/path/to/ca-bundle.crt`，提供含公共根证书的 CA 包。该挂载只用于构建。

### 2. 初始化并启动

```bash
umask 077
mkdir -p .local
# 只在首次创建，务必备份并保管此文件
if [ ! -f .local/company.env ]; then
  printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .local/company.env
fi
# 新开 shell 后重新定义此函数，后续命令都使用同一个项目
cmdb_compose() { docker compose --env-file .local/company.env -f compose.company.yaml "$@"; }
cmdb_compose config -q
cmdb_compose up -d --wait db redis
(
  read -rsp '首次 ops 密码（12 到 72 字节） ' CMDB_BOOTSTRAP
  echo
  export CMDB_BOOTSTRAP
  cmdb_compose run --rm init
) && cmdb_compose up -d api frontend
cmdb_compose ps
curl -fsS http://127.0.0.1:9361/ >/dev/null
```

在部署机访问 http://127.0.0.1:9361/ ，使用 `ops` 登录。其他机器可通过 SSH 本地端口转发访问，或由公司 HTTPS 网关代理到该地址。可在环境文件中用 `CMDB_PORT` 改端口。仅前端端口绑定到本机回环。PostgreSQL、Redis 仅在 Compose 网络内访问。此配置用于单机内网验证，跨主机数据库要配置 TLS，上线前还需落实备份、网关限流、凭据管理与审计。

### 3. 登记云账号并授权

1. 打开「权限管理 → 云账号登记」。例如选择百度云，账号标识填 `prod-main`，账号名称填「生产账号」，地域填 `bj`。火山引擎使用其地域代码，例如 `cn-beijing`。标识只用非敏感别名。同一厂商的一套 AK/SK 对应一个账号标识，每个地域登记一行。
2. 记下页面返回的范围 ID 和 WORKER_SCOPE。进入「账号授权」，选择用户 `ops` 或指定运维人员、角色「运维」、账号和地域，点击「添加授权」及「保存角色与授权」。只读用户可用「观察者」。平台管理员也要显式分配资产权限。
3. 每个范围独立启动 Worker。仅公司本地采集进程需要云端只读访问权限，云密钥不要提交到 Git、镜像、网页或聊天。

### 4. 启动采集器

优先由公司密钥管理服务注入 Worker 环境变量。以下为单机试运行示例，请按登记结果替换范围 ID 和 WORKER_SCOPE。Docker 管理员可以查看容器环境变量，限制 Docker 权限。使用临时身份时同时注入 WORKER_TOKEN。

```bash
(
  export SCOPE_ID=1 WORKER_SCOPE=baidu/prod-main/bj
  read -rsp '只读 AK ' WORKER_ACCESS; echo
  read -rsp '只读 SK ' WORKER_SECRET; echo
  read -rsp '临时身份 Token，长期凭据留空 ' WORKER_TOKEN; echo
  export WORKER_ACCESS WORKER_SECRET WORKER_TOKEN
  cmdb_compose run -d --no-deps --name "cmdb-worker-$SCOPE_ID" worker
)
docker logs --tail 50 cmdb-worker-1
```

每个范围使用独立的容器名。首次绑定会在云端认证前记录 AK 指纹，登记有误或轮换时按[账号与密钥轮换说明](docs/account-iam.md)操作。进入「采集管理」，先手动触发一次，再配置定时。核对任务状态、账号全景中的采集核查、控制台实际数量及抽样关系。Worker 空闲时可能没有日志。失败时可反馈版本号、厂商、地域、操作代号、脱敏错误和预期数量。不要发请求头、凭据、原始响应或含敏感资产的截图。

### 5. 升级和回退

暂停定时任务，等运行中的任务完成。逐个停止并移除已登记的 Worker 容器（如 `docker stop cmdb-worker-1 && docker rm cmdb-worker-1`），保留其本地配置。停止 API 和前端写入后备份，使用新版本的 Compose 文件和镜像。不要删除数据卷。

```bash
cmdb_compose stop frontend api
cmdb_compose exec -T db pg_dump -U cmdb -Fc cmdb > ".local/cmdb-$(date +%Y%m%d-%H%M%S).dump"
# 确认备份可读并已在隔离库验证恢复后再继续
cmdb_compose run --rm init && cmdb_compose up -d --force-recreate api frontend
```

已有库运行 init 会迁移结构，保留原用户及密码。按第 4 步重建各范围的 Worker 并重新采集。回退时将备份还原到独立空库，使用原配套镜像、Compose 和配置验证后切换。不要混用不同版本的 API 与 Worker。

## 本机体验

安装 Docker Compose v2，在项目根目录通过 Bash 启动演示环境。首次启动生成本机数据库密码，自行设置 ops 登录密码。重复启动使用同一组值，数据库存放在 Compose 卷中。

```bash
export DB_PASSWORD="$(openssl rand -hex 24)"
read -rsp '本机 ops 初始密码（12 到 72 字节）' CMDB_BOOTSTRAP
export CMDB_BOOTSTRAP
docker compose up --build
```

访问 http://127.0.0.1:9361/ 。搜索 10.20.1.11 并选择云服务器，沿两台主机查看各自的集群、云盘和后端。Compose 默认仅用于本机演示。单独运行任一项目、替换公司前端、生成离线样例及测试方法见[交付说明](docs/release-0.5.md)。

| 目录 | 责任 |
| --- | --- |
| [backend](backend) | Go 服务、Casbin 授权、OIDC 令牌验证、采集器、数据库和集成测试 |
| [frontend](frontend) | 独立 Vue 项目，支持替换整个目录 |
| [contracts](contracts/openapi.yaml) | OpenAPI 3 接口定义 |
| [lab](lab) | 独立 SQL 和 Ansible 实验 |

## 首个功能是账号级资源管理

打开一个云账号就能查清资源清单、详细配置、技术隶属、业务与费用归属、上下游依赖、策略和历史。以子网 → VPC、BCC ↔ CCE、BLB → 监听 → 服务器组或 IP 组 → 成员、安全组双向规则作为首批验收场景。网络路径是其中一个视图。未采到的产品与证据必须显式标明。

已加入 50 个独立会话的 HTTP 测试及数据库基准。完整平台仍按[容量方案](docs/capacity.md)单独验收。

| 文档 | 用途 |
| --- | --- |
| [开发计划](docs/plan.md) | 里程碑、首个迭代、工作量假设、交付条件和风险 |
| [双云模型与多接口采集契约](docs/cloud-model.md) | 88 项读取操作、129 项统一字段、两家厂商的差异与来源优先级 |
| [接口清单](model/sources.csv) · [采集依赖](model/collection-plan.csv) · [响应路径](model/response-fields.csv) · [字段对照](model/field-map.csv) | 按 source_id 关联，逐项回查官网文档 |
| [资产中心交互原型](docs/asset-demo.html) | 下载 HTML 后离线打开，17 个合成对象可搜索和双向跳转，无需服务或凭据 |
| [账号全景与资源档案](docs/assets.md) | 5 个用户入口、分产品字段清单、归属管理、覆盖率核对 |
| [资源关联与接口依据](docs/relationships.md) | 资源关系图、BCC 与 CCE、两类后端组、策略和反查、入库约束 |
| [容量与 50 并发](docs/capacity.md) | 部署与连接预算、负载、通过条件、数据库实测与边界 |
| [平台架构与权限](docs/platform.md) | 系统架构图、账号与数据范围、审计、关键表和接口 |
| [云接入与网络拓扑](docs/network.md) | 两家官方 SDK 对照、资源关系图、入站和出站判定 |
| [自动化、成本与安全](docs/modules.md) | 选机执行、月度费用归因、每日巡检与厂商补丁建议 |
| [测试与上线](docs/validation.md) | 无常驻测试环境时的复现步骤、验收场景、灰度与回退 |

## 离线查询

在仓库根目录运行 `python3 model/render.py > cloud-model.html` 即可生成独立的双云字段查询页。用浏览器打开，按资源类型、接口、字段名或 JSON 路径查找。只有点击官网来源链接时才需联网。

## 本地验证

有 Docker、Make 和 Bash 即可运行 `make lab`。用 `make lab-model` 验证双云模型、官方示例路径和合成响应。用 `make lab-bench` 运行独立的 50 客户端数据库基准。安装 [实验依赖](docs/validation.md#本地复现) 后运行 `make lab-ansible`，可再验证从临时数据库选机到执行本地 Playbook 的过程。全部输入均为合成数据，无需云账号、GitLab、SSH 密钥或公司网络。

请勿将真实云密钥、私钥、生产资产快照、账单或巡检清单提交到仓库。
