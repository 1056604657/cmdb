"""Collect outside the transaction. Publish exactly one complete scope, atomically."""

from collections import defaultdict
from datetime import timedelta

from django.db import transaction
from django.utils import timezone

from .cloud.catalog import Incomplete, Reader, require
from .cloud.normalize import Inventory
from .models import Audit, Edge, Resource, Revision, Run, Scope
from .paths import build


@transaction.atomic
def begin(scope, actor):
    Scope.objects.select_for_update().get(pk=scope.pk)
    running = Run.objects.filter(scope=scope, status="running")
    running.filter(started__lt=timezone.now() - timedelta(hours=4)).update(
        status="failed", finished=timezone.now(), error="lease_expired"
    )
    require(not running.exists(), "already_running")
    run = Run.objects.create(scope=scope, actor=actor)
    Audit.objects.create(actor=actor, action="cloud.sync.run", target=str(run.pk))
    return run


def sync(scope, transport, actor):
    run = begin(scope, actor)
    reader = Reader(scope.provider, transport)
    try:
        items = Inventory(reader).collect()
        publish(run, items, reader.counts)
    except Exception as exc:
        code = (
            str(exc) if isinstance(exc, Incomplete) else "invalid_response_or_publish"
        )
        Run.objects.filter(pk=run.pk, status="running").update(
            status="failed",
            finished=timezone.now(),
            counts=reader.counts,
            error=reader.current + "/" + code,
        )
        if not isinstance(exc, Incomplete):
            raise
    run.refresh_from_db()
    return run


def names(item):
    f = item.fields
    return str(f.get("name") or f.get("address") or item.id), str(
        f.get("state") or f.get("phase") or ""
    )


@transaction.atomic
def publish(run, items, counts):
    scope = Scope.objects.select_for_update().get(pk=run.scope_id)
    require(Run.objects.filter(id=run.id, status="running").exists(), "lease_expired")
    old = {
        (r.kind, r.parent, r.native_id): r
        for r in Resource.objects.filter(scope=scope, retired=None)
    }
    previous = defaultdict(set)
    for src, rel, dst in Edge.objects.filter(scope=scope).values_list(
        "src_id", "relation", "dst_id"
    ):
        previous[src].add((rel, str(dst)))
    created, updated, edges, revisions = [], [], [], []
    current = {}
    changes = defaultdict(dict)
    now = timezone.now()
    for key, item in items.items():
        resource = old.pop(key, None)
        if resource is None:
            resource = Resource(
                scope=scope,
                kind=item.kind,
                product=item.product,
                parent=item.parent,
                native_id=item.id,
            )
            created.append(resource)
            changes[resource.pk]["event"] = "新增"
        else:
            require(resource.product == item.product, "product_mismatch")
            updated.append(resource)
            # A missing optional property is not evidence it was cleared.
            for name, value in resource.fields.items():
                if name not in item.fields:
                    item.fields[name] = value
                    item.sources[name] = {
                        "retained_from": resource.last_seen_id,
                        **resource.sources[name],
                    }
            diff = {
                k: [resource.fields.get(k), v]
                for k, v in item.fields.items()
                if resource.fields.get(k) != v
            }
            if diff:
                changes[resource.pk]["fields"] = diff
        resource.name, resource.state = names(item)
        resource.fields = item.fields
        resource.sources = item.sources
        resource.missing = 0
        resource.unresolved = []
        resource.last_seen = run
        current[key] = resource

    for r in old.values():
        r.missing += 1
        r.summary = []
        if r.missing >= 2:
            r.retired = now
            changes[r.pk]["event"] = "连续两轮未出现，已归档"
        else:
            changes[r.pk]["event"] = "本轮未出现"
        updated.append(r)

    # Only form links from this release. Never attach a new record to a stale ID.
    for key, item in items.items():
        src = current[key]
        active = set()
        for rel, target, source in item.refs:
            dst = current.get(target)
            if not dst:
                src.unresolved.append(
                    {"relation": rel, "kind": target[0], "native_id": target[2]}
                )
                continue
            pair = rel, str(dst.pk)
            if pair not in active:
                edges.append(
                    Edge(scope=scope, src=src, dst=dst, relation=rel, source=source)
                )
                active.add(pair)
        prior = previous[src.pk]
        if active != prior:
            changes[src.pk].update(
                added=sorted(active - prior), removed=sorted(prior - active)
            )

    build(edges, current.values())
    Resource.objects.bulk_create(created, batch_size=500)
    Resource.objects.bulk_update(
        updated,
        [
            "name",
            "state",
            "missing",
            "fields",
            "sources",
            "retired",
            "last_seen",
            "unresolved",
            "summary",
        ],
        batch_size=200,
    )
    Edge.objects.filter(scope=scope).delete()
    Edge.objects.bulk_create(edges, batch_size=500)
    for pk, diff in changes.items():
        revisions.append(Revision(resource_id=pk, run=run, changes=diff))
    Revision.objects.bulk_create(revisions, batch_size=500)
    run.counts = counts
    run.status = "complete"
    run.finished = now
    run.save()
