from django.conf import settings
from django.contrib.auth.models import User
from django.core.management.base import BaseCommand, CommandError

from inventory.access import ACTIONS
from inventory.cloud.samples import ACCOUNTS, Replay
from inventory.models import Binding, Role, Scope
from inventory.publish import sync


class Command(BaseCommand):
    help = "Load synthetic scopes for a local test site and explicitly grant a named existing user access."

    def add_arguments(self, p):
        p.add_argument("--user", required=True)

    def handle(self, user, **options):
        if not settings.LOCAL:
            raise CommandError("仅限本地测试实例")
        u = User.objects.get(username=user)
        role, _ = Role.objects.get_or_create(
            name="演示运维", defaults={"actions": list(ACTIONS)}
        )
        Role.objects.get_or_create(
            name="资产观察者", defaults={"actions": ["asset.read", "relation.read"]}
        )
        for provider, account, region, name in ACCOUNTS:
            scope, _ = Scope.objects.get_or_create(
                provider=provider,
                account=account,
                region=region,
                defaults={"name": name, "demo": True},
            )
            if not scope.demo:
                raise CommandError("账号已被正式范围占用")
            Binding.objects.get_or_create(user=u, role=role, scope=scope, deny=False)
            run = sync(scope, Replay(provider), "seed_demo")
            if run.status != "complete":
                raise CommandError(run.error)
            self.stdout.write(
                f"{scope}: {len(run.counts)} APIs, {scope.resource_set.filter(retired=None).count()} resources"
            )
