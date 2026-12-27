"""Local integration smoke, no production targets. Run with the same env as local Gunicorn."""

import os
import sys
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from threading import Barrier

import django
import requests

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
os.environ.setdefault("DJANGO_SETTINGS_MODULE", "inventory.settings")
django.setup()

from django.conf import settings
from django.contrib.auth.models import User
from django.contrib.sessions.models import Session
from django.db import connection
from django.test import Client

from inventory.cloud.samples import ACCOUNTS
from inventory.models import Binding, Resource, Role, Scope

if not settings.LOCAL or connection.vendor != "postgresql":
    raise SystemExit("Use a local PostgreSQL test instance only.")
scopes = [
    Scope.objects.get(provider=p, account=a, region=r, demo=True)
    for p, a, r, _ in ACCOUNTS
]
resources = [
    Resource.objects.get(native_id="i-demo-01", scope=s, retired=None) for s in scopes
]
tag = "smoke-" + uuid.uuid4().hex
actors = []
sessions = []
barrier = Barrier(50)


def visit(index):
    own = index % 2
    paths = [
        ("list", "?q=i-demo-01&kind=compute.instance", 200),
        ("detail", f"/{resources[own].id}", 200),
        ("relations", f"/{resources[own].id}/relations", 200),
        ("other_scope", f"/{resources[1 - own].id}", 404),
    ]
    out = []
    with requests.Session() as http:
        http.trust_env = False
        http.cookies.set(settings.SESSION_COOKIE_NAME, sessions[index])
        for i in range(12):
            label, path, expected = paths[(index + i) % 4]
            barrier.wait(timeout=30)
            t = time.monotonic()
            resp = http.get(
                "http://127.0.0.1:9361/v1/resources" + path,
                timeout=10,
                allow_redirects=False,
            )
            out.append((label, 1000 * (time.monotonic() - t)))
            assert resp.status_code == expected, (index, label, resp.status_code)
            data = resp.json()
            if label == "list":
                assert len(data["items"]) == 1 and {
                    x["scope_id"] for x in data["counts"]
                } == {scopes[own].pk}
                assert data["items"][0]["id"] == str(resources[own].id)
            elif label == "detail":
                assert data["scope"] == scopes[own].pk and "sources" not in data
            elif label == "relations":
                assert data["items"] and all(
                    row["resource"]["scope"] == scopes[own].pk for row in data["items"]
                )
            else:
                assert list(data) == ["error"]
    return out


role = Role.objects.create(name=tag, actions=["asset.read", "relation.read"])
try:
    for i in range(50):
        actor = User.objects.create_user(f"{tag}-{i}")
        actors.append(actor.pk)
        Binding.objects.create(user=actor, scope=scopes[i % 2], role=role)
        c = Client()
        c.force_login(actor)
        sessions.append(c.cookies[settings.SESSION_COOKIE_NAME].value)
    start = time.monotonic()
    with ThreadPoolExecutor(max_workers=50) as pool:
        rows = [r for result in pool.map(visit, range(50)) for r in result]
    print(
        f"PASS {len(rows)} checks with 50 local sessions in {time.monotonic() - start:.2f}s"
    )
    for label in sorted({k for k, _ in rows}):
        times = sorted(v for k, v in rows if k == label)
        print(
            f"{label}: n={len(times)} p95={times[(len(times) * 95 + 99) // 100 - 1]:.1f} ms"
        )
finally:
    Session.objects.filter(session_key__in=sessions).delete()
    User.objects.filter(pk__in=actors, username__startswith=tag).delete()
    role.delete()
