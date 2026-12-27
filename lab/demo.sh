#!/usr/bin/env bash
# Local disposable demo only. No cloud transports are started.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
export CMDB_LOCAL=1 CMDB_SQLITE=1 CMDB_HOSTS=localhost,127.0.0.1
CMDB_SECRET_KEY=$(python3 -c 'import secrets; print(secrets.token_urlsafe(54))')
export CMDB_SECRET_KEY
python3 manage.py migrate --noinput
python3 manage.py collectstatic --noinput
if ! python3 manage.py shell -c 'from django.contrib.auth.models import User; raise SystemExit(not User.objects.filter(username="ops").exists())'; then
    python3 manage.py createsuperuser --username ops --email ops@example.invalid
fi
python3 manage.py seed_demo --user ops
exec python3 manage.py runserver 127.0.0.1:9361 --noreload
