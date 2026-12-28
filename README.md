# 多云 CMDB

## 公司服务器首次部署 · 从 main 构建

在 Linux amd64 服务器安装 Git、Docker Engine（启用 BuildKit）、Docker Compose v2.24+、Bash、OpenSSL 和 tar。部署账号须能操作 Docker。无需传输离线包，无需宿主机安装 Go、Node 或 PostgreSQL。

```bash
git clone --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
bash company.sh init
bash company.sh ps
```

首次 init 自动构建当前 Git 提交的前后端镜像，按摘要取得 PostgreSQL 16 和 Redis 7，核对镜像 ID，提示设置 ops 密码（12 到 72 字节），初始化空库并启动服务。公司版强制关闭 DEMO。根目录的 `docker compose up` 使用演示配置，请使用上述脚本。访问 http://127.0.0.1:9361/ 。远程电脑可执行 `ssh -L 9361:127.0.0.1:9361 用户@服务器` 后在本地浏览器打开该地址。

**网络要求**　git clone 取得完整源码。首次构建还需要 Docker Hub、Go 模块代理及校验服务、npm 仓库或可用的公司镜像代理。如果网络只放行 GitHub，需先在公司配置依赖访问。若构建容器需要公司 CA，运行 init 前设置 `export CMDB_BUILD_CA=/绝对路径/ca-bundle.crt` 指向可信 CA 证书集合。Docker 拉取基础镜像的信任配置由 Docker Engine 管理。构建前请检查磁盘余量。

**首次接入云账号**　管理员使用 HTTPS 或本机回环地址登录，在「系统管理 → 云账号管理」选择「新增云账号」。选择百度智能云或火山引擎，填写非敏感账号别名、名称和地域（如 bj 或 cn-beijing），录入只读 AK/SK。点击「测试连接」后确认账号身份再保存。测试仅请求该地域 BCC/ECS 列表，不能验证全部产品权限。Key Vault 仅为禁用占位。演示站禁止录入真实密钥。

**授权与采集**　在「权限管理 → 账号授权」给 ops 分配相应地域的运维角色并保存。在「采集管理」先手动采集并核对，再设置定时。公司 Compose 随服务启动 managed-worker，串行处理已托管范围的任务，无需为这些范围另启 Worker。一个云账号的多个地域共用凭据和附加产品设置，每个地域单独授权。DNS 只在首次登记的归属地域采集。「添加地域」不要求再次填写密钥。

**凭据安全**　页面托管的 AK 和 SK 使用 AES-256-GCM 加密入库，管理接口不返回密钥。请限制 Docker 和主机管理员权限，禁止代理记录请求体。只在公司可信终端输入。首次 init 或升级自动生成 CMDB_CREDENTIAL_KEY，保存在 .local/env/cmdb-company.env（自定义项目名时对应文件名变化）。请在数据库之外单独加密备份该文件。恢复到新项目时，在 restore 之后、upgrade 之前将原 CMDB_CREDENTIAL_KEY 一行安全复制到目标私有环境文件，保留新数据库密码。丢失原密钥无法解密，切勿直接替换。

**凭据维护**　更新前暂停计划并等待任务结束，确认新 AK 仍属于原账号。更新影响所有地域，下一次任务读取新凭据。移除前关闭所有地域定时计划，移除保留台账、权限及原 AK 指纹，重新接入须使用对应 AK。操作记录在权限管理审计中。从命令行迁移时先停止并移除原账号所有手动 Worker，使用原 AK 录入。需要临时 Token 时仍使用下方命令行方式。

**版本与数据**　`git rev-parse HEAD` 是实际构建版本。脚本只使用已提交文件。先单独构建可运行 `bash company.sh build`。本机镜像清单与正式 Compose 保存在 `.local/releases/<提交号>/`，数据库环境文件保存在 `.local/env/cmdb-company.env`，请备份并保管。不要删除 .local 或数据库卷。所有命令在仓库根目录执行，备份和恢复请使用绝对路径。

**后续更新**　暂停采集、等待任务完成，按「升级与回滚」停止并移除 Worker。先记下旧提交和端口，保留旧镜像，执行 `bash company.sh backup "$PWD/before.dump"`。再依次执行 `git pull --ff-only origin main`、`bash company.sh build` 和 `bash company.sh upgrade`，核对后仅重新创建原有手动 Worker。源码方式不执行 load。回退时先停止新 Worker 和应用，在同一仓库执行 `git switch --detach 旧提交号`，用独立项目名和端口执行下方 restore 和 upgrade，保留原库。恢复后只包含备份时的数据。

---

[v0.14 双云数据库、Redis 与 DNS](docs/managed-0.14.md) · [上一稳定版本 v0.15.0](https://github.com/1056604657/cmdb/tree/release/company-0150) · [验收记录](deploy/VALIDATION.md)
[后续开发与验收计划](docs/roadmap-after-0.14.md)

[查看演示截图及离线版下载说明](docs/demo/README.md)

公司内部的资产、网络、自动化、成本和补丁管理平台。百度智能云与火山引擎在同一迭代交付适配器、模型、资产界面和回归用例。平台代码放在 [1056604657/cmdb](https://github.com/1056604657/cmdb)，业务 Playbook 继续保存在公司 GitLab。

**v0.16 使用 Go + Gin + GORM + PostgreSQL，Vue 3 + TypeScript 独立构建。** 核心 API 和采集器无需 Python 或前端文件。当前实现账号权限、双云资产、关系拓扑、采集和变更记录。仅在公开文档与合成数据上验证，未使用公司云凭据。

[v0.11 至 v0.13 双云关系修复、资源详情与拓扑升级](docs/asset-0.13.md) · [v0.10 云账号筛选与管理员权限](docs/account-iam.md) · [v0.9 账号全景、业务归属与采集核查](docs/release-0.9.md) · [v0.8 全局搜索、侧栏预览与影响分析](docs/asset-explorer.md) · [v0.7 手动采集、定时计划和跨资产返回](docs/asset-sync.md) · [v0.6 资产关系图与标签](docs/asset-paths.md) · [OpenAPI](contracts/openapi.yaml)

公司版从 v0.15 升级时请先备份，按下方「升级与回滚」执行。

在资产台账的标签框输入 `service=api-gateway` 并回车，打开一台服务器，切换到「关系拓扑」标签。点击负载均衡节点可以切到整个入口，比较不同转发分支。

## 可选方式 · 已有 v0.16.0 离线包

应用源码固定在 `660d740139821e6a7cde854a098050ad14cc9995`，镜像清单见 images.lock。四个镜像均随包交付。部署机只需 Docker Engine、Compose v2.24+、Bash、OpenSSL、tar 和 sha256sum。无需源码、Git、Go、Node、镜像仓库或联网编译。请为 Docker 和备份预留磁盘空间。管理员须能操作 Docker。此方案用于单机内网部署，未配置高可用。

## 离线包首次安装

先在包和校验文件所在目录执行 `sha256sum -c cmdb-company-0.16.0.sha256`，核对外部发布的包哈希。以下命令在同一台主机按顺序执行。

```bash
mkdir cmdb-0160
tar -xf cmdb-company-0.16.0-linux-amd64.tar -C cmdb-0160
cd cmdb-0160
bash company.sh load
bash company.sh init
bash company.sh ps
```

load 校验文件、导入镜像并核对镜像 ID。init 输入一次 ops 密码（12 到 72 字节），自动生成并保留 .local/cmdb-company.env，启动 PostgreSQL 和 Redis，等待健康检查，通过一次性 init 迁移后启动 API、Nginx。保管好环境文件和数据库卷。重复初始化保留已有密码。公司 Compose 强制 CMDB_DEMO=0，独立空库的账号与资产初始均为零。切勿连接演示库。初始化失败先排查密码及数据库日志，再重试。

本机访问 http://127.0.0.1:9361/ ，远程可用 `ssh -L 9361:127.0.0.1:9361 用户@服务器` 或在同机配置 HTTPS 反向代理。端口冲突可在初始化前 export CMDB_PORT=9461，后续保持一致。仅前端绑定回环地址，数据库与 Redis 只在容器网络内开放。仅纯部署可以离线，真实采集须允许 Worker 访问云 API。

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

## 新产品开关

默认延续 v0.13.1 的核心清单。开通对应只读权限后，在首次创建 Worker 时选择下例替代上面的启动命令。已有 Worker 需要先暂停计划、等待任务完成，再停止并移除旧容器后重新创建。不要在同一范围重复启动。

```bash
# 百度 RDS、Redis、公网 DNS
WORKER_PRODUCTS=rds,redis,dns bash company.sh worker 1 baidu/prod-main/bj
# 火山 MySQL、PostgreSQL、Redis、公网 DNS
WORKER_PRODUCTS=rds,postgres,redis,dns bash company.sh worker 2 volcengine/prod-data/cn-beijing
```

DNS 属于账号级产品，每个账号只在一个指定地域启用。记录会按该地域的权限展示，只在本范围查找解析候选。切勿把 DNS 记录误判为访问路径。停用产品后保留原清单，标记暂停。已启用的接口若权限不足或采集失败，整批不发布，排除问题后再试。首次升级建议先保持核心采集，再逐个启用产品核对。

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

**以下命令会永久删除部分历史快照。** 仅在确认公司保留要求、停止 Worker、按下方步骤完成备份并验证可恢复后执行。保留数据库和 Redis 运行，执行后用 upgrade 恢复应用，再按原配置启动 Worker。

```bash
bash company.sh history 365 --apply
```

保留迁移基线、窗口前最后一批、当前及归档版本的起始批次、归档和待复核资源的最后观测批次及其快照。变更日志与采集任务记录保留，但被清理的发布不能再通过变更中心回看。PostgreSQL 通常会复用清理后的空间，磁盘文件不一定立刻缩小。

## 升级与回滚

升级前用 `docker system df` 及 `df -h` 核对 Docker 数据目录和备份目录的可用空间。离线包是压缩镜像，升级还要容纳备份、新旧容器的临时层和数据库增长，使用 vfs 的主机尤其要留足空间。若切换容器时遇到磁盘不足，先保持 Worker 停止并确认升级前的备份有效。扩容后优先在新版目录用原项目名和原环境文件重试 `bash company.sh upgrade`。切勿清除数据卷或执行全局 Docker 清理。若数据库状态异常，按下方步骤在独立空库恢复升级前的备份。

仅用于兼容的公司版 PostgreSQL 16。先暂停定时、等待任务结束，记录端口、所有 Worker 的 ID、范围及内部密钥引用。保留旧包、环境文件、旧卷和原部署目录。每个 Worker 执行以下停止和移除命令。备份会停止前端、API 和托管 Worker，使用此前不存在的绝对路径并妥善保管。

```bash
docker stop cmdb-company-worker-1
docker rm cmdb-company-worker-1
bash company.sh backup "$PWD/before.dump"
```

将新版解压到相邻的新目录，复制原 .local/cmdb-company.env 到新版同一相对路径，保持项目名 cmdb-company 和卷名不变。在新目录执行以下命令，使用新镜像迁移并重建应用。核对登录、权限和资产，按前述步骤重新创建 Worker，按范围重新采集后再恢复计划。

```bash
bash company.sh load
bash company.sh upgrade
```

升级前建议先演练恢复。回退时停止新 Worker，执行新版 `bash company.sh stop`。在旧版本目录使用旧包和全新项目名，将升级前的备份恢复到独立空库，原库保留。回退会失去备份之后的变更，切换前须先核对。以下示例用独立端口，验证后切换网关并按原范围重建 Worker。后续操作保留项目名和端口，容器名前缀也会相应变更。

```bash
export COMPOSE_PROJECT_NAME=cmdb-recovery CMDB_PORT=9461
bash company.sh load
bash company.sh restore "$PWD/before.dump"
bash company.sh upgrade
bash company.sh ps
```

不要执行 down -v。restore 要求空库并在一个事务中恢复。部署包与备份分别保管，不要把 .local 或 dump 放入交付包。

## 构建机重新制作固定版离线包

部署机直接用上方离线包。以下仅供构建机，在包含 deploy 脚本的仓库根目录执行。使用独立工作树固定应用代码，数据库依赖按摘要拉取。构建需要访问公开依赖，企业 CA 可用 Docker build 的 --secret id=build_ca,src=/path/to/ca-bundle.crt 传入。各次编译以包内完整镜像 ID 为准。

```bash
rev=660d740139821e6a7cde854a098050ad14cc9995
git worktree add --detach ../cmdb-build-0160 "$rev"
for s in backend frontend; do
  docker build --label org.opencontainers.image.revision="$rev" -t cmdb-$s:v0.16.0 ../cmdb-build-0160/$s
done
pg=postgres@sha256:e7642ac3e515e24afb33f63eb6a21f3326e4c0ae6110129f5ef206ee48502c93
rd=redis@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe
docker pull "$pg" && docker tag "$pg" cmdb-postgres:16-f67ed0fd7192
docker pull "$rd" && docker tag "$rd" cmdb-redis:7-bb8953020f65
bash deploy/package.sh ../bundle16
sha256sum ../cmdb-company-0.16.0-linux-amd64.tar
```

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
