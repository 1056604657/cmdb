# CMDB 部署

## 单机部署

1. 在这台服务器完成下方[环境准备](#环境准备)。
2. 在仓库根目录执行以下命令。仅首次使用专用空库时执行 `init`，按提示设置管理员 `ops` 的密码（12–72 字节）。已有系统请看[迁移与升级](#迁移与升级)。

```bash
bash deploy/build.sh cmdb
bash deploy/init-db.sh init
# 立即安全备份 .env.rds 和 .local/env/cmdb-company.env
bash deploy/run.sh cmdb
bash deploy/run.sh managed-worker
```

3. [登录并采集服务器](#访问与验收)。需要批量执行时，在本机按 [Ansible 说明](automation.md#部署独立执行器)准备 SSH 文件并启动执行器。单机无需复制密钥。

## 多机部署

每台服务器都先完成[环境准备](#环境准备)，核对 `git rev-parse HEAD` 的结果一致。若不一致，在其他机器执行 `git checkout --detach <A的完整提交号>`。各机连接同一 PostgreSQL 主库，Worker 主动领取任务并回写结果，无需向 API 开放 Worker 入站端口。

**A 机运行前端和 API**。仅首次使用专用空库时执行初始化。已有系统请看[迁移与升级](#迁移与升级)。

```bash
bash deploy/build.sh cmdb
bash deploy/init-db.sh init
# 立即安全备份 .env.rds 和 .local/env/cmdb-company.env
bash deploy/run.sh cmdb
```

**采集 Worker 选一处启动**。两台机器时在 A 机执行 `bash deploy/run.sh managed-worker`。需要独立采集机时，在 C 机按[密钥分发](#密钥分发)仅配置 `CMDB_CREDENTIAL_KEY`，然后执行以下命令。

```bash
bash deploy/build.sh managed-worker
bash deploy/run.sh managed-worker
```

**B 机运行 Ansible**。先[登录并采集服务器](#访问与验收)，再在 B 机按[密钥分发](#密钥分发)仅配置 `CMDB_AUTOMATION_KEY`。按 [Ansible 说明](automation.md#部署独立执行器)准备 SSH 文件并启动执行器。automation-worker 和 play 共享本地 SSH 控制套接字，必须在同一 Docker 主机，每套系统只启动一组。

## 环境准备

Linux x86_64 需安装 Git、Bash、OpenSSL 和启用 BuildKit 的 Docker Engine。构建时需能访问 GitHub、Docker Hub、Go 模块代理及校验服务、npm，自动化机还需访问 Alpine 软件源和 PyPI。公司代理需要自有 CA 时设置 `export CMDB_BUILD_CA=/绝对路径/ca-bundle.crt`。

```bash
git clone --single-branch --branch main https://github.com/1056604657/cmdb.git
cd cmdb
git rev-parse HEAD
test -e .env.rds || install -m 600 deploy/postgres.env.example .env.rds
vi .env.rds
```

准备外部 PostgreSQL 主库（建议 16），专用用户需有数据库的 CONNECT 和 public schema 的 USAGE、CREATE 权限。放行各机到主库的访问。只运行前端的机器无需数据库配置。

在 `.env.rds` 填写 PGHOST、PGPORT、PGDATABASE、PGUSER、PGPASSWORD。每行一个参数，值不加引号，密码原样填写，不要 source 文件。默认 PGSSLMODE=verify-full，主机域名需匹配证书，PGSSLROOTCERT 填本机容器 UID 65532 可读的 CA 文件绝对路径。

## 密钥分发

首次初始化在 API 机器生成密钥。如第一次初始化中途失败，修正后用 `bash deploy/init-db.sh retry` 保留原密钥。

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

## 前端单独放置（多机可选）

前后端也能拆开，分别执行 `bash deploy/build.sh api` 和 `bash deploy/build.sh frontend`，用以下启动命令代替 cmdb。示例使用 HTTP 内网通信，仅用于受信任的隔离网络，安全组仅允许前端机访问 API。跨不可信网络使用加密隧道。每次重建保留相同的地址参数。

```bash
# API 主机
API_BIND=10.0.1.10:9361 bash deploy/run.sh api
# 前端主机
API_UPSTREAM=10.0.1.10:9361 FRONTEND_BIND=127.0.0.1:9361 bash deploy/run.sh frontend
```

## 访问与验收

前端默认监听 127.0.0.1:9361。在个人电脑运行 `ssh -N -L 9361:127.0.0.1:9361 用户名@前端服务器`，打开 http://127.0.0.1:9361/，使用 ops 登录。团队访问请配置 HTTPS 反代。

`run.sh` 接受组名或表中单个容器名。追加 `check` 仅检查配置、镜像和 SSH 文件可读性，不验证远端连通性。追加 `stop` 停止并移除指定容器，保留数据卷和配置。默认会重建所选容器，请先等任务结束。日常查看和重启示例如下。

```bash
docker ps -a --filter name=cmdb-run-
docker logs --tail 100 -f cmdb-run-managed-worker
docker restart cmdb-run-managed-worker
curl -i http://127.0.0.1:9361/api/v1/automation
```

未登录时接口应返回 401。登录后按[接入与验收说明](operations.md)核对采集和账单，再对一台测试服务器执行 SSH 接入检查。启动命令返回容器 ID 仅代表已提交启动，持续重启时检查对应日志。

## 迁移与升级

1. 记录原版本和启动参数，暂停计划和提交，等待任务结束。备份主库快照、密钥、数据库配置及 SSH 文件。已有默认 Compose 部署直接沿用原文件。自定义项目名需把原 `.local/env/<项目名>.env` 的两行密钥安全迁移至默认文件。禁止对已有库重新 init。
2. 在旧版本停止各机对应组件，例如 `bash deploy/run.sh all stop`。首次从 Compose 切换时，在旧仓库执行 `bash automation/worker.sh stop`（如已启用）和 `bash company.sh stop`，另行停掉手动启动的采集进程。避免同一任务被两套服务处理。
3. 各机执行 `git fetch origin main` 和 `git checkout --detach <目标完整提交号>`。按所选部署方式构建，分发原密钥，运行对应的 `bash deploy/run.sh <组名> check`。仅在 API 机器执行一次 `bash deploy/init-db.sh upgrade`，成功后按原机器分工启动。
4. 回滚时停掉新容器。若已执行数据库迁移，先将升级前快照恢复至独立库并更新各机 `.env.rds`，核对升级后新增数据和已执行任务，避免重复执行。恢复配套密钥、SSH 配置和原提交，用原镜像及原方式启动。核对未完成任务后再开 Worker 和计划。

安全中心升级还需同步 GitLab 巡检仓库，参见[公司验收与试点](security-center/09-company-test.md)。默认不启用安装。
