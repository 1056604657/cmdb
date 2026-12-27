from functools import wraps

from django.conf import settings
from django.contrib.auth.decorators import login_required
from django.db.models import Count, Q
from django.http import JsonResponse
from django.shortcuts import render
from django.views.decorators.cache import never_cache
from django.views.decorators.csrf import ensure_csrf_cookie
from django.views.decorators.http import require_GET, require_POST

from .access import ACTIONS, permissions
from .cloud.catalog import SOURCES, Incomplete
from .cloud.samples import Replay
from .models import Audit, Edge, Resource, Run, Scope
from .publish import sync


def api(action):
    def protect(view):
        @wraps(view)
        @never_cache
        def call(request, *args, **kwargs):
            if not request.user.is_authenticated:
                return JsonResponse({"error": "请登录"}, status=401)
            request.grants = permissions(request.user)
            request.scopes = [
                s for s, actions in request.grants.items() if action in actions
            ]
            if action and not request.scopes:
                Audit.objects.create(
                    actor=request.user.username,
                    action=action,
                    target=str(kwargs.get("pk", "")),
                    allowed=False,
                )
                return JsonResponse({"error": "无此操作权限"}, status=403)
            return view(request, *args, **kwargs)

        return call

    return protect


def missing():
    return JsonResponse({"error": "未找到资源"}, status=404)


@never_cache
@login_required
@ensure_csrf_cookie
def index(request):
    return render(request, "index.html")


@require_GET
@api(None)
def me(request):
    scopes = [
        dict(
            id=s.pk,
            provider=s.provider,
            region=s.region,
            name=s.name,
            account=s.account,
            demo=s.demo,
            actions=sorted(request.grants[s.pk]),
            replay=s.demo
            and settings.LOCAL
            and "cloud.sync.run" in request.grants[s.pk],
        )
        for s in Scope.objects.filter(pk__in=request.grants).order_by("provider", "id")
    ]
    return JsonResponse(
        {
            "name": request.user.username,
            "admin": request.user.is_superuser and request.user.is_staff,
            "scopes": scopes,
            "actions": ACTIONS,
        }
    )


def visible(request):
    return Resource.objects.filter(scope_id__in=request.scopes, retired=None)


def card(r):
    f = r.fields
    return dict(
        id=str(r.pk),
        scope=r.scope_id,
        kind=r.kind,
        product=r.product,
        name=r.name,
        native_id=r.native_id,
        state=r.state,
        missing=r.missing,
        address=f.get("private_ip")
        or f.get("address")
        or f.get("cidr")
        or f.get("public_ip")
        or f.get("source")
        or f.get("pool"),
        zone=f.get("zone"),
        cpu=f.get("vcpus"),
        memory=f.get("memory"),
        unit=r.sources.get("memory", {}).get("unit"),
        observed=r.last_seen.finished,
    )


@require_GET
@api("asset.read")
def resources(request):
    try:
        page = int(request.GET.get("page", 1))
        limit = int(request.GET.get("limit", 10))
        scope = int(request.GET.get("scope", 0))
        if not (1 <= page <= 1000000 and 1 <= limit <= 100 and 0 <= scope < 2**63):
            raise ValueError
    except ValueError:
        return JsonResponse({"error": "无效分页或范围"}, status=400)
    data = visible(request)
    if scope:
        data = data.filter(scope_id=scope)
    if term := request.GET.get("q", "").strip()[:100]:
        data = data.filter(
            Q(name__icontains=term)
            | Q(native_id__icontains=term)
            | Q(product__icontains=term)
            | Q(fields__icontains=term)
        )
    counts = list(
        data.values("kind", "scope_id")
        .annotate(n=Count("id"))
        .order_by("kind", "scope_id")
    )
    if kind := request.GET.get("kind"):
        data = data.filter(kind=kind)
    records = (
        data.select_related("last_seen")
        .defer("last_seen__counts", "summary", "unresolved")
        .order_by("kind", "name", "id")
    )
    return JsonResponse(
        {
            "items": [card(r) for r in records[(page - 1) * limit : page * limit]],
            "counts": counts,
        }
    )


@require_GET
@api("asset.read")
def details(request, pk):
    r = (
        visible(request)
        .select_related("last_seen")
        .defer("last_seen__counts")
        .filter(pk=pk)
        .first()
    )
    if not r:
        return missing()
    info = card(r) | {
        "fields": r.fields,
        "first_seen": r.first_seen,
        "batch": r.last_seen_id,
        "parent": r.parent,
        "retained": [k for k, v in r.sources.items() if "retained_from" in v],
    }
    grants = request.grants[r.scope_id]
    if "asset.evidence.read" in grants:
        info["sources"] = {
            k: v
            | {
                "url": SOURCES[v["api"]]["official_url"],
                "label": SOURCES[v["api"]]["label"],
            }
            for k, v in r.sources.items()
        }
    if "relation.read" in grants:
        info["unresolved"] = r.unresolved
        info["summary"] = r.summary
    return JsonResponse(info)


@require_GET
@api("relation.read")
def relations(request, pk):
    r = visible(request).only("scope_id").filter(pk=pk).first()
    if not r:
        return missing()
    try:
        offset = int(request.GET.get("offset", 0))
        if not 0 <= offset <= 1000000:
            raise ValueError
    except ValueError:
        return JsonResponse({"error": "无效偏移"}, status=400)
    edges = (
        Edge.objects.filter(
            scope_id=r.scope_id,
            src__scope_id=r.scope_id,
            dst__scope_id=r.scope_id,
            src__retired=None,
            dst__retired=None,
        )
        .filter(Q(src=r) | Q(dst=r))
        .select_related("src", "dst")
        .only(
            "src__name",
            "src__native_id",
            "src__kind",
            "src__scope_id",
            "dst__name",
            "dst__native_id",
            "dst__kind",
            "dst__scope_id",
            "relation",
        )
        .order_by("relation", "src_id", "dst_id")
    )
    rows = []
    for edge in edges[offset : offset + 101]:
        outgoing = edge.src_id == pk
        other = edge.dst if outgoing else edge.src
        rows.append(
            {
                "relation": edge.relation,
                "out": outgoing,
                "resource": {
                    "id": str(other.pk),
                    "name": other.name,
                    "native_id": other.native_id,
                    "kind": other.kind,
                    "scope": other.scope_id,
                },
            }
        )
    return JsonResponse({"items": rows[:100], "more": len(rows) > 100})


@require_GET
@api("asset.history.read")
def changes(request, pk):
    r = visible(request).only("scope_id").filter(pk=pk).first()
    if not r:
        return missing()
    with_edges = "relation.read" in request.grants[r.scope_id]
    rows = []
    for rev in r.revision_set.select_related("run").defer("run__counts")[:50]:
        data = rev.changes.copy()
        if not with_edges:
            data.pop("added", None)
            data.pop("removed", None)
        if data:
            rows.append(dict(batch=rev.run_id, time=rev.run.finished, changes=data))
    return JsonResponse({"items": rows})


@require_GET
@api("coverage.read")
def runs(request):
    return JsonResponse(
        {
            "items": [
                {
                    "scope": r.scope_id,
                    "batch": r.pk,
                    "status": r.status,
                    "started": r.started,
                    "finished": r.finished,
                    "error": r.error,
                    "counts": {
                        k: v
                        | {
                            "label": SOURCES[k]["label"],
                            "url": SOURCES[k]["official_url"],
                        }
                        for k, v in r.counts.items()
                    },
                }
                for r in Run.objects.filter(scope_id__in=request.scopes)[:100]
            ]
        }
    )


@require_POST
@api("cloud.sync.run")
def replay(request, pk):
    scope = Scope.objects.filter(pk=pk, id__in=request.scopes, demo=True).first()
    if not settings.LOCAL or not scope:
        return missing()
    try:
        r = sync(scope, Replay(scope.provider), request.user.username)
    except Incomplete:
        return JsonResponse({"error": "已有采集进行中"}, status=409)
    return JsonResponse(
        {"batch": r.pk, "status": r.status},
        status=200 if r.status == "complete" else 502,
    )
