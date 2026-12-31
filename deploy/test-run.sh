#!/usr/bin/env bash
# Exercise each host role without a daemon or credentials.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp"/{deploy,.local/automation,bin}
cp deploy/{init-db,run,build}.sh "$tmp/deploy"
export PATH="$tmp/bin:$PATH"
git archive HEAD backend automation frontend | tar -xf - -C "$tmp"
cd "$tmp"
git init -q
git add .
git -c user.email=test@example.org -c user.name=test commit -qm fixture
cat >bin/docker <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
  build) tar -tf - | grep -Fx Dockerfile >/dev/null ;;
  container) exit 1 ;;
  run)
    if [[ "$*" == *' -e PGPASSWORD '* ]]; then [[ $PGPASSWORD == 'pa$#=ss' ]]; fi
    if [[ $2 == -d ]]; then
      printf '%s\n' "$*" >>calls
    fi ;;
esac
MOCK
chmod +x bin/docker
cat >.env.rds <<'DB'
PGHOST=db
PGDATABASE=cmdb
PGUSER=cmdb
PGPASSWORD=pa$#=ss
PGSSLMODE=disable
DB
bash deploy/build.sh all
bash deploy/init-db.sh init <<< 'long-test-password'
keys=.local/env/cmdb-company.env
cp "$keys" original
if bash deploy/init-db.sh init </dev/null; then exit 1; fi
cmp "$keys" original
bash deploy/run.sh all
[[ $(wc -l <calls) == 5 ]]
grep -q 'cmdb-run-play .*--network none .*jobs:ro .*play.py' calls
grep -q 'cmdb-run-api .*CMDB_CREDENTIAL_KEY .*CMDB_AUTOMATION_KEY' calls
if grep -E 'cmdb-run-(play|frontend) ' calls | grep -E 'PGPASSWORD|_KEY|/run/ssh'; then exit 1; fi
if grep -Eq 'pa\$#|[0-9a-f]{64}' calls; then exit 1; fi
grep '^CMDB_CREDENTIAL_KEY=' original >"$keys"
bash deploy/run.sh managed-worker
if bash deploy/run.sh automation; then exit 1; fi
[[ $(wc -l <calls) == 6 ]]
grep '^CMDB_AUTOMATION_KEY=' original >"$keys"
bash deploy/run.sh automation
if grep 'cmdb-run-managed-worker ' calls | grep -q AUTOMATION_KEY; then exit 1; fi
if grep 'cmdb-run-automation-worker ' calls | grep -q CREDENTIAL_KEY; then exit 1; fi
mv .env.rds db
mv "$keys" saved
API_UPSTREAM=10.1.1.1:9361 bash deploy/run.sh frontend
grep -q 'API_UPSTREAM=10.1.1.1:9361' calls
bash deploy/run.sh play
echo 'Independent deployment checks passed'
