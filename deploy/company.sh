#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(dirname "$0")"
project=${COMPOSE_PROJECT_NAME:-cmdb-company}
mkdir -p .local
envfile=".local/$project.env"
[[ $project =~ ^[a-z0-9][a-z0-9_-]*$ ]] || exit 2
unset CMDB_CREDENTIAL_KEY DB_PASSWORD CMDB_BACKEND_IMAGE CMDB_FRONTEND_IMAGE
dc() { docker compose -p "$project" --env-file "$envfile" -f compose.company.yaml "$@"; }
check_images() {
  while read -r image id; do
    [[ $(docker image inspect -f '{{.Id}}' "$image") == "$id" ]] || { echo "镜像不匹配 $image"; exit 1; }
  done < images.lock
}
if [[ $1 == load ]]; then
  sha256sum -c SHA256SUMS
  docker image load -i images.tar.gz
  check_images
  exit
fi
# Read only libpq settings. Never source a file containing a database password.
pgfile=${CMDB_PG_FILE:-"$PWD/.env.rds"}
if [[ -f $pgfile ]]; then
  unset PGHOST PGPORT PGDATABASE PGUSER PGPASSWORD PGSSLMODE PGSSLROOTCERT
  while IFS= read -r line || [[ -n $line ]]; do
    line=${line%$'\r'}
    case "$line" in
      ''|'#'*) continue ;;
      PGHOST=*|PGPORT=*|PGDATABASE=*|PGUSER=*|PGPASSWORD=*|PGSSLMODE=*|PGSSLROOTCERT=*) export "$line" ;;
      *) echo '数据库配置文件存在不支持的字段或格式'; exit 1 ;;
    esac
  done < "$pgfile"
  unset line
fi
: "${PGHOST:?请配置 RDS 主机}" "${PGDATABASE:?请配置数据库名}" "${PGUSER:?请配置数据库用户名}" "${PGPASSWORD:?请配置数据库密码}"
export PGPORT=${PGPORT:-5432} PGSSLMODE=${PGSSLMODE:-verify-full} PGCONNECT_TIMEOUT=10
[[ $PGHOST =~ ^[a-zA-Z0-9_.:-]+$ && $PGPORT =~ ^[1-9][0-9]{0,4}$ && $PGPORT -le 65535 && $PGDATABASE =~ ^[a-zA-Z0-9_-]+$ ]] || { echo '请检查 PGHOST、PGPORT 和 PGDATABASE'; exit 1; }
case "$PGSSLMODE" in
  verify-ca|verify-full) [[ ${PGSSLROOTCERT:-} == /* && -f $PGSSLROOTCERT && -r $PGSSLROOTCERT ]] || { echo 'PGSSLROOTCERT 需要指向可读的 RDS CA 证书绝对路径'; exit 1; } ;;
  require|disable) unset PGSSLROOTCERT ;;
  *) echo 'PGSSLMODE 仅支持 verify-full、verify-ca、require 或 disable'; exit 1 ;;
esac
unset PGSERVICE PGHOSTADDR PGOPTIONS
if [[ $1 == init || $1 == restore || $1 == upgrade ]]; then
  touch "$envfile"
  chmod 600 "$envfile"
fi
[[ -f $envfile ]] || { echo "缺少 $envfile"; exit 1; }
check_pg_tools() {
  local tool version major
  for tool in psql pg_restore "$@"; do
    command -v "$tool" >/dev/null || { echo "缺少 $tool，请安装与数据库同主版本的 PostgreSQL 客户端或使用 RDS 快照"; exit 1; }
  done
  major=$(psql -X -w -At -v ON_ERROR_STOP=1 -c "select current_setting('server_version_num')::int / 10000")
  for tool in pg_restore "$@"; do
    version=$("$tool" --version)
    [[ $version =~ PostgreSQL\)\ ([0-9]+) && ${BASH_REMATCH[1]} == "$major" ]] ||
      { echo "请使用 PostgreSQL $major 的 $tool，当前为 $version"; exit 1; }
  done
}
case "$1" in
  init|upgrade)
    check_images
    if [[ $1 == init ]]; then
      if [[ -z ${CMDB_BOOTSTRAP:-} ]]; then read -rsp "ops 初始密码 " CMDB_BOOTSTRAP; echo; fi
      export CMDB_BOOTSTRAP
    else
      unset CMDB_BOOTSTRAP
    fi
    if ! grep -q '^CMDB_CREDENTIAL_KEY=' "$envfile"; then
      key=$(openssl rand -hex 32)
      printf 'CMDB_CREDENTIAL_KEY=%s\n' "$key" >> "$envfile"
      unset key
    fi
    grep -Eq '^CMDB_CREDENTIAL_KEY=[a-fA-F0-9]{64}$' "$envfile" || { echo '凭据主密钥格式错误'; exit 1; }
    dc run --rm --no-deps init
    unset CMDB_BOOTSTRAP
    dc up -d --no-deps --force-recreate api managed-worker frontend
    dc ps ;;
  worker)
    [[ $2 =~ ^[1-9][0-9]*$ ]]
    export SCOPE_ID=$2 WORKER_SCOPE=$3
    case "$WORKER_SCOPE" in
      baidu/*/*) allowed='^(rds|redis|dns|vpn|object|cdn|cert|firewall|waf|interconnect|dedicated|kafka)$' ;;
      volcengine/*/*) allowed='^(rds|redis|postgres|dns|vpn|object|cdn|cert|firewall|waf|interconnect|dedicated|kafka)$' ;;
      *) echo '范围格式应为厂商/账号/地域'; exit 2 ;;
    esac
    IFS=, read -ra products <<< "${WORKER_PRODUCTS:-}"
    for product in "${products[@]}"; do
      [[ $product =~ $allowed ]] || { echo "请检查 WORKER_PRODUCTS 及厂商"; exit 2; }
    done
    if [[ -z ${WORKER_ACCESS:-} ]]; then read -rsp "只读 AK " WORKER_ACCESS; echo; fi
    if [[ -z ${WORKER_SECRET:-} ]]; then read -rsp "只读 SK " WORKER_SECRET; echo; fi
    export WORKER_ACCESS WORKER_SECRET
    : "${WORKER_ACCESS:?}" "${WORKER_SECRET:?}"
    name="$project-worker-$2"
    dc run -d --no-deps --name "$name" worker
    docker update --restart unless-stopped "$name"
    sleep 2
    [[ $(docker inspect -f '{{.State.Status}}' "$name") == running ]] || { docker logs --tail 10 "$name"; exit 1; } ;;
  history)
    check_images
    [[ ${2:-} =~ ^[1-9][0-9]{0,4}$ && $2 -le 36500 ]] || { echo "请提供 1 到 36500 的保留天数"; exit 2; }
    if [[ $# == 2 ]]; then
      dc run --rm --no-deps init history-maintenance "$2"
    elif [[ $# == 3 && $3 == --apply ]]; then
      dc run --rm --no-deps init history-maintenance "$2" --apply
    else
      echo "history DAYS [--apply]"; exit 2
    fi ;;
  backup)
    [[ $2 == /* && ! -e $2 && ! -e $2.partial ]] || { echo '需要未使用的备份绝对路径'; exit 1; }
    check_pg_tools pg_dump
    dc stop frontend api managed-worker
    pg_dump -w -Fc --no-acl > "$2.partial"
    pg_restore -l < "$2.partial" >/dev/null
    mv "$2.partial" "$2" ;;
  restore)
    check_images
    [[ $2 == /* && -s $2 ]]
    check_pg_tools
    [[ $(psql -X -w -Atc "select count(*) from pg_tables where schemaname='public'") == 0 ]] || { echo '仅支持空库恢复'; exit 1; }
    pg_restore -w -d "$PGDATABASE" --single-transaction --no-owner --no-acl < "$2" ;;
  ps) dc ps -a ;;
  stop) dc stop frontend api managed-worker ;;
  *) echo "load | init | worker ID SCOPE | history DAYS [--apply] | backup FILE | upgrade | restore FILE | ps | stop"; exit 2 ;;
esac
