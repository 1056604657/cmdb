# CMDB Linux 系统巡检

[automation/ansible](../automation/ansible/) 目录可以直接作为独立的 GitLab 项目根目录。唯一的入口是 [playbooks/system-inspection.yml](../automation/ansible/playbooks/system-inspection.yml)，[catalog.yml](../automation/ansible/catalog.yml) 可为 CMDB 提供显示名称。巡检只读目标机，报告写在执行端。目标组固定为 `cmdb_targets`，远端使用普通用户 `ansible`，不需要 sudo。

## 先在本机验证

下列本机命令在 `automation/ansible/` 目录执行。

执行端使用 Linux、Python 3.12 和 OpenSSH 客户端。被巡检的 Linux 需要 Python 3.9 或更高的兼容版本、可读的 /proc、/etc/os-release 和根文件系统统计。自带模块只使用 Python 标准库和 Ansible 内置功能。安装依赖时可用公司 Python 镜像。

```bash
python3.12 -m venv .venv
. .venv/bin/activate
python -m pip install -r requirements.txt
bash tests/smoke.sh
```

测试临时创建两个本机别名，不走 SSH，不读生产清单。它会检查语法、check 模式、每台机器独立的 JSON、权限、阈值、单机选择和软件包开关，退出时清除临时报告。测试机上的包名和版本不会打印到控制台。

## 一次性准备目标机

平台只用普通用户 `ansible` 连接目标机私网 TCP 22。root 仅在目标机可信控制台执行一次[初始化脚本](../automation/init-host.sh)，无需向平台提供 root 密码或私钥。适用于标准 OpenSSH、启用 PAM、已安装 sudo、Python 3.9+ 的 Rocky 和 Ubuntu 新主机。已有账号、统一身份管理或自定义 SSH 策略请按公司流程核对授权，脚本不会覆盖现有账号。

1. 在 automation-worker 所在机器准备专用 Ed25519 密钥。已有执行器沿用现有密钥，只导出公钥。新部署可在私有目录执行以下命令，已存在同名文件时不要覆盖。

```bash
umask 077
ssh-keygen -t ed25519 -N '' -f ./cmdb-ansible
ssh-keygen -lf ./cmdb-ansible.pub
# 已部署时改用以下命令从现有私钥导出公钥
# sudo ssh-keygen -y -f .local/automation/id > ./cmdb-ansible.pub
```

2. 在「自动化 → 批量执行 → 主机公钥」复制该机器完整别名。将脚本和 **.pub 公钥** 安全送到目标机的 /root，核实指纹后执行。将下例 IP 替换为目标机实际看到的 Worker 来源地址（经过 NAT 时填转换后的地址），别名替换为页面值。

```bash
ssh-keygen -lf /root/cmdb-ansible.pub
bash /root/init-host.sh /root/cmdb-ansible.pub 10.0.0.8 host_12345678-1234-1234-1234-123456789012_g1
```

3. 脚本创建并锁定账号口令，限定登录公钥来源，禁止交互终端和转发。家目录及授权文件由 root 管理，仅开放 `~/.ansible` 给该用户写入。脚本不修改 sshd 配置，默认在 `/etc/sudoers.d/90-cmdb-ansible` 授予全量免密 sudo。旧版脚本创建的账号可使用原公钥、来源和别名重新执行，账号或授权不符时会拒绝。若命令失败，先检查账号、组、目录和 SSH 策略，勿直接删除已有用户。
4. 核对最后输出的 `host_…_g… ssh-ed25519 …` 行及目标机主机指纹，将这一行登记到执行器的 `.local/automation/known_hosts`。保留其他主机，每个别名仅一行。按[执行器部署](automation.md#部署独立执行器)安装私钥并启动。旧版执行器需重建和更新 automation 组件，以禁用交互终端请求。
5. 在 CMDB 先执行「SSH 接入检查」，再选择已同步的 GitLab Playbook。目标组用 `cmdb_targets`。需要 root 的 Playbook 使用 `become: true`，Shell 使用 `sudo -n`。内置巡检仍以普通身份运行。公钥变更、主机重建或下线时，重新核实或撤销对应的两端授权。

## 独立执行一次

复制 [inventory.example.yml](../automation/ansible/inventory.example.yml) 到忽略跟踪的本地文件，替换目标地址。仅使用受信任的清单，别名格式为 `host_` 加字母、数字、下划线或连字符。执行前核对目标数量。每次创建全新的私有目录，避免把上一次的报告算入本次。

```bash
test -e inventory.local.yml || cp inventory.example.yml inventory.local.yml
vi inventory.local.yml
umask 077
export CMDB_REPORT_DIR="$(mktemp -d)"
export ANSIBLE_HOST_KEY_CHECKING=True
export ANSIBLE_SSH_USETTY=false
export ANSIBLE_SSH_COMMON_ARGS='-o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/run/cmdb/known_hosts'
ansible-playbook -i inventory.local.yml playbooks/system-inspection.yml --list-hosts
ansible-playbook -i inventory.local.yml playbooks/system-inspection.yml \
  --private-key /run/cmdb/identity --forks 5 \
  -e '{"disk_warn_pct":85,"memory_warn_pct":90,"collect_packages":false}'
printf '%s\n' "$CMDB_REPORT_DIR"
```

`--check` 可验证远端的实际只读检查，跳过报告落盘。正式运行未设置报告目录时只打印摘要。开启软件包清单必须设置报告目录。涉及包清单的任务会隐藏敏感输出。不要提交私钥、真实主机清单或报告。

## 如何读结果

- 每台完成巡检的机器生成 `$CMDB_REPORT_DIR/<主机别名>.json`，文件权限 0600。写文件由执行端 localhost 完成，Ansible 的 changed 计数可能包含这次本地写入。没有文件或格式错误时，不能认定巡检成功。
- 普通巡检顶层字段为 `schema=cmdb.linux-inspection.v1`、`observed_at`（UTC）、`summary`。成功采包时改为 `cmdb.linux-inspection.v2`，增加 packages 和可为空的 kernel_owner。摘要含系统发行版、内核、架构、逻辑 CPU、运行秒数、1/5/15 分钟负载、内存与根分区的字节数及百分比。负载不是 CPU 使用率。
- 内存使用率按 `1 - MemAvailable / MemTotal` 计算。根分区使用率按 `used / (used + available)` 计算，扣除普通用户不可用的预留块。任一指标达到阈值则 `health=warning`，`alerts` 包含 `root_usage` 或 `memory_usage`。执行本身仍可成功。健康状态只评价这两项。
- `package_status` 为 `skipped`、`ok` 或 `unknown`。仅在成功时返回 `packages`，每项含 `name`、`version`、`arch`。使用 dpkg-query 或 rpm 读取本地已安装包，不更新索引、不联网、不安装软件。查询超时、不支持或结果为空均为 unknown，不能据此清空上次清单或断言无漏洞。
- 执行结束后将报告送入授权存储并按保留策略清除工作目录。平台接入时由 Worker 负责这一步，独立运行时由操作者负责。

[安全中心接入和版本要求](security.md)包含动态巡检、权限和维护说明。变更巡检模块时须同步更新 CMDB、GitLab 项目及配套执行器。
