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

由管理员在受管主机的可信控制台完成，先选一台测试机。平台、GitLab 和日常 Worker 均不接触 root 凭据。若公司已经有统一的用户和 SSH 公钥管理，优先沿用。

1. 在执行区域的密钥管理系统中准备专用 SSH 密钥对。每个安全域单独使用密钥。只把公钥送到目标机，凭据与云 AK/SK、GitLab 只读凭据分别管理。
2. root 先核验 `getent passwd ansible` 与 `id ansible`。若已有同名账号，先核实归属、用户组和 sudo 策略，禁止直接覆盖。以下命令只供**新账号**使用。

```bash
# 在目标机的 root 控制台执行，仅适用于本地用户管理的 Linux
if ! getent passwd ansible >/dev/null; then
  useradd --create-home --user-group --shell /bin/bash ansible &&
    passwd --lock ansible
fi
id ansible
```

3. 由 root 在公司管理的公钥服务登记此公钥。若使用 OpenSSH 文件，可用下列配置示例。先在目标机核对公钥指纹和执行节点**实际来源地址**，将示例网段和公钥替换为已核准的值。根目录及文件均由 root 管理，避免普通脚本自行添加登录密钥。

```text
# /etc/ssh/authorized_keys/ansible，目录 root:root 0755，文件 root:root 0644
restrict,from="192.0.2.8/32" ssh-ed25519 <专用公钥正文> cmdb-inspection
```

```text
# 由管理员合入 sshd_config 的合适位置，仅作用于 ansible
Match User ansible
    AuthenticationMethods publickey
    AuthorizedKeysFile /etc/ssh/authorized_keys/%u
    DisableForwarding yes
    PermitTTY no
    PermitUserRC no
Match all
```

4. 保留现有管理会话，运行 `sshd -t`，用 `sshd -T -C user=ansible,host=目标机名,addr=实际来源地址` 检查生效配置，确认后按公司流程重载。检查是否存在其他认证源、组授权或 SELinux 限制。部分发行版对锁定密码账号的公钥登录也有限制，按公司账号策略处理。禁止授予免密全量 sudo、Docker 组或其他等同 root 的权限。
5. 从可信控制台取得目标机主机公钥及指纹，例如 `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`。在执行端为该网络区域维护经核验的 known_hosts。主机重建时重新绑定，不能自动接受变化的密钥。
6. 在执行端以普通账号试连并核对返回的用户名。示例 IP 仅用于文档。

```bash
ssh -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o UserKnownHostsFile=/run/cmdb/known_hosts -i /run/cmdb/identity \
  ansible@192.0.2.10 id -un
```

确认返回 `ansible` 后再放开批量操作。注销时先禁用 CMDB 中的主机绑定，停止新任务并处理在途作业，再撤销对应公钥。密钥轮换可先登记新公钥，完成试连后撤销旧公钥。

## 独立执行一次

复制 [inventory.example.yml](../automation/ansible/inventory.example.yml) 到忽略跟踪的本地文件，替换目标地址。仅使用受信任的清单，别名格式为 `host_` 加字母、数字、下划线或连字符。执行前核对目标数量。每次创建全新的私有目录，避免把上一次的报告算入本次。

```bash
test -e inventory.local.yml || cp inventory.example.yml inventory.local.yml
vi inventory.local.yml
umask 077
export CMDB_REPORT_DIR="$(mktemp -d)"
export ANSIBLE_HOST_KEY_CHECKING=True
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

[安全中心接入和版本要求](security-center/09-company-test.md)包含动态巡检、权限和维护说明。变更巡检模块时须同步更新 CMDB、GitLab 项目及配套执行器。
