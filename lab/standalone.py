"""Export an entirely synthetic, offline site in a NEW in-memory database.
Never open a configured database or log a real user in.
"""

import json
import os
import secrets
import sys
from pathlib import Path

base = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(base))
os.environ.update(
    CMDB_LOCAL="1",
    CMDB_SQLITE="1",
    CMDB_HOSTS="testserver",
    CMDB_SECRET_KEY=secrets.token_urlsafe(54),
    DJANGO_SETTINGS_MODULE="inventory.settings",
)
import django
from django.conf import settings

settings.DATABASES["default"]["NAME"] = ":memory:"
django.setup()

from django.contrib.auth.models import User
from django.core.management import call_command
from django.test import Client

call_command("migrate", verbosity=0, interactive=False)
user = User.objects.create_user("demo")
call_command("seed_demo", user=user.username)
c = Client()
c.force_login(user)


def read(path):
    response = c.get("/v1/" + path)
    assert response.status_code == 200, path
    return response.json()


data = {
    "items": read("resources?limit=100")["items"],
    "runs": read("runs"),
    "me/permissions": read("me/permissions"),
}
for r in data["items"]:
    for suffix in ("", "/relations", "/changes"):
        path = "resources/" + r["id"] + suffix
        data[path] = read(path)

html = (base / "inventory/templates/index.html").read_text()
css = (base / "inventory/static/console.css").read_text()
js = (base / "inventory/static/console.js").read_text()
html = html.replace(
    '<link rel="stylesheet" href="/static/console.css">', "<style>" + css + "</style>"
)
html = html.replace(
    '<form id="logout" method="post" action="/logout/">{% csrf_token %}</form>', ""
)
snapshot = json.dumps(data, ensure_ascii=False).replace("<", "\\u003c")
html = html.replace(
    '<script src="/static/console.js"></script>',
    "<script>window.CMDB_SNAPSHOT="
    + snapshot
    + ";</script><script>"
    + js
    + "</script>",
)
Path(sys.argv[1]).write_text(html, encoding="utf-8")
