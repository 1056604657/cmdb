# CMDB 中的 Ansible

[单机和多机部署](deployment.md)使用相同的执行器。下列命令在运行 Ansible 的服务器上执行。

在 **自动化 → 批量执行** 筛选服务器，选择 GitLab Playbook 或填写 Bash，设置并发并确认。确认后直接入队。任务页可以查看 Ansible 日志、每台机器的状态和输出。「我的执行记录」展示本人最近 200 条逐机记录。审批和强制首台试跑已移除。

## 授权

**初始化后的 ansible 账号可免密 sudo 至 root。** 将任意脚本、可修改的 Playbook 及对应 GitLab 仓库写入权限按目标机 root 权限管理。

所有操作均需目标账号、地域的 `asset.read` 和 `automation.read`。管理员也要显式授权。

| 功能 | 额外权限 |
| --- | --- |
| 选择 GitLab Playbook 并查看输出 | `automation.custom.run`、`automation.output.read` |
| 执行 Bash 并查看输出 | `automation.shell.run`、`automation.output.read` |
| SSH 接入检查、内置 Linux 巡检 | `automation.playbook.run`，查看日志再加 `automation.output.read` |
| 每天巡检 | `automation.playbook.run`、`automation.schedule` |

**升级前**请复核已有 Bash 和自定义执行授权。它们现在能直接使用普通账户在目标机上执行代码。升级会从角色中移除旧审批权限，取消旧版未执行的申请，保留历史记录。升级前停止新提交，等待已运行任务结束，执行 `bash deploy/run.sh automation stop`，再按[迁移与升级](deployment.md#迁移与升级) 备份并升级。恢复快照时先核对未完成任务和计划，再启用执行器。数据库和 `.local/env/cmdb-company.env` 一并安全备份，丢失 `CMDB_AUTOMATION_KEY` 后无法解密项目和输出。

## 部署独立执行器

在 Linux 部署机的 CMDB 仓库根目录操作。确认 API 机器已按[部署说明](deployment.md)完成同一提交的初始化或升级，执行器机器无需重复初始化。新表由初始化命令创建。当前每套 CMDB 只启动一个执行器，服务一个可路由的私网区域，同一时间处理一个批次。若不同 VPC 有重叠网段，先只接入可唯一定位的主机。执行器通过目标私网 IP 的 TCP 22 直连，不切换到公网。

1. **授权**　按上表给使用者授予对应账号和地域的权限。
2. **准备登录身份**　按[目标机初始化](ansible.md#一次性准备目标机)由管理员创建普通账户 `ansible` 并安装专用登录公钥。受管 Linux 需要 Python 3.9 或以上兼容版本。执行器使用一套专用、无交互口令的 SSH 密钥。不要使用 root 密钥、云 AK/SK 或 GitLab 令牌登录主机。
3. **登记主机公钥**　在「自动化 → 批量执行」点击每台机器的「主机公钥」，复制该资源代次的完整别名。即使执行器未启动也可查看。通过可信控制台读取目标机的 `/etc/ssh/ssh_host_ed25519_key.pub` 并核实指纹。在部署机准备 `known_hosts` 文件，每行写一个别名、密钥类型和公钥正文。例如下方的占位符需要全部替换。每个别名只登记一次，禁止使用通配符。不要把登录公钥当成服务器的主机公钥。

```text
host_<资源UUID>_g<代次> ssh-ed25519 <目标机公钥正文>
```

4. **安装文件并启动**　以下命令假设普通 rootful Docker，专用登录私钥和上一步的主机公钥清单已在部署机安全目录中备好。替换两个源路径，凭据只放在已忽略的 `.local/automation` 目录，勿提交 Git。使用 rootless Docker 时按容器 UID 映射设置所有者，确保容器内 UID 65532 可读取文件且私钥仅其所有者可读。

```bash
sudo install -d -o 65532 -g 65532 -m 0700 .local/automation
sudo install -o 65532 -g 65532 -m 0600 /安全目录/巡检专用私钥 .local/automation/id
sudo install -o 65532 -g 65532 -m 0600 /安全目录/known_hosts .local/automation/known_hosts
bash deploy/build.sh automation
bash deploy/run.sh automation
docker ps -a --filter name=cmdb-run-
docker logs --tail 100 cmdb-run-automation-worker
docker logs --tail 100 cmdb-run-play
```

执行器沿用 `.env.rds` 或 `CMDB_PG_FILE`。构建代理的 CA 可用 `CMDB_BUILD_CA` 提供。升级后从同一 Git 提交运行启动脚本即可更新两个容器。修改主机公钥后等待约 5 秒再刷新。主机重建要重新核对代次和公钥。仅运行 Bash 或 SSH 检查时不需要 GitLab。

## GitLab 接入和发版

将 [ansible/](../automation/ansible/) 作为单独私有项目的仓库根目录。下列命令在已克隆的 CMDB 根目录执行，导出当前提交中的文件，不带主仓库历史、未提交文件和本地凭据。

```bash
dest="$(mktemp -d)"
git archive HEAD:automation/ansible | tar -x -C "$dest"
git -C "$dest" init -b main
git -C "$dest" add .
git -C "$dest" commit -m "Add read-only Linux inspection"
# 确认目标是公司新建的空项目后，使用实际的 GitLab SSH 地址
git -C "$dest" remote add origin git@gitlab.example.com:ops/cmdb-ansible.git
git -C "$dest" push -u origin main
```

#### 公司版已支持的配置

也可以直接接入已有的 Ansible 项目。进入 **系统管理 → GitLab 接入**，填写服务地址、项目、分支和相对目录，测试连接、保存并同步。请给私有项目专用的 Reporter 令牌授予 `read_api`。只允许在可信内网测试时勾选 HTTP，令牌与代码都会明文传输。生产请使用 HTTPS 和受保护分支，限制项目写入和合并权限。

- 同步会通过 GitLab v4 Repository Archive API 获取分支完整归档，根据提交号锁定版本。项目有更新时重新点击「同步目录」。同步失败保留旧版本，保存新配置后需重新同步。旧令牌若无归档读取权限，请更换为上述只读项目令牌。
- 选定目录是执行时的项目根目录。自动识别含 `hosts` 或 `import_playbook` 的 YAML 列表。可选的 `catalog.yml` 可以给文件设置中文名。独立仓库模板配置了 `entry_dir: playbooks`，仅列出该目录直属入口，角色和测试文件仍会随项目同步。入口最大 2 MiB，压缩归档最大 16 MiB，展开项目最大 64 MiB。普通文件及执行位会保留，不支持符号链接、子模块或特殊文件。
- 建议入口使用 `hosts: all` 或 `hosts: cmdb_targets`。CMDB 只提供已选择的机器，不导入仓库 Inventory。需要读取项目相对路径时，将角色、任务、变量、模板、自定义模块等一起提交。默认使用 ansible-core 和内置模块，第三方 Collection 可放在项目的 `collections/ansible_collections/` 下。Python 等额外运行依赖需随执行镜像安装。
- 在页面的「额外变量」中填写可选 JSON 对象，例如 `{"env":"test","services":["api","web"],"port":8080}`。Ansible 通过 `--extra-vars @文件` 读取。无需声明参数清单。不要在仓库、脚本或变量中放置密码、私钥或令牌。对涉及敏感信息的任务使用 `no_log: true`，不要依赖日志自动隐藏所有秘密。

## 执行和排查

1. **批次**　每次最多选 50 台，并发数 1–20，默认 5。服务端按本人授权重新核对目标、资产代次、IP 和公钥。SSH 连接超时约 10 秒。连接失败的主机单独标记，连通主机组成同一份 Inventory。使用一次 `ansible-playbook --limit cmdb_targets --forks N` 执行整个批次，保留角色、条件、循环、`serial`、`run_once` 等语义。Bash 通过 `ansible.builtin.script` 原样传到远端并用 `/bin/bash` 执行，最多 64 KiB。
2. **隔离**　`automation-worker` 负责 PostgreSQL 队列、SSH 主机公钥核验与已选主机的 SSH 会话。`play` 是无外部网络的独立容器，通过只读共享目录中的 OpenSSH 控制套接字复用本批会话。它不挂载 SSH 私钥、Docker socket 或数据库配置。完成后该容器自动重新启动，短暂的重启属于预期行为。忽略仓库内的 `ansible.cfg`。控制端本地任务不能直接访问外部网络，受管主机自身的网络与系统权限仍由公司管理。
3. **结果**　任务页约每 1.4 秒刷新。日志保留末尾 128 KiB，每台输出保留前 8192 个字符。任务输出和项目快照使用独立自动化密钥加密。排队、运行各有 30 分钟上限，执行中断无心跳超过 3 分钟标为「待核实」。没有自动重试。超时不能保证远程变更已回滚，请先确认目标机状态。
4. **巡检**　内置 Linux 巡检通过同步项目中固定的巡检文件与模块摘要核对版本，可选按北京时间每日运行。目标、授权或提交变化后计划会停用。错过 30 分钟窗口时跳过本次。失败、结果待核实和巡检告警在「提醒」查看。
5. **故障**　执行器离线时检查两个容器、数据库配置和项目环境文件。已连接但未执行时核对 Playbook 的 `hosts`、Git 提交和任务条件。执行内容变化或授权失效时重新选机提交。前后端接口见 [OpenAPI](../contracts/openapi.yaml)。
