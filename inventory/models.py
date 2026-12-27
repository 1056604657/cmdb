import uuid

from django.contrib.auth.models import Group, User
from django.db import models
from django.db.models import Q
from django.utils import timezone


class Scope(models.Model):
    provider = models.CharField(
        "云厂商",
        max_length=12,
        choices=[("baidu", "百度智能云"), ("volcengine", "火山引擎")],
    )
    account = models.CharField("所有者账号", max_length=100)
    region = models.CharField("地域", max_length=50)
    name = models.CharField("账号别名", max_length=100)
    demo = models.BooleanField("合成数据", default=False)

    class Meta:
        verbose_name = verbose_name_plural = "云账号范围"
        constraints = [
            models.UniqueConstraint(
                fields=["provider", "account", "region"], name="cloud_namespace"
            )
        ]

    def __str__(self):
        return f"{self.get_provider_display()} / {self.name} / {self.region}"


class Role(models.Model):
    name = models.CharField("角色名称", max_length=60, unique=True)
    actions = models.JSONField("允许动作", default=list, blank=True)

    class Meta:
        verbose_name = verbose_name_plural = "功能角色"

    def __str__(self):
        return self.name


class Binding(models.Model):
    user = models.ForeignKey(
        User, on_delete=models.CASCADE, blank=True, null=True, verbose_name="用户"
    )
    group = models.ForeignKey(
        Group, on_delete=models.CASCADE, blank=True, null=True, verbose_name="用户组"
    )
    scope = models.ForeignKey(
        Scope, on_delete=models.CASCADE, verbose_name="云账号范围"
    )
    role = models.ForeignKey(Role, on_delete=models.PROTECT, verbose_name="角色")
    expires = models.DateTimeField("截止时间", null=True, blank=True)
    deny = models.BooleanField("显式拒绝", default=False)

    class Meta:
        verbose_name = verbose_name_plural = "角色授权"
        constraints = [
            models.CheckConstraint(
                condition=Q(user__isnull=False, group__isnull=True)
                | Q(user__isnull=True, group__isnull=False),
                name="one_principal",
            )
        ]

    def __str__(self):
        return f"{self.user or self.group} · {self.role} · {self.scope}"


class Run(models.Model):
    scope = models.ForeignKey(Scope, on_delete=models.PROTECT)
    started = models.DateTimeField(default=timezone.now)
    finished = models.DateTimeField(null=True)
    status = models.CharField(max_length=16, default="running")
    counts = models.JSONField(default=dict)
    error = models.CharField(max_length=80, blank=True)
    actor = models.CharField(max_length=155)

    class Meta:
        ordering = ["-id"]
        indexes = [models.Index(fields=["scope", "-id"])]


class Resource(models.Model):
    id = models.UUIDField(primary_key=True, default=uuid.uuid4, editable=False)
    scope = models.ForeignKey(Scope, on_delete=models.PROTECT)
    kind = models.CharField(max_length=50)
    product = models.CharField(max_length=40)
    parent = models.CharField(max_length=512, blank=True)
    native_id = models.CharField(max_length=256)
    name = models.CharField(max_length=256)
    state = models.CharField(max_length=80, blank=True)
    fields = models.JSONField()
    sources = models.JSONField()
    missing = models.PositiveSmallIntegerField(default=0)
    first_seen = models.DateTimeField(default=timezone.now)
    last_seen = models.ForeignKey(Run, on_delete=models.PROTECT)
    retired = models.DateTimeField(null=True)
    unresolved = models.JSONField(default=list)
    summary = models.JSONField(default=list)

    class Meta:
        constraints = [
            models.UniqueConstraint(
                fields=["scope", "product", "kind", "parent", "native_id"],
                condition=Q(retired=None),
                name="active_identity",
            ),
            models.UniqueConstraint(fields=["scope", "id"], name="resource_scope_key"),
        ]
        indexes = [
            models.Index(
                fields=["scope", "kind", "name"],
                condition=Q(retired=None),
                name="browse_active",
            )
        ]


class Edge(models.Model):
    scope = models.ForeignKey(Scope, on_delete=models.PROTECT)
    src = models.ForeignKey(Resource, on_delete=models.CASCADE, related_name="outbound")
    dst = models.ForeignKey(Resource, on_delete=models.CASCADE, related_name="inbound")
    relation = models.CharField(max_length=50)
    source = models.CharField(max_length=50)

    class Meta:
        constraints = [
            models.UniqueConstraint(fields=["src", "dst", "relation"], name="edge_key")
        ]


class Revision(models.Model):
    resource = models.ForeignKey(Resource, on_delete=models.PROTECT)
    run = models.ForeignKey(Run, on_delete=models.PROTECT)
    changes = models.JSONField()

    class Meta:
        ordering = ["-id"]


class Audit(models.Model):
    created = models.DateTimeField("时间", auto_now_add=True)
    actor = models.CharField("操作人", max_length=155)
    action = models.CharField("操作", max_length=80)
    target = models.CharField("对象", max_length=255, blank=True)
    allowed = models.BooleanField("允许", default=True)

    class Meta:
        ordering = ["-id"]
        verbose_name = verbose_name_plural = "审计事件"
