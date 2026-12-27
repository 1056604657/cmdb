from datetime import timedelta

from django.contrib.auth.models import Group, User
from django.db import IntegrityError, connection, transaction
from django.test import Client, TestCase, override_settings
from django.utils import timezone

from inventory.access import ACTIONS
from inventory.cloud.catalog import Incomplete
from inventory.cloud.samples import ACCOUNTS, Replay
from inventory.models import Audit, Binding, Edge, Resource, Revision, Role, Scope
from inventory.publish import begin, sync


class Seed(TestCase):
    @classmethod
    def setUpTestData(cls):
        cls.a, cls.b = [
            Scope.objects.create(
                provider=p, account=account, region=region, name=name, demo=True
            )
            for p, account, region, name in ACCOUNTS
        ]
        for s in [cls.a, cls.b]:
            data = Replay(s.provider)
            if s == cls.b:
                data.data["vnode"][0].update(
                    PreScript="private value", InitializeScript="private value"
                )
            sync(s, data, "test")
        cls.bcc, cls.ecs = [
            Resource.objects.get(scope=s, native_id="i-demo-01") for s in [cls.a, cls.b]
        ]


class DualCloud(Seed):
    def test_materialized_paths_are_scoped(self):
        for r in (self.bcc, self.ecs):
            titles = {x["title"] for x in r.summary}
            self.assertTrue(
                {"容器归属", "网卡归属", "挂载云盘", "后端成员", "安全组"} <= titles
            )
            for path in r.summary:
                for item in path["items"]:
                    self.assertTrue(
                        Resource.objects.filter(pk=item["id"], scope=r.scope).exists()
                    )
            sg = Resource.objects.get(scope=r.scope, kind="policy.group")
            self.assertEqual({x["title"] for x in sg.summary}, {"入站", "出站"})

    def test_scope_units_and_roles(self):
        self.assertNotEqual(self.bcc.pk, self.ecs.pk)
        self.assertEqual(self.bcc.fields["memory"], 32)
        self.assertEqual(self.ecs.fields["memory"], 32768)
        self.assertEqual(self.bcc.sources["expires_at"]["api"], "blist")
        self.assertEqual(self.ecs.sources["memory"]["unit"], "MiB")
        self.assertFalse(self.bcc.fields["deletion_protection"])
        self.assertFalse(
            Resource.objects.filter(fields__icontains="private value").exists()
        )
        for host in (self.bcc, self.ecs):
            self.assertEqual(
                host.inbound.get(relation="运行于").src.native_id, "node-1"
            )
            self.assertEqual(host.inbound.filter(src__kind="storage.disk").count(), 1)
            self.assertEqual(
                host.outbound.get(relation="所属子网")
                .dst.outbound.get(relation="所属网络")
                .dst.native_id,
                "vpc-core",
            )
        self.assertFalse(
            Edge.objects.filter(src__native_id="node-4", relation="运行于").exists()
        )
        self.assertEqual(Resource.objects.filter(native_id="disk-7").count(), 2)
        self.assertFalse(Edge.objects.filter(src__native_id="disk-7").exists())
        self.assertEqual(
            Resource.objects.filter(
                kind="policy.rule", fields__direction="egress"
            ).count(),
            2,
        )
        self.assertEqual(Resource.objects.filter(kind="net.dnat").count(), 2)

    def test_lb_identities_and_redirect(self):
        self.assertEqual(self.bcc.inbound.filter(relation="后端主机").count(), 2)
        self.assertEqual(
            Edge.objects.get(src__native_id="backend-2", relation="后端网卡").dst.kind,
            "net.eni",
        )
        self.assertTrue(
            Edge.objects.filter(
                src__native_id="policy-2", dst__kind="lb.ip_group"
            ).exists()
        )
        self.assertFalse(
            Edge.objects.filter(src__native_id="r-2", relation="转发至").exists()
        )
        self.assertEqual(Resource.objects.get(kind="lb.ip_member").fields["weight"], 0)

    def test_database_guards(self):
        if connection.vendor != "postgresql":
            self.skipTest("PostgreSQL composite FK")
        with self.assertRaises(IntegrityError), transaction.atomic():
            Edge.objects.create(
                scope=self.a,
                src=self.bcc,
                dst=self.ecs,
                relation="invalid",
                source="blist",
            )

    def test_idempotence_partial_failure_and_history(self):
        versions = Revision.objects.count()
        sync(self.a, Replay("baidu"), "test")
        self.assertEqual(versions, Revision.objects.count())
        bad = Replay("baidu")
        bad.data["blist"] = []
        bad.data["bsgd"]["sg-web"]["rules"] = None
        self.assertEqual(sync(self.a, bad, "test").status, "failed")
        self.bcc.refresh_from_db()
        self.assertFalse(self.bcc.missing)
        self.assertTrue(self.bcc.inbound.exists())
        update = Replay("baidu")
        update.data["bdetail"]["i-demo-01"]["cpuCount"] = 16
        update.data["blist"][0].pop("expireTime")
        sync(self.a, update, "test")
        self.bcc.refresh_from_db()
        self.assertIn("retained_from", self.bcc.sources["expires_at"])
        self.assertEqual(
            self.bcc.revision_set.first().changes["fields"]["vcpus"], [8, 16]
        )
        self.assertEqual(self.ecs.fields["vcpus"], 8)

    def test_retirement_and_new_generation(self):
        data = Replay("baidu")
        data.data["blist"].pop(0)
        for i in [1, 2]:
            self.assertEqual(sync(self.a, data, "test").status, "complete")
            self.bcc.refresh_from_db()
            self.assertEqual(self.bcc.missing, i)
            self.assertEqual(bool(self.bcc.retired), i == 2)
            self.assertTrue(
                Resource.objects.get(scope=self.a, native_id="eni-1").unresolved
            )
        sync(self.a, Replay("baidu"), "test")
        self.assertNotEqual(
            Resource.objects.get(scope=self.a, native_id="i-demo-01", retired=None).pk,
            self.bcc.pk,
        )

    def test_busy(self):
        begin(self.a, "test")
        with self.assertRaises(Incomplete):
            begin(self.a, "other")


class Access(Seed):
    # Use the same fixture without inheriting the ingestion assertions.
    def setUp(self):
        self.user = User.objects.create_user("viewer")
        self.client.force_login(self.user)
        self.reader = Role.objects.create(name="read", actions=["asset.read"])
        self.all = Role.objects.create(name="all", actions=list(ACTIONS))
        self.binding = Binding.objects.create(
            user=self.user, scope=self.a, role=self.reader
        )

    def get_asset(self, r, extra=""):
        return self.client.get(f"/v1/resources/{r.pk}" + extra)

    def test_filtered_metadata_and_revocation(self):
        result = self.client.get(
            "/v1/resources?q=10.20.1.11&kind=compute.instance"
        ).json()
        self.assertEqual([r["id"] for r in result["items"]], [str(self.bcc.pk)])
        self.assertEqual({r["scope_id"] for r in result["counts"]}, {self.a.pk})
        self.assertEqual(
            self.client.get("/v1/resources", {"scope": self.b.pk}).json()["counts"], []
        )
        self.assertNotIn("summary", self.get_asset(self.bcc).json())
        self.assertNotIn("sources", self.get_asset(self.bcc).json())
        self.assertEqual(self.get_asset(self.ecs).status_code, 404)
        self.assertEqual(self.get_asset(self.bcc, "/relations").status_code, 403)
        self.assertEqual(self.get_asset(self.bcc, "/changes").status_code, 403)
        self.assertEqual(self.client.get("/v1/runs").status_code, 403)
        self.assertTrue(Audit.objects.filter(allowed=False).exists())
        self.binding.delete()
        self.assertEqual(self.get_asset(self.bcc).status_code, 403)
        self.user.is_active = False
        self.user.save()
        self.assertEqual(self.get_asset(self.bcc).status_code, 401)

    def test_group_deny_and_expiration(self):
        team = Group.objects.create(name="ops")
        self.user.groups.add(team)
        grant = Binding.objects.create(group=team, scope=self.b, role=self.all)
        self.assertEqual(self.get_asset(self.bcc, "/relations").status_code, 404)
        self.assertEqual(self.get_asset(self.ecs, "/relations").status_code, 200)
        self.assertEqual(
            self.client.post(f"/v1/scopes/{self.a.pk}/replay").status_code, 404
        )
        deny = Binding.objects.create(
            user=self.user, scope=self.b, role=self.reader, deny=True
        )
        self.assertEqual(self.get_asset(self.ecs).status_code, 404)
        deny.delete()
        grant.expires = timezone.now() - timedelta(hours=1)
        grant.save()
        self.assertEqual(self.get_asset(self.ecs).status_code, 404)

    @override_settings(LOCAL=True)
    def test_replay_and_csrf(self):
        self.binding.role = self.all
        self.binding.save()
        url = f"/v1/scopes/{self.a.pk}/replay"
        self.assertEqual(self.client.get(url).status_code, 405)
        secure = Client(enforce_csrf_checks=True)
        secure.force_login(self.user)
        self.assertEqual(secure.post(url).status_code, 403)
        self.assertEqual(self.client.post(url).json()["status"], "complete")
        self.a.demo = False
        self.a.save()
        self.assertEqual(self.client.post(url).status_code, 404)

    def test_admin_role_configuration(self):
        self.user.is_superuser = True
        self.user.is_staff = True
        self.user.save()
        result = self.client.post(
            "/admin/inventory/role/add/",
            {
                "name": "custom",
                "actions": ["asset.read", "relation.read"],
                "_save": "save",
            },
        )
        self.assertEqual(result.status_code, 302)
        self.assertEqual(
            Role.objects.get(name="custom").actions, ["asset.read", "relation.read"]
        )
        self.assertEqual(self.get_asset(self.ecs).status_code, 404)
