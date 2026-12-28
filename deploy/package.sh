#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
rev=$(git rev-parse --verify HEAD)
dest=${1:?output directory}
release=.local/releases/$rev
[[ -f $release/images.lock ]] || bash company.sh build
mkdir -p "$dest"
cp "$release"/{company.sh,compose.company.yaml,REVISION,images.lock} "$dest/"
git show "$rev:deploy/README.md" > "$dest/README.md"
git show "$rev:deploy/postgres.env.example" > "$dest/postgres.env.example"
cd "$dest"
images=()
while read -r tag id; do
  [[ $(docker image inspect -f '{{.Id}}' "$tag") == "$id" ]]
  images+=("$tag")
done < images.lock
docker save "${images[@]}" | gzip -1 > images.tar.gz
files=(company.sh compose.company.yaml README.md postgres.env.example REVISION images.lock images.tar.gz)
sha256sum "${files[@]}" > SHA256SUMS
tar -cf "../cmdb-company-$rev-linux-amd64.tar" "${files[@]}" SHA256SUMS
