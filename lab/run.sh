#!/usr/bin/env bash
# Temporary, synthetic data only. No host mounts, published ports or remote inventory.
set -euo pipefail
cd "$(dirname "$0")"

if [[ ${1:-} == --ansible ]] && ! command -v ansible-playbook >/dev/null; then
    echo '请按 docs/validation.md 安装 ansible-core。' >&2
    exit 1
fi

umask 077
workdir=$(mktemp -d "$PWD/.run.XXXXXXXX")
container=
cleanup() {
    if [[ -n "$container" ]]; then
        docker stop --timeout 5 "$container" >/dev/null || echo "请检查实验容器 $container" >&2
    fi
    rm -f "$workdir/inventory.yml"
    rmdir "$workdir"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# Only the private Unix socket inside this disposable container accepts connections.
container=$(docker run --detach --rm --network none \
    --tmpfs /var/lib/postgresql/data:rw,size=512m \
    -e POSTGRES_HOST_AUTH_METHOD=trust \
    postgres:16-alpine@sha256:e7642ac3e515e24afb33f63eb6a21f3326e4c0ae6110129f5ef206ee48502c93 \
    -c listen_addresses='')
for attempt in {1..60}; do
    if docker exec "$container" sh -c 'test "$(cat /proc/1/comm)" = postgres && pg_isready -q -U postgres'; then
        break
    fi
    if [[ $attempt == 60 ]]; then
        docker logs "$container" >&2
        exit 1
    fi
    sleep 1
done

if [[ ${1:-} == --model ]]; then
    docker cp ../model "$container:/tmp/model"
    docker exec -i "$container" psql -Xq -U postgres -v ON_ERROR_STOP=1 < model.sql
    exit 0
fi

if [[ ${1:-} == --bench ]]; then
    docker cp bench "$container:/tmp/bench"
    docker exec "$container" sh /tmp/bench/run.sh
    exit 0
fi

docker exec -i "$container" psql -XqAt -U postgres -v ON_ERROR_STOP=1 \
    < verify.sql > "$workdir/inventory.yml"
test -s "$workdir/inventory.yml"
echo 'PostgreSQL 合成数据验证通过。'

if [[ ${1:-} == --ansible ]]; then
    ANSIBLE_HOME="$workdir" ANSIBLE_LOCAL_TEMP="$workdir" \
        ANSIBLE_RETRY_FILES_ENABLED=false ansible-playbook \
        -i "$workdir/inventory.yml" -c local local.yml
fi
