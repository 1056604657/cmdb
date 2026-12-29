# 多云 CMDB

## 公司服务器首次部署 · 从 main 构建

公司版连接外部 PostgreSQL（百度云 RDS 或自建 PG），默认常驻前端、API 和托管 Worker 三个容器。Compose 不创建数据库服务、PG 数据卷或数据库实例。Linux amd64 主机安装 Git、Docker Engine（启用 BuildKit）、Docker Compose v2.24+、Bash、OpenSSL 和 tar，部署用户须能操作 Docker。初始化无需在宿主机安装 Go、Node 或 PostgreSQL。只在使用脚本逻辑备份、恢复时需要 PostgreSQL 客户端。

### 1. 准备外部数据库

在百度云 RDS 创建专用的 PostgreSQL 空库和登录用户，建议 PostgreSQL 16。使用内网**可写主库**地址，确认容器网络可以解析并连接该地址，RDS 白名单仅放行部署机实际出口地址。请勿连接业务库、演示库或只读副本。数据库用户需有 CONNECT、public schema 的 USAGE 和 CREATE 权限，并能修改自己创建的表和索引。后续迁移使用同一用户，无需超级用户。RDS 控制台已授予等效权限时无需重复授权。

### 2. 配置连接

```bash
git clone --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
# 仅首次创建，已有配置时请保留
test -e .env.rds || install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

```dotenv
PGHOST=填写实际的内网连接域名
PGPORT=5432
PGDATABASE=cmdb
PGUSER=cmdb
PGPASSWORD=填写数据库密码
PGSSLMODE=verify-full
PGSSLROOTCERT=/etc/cmdb/rds-ca.pem
```

- 地址不加协议、端口或路径，端口以实例为准。每行一个参数，等号后直接填写原值，不添加引号，密码中的 `$`、`#`、`=` 均保留。不要执行 source。配置文件不会打包进镜像或提交到 Git。
- 推荐开启 RDS SSL 并使用 `verify-full`，填写匹配证书的域名和部署机上 CA 公共证书的绝对路径。证书只读挂载，容器内 UID 65532 需可读。可选 `verify-ca` 仅验证签发链，`require` 仅要求加密。仅在确认内网实例未启用 SSL 且符合公司要求时显式设为 `disable`，此时连接为明文。后两种模式留空 PGSSLROOTCERT。
- 文件路径可用 `export CMDB_PG_FILE=/绝对路径/连接配置` 指定。没有配置文件时也可通过进程环境注入上述变量。配置文件存在时整组优先读取文件，避免不同环境串库。所有后续命令使用同一配置。请勿将密码或完整 Compose 配置输出发给他人。

### 3. 构建并启动

```bash
bash company.sh init
bash company.sh ps
```

首次 init 构建当前 Git 提交的前后端镜像，核对镜像 ID，提示设置 ops 密码（12 到 72 字节），在外部数据库中迁移表并启动服务。公司版强制关闭 DEMO。访问 http://127.0.0.1:9361/ 。远程电脑可执行 `ssh -L 9361:127.0.0.1:9361 用户@服务器` 后在本地浏览器打开该地址。数据库连接失败先核对地址、白名单、端口、证书、密码和权限，不会回退到本地数据库。

**登录保护**　登录限流由单个 API 进程在内存中完成。每分钟同一本地账号最多 30 次失败或正在验证的请求，所有账号和 OIDC 校验合计最多 300 次。成功验证立即释放对应名额。共用出口 IP 的用户分别计数，重启 API 会清空计数。会话仍存储在 PostgreSQL。多实例部署时应在网关补充统一限流。

**网络要求**　git clone 取得完整源码。首次构建还需要 Docker Hub、Go 模块代理及校验服务、npm 仓库或可用的公司镜像代理。如果网络只放行 GitHub，需先在公司配置依赖访问。若构建容器需要公司 CA，运行 init 前设置 `export CMDB_BUILD_CA=/绝对路径/ca-bundle.crt` 指向可信 CA 证书集合。Docker 拉取基础镜像的信任配置由 Docker Engine 管理。构建前请检查磁盘余量。

**首次接入云账号**　管理员使用 HTTPS 或本机回环地址登录，在「系统管理 → 云账号管理」选择「新增云账号」。选择百度智能云或火山引擎，填写非敏感账号别名、名称和地域（如 bj 或 cn-beijing），录入只读 AK/SK。点击「测试连接」后确认账号身份再保存。测试仅请求该地域 BCC/ECS 列表，不能验证全部产品权限。Key Vault 仅为禁用占位。演示站禁止录入真实密钥。

**授权与采集**　在「权限管理 → 账号授权」给 ops 分配相应地域的运维角色并保存。在「采集管理」先手动采集并核对，再设置定时。公司 Compose 随服务启动 managed-worker，串行处理已托管范围的任务，无需为这些范围另启 Worker。一个云账号的多个地域共用凭据，每个地域单独授权。账号级产品只在归属地域采集，请注意该地域的查看权限。「添加地域」不要求再次填写密钥。

**凭据安全**　页面托管的 AK 和 SK 使用 AES-256-GCM 加密入库，管理接口不返回密钥。请限制 Docker 和主机管理员权限，禁止代理记录请求体。只在公司可信终端输入。首次 init 或升级自动生成 CMDB_CREDENTIAL_KEY，保存在 .local/env/cmdb-company.env（自定义项目名时对应文件名变化）。请在数据库之外单独加密备份该文件。恢复到新项目时，在 restore 之后、upgrade 之前将原 CMDB_CREDENTIAL_KEY 一行安全复制到目标私有环境文件，目标数据库连接单独配置在 .env.rds。丢失原密钥无法解密，切勿直接替换。

**凭据维护**　更新前暂停计划并等待任务结束，确认新 AK 仍属于原账号。更新影响所有地域，下一次任务读取新凭据。移除前关闭所有地域定时计划，移除保留台账、权限及原 AK 指纹，重新接入须使用对应 AK。操作记录在权限管理审计中。从命令行迁移时先停止并移除原账号所有手动 Worker，使用原 AK 录入。需要临时 Token 时仍使用下方命令行方式。

**版本与数据**　`git rev-parse HEAD` 是实际构建版本。脚本只使用已提交文件。先单独构建可运行 `bash company.sh build`。本机镜像清单与正式 Compose 保存在 `.local/releases/<提交号>/`，服务密钥文件保存在 `.local/env/cmdb-company.env`，请备份并保管。单独保管 .env.rds 和 .local。所有命令在仓库根目录执行，备份和恢复请使用绝对路径。

**后续更新**　见[升级与回滚](#升级与回滚)。更换项目名或端口不会隔离外部数据库，恢复必须指定另一个空库。

---

[v0.14 双云数据库、Redis 与 DNS](docs/managed-0.14.md) · [上一稳定版本 v0.15.0](https://github.com/1056604657/cmdb/tree/release/company-0150) · [验收记录](deploy/VALIDATION.md)
[后续开发与验收计划](docs/roadmap-after-0.14.md)

[查看演示截图及离线版下载说明](docs/demo/README.md)

公司内部的资产、网络、自动化、成本和补丁管理平台。百度智能云与火山引擎在同一迭代交付适配器、模型、资产界面和回归用例。平台代码放在 [1056604657/cmdb](https://github.com/1056604657/cmdb)，业务 Playbook 继续保存在公司 GitLab。

**v0.19.1 使用 Go + Gin + GORM + PostgreSQL，Vue 3 + TypeScript 独立构建。** 核心 API 和采集器无需 Python 或前端文件。当前实现账号权限、双云资产、关系拓扑、采集和变更记录。仅在公开文档与合成数据上验证，未使用公司云凭据。

[v0.11 至 v0.13 双云关系修复、资源详情与拓扑升级](docs/asset-0.13.md) · [v0.10 云账号筛选与管理员权限](docs/account-iam.md) · [v0.9 账号全景、业务归属与采集核查](docs/release-0.9.md) · [v0.8 全局搜索、侧栏预览与影响分析](docs/asset-explorer.md) · [v0.7 手动采集、定时计划和跨资产返回](docs/asset-sync.md) · [v0.6 资产关系图与标签](docs/asset-paths.md) · [OpenAPI](contracts/openapi.yaml)

公司版从 v0.15 升级时请先备份，按下方「升级与回滚」执行。

在资产台账的标签框输入 `service=api-gateway` 并回车，打开一台服务器，切换到「关系拓扑」标签。点击负载均衡节点可以切到整个入口，比较不同转发分支。

## 可选离线部署

公司只允许 git clone 时按本文开头部署。需要生成离线包时，在构建机执行 `bash company.sh build` 和 `bash deploy/package.sh /绝对路径/新建的空目录`，交付包位于该目录的上级，文件名含源提交号。仅打包后端与前端两个镜像，Worker 复用后端镜像。详见 [离线部署](deploy/README.md)。旧版内置 PostgreSQL 的包不适用于本流程。

## 授权与 Worker

以下命令仅用于选择手动管理凭据的账号。网页托管账号跳过本节。

用 ops 在「权限管理 → 云账号登记」按账号、地域登记，账号标识用非敏感别名，一套 AK/SK 一个标识。记录范围 ID 与 WORKER_SCOPE。「账号授权」选 ops、运维、指定账号及地域，添加并保存，采集菜单应立即出现。按需为其他用户分配观察者角色。账号授权不会自动包含新地域。

每个范围启动一个 Worker，以下数字与字符串请替换为登记结果。只在公司机器输入云端只读凭据，优先由内部密钥服务注入 WORKER_ACCESS、WORKER_SECRET 和可选 WORKER_TOKEN。Docker 管理员可读取容器环境，务必限制其权限。无需给开发方提供凭据。

```bash
bash company.sh worker 1 baidu/prod-main/bj
docker inspect -f '{{.State.Status}} {{.HostConfig.RestartPolicy.Name}}' cmdb-company-worker-1
docker logs --tail 20 cmdb-company-worker-1
```

应为 running unless-stopped。手动 stop 后须手动 start。首次启动会在云端认证前绑定 AK 指纹，请核对账号。首次在「采集管理」手动采集并对账，确认后再设置定时。任务失败可提供脱敏后的操作代号、错误和数量，勿发送凭据或原始资产。启动成功只证明进程可运行。

## v0.18.2 全量采集与结果核对

每个登记地域自动读取该云厂商已接入的产品，无需勾选。托管 Worker 和外置 Worker 均忽略旧产品配置。已有密钥无需重新录入。升级前核对账号级清单的地域授权，并按下文升级前端、API 与 Worker。查询动作、版本和公开资料链接见 [采集接口清单](backend/collector/operations.json)。

- 在「采集管理」点击「立即采集」，弹窗按批次显示结果。成功项统计入库清单条数，包含子资源。失败项列出失败接口或未完成的依赖及原因。失败组不发布残缺清单，不累计缺失次数。其余成功组一起发布。全部失败或发布失败时保留原批次。旧批次不补造产品明细。
- 选「每天 00:00（北京时间）」并保存计划。首次需要有定时权限的用户开启，已有关闭状态和其他间隔保留。旧的每天计划在下一次执行后对齐零点，需立即调整可先关闭再保存。Worker 按地域排队执行，实际开始时间可能稍晚。
- 「定时采集日报」默认显示昨天，可选今天或历史日期。按实际开始时间的北京时间自然日统计所有可见地域的定时任务，不受下方最近 100 批次限制。没有记录时核对计划、权限与 Worker。账号级清单须在归属地域核对。

| 标识 | 百度智能云 | 火山引擎 |
|---|---|---|
| `object` | BOS 存储桶、地域、多可用区 | TOS 存储桶、地域、项目和访问端点 |
| `cdn` | 域名列表与配置、回源地址、HTTPS | 域名、配置、源站及显式存储桶引用 |
| `cert` | 证书元数据、有效期、指纹 | 证书实例、域名、有效期、签发方 |
| `waf` | 防护域名、实例标识、开关及健康状态 | 防护域名、VPC、负载均衡与证书引用 |
| `firewall` | 云防火墙、规则和边界实例 | NAT 与 VPC 防火墙清单、网关和中转路由器标识 |
| `dedicated` | 物理专线及通道 | 物理专线、专线网关与虚拟接口 |
| `interconnect` | 对等连接及两端网络标识 | 云企业网和挂载实例 |
| `kafka` | 集群、规格、VPC、子网与安全组 | 实例、规格、VPC、子网与公网 IP 引用 |

**账号级数据权限**　DNS、对象存储、CDN、证书，以及百度云防火墙和火山云企业网，共用一个账号级清单归属地域。沿用已有 DNS 归属，否则使用首个登记地域。授权查看这一地域的用户可能看到整个账号的这些清单，包括其他地域的桶名称。实际资源地域以云端返回的字段为准。其他地域将显示由归属地域采集，这不表示归属地域已成功。

**核对范围**　先手动采集，再按地域查看「账号全景 → 采集核查」。新版本登记百度云 65 项、火山引擎 68 项操作，详情调用次数随上游资源数变化。未调用不代表资源为零。数据只包含列出的产品和属性，不读取桶内对象、证书私钥、BGP 密钥或 Kafka 消息，不代表覆盖所有云产品和所有控制台配置。跨地域、跨账号只保留可核实的标识，不把外部引用连到本地同名资源。CDN 源站仅按地址匹配时显示为候选。

**地域兼容性**　[百度云 WAF 官方服务域名表](https://cloud.baidu.com/doc/WAF/s/qjwvyox4n)的广州行与香港指向相同地址，尚无法验证广州专属地址。当前仅对 bj、su、fwh、bd、cd、yq、nj、hkg 构造 WAF 请求。其他地域将报告 WAF 失败，保留旧数据，其他产品可独立更新。所有云端调用仍需在公司环境核实实际权限、地域可用性和清单。

## 资产历史与保护

在「变更中心」选择账号和地域，按产品、资产、字段、风险或时间查询。点击资源名后选择两个成功批次，进入该资产的「关系拓扑」查看新增、移除、修改和留存，点击节点继续追溯。时间定位取不晚于输入时间的最近一次发布。归档库保留原标识、字段、标签与归属，优先与最后一次观测对比。归属修改立即写日志，批次快照固定在发布时。风险提示依据资源类型、关系、具体配置字段和前后值，须结合规则和路由人工判断。观测时间、发布时间、任务发起人均不能证明云端实际操作时间或操作人。

历史沿用当前账号地域授权。基础权限为 asset.read，历史另需 asset.history.read，拓扑和字段来源分别需要 relation.read、asset.evidence.read。在「采集管理 → 采集质量与脱敏诊断」查看各产品覆盖、暂停、待复核、未解析数量和接口耗时，需要 coverage.read。诊断 JSON 只导出操作代号与数字。

启用 Worker 时可通过环境变量调整下表。默认值适合先对账，稳定后再调整。

| 变量 | 默认值 | 作用 |
| --- | ---: | --- |
| CMDB_MISSING_RUNS | 3 | 至少连续缺失的完整发布次数，最低 2 |
| CMDB_MISSING_MINUTES | 60 | 从首次有效缺失到归档至少间隔的分钟数 |
| CMDB_DROP_MIN | 5 | 同产品同类型数量骤降保护的最小减少量 |
| CMDB_DROP_PERCENT | 20 | 同时达到减少量和降幅百分比时暂停自动归档 |

空清单始终保护，最后一项消失也会保持待复核。核对云端数量、只读权限和分页后再重新采集。支持二次查询的资源还要取得明确的不存在错误码，普通 404 或详情失败保持待复核。整批采集失败不推进计数。相同云 ID 重现会尝试恢复原归属，明确的创建时间变化会另起一代。跨地域重复启用同一账号的 DNS 会阻止第二个地域发布，升级前请检查已有配置。

升级会把各范围现有清单和关系作为基线，保留原始日志，不补造早期拓扑。上线后持续保留版本和归档，目前无自动清理。定期检查 PostgreSQL 容量、备份与恢复耗时。历史表包含资产与业务信息，备份按生产数据保护。

## v0.16 资产数据与接口兼容性

- 升级后，新采集确认父资源重建时，依赖父资源身份的端点、节点或规则改用新 UUID。旧归属留在历史版本。不会追溯修改升级前已经录入的归属或风险结果。建议复核曾经重建过的实例及其子资源。
- 台账标签候选按已授权账号和地域提供，最多展示 300 个，仍支持手动输入。暂停、缺失或仅保留上次标签的资产不会命中精确标签查询。详情页和历史页会标明沿用字段。
- 历史批次每次加载 200 项，支持按时间定位。对比时默认突出变化和待核实关系，可勾选显示未变化关系。详情页的四个页签支持 Tab、Enter 和空格。
- 本次调整了资产历史相关 JSON 字段，前端和 API 应一起升级。自研前端请按 OpenAPI 更新。历史行和节点如 Resource、Native、LastSeen 分别改为 resource、native_id、last_seen。原始变更记录的 Batch、Time、Diff 等改为小写，未解析引用改为 relation 和 target。业务字段名与云标签键保持原样。IAM 接口沿用原格式。

## 历史容量维护

默认永久保留，不会定时删除。以下命令作用于整个部署的全部账号。运维人员可以在维护窗口预估保留最近 365 天时可清理的记录数。天数允许 1 至 36500。

```bash
bash company.sh history 365
```

检查 history_bytes（版本、发布和变更表及其索引占用）、expired_batches（可清理发布数）和 expired_versions（可清理版本数）。预估也会短暂锁定相关表，若有写入冲突会直接失败。预估后若已过一段时间，实际范围可能变化。

**以下命令会永久删除部分历史快照。** 仅在确认公司保留要求、停止 Worker、按下方步骤完成备份并验证可恢复后执行。保持外部数据库可用，执行后用 upgrade 恢复应用，再按原配置启动 Worker。

```bash
bash company.sh history 365 --apply
```

保留迁移基线、窗口前最后一批、当前及归档版本的起始批次、归档和待复核资源的最后观测批次及其快照。变更日志与采集任务记录保留，但被清理的发布不能再通过变更中心回看。PostgreSQL 通常会复用清理后的空间，磁盘文件不一定立刻缩小。

## 升级与回滚

暂停定时、等待采集完成，记录旧提交号、项目名和端口，单独备份 .env.rds 及 .local/env 下的主密钥文件。手动创建的 Worker 需要单独停止并移除，例如 `docker stop cmdb-company-worker-1` 和 `docker rm cmdb-company-worker-1`。请保留旧镜像和原数据库。

**备份**　可执行 `bash company.sh stop` 后在 RDS 控制台制作快照，确认成功后再升级。也可以安装与服务器主版本一致的 PostgreSQL 客户端（pg_dump、pg_restore、psql）执行以下逻辑备份。备份命令会停止前端、API 和托管 Worker，主机也须能访问 RDS。备份数据按生产资产保护。

```bash
bash company.sh backup "$PWD/before.dump"
```

**升级**　从 main 部署时执行以下命令。托管 Worker 自动启动，手动 Worker 在核对后按需重建。数据库连接参数变更后也要重建服务。

```bash
git pull --ff-only origin main
bash company.sh build
bash company.sh upgrade
bash company.sh ps
```

**回滚**　停止新版和所有手动 Worker，切回支持外部 PG 的旧提交，准备独立恢复库。将 .env.rds 复制到 .env.recovery 并修改为恢复库地址及库名。用 RDS 快照恢复到新实例时跳过 restore。逻辑恢复仅面向新建空库，要求绝对路径。恢复仅包含备份时的数据。

```bash
bash company.sh stop
git switch --detach 旧提交号
export COMPOSE_PROJECT_NAME=cmdb-recovery CMDB_PORT=9461
export CMDB_PG_FILE="$PWD/.env.recovery"
install -m 600 .local/env/cmdb-company.env .local/env/cmdb-recovery.env
bash company.sh build
bash company.sh restore "$PWD/before.dump"
bash company.sh upgrade
bash company.sh ps
```

旧版升级后如仍有原项目的 Redis 容器，确认项目名和用途后可单独停止移除，例如默认项目执行 `docker stop cmdb-company-redis-1` 和 `docker rm cmdb-company-redis-1`。云账号中可选的 Redis 采集项仅用于登记云资产。

**从旧内置库迁移**　如已有旧版数据，在切换代码前使用旧脚本备份并停止旧服务，保留原卷和凭据主密钥。更新代码并构建后，将备份恢复到独立 RDS 空库，再执行 upgrade。切勿将旧内置版 Compose 当作外部数据库版本回退。

## 本机体验

安装 Docker Compose v2，在项目根目录通过 Bash 启动演示环境。首次启动生成本机数据库密码，自行设置 ops 登录密码。重复启动使用同一组值，数据库存放在 Compose 卷中。

```bash
export DB_PASSWORD="$(openssl rand -hex 24)"
read -rsp '本机 ops 初始密码（12 到 72 字节）' CMDB_BOOTSTRAP
export CMDB_BOOTSTRAP
docker compose -f compose.demo.yaml up --build
```

访问 http://127.0.0.1:9361/ 。搜索 10.20.1.11 并选择云服务器，沿两台主机查看各自的集群、云盘和后端。该独立文件含临时 PostgreSQL，仅用于本机演示。单独运行任一项目、替换公司前端、生成离线样例及测试方法见[交付说明](docs/release-0.5.md)。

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

### v0.19.1 资产更新状态

账号全景的资产和服务器数量按已发布批次中实际采到的记录统计。未更新与待复核的旧记录分开列出，可展开查看上次采到的批次。拥有采集查看权限时，页面同时提示发布批次失败的产品和后续未发布任务。独立清单对账将历史记录、重复原生 ID 与真正的单边差异分开，输入仅在浏览器内处理。

### v0.19 账号架构导览

在「账号全景 → 架构导览」按账号和地域选择范围。可从请求转发、服务器归属、网关地址转换、防火墙和集群五个问题进入，按名称、原生 ID、人工登记的业务或 service 标签查找资源。点击节点打开详情，关闭后保留当前视角。

- 服务器网络归属使用嵌套边框，同一子网的主机和网卡合并展示。其他关系按类型拆分，共同路径在同页合并，箭头标明关系。每页最多六条路径，本页资源数按类型和 ID 去重。
- 导览复用授权范围内的已发布关系，排除未更新与待复核资产。候选路径需要进一步核实，配置图不能证明流量实际可达。未采到路径时可在采集核查中核对权限、产品结果和未解析引用。
- 此版本沿用现有 API 和数据库结构，需同时具有资产读取和关系查看权限。采集期间如果批次变化，请刷新后再查。

### v0.17 采集核查

在「账号全景 → 采集核查」按账号、地域查看最近任务的产品接口调用状态。成功时间与清单对应最后一次发布的批次。地域发现使用 BCC/ECS DescribeRegions，仅提示计算服务可用地域。未显示的地域可能未配置或未授权，发现失败不影响已配置地域采集。管理员需在云账号管理中添加实际使用的地域。

VPN 网关自动采集。百度云按 VPC 查询，火山引擎按地域分页。仅采集网关属性，不保存隧道密钥。

独立清单对账使用相同账号、地域、资源类型的唯一原生 ID，每行一个，在浏览器内核对双向差集。暂停及待复核记录单列。对账只说明所选类型的 ID 差异，不证明属性或实际访问关系。云上生产验证仍需在公司环境进行。

### v0.18 关系核验与升级

使用上文公司版升级流程，先备份，再升级 API、Worker 与前端。数据库初始化会扩充 edges 和 runs，已有资产无需重新导入。升级后按地域手动采集一次，旧批次没有保存的关系证据不会被追溯补写。

- 在资产详情查看直接关系与核验依据。两端一致表示两份当前配置相互印证。资源 ID 表示明确的引用。父级查询表示在指定父资源下查到子资源。候选路径仅供核查，不作为已确认的依赖传播。
- 在账号全景的采集核查中查看单独列出的未关联资产和冲突引用。网卡、云盘、子网、集群等引用出现矛盾时，受影响的引用保留为待核实，不进入已确认路径。未挂载云盘可能是正常库存。
- 在变更中心按批次查看历史关系。直接关系与历史关系需要 relation.read，接口与字段路径另需 asset.evidence.read，历史快照另需 asset.history.read。
- 采集核查包含 51 类资源的关键字段检查。只读 API 数据无法证明真实业务访问，跨账号、跨地域依赖需独立核实。

本地回归需独立测试库。后端在 backend 目录设置 TEST_DATABASE_URL 并运行 `CMDB_SCALE_TEST=1 go test -count=1 -tags=nomsgpack ./...`。前端在 frontend 目录运行 `npm ci && npm run build`。仅对已重采双云合成数据的本机演示站设置 CMDB_UI_URL 和临时 CMDB_BOOTSTRAP，在仓库根目录使用装有 Playwright 和 Chromium 的测试环境执行 `CMDB_AUDIT_UI=1 python3 frontend/tests/asset_ui.py live`。
