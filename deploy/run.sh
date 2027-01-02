#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
rev=$(git rev-parse HEAD)
network=cmdb-run
label=cmdb.independent
fail() { echo "$*" >&2; exit 1; }
case "${1:-}" in
  all) services=(api frontend managed-worker play automation-worker) ;;
  cmdb) services=(api frontend) ;;
  automation) services=(play automation-worker) ;;
  api|frontend|managed-worker|automation-worker|play|init) services=("$1") ;;
  *) fail 'bash deploy/run.sh all | cmdb | automation | api | frontend | managed-worker | automation-worker | play [check|stop]' ;;
esac
action=${2:-up}
case "$action" in check|up|stop) ;; *) fail "未知操作" ;; esac

database() {
  local line file=${CMDB_PG_FILE:-.env.rds}
  unset PGHOST PGPORT PGDATABASE PGUSER PGPASSWORD PGSSLMODE PGSSLROOTCERT
  while IFS= read -r line || [[ -n $line ]]; do
    line=${line%$'\r'}
    case "$line" in
      ''|'#'*) continue ;;
      PGHOST=*|PGPORT=*|PGDATABASE=*|PGUSER=*|PGPASSWORD=*|PGSSLMODE=*|PGSSLROOTCERT=*) export "$line" ;;
      *) fail '数据库配置格式错误' ;;
    esac
  done < "$file"
  : "${PGHOST:?}" "${PGDATABASE:?}" "${PGUSER:?}" "${PGPASSWORD:?}"
  export PGPORT=${PGPORT:-5432} PGSSLMODE=${PGSSLMODE:-verify-full}
  case "$PGSSLMODE" in
    verify-full|verify-ca)
      [[ ${PGSSLROOTCERT:-} == /* && -f $PGSSLROOTCERT && -r $PGSSLROOTCERT ]] || fail '请检查 RDS CA 路径'
      flags+=(--mount "type=bind,src=$PGSSLROOTCERT,dst=/run/cmdb-ca.crt,readonly" -e PGSSLROOTCERT=/run/cmdb-ca.crt) ;;
    require|disable) ;;
    *) fail '请检查 PGSSLMODE' ;;
  esac
  flags+=(-e PGHOST -e PGPORT -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE
          -e 'DATABASE_URL=connect_timeout=10 search_path=public' -e CMDB_DEMO=0)
}
key() {
  local line value=''
  while IFS= read -r line || [[ -n $line ]]; do
    if [[ $line == "$1="* ]]; then value=${line#*=}; fi
  done < .local/env/cmdb-company.env
  [[ $value =~ ^[a-fA-F0-9]{64}$ ]] || fail "缺少或无效的 $1"
  export "$1=$value"
  flags+=(-e "$1")
}
check_bind() {
  [[ $1 =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}:[1-9][0-9]{0,4}$ && ${1##*:} -le 65535 ]] ||
    fail '监听地址需填写 IPv4:端口'
}
configure() {
  flags=(--pull never --security-opt no-new-privileges:true)
  args=()
  image=cmdb-backend:git-$rev
  if [[ $service == init ]]; then
    flags+=(--rm)
  else
    flags+=(--name "$name" --label "$label=$service" --restart unless-stopped)
  fi
  if [[ $service == play ]]; then flags+=(--network none); else flags+=(--network "$network"); fi
  if [[ $service != frontend ]]; then flags+=(--read-only --cap-drop ALL); fi
  case "$service" in
    frontend)
      image=cmdb-frontend:git-$rev
      local upstream=${API_UPSTREAM:-api:9361}
      [[ $upstream =~ ^[a-zA-Z0-9_.-]+:[1-9][0-9]{0,4}$ && ${upstream##*:} -le 65535 ]] || fail 'API_UPSTREAM 需填写主机:端口'
      check_bind "${FRONTEND_BIND:-127.0.0.1:9361}"
      flags+=(-p "${FRONTEND_BIND:-127.0.0.1:9361}:80" -e "API_UPSTREAM=$upstream") ;;
    api|managed-worker|init)
      database
      key CMDB_CREDENTIAL_KEY
      flags+=(-e CMDB_EXTERNAL_PG=1)
      case "$service" in
        api)
          key CMDB_AUTOMATION_KEY
          if grep -q "^CMDB_PATCH_SEED=." .local/env/cmdb-company.env; then key CMDB_PATCH_SEED; fi
          flags+=(--network-alias api -e CMDB_ADDR=0.0.0.0:9361)
          if [[ -n ${API_BIND:-} ]]; then check_bind "$API_BIND"; flags+=(-p "$API_BIND:9361"); fi ;;
        managed-worker)
          flags+=(-e CMDB_MISSING_RUNS -e CMDB_MISSING_MINUTES -e CMDB_DROP_MIN -e CMDB_DROP_PERCENT)
          args=(managed-worker) ;;
        init) flags+=(-e CMDB_BOOTSTRAP); args=(init) ;;
      esac ;;
    automation-worker|play)
      image=cmdb-inspection:git-$rev
      flags+=(--init --tmpfs /tmp:rw,nosuid,nodev,size=512m,mode=1777)
      if [[ $service == play ]]; then
        flags+=(--pids-limit 256 --memory 1g -v cmdb-run-jobs:/opt/cmdb/jobs:ro --entrypoint python3)
        args=(/opt/cmdb/play.py)
      else
        database
        key CMDB_AUTOMATION_KEY
        [[ -d .local/automation ]] || fail '请先按 docs/automation.md 准备 .local/automation'
        flags+=(--stop-timeout 100 -v cmdb-run-jobs:/opt/cmdb/jobs
                --mount "type=bind,src=$PWD/.local/automation,dst=/run/ssh,readonly")
      fi ;;
  esac
  docker image inspect "$image" >/dev/null || fail "请先构建 $image"
}

# Validate the entire requested group before stopping any service.
declare -A existing
docker info >/dev/null
for service in "${services[@]}"; do
  name=cmdb-run-$service
  if owner=$(docker container inspect -f '{{index .Config.Labels "cmdb.independent"}}' "$name" 2>/dev/null); then
    [[ $owner == "$service" ]] || fail "$name 已被其他部署占用"
    existing[$service]=yes
  fi
  if [[ $action != stop ]]; then
    (configure)
    if [[ $service == automation-worker ]]; then
      docker run --rm --pull never --network none --read-only --cap-drop ALL \
        --mount "type=bind,src=$PWD/.local/automation,dst=/run/ssh,readonly" \
        --entrypoint sh "cmdb-inspection:git-$rev" -ec \
        'test -r /run/ssh/id && test -s /run/ssh/id && test -r /run/ssh/known_hosts' ||
        fail '请检查容器用户能否读取 SSH 私钥 id 和 known_hosts'
    fi
  fi
done
if [[ $action == check ]]; then echo "本机配置与镜像检查通过 $rev"; exit; fi
if [[ $action == up && $1 != play ]]; then
  docker network inspect "$network" >/dev/null 2>&1 || docker network create "$network"
fi
for ((i=${#services[@]}-1; i>=0; i--)); do
  service=${services[i]}
  if [[ -n ${existing[$service]:-} ]]; then
    docker stop "cmdb-run-$service"
    docker rm "cmdb-run-$service"
  fi
done
if [[ $action == stop ]]; then exit 0; fi
for service in "${services[@]}"; do
  (
    name=cmdb-run-$service
    configure
    if [[ $service == init ]]; then
      docker run "${flags[@]}" "$image" "${args[@]}"
    else
      docker run -d "${flags[@]}" "$image" "${args[@]}"
    fi
  )
done
