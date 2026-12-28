#!/usr/bin/env bash
# Source checkout entry point. The offline installer is reused unchanged.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
rev=$(git rev-parse --verify HEAD)
release=".local/releases/$rev"
mkdir -p .local/releases .local/env
action=${1:-help}
export CMDB_PG_FILE=${CMDB_PG_FILE:-"$PWD/.env.rds"}
if [[ $action == init && ! -s $CMDB_PG_FILE && -z ${PGHOST:-} ]]; then
  echo '请先复制 deploy/postgres.env.example 到 .env.rds 并填写外部 PostgreSQL 参数'
  exit 1
fi

build() (
  docker compose version
  [[ $(docker info --format '{{.OSType}}/{{.Architecture}}') =~ ^linux/(amd64|x86_64)$ ]] ||
    { echo '需要 Linux amd64 Docker Engine'; exit 1; }
  local tmp name tag ref
  tmp=$(mktemp -d .local/build.XXXXXXXX)
  trap 'rm -rf -- "$tmp"' EXIT
  # Always build the committed tree, never local secrets or untracked files.
  git archive "$rev" backend frontend deploy/company.sh compose.company.yaml | tar -xf - -C "$tmp"
  local -a opts=(--label "org.opencontainers.image.revision=$rev")
  if [[ -n ${CMDB_BUILD_CA:-} ]]; then
    [[ -r $CMDB_BUILD_CA ]] || { echo '无法读取 CMDB_BUILD_CA'; exit 1; }
    opts+=(--secret "id=build_ca,src=$CMDB_BUILD_CA")
  fi
  local -a images=()
  for name in frontend backend; do
    tag="cmdb-$name:git-$rev"
    DOCKER_BUILDKIT=1 docker build "${opts[@]}" -t "$tag" "$tmp/$name"
    images+=("$tag")
  done
  while read -r ref tag; do
    docker image inspect "$ref" >/dev/null 2>&1 || docker pull "$ref"
    docker tag "$ref" "$tag"
    images+=("$tag")
  done <<'IMAGES'
redis@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe cmdb-redis:7-bb8953020f65
IMAGES
  mkdir "$tmp/runtime"
  cp "$tmp/deploy/company.sh" "$tmp/runtime/"
  sed -E "s/cmdb-(backend|frontend):v[0-9.]+/cmdb-\\1:git-$rev/g" "$tmp/compose.company.yaml" >"$tmp/runtime/compose.company.yaml"
  for tag in "${images[@]}"; do
    grep -Fq "$tag" "$tmp/runtime/compose.company.yaml" || { echo "Compose 未引用 $tag"; exit 1; }
    docker image inspect --format "$tag {{.Id}}" "$tag"
  done >"$tmp/runtime/images.lock"
  printf '%s\n' "$rev" >"$tmp/runtime/REVISION"
  mkdir -p "$release"
  cp "$tmp/runtime/"{company.sh,images.lock,compose.company.yaml,REVISION} "$release/"
  [[ -L $release/.local ]] || ln -s ../../env "$release/.local"
  echo "已构建公司版 $rev"
)

case "$action" in
  build) build ;;
  init|upgrade|restore|worker|history|backup|ps|stop)
    if [[ ! -s $release/images.lock ]]; then
      if [[ $action == init ]]; then build
      else echo '当前提交尚未构建，请先运行 bash company.sh build'; exit 1; fi
    fi
    exec bash "$release/company.sh" "$@" ;;
  *) echo 'bash company.sh build | init | ps | worker ID SCOPE | history DAYS [--apply] | backup FILE | upgrade | restore FILE | stop'; exit 2 ;;
esac
