"""Optional operator CLI only, strictly separated from web service and fixture paths."""

import os

from django.core.management.base import BaseCommand, CommandError
from django.db import connection

from inventory.cloud.catalog import Incomplete
from inventory.cloud.http import CloudHTTP
from inventory.models import Scope
from inventory.publish import sync


class Command(BaseCommand):
    help = "Run an explicitly opted-in read-only collector on a private worker."

    def add_arguments(self, p):
        p.add_argument("scope_id", type=int)
        p.add_argument("--confirm-scope", required=True)

    def handle(self, scope_id, confirm_scope, **options):
        if connection.vendor != "postgresql" or os.getenv("CMDB_WORKER_LIVE") != "1":
            raise CommandError("仅供专用内网 Worker 显式启用")
        scope = Scope.objects.filter(pk=scope_id, demo=False).first()
        if (
            not scope
            or confirm_scope != f"{scope.provider}/{scope.account}/{scope.region}"
            or os.getenv("CMDB_WORKER_SCOPE") != confirm_scope
        ):
            raise CommandError("范围不一致或为演示账号")
        try:
            transport = CloudHTTP(
                scope.provider,
                scope.region,
                os.getenv("CMDB_WORKER_ACCESS"),
                os.getenv("CMDB_WORKER_SECRET"),
                os.getenv("CMDB_WORKER_TOKEN", ""),
            )
            run = sync(scope, transport, "collector")
        except Incomplete as exc:
            raise CommandError(str(exc)) from None
        except Exception:
            raise CommandError("采集中止，检查采集记录") from None
        if run.status != "complete":
            raise CommandError(run.error)
        self.stdout.write(f"#{run.pk} complete")
