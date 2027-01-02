# 安全中心接入与运维

## 首次部署只做巡检

1. 先按[单机与多机部署手册](deployment.md)备份外部 PostgreSQL、配置和密钥。已有库执行升级流程，禁止重新初始化。前端、API、managed-worker、automation-worker、play 使用同一 Git 提交。保留原有云账号与 SSH 登记。不设置 CMDB_PATCH_SEED，不分发 fix_id，系统无法签发安装授权。
2. 同步本提交的 `automation/ansible/` **目录内容**到内部 GitLab 项目根目录，在自动化页面重新同步并核对提交。巡检文件摘要变化后，停用并重建旧巡检日程。按[Ansible 接入](ansible.md)配置普通 ansible 用户和已核实的主机公钥。
3. 在同一个云账号地域授予 asset.read、security.read、security.packages.read。手动采包另需 automation.read、automation.playbook.run、security.inspect.run，定时任务另需 automation.schedule。基线另需 security.baseline.read。管理公告同步需管理员及对应范围的 security.feed.manage。已有角色不会自动增权。
4. 各选一台 Rocky 和 Ubuntu 测试机，先在自动化页面选择系统巡检，勾选采集软件包和基线，核对主机再运行。到「安全中心 → 主机巡检」检查最近执行状态、上次成功时间、发行版与包数量。抽查包名、架构、版本，分别与 rpm -q 和 dpkg-query 的结果核对。失败后上次成功记录仍保留。动态巡检先预览账号地域及标签范围，再决定是否每天包含新增机器。
5. managed-worker 需要通过 HTTPS 直连 dl.rockylinux.org 和 security-metadata.canonical.com。它约每 30 秒检查一次需要同步的发行版，首次同步需等待下载和比对，每 24 小时更新，失败约 15 分钟后重试。仅下载公共公告，在本地比对，不上传公司主机名、IP 或软件清单。旧清单自动补齐公告源索引，基线需重新巡检。
6. 在「发行版公告」查看成功时间、规则和跳过数量。在「CVE 安全更新」按主机、包或公告筛选，点击公告复核。资产详情也可查看该主机结果。验证无权账号不可见。到「Linux 安全基线」展开检查项，对照检查时间和建议。基线只读，普通用户无法确认的项显示未知，例如不会读取口令散列来判断空密码。
7. 断开测试环境的公告源或暂停执行器时，核对过期、等待和失败状态。没有命中不能证明主机安全。排查时先查看对应服务的 docker logs，再核对出网、证书、GitLab 版本、主机公钥和系统时钟。

## 比对范围

- Rocky 8、9、10 的 x86_64 和 aarch64 使用 BaseOS、AppStream 更新公告。Ubuntu 20.04、22.04、24.04、26.04 使用对应系列的 Canonical USN OVAL。发行版必须仍提供兼容的元数据。实际样本覆盖 Rocky 9 x86_64 和 Ubuntu 22.04。
- 一行代表一台机器上的一个软件包与一份公告的匹配。CVE 是公告引用，不能将公告内每个 CVE 都当成该二进制包已确认的漏洞。复杂条件、第三方仓库、无修复公告以及无法确定的模块不保证覆盖。版本下限与本机仓库实际可安装版本分开展示。订阅和补丁回移需人工复核。
- 过期、未支持、同步失败与未巡检应单独处理。基线共 11 项，仅使用可读证据，未覆盖所有安全策略。

## 可选的修复试点

先准备可恢复快照、维护窗口、可信的 HTTPS 登录入口及时间同步。仅对隔离测试机启用，内置巡检不提权。初始化脚本给 ansible 全量免密 sudo，能执行任意自动化脚本的用户可在安全中心审批流程之外修改系统包。预检、安装使用专用 SSH 通道，独立复检走原有 Ansible 巡检。

1. 在 automation-worker 机器为试点生成独立 SSH 密钥对，私钥存放于 `.local/automation/fix_id`，权限及属主同 id，仅供该 Worker 读取。不要复用 ansible 登录密钥。沿用已登记的主机公钥及其完整 HostKeyAlias，机器重建后重新登记。
2. 在试点主机准备独立且禁用口令登录、仅允许密钥登录的 cmdbpatch 用户，禁止其他登录方式与通用 sudo。将本提交 `automation/patch/cmdb_patch.py` 原样安装到 /usr/local/sbin/cmdb-patch，root 持有，权限 0755。创建 root 持有的 /var/lib/cmdb-patch 目录（0700）和其中的 transaction.lock 空文件（0600）。不要清空已有的防重放记录。需系统 Python 3.9+、python3-cryptography，以及 Ubuntu 的 python3-apt 或 Rocky 的 python3-dnf 与 hawkey。旧系统缺少匹配的原生绑定时仅做巡检。
3. 由管理员维护该用户的 authorized_keys，只登记带以下前缀的专用公钥。用 visudo 校验仅允许无参数调用固定程序的规则。确保账户不能修改配置、程序、授权文件或导入路径。

```text
restrict,command="sudo -n /usr/local/sbin/cmdb-patch" ssh-ed25519 <专用公钥内容>
```

```text
cmdbpatch ALL=(root) NOPASSWD: /usr/local/sbin/cmdb-patch ""
```

4. 在可信管理机生成独立的 32 字节随机种子（openssl rand -hex 32），保存到受控密钥库。以下命令只打印公钥。**不要将种子写入主机配置或 Worker**。试点前仅配置公钥。

```bash
python3 - <<'PY'
from getpass import getpass
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
k = Ed25519PrivateKey.from_private_bytes(bytes.fromhex(getpass("Seed ")))
print(k.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw).hex())
PY
```

5. 每台试点机 /etc/cmdb-patch.json 由 root 持有，权限 0600。替换别名和公钥。Rocky 的 repos 改成实际批准的仓库 ID，例如 ["baseos","appstream"]。Ubuntu 填可信镜像站域名。由运维按现有流程刷新本机签名仓库缓存。

```json
{"alias":"替换为该机器在 known_hosts 中的完整别名","public_key":"替换为64位十六进制公钥","repos":["archive.ubuntu.com","security.ubuntu.com"],"enable_apply":false}
```

6. 授予巡检、包查询和 security.fix.plan。选择少量公告预检，核对账号、地域、实例、IP、版本、来源及摘要。不会自动刷新软件源。需要额外安装、移除依赖、内核升级、没有合规候选、仓库不可用等情况应停止，由运维另行处理。
7. 只有正式批准试点后才在 API 机器的 `.local/env/cmdb-company.env` 单独增加 CMDB_PATCH_SEED=独立种子并重建 API 容器，试点机将 enable_apply 改为 true。不要把增加后的文件整体复制到其他机器。授予本地运维用户 security.fix.confirm。创建人本人逐台核对最终清单，勾选确认并重新输入密码。OIDC 账号不支持此确认。预检有效期 15 分钟，单机签名有效期最多 60 秒。撤权、清单变化或超时后重新预检。
8. 逐机串行处理，失败或不确定时停止。停止按钮不会强杀正在进行的包管理器事务。安装可能重启服务，系统不自动重启主机。等待重新巡检、版本与公告检查，再人工检查服务健康。状态未知时先查系统包管理器日志，禁止盲目重试。出现故障按试点机快照恢复，回滚 CMDB 不会撤销目标机上的更新。
9. 结束试点后先停计划并确认无运行中事务，关闭 enable_apply、撤销专用公钥与授权、移除 API 签名种子并重建 API。轮换时更新全部试点机公钥并重新预检。

## 巡检记录维护

系统默认保留巡检历史。在 API 容器内运行 `cmdb security-maintenance 90` 预估清理范围。确认保留期限符合公司要求、已备份且没有进行中的修复或复检后，才运行 `cmdb security-maintenance 90 --apply`。该操作保留当前清单和每台主机最近一次巡检任务。

## 上线前核对

隔离容器已通过 SSH 巡检、单包安装和复检，使用了预下载的官方软件包。扩大修复范围前，在隔离环境验证公司 GitLab、在线下载、完整容器部署、定时任务连续运行、多机遇错停止和 Worker 中断恢复。并发验收按 50 人同时访问测试。
