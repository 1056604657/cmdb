# 独立容器部署

使用 Docker Engine 和 Bash。数据库使用同一个外部 PostgreSQL 主库。公司版关闭 DEMO，不依赖 Redis 或 Compose。脚本在本机执行，跨机时分别登录对应服务器执行。

| 部署方式 | 服务器 A | 服务器 B | 服务器 C |
| --- | --- | --- | --- |
| 单机 | all | | |
| 两台，推荐 | cmdb 和 managed-worker | automation | |
| 三台 | cmdb | managed-worker | automation |

`cmdb` 包含前端和 API。`automation` 包含 automation-worker 和 play。两个自动化容器通过 Docker 本地卷共享 SSH 控制套接字，必须在同一个 Docker 主机。每套系统只运行一组自动化容器。API 将任务写入 PostgreSQL，Worker 主动领取和回写结果，无需配置 Worker IP 或开放 Worker 入站端口。

## 1. 每台机器准备同一版本

按[环境和数据库准备说明](compose.md) 第 1、2 节准备 Linux、Git、Bash、OpenSSL、启用 BuildKit 的 Docker Engine、数据库和 CA。无需安装 Compose、Go、Node 或 Ansible。自动化构建还需访问 Alpine 软件源和 PyPI。

```bash
git clone --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
git rev-parse HEAD
```

记录 A 的完整提交号。其他机器如有差异，执行 `git checkout --detach <A的提交号>`。构建读取已提交代码，运行只使用本地 `git-<完整提交号>` 镜像。API 与采集共用后端镜像，自动化两容器共用 Ansible 镜像。按所在机器选择一条构建命令。

```bash
bash deploy/build.sh all             # 单机
bash deploy/build.sh cmdb            # 前端和 API，也可直接启动采集
bash deploy/build.sh managed-worker  # 独立采集机
bash deploy/build.sh automation      # 自动化机，自动构建后端依赖
```

## 2. 配置和初始化

在 API 和两类 Worker 所在机器分别配置仓库根目录的 `.env.rds`，放行各机到主库的访问。使用相同数据库，各机 CA 路径可以不同。只部署前端的主机跳过此步。

```bash
test -e .env.rds || install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

**仅全新空库**在 API 机器执行一次以下命令，按提示设置 ops 初始密码（12–72 字节）。如首次初始化失败，修正后用 `bash deploy/init-db.sh retry` 保留已生成的密钥。已有系统请直接看第 4 节。

```bash
bash deploy/init-db.sh init
```

立即加密备份 `.local/env/cmdb-company.env`、数据库配置和数据库。两个密钥均为 64 位十六进制字符串，由初始化生成。切勿在远端重新生成。云账号 AK/SK 在网页录入。

| 容器 | 数据库 | 从密钥文件读取的变量 | 其他配置 |
| --- | --- | --- | --- |
| api | 是 | CMDB_CREDENTIAL_KEY、CMDB_AUTOMATION_KEY | 默认只在容器网络监听 |
| frontend | 否 | 无 | 默认 127.0.0.1:9361 |
| managed-worker | 是 | CMDB_CREDENTIAL_KEY | 需能访问云 API |
| automation-worker | 是 | CMDB_AUTOMATION_KEY | 挂载 .local/automation，需能访问目标机 SSH |
| play | 否 | 无 | 禁用独立网络，只读挂载任务卷 |

同机无需复制密钥。分机时通过公司安全渠道将对应的 `变量名=原值` 整行写入远端同一路径，仅分发该机器需要的行。远端可先执行以下命令。不要把密码或密钥写入 Git、命令参数或聊天。限制 Docker 管理权限，有 Docker 权限的人可查看容器环境变量。

```bash
mkdir -p .local/env
touch .local/env/cmdb-company.env
chmod 600 .local/env/cmdb-company.env
vi .local/env/cmdb-company.env
```

## 3. 按机器启动

第一次接入可以先启动 CMDB 和采集，登录并采集服务器。按 [Ansible 说明](automation.md) 准备目标账号、主机公钥和自动化机的 `.local/automation/id`、`known_hosts`，跳过其中的 Compose 启动命令。已有 SSH 文件的单机直接执行 `bash deploy/run.sh all`。

```bash
# A
bash deploy/run.sh cmdb
# 两台方案在 A 执行，三台方案在 B 执行
bash deploy/run.sh managed-worker
# 在有 SSH 文件的自动化机执行
bash deploy/run.sh automation
```

默认从服务器本地访问 http://127.0.0.1:9361/ 。团队访问请配置 HTTPS 反代。前后端也能拆开，分别执行 `bash deploy/build.sh api` 和 `bash deploy/build.sh frontend`，用以下启动命令代替 cmdb。示例使用 HTTP 内网通信，仅用于受信任的隔离网络，安全组仅允许前端机访问 API。跨不可信网络使用加密隧道。每次重建保留相同的地址参数。

```bash
# API 主机
API_BIND=10.0.1.10:9361 bash deploy/run.sh api
# 前端主机
API_UPSTREAM=10.0.1.10:9361 FRONTEND_BIND=127.0.0.1:9361 bash deploy/run.sh frontend
```

`run.sh` 接受组名或表中单个容器名。追加 `check` 仅检查配置、镜像和 SSH 文件可读性，不验证远端连通性。追加 `stop` 停止并移除指定容器，保留数据卷和配置。默认会重建所选容器，请先等任务结束。日常查看和重启示例如下。

```bash
docker ps -a --filter name=cmdb-run-
docker logs --tail 100 -f cmdb-run-managed-worker
docker restart cmdb-run-managed-worker
curl -i http://127.0.0.1:9361/api/v1/automation
```

未登录时接口应返回 401。登录后按[接入与验收说明](compose.md#4-接入云账号并验收)核对采集和账单，再对一台测试服务器执行 SSH 接入检查。启动命令返回容器 ID 仅代表已提交启动，持续重启时检查对应日志。

## 4. 迁移、升级和回滚

1. 记录原版本和启动参数，暂停计划和提交，等待任务结束。备份主库快照、密钥、数据库配置及 SSH 文件。已有默认 Compose 部署直接沿用原文件。自定义项目名需把原 `.local/env/<项目名>.env` 的两行密钥安全迁移至默认文件。禁止对已有库重新 init。
2. 在旧版本停止各机对应组件，例如 `bash deploy/run.sh all stop`。首次从 Compose 切换时，在旧仓库执行 `bash automation/worker.sh stop`（如已启用）和 `bash company.sh stop`，另行停掉手动启动的采集进程。避免同一任务被两套服务处理。
3. 各机执行 `git fetch origin main` 和 `git checkout --detach <目标完整提交号>`。按第 1 节构建，按第 2 节分发原密钥，运行对应的 `bash deploy/run.sh <组名> check`。仅在 API 机器执行一次 `bash deploy/init-db.sh upgrade`，成功后按第 3 节启动。
4. 回滚时停掉新容器。若已执行数据库迁移，先将升级前快照恢复至独立库并更新各机 `.env.rds`，核对升级后新增数据和已执行任务，避免重复执行。恢复配套密钥、SSH 配置和原提交，用原镜像及原方式启动。回到 Compose 时按原版本的 Compose 说明 升级启动流程操作。核对未完成任务后再开 Worker 和计划。
