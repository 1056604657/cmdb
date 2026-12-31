#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
file=.local/env/cmdb-company.env
unset CMDB_BOOTSTRAP
case "${1:-}" in
  init)
    [[ ! -e $file ]] || { echo "已存在密钥，重试请用 retry，已有库请用 upgrade"; exit 1; }
    mkdir -p .local/env
    cloud=$(openssl rand -hex 32)
    automation=$(openssl rand -hex 32)
    (set -C; printf 'CMDB_CREDENTIAL_KEY=%s\nCMDB_AUTOMATION_KEY=%s\n' "$cloud" "$automation" > "$file")
    ;;
  retry|upgrade) ;;
  *) echo 'bash deploy/init-db.sh init | retry | upgrade'; exit 2 ;;
esac
if [[ $1 != upgrade ]]; then
  read -rsp 'ops 初始密码 ' CMDB_BOOTSTRAP
  echo
  export CMDB_BOOTSTRAP
fi
exec bash deploy/run.sh init
