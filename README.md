# 多云 CMDB 公司版部署

从 GitHub 的 `main` 分支部署。运行前端、API 和采集 Worker，连接外部 PostgreSQL（百度云 RDS 或自建）。公司版关闭 DEMO，不启动 PostgreSQL 或 Redis。宿主机无需安装 Go、Node.js，也无需手动编译或传包。

**推荐使用 [独立容器部署](deploy/independent.md)**。支持单机、CMDB 与 Ansible 分机、采集 Worker 单独部署。只需 Docker Engine，可沿用现有数据库和密钥。下文是保留的 Compose 方案，两种方式不要同时运行同一组件。

## 1. 准备服务器和数据库

- Linux x86_64，安装 Git、Bash、OpenSSL、tar、Docker Engine（启用 BuildKit）和 Docker Compose v2.24+。部署用户须能运行 Docker。
- 构建时需访问 GitHub、Docker Hub、Go 模块代理及校验服务、npm 仓库。若公司代理需要自有 CA，构建前执行 `export CMDB_BUILD_CA=/绝对路径/ca-bundle.crt`。
- 在 PostgreSQL（建议 16）创建专用空库和用户，例如都叫 `cmdb`。授予该用户数据库的 `CONNECT` 和 `public` schema 的 `USAGE`、`CREATE` 权限。后续升级使用同一用户。
- 在 RDS 白名单或安全组放行部署机的实际出口 IP 和数据库端口。准备可写主库的内网域名和 RDS CA 证书。

## 2. 拉取代码，配置数据库

```bash
git clone --depth 1 --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
test -e .env.rds || install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

以下为示例，按实例实际参数修改。后续部署命令均在仓库根目录执行。

```dotenv
PGHOST=主库内网域名
PGPORT=5432
PGDATABASE=cmdb
PGUSER=cmdb
PGPASSWORD=数据库密码
PGSSLMODE=verify-full
PGSSLROOTCERT=/etc/cmdb/rds-ca.pem
```

- `PGHOST` 只填容器可访问的域名，不带协议、端口或路径。每行一个参数，值不加引号，密码中的 `$`、`#`、`=` 原样填写。不要执行 `source .env.rds`。
- 推荐 `verify-full`。数据库须启用 TLS，域名须匹配证书。将 CA 证书放在部署机上，`PGSSLROOTCERT` 填文件绝对路径，部署用户及容器 UID 65532 均须可读。仅当自建库未启用 TLS 且公司允许明文内网连接时，才使用 `PGSSLMODE=disable` 并留空 `PGSSLROOTCERT`。

## 3. 首次启动和登录

```bash
bash company.sh init
bash company.sh ps
```

`init` 自动从当前 Git 提交构建并校验镜像、初始化数据库、启动服务。按提示设置管理员 `ops` 的初始密码（12–72 字节）。确认 `frontend`、`api` 和 `managed-worker` 均为运行状态。

**立即分别加密备份 `.env.rds` 和 `.local/env/cmdb-company.env`。** 后者包含解密云账号 AK/SK 和 GitLab 只读令牌的主密钥。重装或恢复时必须保留原密钥，仅备份数据库无法恢复凭据。

默认只监听部署机的 `127.0.0.1:9361`。在个人电脑执行以下命令并保持连接，浏览器打开 [http://127.0.0.1:9361/](http://127.0.0.1:9361/)，用 `ops` 和刚设置的密码登录。团队访问请在部署机配置公司 HTTPS 反向代理，转发到该地址。

```bash
ssh -N -L 9361:127.0.0.1:9361 用户名@服务器地址
```

## 4. 接入云账号并验收

1. **系统管理 → 云账号管理 → 新增云账号**，填写账号别名、地域和只读 AK/SK。测试连接依次尝试云服务器、VPC 和公网 IP 列表，任一列表可读即通过。若三者均不可读，可保存后通过完整采集验证其他产品。保存后由托管 Worker 采集，无需手动启动其他 Worker。
2. **权限管理 → 账号授权**，为 `ops` 分配对应账号、地域的运维角色。管理员也需要数据授权，新增地域后要补授权。
3. **采集管理 → 立即采集**，逐项检查成功和失败结果。用实例 ID 在资产台账核对 IP、标签、规格和关系拓扑，再启用定时采集。采集失败可能保留旧数据。
4. **成本中心 → 账单同步**，确认凭据具备账单只读权限，选一个已结账月份与云控制台核对应付和摊销。账单按账号自动同步，集团代付需检查不同凭据可见的费用是否重叠。

成本中心要求同一账号所有已接入地域均有相应权限。升级后已有角色不会自动扩权。

| 操作 | 权限 |
| --- | --- |
| 查看账单总览 | `asset.read`、`cost.read` |
| 查看明细和增减分析 | 总览权限加 `cost.detail`，导出另加 `cost.export` |
| 查看成本优化 | 明细权限加 `relation.read`，处理建议另加 `cost.optimize` |
| 重新同步账单或管理监控 | 在相应查看权限上加 `cost.sync` |
| 设置预算 | `cost.read`、`cost.budget` |

云监控默认关闭，账单和闲置资源检查可直接使用。需要规格建议时，先确认监控 API 权限、配额及费用，再到 **成本优化 → 监控设置** 按地域启用。百度云需填写 BCM 用户 ID。

### 可选接入自建 GitLab

已有部署先按第 6 节升级，完成数据库迁移。以管理员身份打开 **系统管理 → GitLab 接入**。GitLab 可只部署在百度云内网，确保 CMDB 的 `api` 容器能解析并访问它的服务地址。在 GitLab 所在 BCC 的安全组中按需放行 CMDB 的实际来源 IP 和 GitLab 服务端口。

1. 选择已有的私有 Ansible 项目，或用 [automation/ansible](automation/ansible/) 初始化独立仓库。推荐使用此项目专用的 Reporter 令牌，授予 `read_api` 以读取仓库归档。
2. 填服务地址（如 `https://gitlab.example.internal:8443`）、项目路径（如 `ops/cmdb-ansible`）或数字 ID、分支 `main` 和令牌。独立仓库的子目录留空。若使用公司内部 CA，展开高级选项粘贴 CA 公共证书。
3. 点击 **测试连接 → 保存配置 → 同步目录**，核对提交号和 Playbook 列表。无需维护模板清单。当前支持一个仓库。同步本身不会连接目标服务器。

**临时内网 HTTP 测试**　填写如 `http://192.168.1.10:8080` 的 GitLab 地址，勾选 **允许内网 HTTP 测试**，使用单独的短期只读令牌，再按上述步骤操作。HTTP 会明文传输令牌和仓库内容，仅限私有内网 IP 或解析到私有地址的域名。重新进入页面后需再次勾选。访问 CMDB 管理页面仍使用 HTTPS 或第 3 节中的 SSH 隧道。

[仓库导入命令、证书要求和故障处理](automation/README.md#gitlab-接入和发版)

### 可选启用 Ansible 批量执行

1. 在 **系统管理 → 权限管理** 按账号和地域[分配执行权限](automation/README.md#授权)。升级前请核对现有角色。**本版直接执行，原有 Bash 和自定义 Playbook 权限不再要求审批或首台放行。**
2. 按[执行器部署和公钥登记](automation/README.md#部署独立执行器)准备普通用户 `ansible`、专用 SSH 密钥和可信主机公钥。升级后请重新同步 GitLab 目录。仅使用 Bash 时无需 GitLab。
3. 在 CMDB 仓库根目录执行 `bash automation/worker.sh up`。一条命令启动 Worker 和隔离的 Ansible 容器。复用外部 PostgreSQL。首次构建需访问 Alpine 软件源和 PyPI。查看状态和日志用 `bash automation/worker.sh ps` 和 `bash automation/worker.sh logs`。
4. 进入 **自动化 → 批量执行**，选择服务器，选择 GitLab Playbook 或编写 Bash，设置并发数，核对清单后确认执行。任务页显示 Ansible 日志、每台主机结果和输出。定时执行仅开放给只读 Linux 巡检，失败和告警见「提醒」。

## 5. 排查启动问题

在默认项目名下查看最近 100 行日志，按需替换服务名为 `frontend`、`api` 或 `managed-worker`。

```bash
bash company.sh ps
docker logs --tail 100 cmdb-company-api-1
docker logs --tail 100 cmdb-company-managed-worker-1
```

- 初始化失败时直接看 `init` 的终端输出。连接超时检查内网域名、端口和白名单，证书错误检查域名及 CA 路径，建表失败检查数据库和 schema 权限。
- 更改数据库连接参数后，确认主密钥文件仍在，执行 `bash company.sh upgrade` 重建服务。请勿把配置文件、密钥或含敏感信息的日志提交到 Git。

### 采集长时间未完成

升级初始化及后续采集会自动清理旧采集记录。每个云账号（同一云厂商、同一账号的所有地域合计）只保留最近两次已结束的任务，排队和执行中的任务另列。定时日报和采集诊断仅能查询保留的批次。资产变更历史、审计和账单不受影响。

凭据验证与资产发布单独判断。任何产品返回有效清单（包括空列表）即可验证该接口的读取权限，地域目录不算。部分产品失败但已发布的批次显示「已完成」，展开记录查看未更新的产品和原因。若只读到部分分页、详情不完整导致没有任何产品可发布，或写库失败，会显示「已读取 · 未发布」，保留原有台账。

在 **采集管理 → 查看进度** 或展开 **采集记录** 查看批次号、当前接口、页数、等待时长和最近 40 条日志。弹窗每秒查询当前批次，列表每 5 秒刷新。接口记录数可能包含同一资源的多次查询，最终资产数以发布后的台账为准。

- **排队中** 表示尚未被领取。托管 Worker 按顺序处理各地域，其他账号的任务可能仍在运行。
- **采集中** 时，若心跳仍在更新但进展不变，查看当前接口和重试情况。数据库发布事务期间暂停心跳。托管 Worker 的普通 HTTP 接口会显示重试原因与间隔，TOS 使用独立 SDK。Worker 每分钟检查中断任务，心跳超过 5 分钟未更新且未锁定发布的批次标为超时，不自动重跑。旧版无心跳的批次按开始时间 4 小时处理。
- 在部署机执行 `docker logs -f --since 30m cmdb-company-managed-worker-1`，按 `batch=批次号` 对照。历史批次无法补录升级前的过程日志。

## 6. 升级与回滚

### 备份并升级

暂停定时采集，等待任务结束。如果已启用自动化，在升级或回滚前暂停提交、等队列清空后运行 `bash automation/worker.sh stop`。该执行器独立于 `company.sh stop`。记录旧提交号，确认已备份配置与主密钥，并保留旧镜像和 `.local/releases`。如另有手动 Worker，需单独停用。

```bash
git rev-parse HEAD
bash company.sh stop
```

**在 RDS 控制台创建快照并确认成功后再继续。** 也可改用 `bash company.sh backup "$PWD/before.dump"` 备份到未使用的绝对路径。逻辑备份和恢复需在部署机安装与数据库同主版本的 PostgreSQL 客户端（psql、pg_dump、pg_restore）。

```bash
git pull --ff-only origin main
bash company.sh build
bash company.sh upgrade
bash company.sh ps
```

`upgrade` 执行数据库迁移并重建服务。登录后重新采集一次并按第 4 步核对。已启用自动化时，核对 GitLab 版本并从新提交重新运行 `bash automation/worker.sh up`。

### 回滚到独立恢复库

从升级前的 RDS 快照恢复到新实例，或为逻辑备份创建空库。以下示例使用原部署目录、独立项目和本机端口 9461。将“旧提交号”替换为升级前记录的值。

```bash
bash company.sh stop
git switch --detach 旧提交号
install -m 600 .env.rds .env.recovery
vi .env.recovery
```

**确认 `.env.recovery` 指向恢复库，切勿指向生产库。** 以下命令在同一终端执行，沿用原主密钥和保留的旧版镜像。只有旧版构建记录或镜像缺失时才需先执行 `bash company.sh build`。

```bash
export COMPOSE_PROJECT_NAME=cmdb-recovery CMDB_PORT=9461
export CMDB_PG_FILE="$PWD/.env.recovery"
install -m 600 .local/env/cmdb-company.env .local/env/cmdb-recovery.env
# 仅使用逻辑备份恢复空库时，取消下一行的注释。RDS 快照恢复跳过此行。
# bash company.sh restore "$PWD/before.dump"
bash company.sh upgrade
bash company.sh ps
```

通过 9461 端口验证登录、资产和账号凭据，确认无误后切换反向代理。恢复库只包含备份时的数据。

离线部署时，在构建机执行 `bash company.sh build` 和 `bash deploy/package.sh /绝对路径/新建空目录`，目标机按[离线安装说明](deploy/README.md)导入镜像。
