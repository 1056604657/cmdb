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
if [[ $1 == init || $1 == restore ]]; then
  if [[ ! -f $envfile ]]; then
    printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 24)" > "$envfile"
  fi
fi
[[ -s $envfile ]] || { echo "缺少 $envfile"; exit 1; }
case "$1" in
  init|upgrade)
    check_images
    if [[ $1 == init ]]; then
      if [[ -z ${CMDB_BOOTSTRAP:-} ]]; then read -rsp "ops 初始密码 " CMDB_BOOTSTRAP; echo; fi
      export CMDB_BOOTSTRAP
    else
      unset CMDB_BOOTSTRAP
    fi
    dc up -d --wait db redis
    dc run --rm --no-deps init
    if ! grep -q '^CMDB_CREDENTIAL_KEY=' "$envfile"; then
      count=$(dc exec -T db psql -U cmdb -Atc 'select count(*) from cloud_credentials')
      [[ $count == 0 ]] || { echo '请先把原环境的 CMDB_CREDENTIAL_KEY 恢复到私有 env 文件'; exit 1; }
      key=$(openssl rand -hex 32)
      printf 'CMDB_CREDENTIAL_KEY=%s\n' "$key" >> "$envfile"
      unset key
    fi
    grep -Eq '^CMDB_CREDENTIAL_KEY=[a-fA-F0-9]{64}$' "$envfile" || { echo '凭据主密钥格式错误'; exit 1; }
    unset CMDB_BOOTSTRAP
    dc up -d --no-deps --force-recreate api managed-worker frontend
    dc ps ;;
  worker)
    [[ $2 =~ ^[1-9][0-9]*$ ]]
    export SCOPE_ID=$2 WORKER_SCOPE=$3
    case "$WORKER_SCOPE" in
      baidu/*/*) allowed='^(rds|redis|dns)$' ;;
      volcengine/*/*) allowed='^(rds|redis|postgres|dns)$' ;;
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
    dc stop frontend api managed-worker
    [[ ! -e $2 ]]
    dc exec -T db pg_dump -U cmdb -Fc cmdb > "$2.partial"
    dc exec -T db pg_restore -l < "$2.partial" >/dev/null
    mv "$2.partial" "$2" ;;
  restore)
    check_images
    [[ -s $2 ]]
    dc up -d --wait db redis
    [[ $(dc exec -T db psql -U cmdb -Atc "select count(*) from pg_tables where schemaname='public'") == 0 ]] || { echo '仅支持空库恢复'; exit 1; }
    dc exec -T db pg_restore -U cmdb -d cmdb --single-transaction --no-owner < "$2" ;;
  ps) dc ps -a ;;
  stop) dc stop frontend api managed-worker ;;
  *) echo "load | init | worker ID SCOPE | history DAYS [--apply] | backup FILE | upgrade | restore FILE | ps | stop"; exit 2 ;;
esac
