#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
rev=532e0bfd311ab16ed00d15f8118ffedbd8d7d044
dest=${1:?output directory}
mkdir -p "$dest"
git show "$rev:compose.company.yaml" > "$dest/compose.company.yaml"
cp deploy/company.sh "$dest/"
cp deploy/README.md "$dest/"
echo "$rev" > "$dest/REVISION"
cd "$dest"
images=(cmdb-backend:v0.13.1 cmdb-frontend:v0.13.1 cmdb-postgres:16-f67ed0fd7192 cmdb-redis:7-bb8953020f65)
for i in "${images[@]:0:2}"; do
  [[ $(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$i") == "$rev" ]]
done
for i in "${images[@]}"; do
  [[ $(docker image inspect -f '{{.Os}}/{{.Architecture}}' "$i") == linux/amd64 ]]
  echo "$i $(docker image inspect -f '{{.Id}}' "$i")"
done > images.lock
docker save "${images[@]}" | gzip -1 > images.tar.gz
sha256sum company.sh compose.company.yaml README.md REVISION images.lock images.tar.gz >SHA256SUMS
tar -cf ../cmdb-company-0.13.1-linux-amd64.tar company.sh compose.company.yaml README.md REVISION images.lock images.tar.gz SHA256SUMS
