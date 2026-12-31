#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
rev=$(git rev-parse HEAD)
opts=()
if [[ -n ${CMDB_BUILD_CA:-} ]]; then
  opts+=(--secret "id=build_ca,src=$CMDB_BUILD_CA")
fi
build_image() {
  local dir=$1 image=$2
  shift 2
  git archive "$rev:$dir" "$@" |
    DOCKER_BUILDKIT=1 docker build "${opts[@]}" -t "cmdb-$image:git-$rev" -
}
backend() { build_image backend backend; }
automation() {
  opts+=(--build-arg "BACKEND=cmdb-backend:git-$rev")
  build_image automation inspection Dockerfile play.py cmdb_results.py ansible/requirements.txt ansible/playbooks
}
case "${1:-}" in
  all) backend; build_image frontend frontend; automation ;;
  cmdb) backend; build_image frontend frontend ;;
  frontend) build_image frontend frontend ;;
  api|managed-worker|backend) backend ;;
  automation) backend; automation ;;
  *) echo 'bash deploy/build.sh all | cmdb | frontend | api | managed-worker | automation'; exit 2 ;;
esac
