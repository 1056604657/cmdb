# CMDB 公司版 v0.16.0 · Linux amd64

应用源码固定在 `660d740139821e6a7cde854a098050ad14cc9995`，镜像清单见 images.lock。四个镜像均随包交付。部署机只需 Docker Engine、Compose v2.24+、Bash、OpenSSL、tar 和 sha256sum。无需源码、Git、Go、Node、镜像仓库或联网编译。请为 Docker 和备份预留磁盘空间。管理员须能操作 Docker。此方案用于单机内网部署，未配置高可用。

## 首次安装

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

仅用于兼容的公司版 PostgreSQL 16。先暂停定时、等待任务结束，记录端口、所有 Worker 的 ID、范围及内部密钥引用。保留旧包、环境文件、旧卷和原部署目录。每个 Worker 执行以下停止和移除命令。备份会停止前端及 API，使用此前不存在的绝对路径并妥善保管。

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
