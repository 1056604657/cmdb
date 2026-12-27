from collections import defaultdict

from django.db.models import Q
from django.utils import timezone

from .models import Binding

ACTIONS = {
    "asset.read": "查看资产",
    "relation.read": "查看关系与拓扑",
    "asset.evidence.read": "查询字段来源",
    "asset.history.read": "查看变更历史",
    "coverage.read": "查看采集批次",
    "cloud.sync.run": "重新采集合成数据",
}


def permissions(user):
    # Even site administrators need an inventory binding.
    if not user.is_authenticated or not user.is_active:
        return {}
    allow, deny = defaultdict(set), defaultdict(set)
    grants = (
        Binding.objects.filter(Q(user_id=user.pk) | Q(group__user=user.pk))
        .filter(Q(expires=None) | Q(expires__gt=timezone.now()))
        .values_list("scope_id", "deny", "role__actions")
    )
    for scope_id, denied, actions in grants:
        table = deny if denied else allow
        table[scope_id].update(set(actions) & ACTIONS.keys())
    return {k: v - deny[k] for k, v in allow.items() if "asset.read" in v - deny[k]}
