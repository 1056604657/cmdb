#!/usr/bin/env bash
# Run once from a trusted root console on the managed host.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
fail() { printf '%s\n' "$*" >&2; exit 1; }
(( EUID == 0 )) || fail '请用 root 在目标机执行'
[[ $# == 3 ]] || fail '用法：bash automation/init-host.sh 执行器公钥文件 执行器来源IP或CIDR CMDB主机别名'
for tool in getent useradd passwd ssh-keygen sshd python3 hostname install stat; do
    command -v "$tool" >/dev/null || fail "缺少命令 $tool，请安装后重试"
done
pub=$1
alias_name=$3
[[ $alias_name =~ ^host_[A-Za-z0-9_-]+_g[0-9]+$ ]] || fail '请复制 CMDB 的完整主机别名'
[[ -f $pub && -r $pub ]] || fail '无法读取执行器公钥'
mapfile -t lines < "$pub"
(( ${#lines[@]} == 1 )) || fail '只接受一行 OpenSSH 公钥'
read -r kind key _ <<< "${lines[0]}"
[[ $kind == ssh-ed25519 && $key =~ ^[a-zA-Z0-9+/]+=*$ ]] || fail '请提供专用 Ed25519 公钥文件'
ssh-keygen -lf - <<< "$kind $key" >&2 || fail '执行器公钥无效'
source_net=$(python3 -I - "$2" <<'PY'
import ipaddress, sys
if sys.version_info < (3,9):
    sys.exit("需要 Python 3.9 或更高版本")
network = ipaddress.ip_network(sys.argv[1])
if network.prefixlen == 0:
    sys.exit("请指定执行器的实际出口地址或受信任网段")
print(network)
PY
)
hostkey=/etc/ssh/ssh_host_ed25519_key.pub
ssh-keygen -lf "$hostkey" >&2 || fail '请先核实目标机 Ed25519 主机公钥'
read -r host_type host_key _ < "$hostkey"
[[ $host_type == ssh-ed25519 ]] || fail '主机公钥类型不符'
home=/home/ansible
if getent passwd ansible >/dev/null || getent group ansible >/dev/null || [[ -e $home || -L $home ]]; then
    fail '已有 ansible 用户、组或家目录，未覆盖。请人工核对归属和现有授权'
fi
[[ -d /home && ! -L /home && $(stat -c %u /home) == 0 ]] || fail '需要 root 管理的本地 /home'
(( (8#$(stat -c %a /home) & 0022) == 0 )) || fail '/home 不能允许组或其他用户写入'
settings=$(sshd -T -C "user=ansible,host=$(hostname),addr=${source_net%/*}")
grep -qx 'pubkeyauthentication yes' <<< "$settings" || fail 'SSHD 未开启公钥登录'
grep -qx 'usepam yes' <<< "$settings" || fail '请人工核对非 PAM 环境的锁定账号策略'
grep -Eq '^authorizedkeysfile (.* )?([%]h/)?\.ssh/authorized_keys( |$)' <<< "$settings" || fail '主机使用自定义公钥路径，请按公司 SSH 策略手工配置'
grep -qx 'hostkey /etc/ssh/ssh_host_ed25519_key' <<< "$settings" || fail 'SSHD 未启用默认 Ed25519 主机密钥'
useradd -M -U -d "$home" -s /bin/bash ansible
passwd -l ansible >&2
[[ $(id -Gn ansible) == ansible ]] || fail '存在额外用户组，未安装公钥，请检查'
install -d -o root -g root -m 0755 "$home" "$home/.ssh"
install -d -o ansible -g ansible -m 0700 "$home/.ansible"
auth=$home/.ssh/authorized_keys
printf 'restrict,from="%s" %s %s cmdb\n' "$source_net" "$kind" "$key" > "$auth"
if command -v restorecon >/dev/null; then restorecon -R "$home"; fi
chmod 0644 "$auth"
printf '%s %s %s\n' "$alias_name" "$host_type" "$host_key"
