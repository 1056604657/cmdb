#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
CMDB_REVISION=$(git rev-parse HEAD)
export CMDB_REVISION
# Read literal libpq values like deploy/company.sh. Compose dotenv expansion
# would otherwise change database passwords containing dollar signs.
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
case "${PGSSLMODE:-verify-full}" in
  verify-ca|verify-full) [[ ${PGSSLROOTCERT:-} == /* && -r $PGSSLROOTCERT ]] || { echo '请检查 PGSSLROOTCERT 证书路径'; exit 1; } ;;
  require|disable) unset PGSSLROOTCERT ;;
  *) echo '请检查 PGSSLMODE'; exit 1 ;;
esac
compose=(docker compose --env-file /dev/null -p cmdb-inspection -f automation/compose.yaml)
case "${1:-}" in
  up)
    opts=()
    if [[ -n ${CMDB_BUILD_CA:-} ]]; then
      opts+=(--secret "id=build_ca,src=$CMDB_BUILD_CA")
    fi
    docker image inspect "cmdb-backend:git-$CMDB_REVISION" >/dev/null || {
      echo '请先在当前 Git 提交运行 bash company.sh build 并完成初始化或升级'; exit 1;
    }
    git archive "$CMDB_REVISION:automation" Dockerfile ansible/requirements.txt ansible/playbooks |
      DOCKER_BUILDKIT=1 docker build "${opts[@]}" --build-arg "BACKEND=cmdb-backend:git-$CMDB_REVISION" -t "cmdb-inspection:git-$CMDB_REVISION" -
    "${compose[@]}" up -d --wait --wait-timeout 45
    "${compose[@]}" ps ;;
  stop|ps) "${compose[@]}" "$1" ;;
  logs) "${compose[@]}" logs --tail 100 ;;
  *) echo 'bash automation/worker.sh up | stop | ps | logs'; exit 2 ;;
esac
