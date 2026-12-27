import json
from urllib.parse import parse_qs, urlsplit

from django.test import SimpleTestCase

from inventory.cloud.catalog import Incomplete, Reader
from inventory.cloud.http import CloudHTTP
from inventory.cloud.normalize import Inventory
from inventory.cloud.samples import ACCOUNTS, Replay


class TransportTests(SimpleTestCase):
    def test_build_signed_requests_without_sending(self):
        for provider, _, region, _ in ACCOUNTS:
            mocked = Replay(provider)
            client = CloudHTTP(provider, region, "example", "dummy", "test-token")
            seen = {}

            def fake(source, args):
                req = client.prepare(source, args)
                parts = urlsplit(req.url)
                self.assertEqual(parts.scheme, "https")
                self.assertTrue(
                    parts.hostname.endswith(
                        ".baidubce.com" if provider == "baidu" else ".volcengineapi.com"
                    )
                )
                self.assertIn("Authorization", req.headers)
                self.assertNotIn("test-token", req.url)
                seen[source] = req
                return mocked(source, args)

            items = Inventory(Reader(provider, fake)).collect()
            self.assertEqual(seen.keys(), mocked.data.keys())
            self.assertTrue(
                all(k in items for x in items.values() for _, k, _ in x.refs)
            )
            if provider == "baidu":
                self.assertEqual(
                    seen["bdetail"].url,
                    "https://bcc.bj.baidubce.com/v2/instance/i-demo-06",
                )
                self.assertEqual(
                    seen["bccenodes"].headers["host"], "cce.bj.baidubce.com"
                )
                self.assertEqual(
                    parse_qs(urlsplit(seen["bpolicy"].url).query)["port"], ["443"]
                )
                self.assertTrue(all(req.method == "GET" for req in seen.values()))
            else:
                self.assertEqual(seen["vlist"].method, "GET")
                self.assertEqual(
                    seen["vlist"].headers["Host"], "ecs.cn-beijing.volcengineapi.com"
                )
                self.assertEqual(seen["vdisk"].method, "POST")
                self.assertEqual(
                    json.loads(seen["vnode"].body)["Filter"],
                    {"ClusterIds": ["cluster-1"]},
                )
                self.assertIn("Action=DescribeInstances", seen["vlist"].url)

    def test_marker_token_and_numbered_pages(self):
        cases = [
            (
                "baidu",
                "blist",
                [
                    {
                        "instances": [{"id": "a"}],
                        "isTruncated": True,
                        "nextMarker": "next",
                    },
                    {"instances": [{"id": "b"}], "isTruncated": False},
                ],
                "marker",
                "next",
            ),
            (
                "volcengine",
                "vlist",
                [
                    {
                        "Result": {
                            "Instances": [{"InstanceId": "a"}],
                            "NextToken": "next",
                        }
                    },
                    {"Result": {"Instances": [{"InstanceId": "b"}]}},
                ],
                "NextToken",
                "next",
            ),
            (
                "baidu",
                "bccecluster",
                [
                    {"clusterPage": {"clusterList": [{}], "pageNo": i, "totalCount": 2}}
                    for i in (1, 2)
                ],
                "pageNo",
                2,
            ),
            (
                "volcengine",
                "vdisk",
                [
                    {"Result": {"Volumes": [{}], "TotalCount": 2, "PageNumber": i}}
                    for i in (1, 2)
                ],
                "PageNumber",
                2,
            ),
        ]
        for provider, source, pages, key, value in cases:
            calls = []

            def fetch(_, params):
                calls.append(params)
                return pages.pop(0)

            self.assertEqual(len(list(Reader(provider, fetch).rows(source))), 2)
            self.assertEqual(calls[1][key], value)

    def test_reject_truncated_and_invalid_responses(self):
        for provider, key, bad in [
            (
                "baidu",
                "bdisk",
                {"volumes": [], "truncated": False, "isTruncated": True},
            ),
            ("baidu", "blist", {"instances": [], "isTruncated": True}),
            ("baidu", "bdetail", {"instance": {"id": "different"}}),
            (
                "volcengine",
                "vlist",
                {"Result": {"Instances": [{}], "NextToken": "repeated"}},
            ),
            ("volcengine", "vlist", {"Result": {"TotalCount": 2, "Instances": [{}]}}),
            (
                "volcengine",
                "vlist",
                {"ResponseMetadata": {"Error": {"Code": "Denied"}}},
            ),
            (
                "volcengine",
                "vnode",
                {"Result": {"Items": [], "TotalCount": 1, "PageNumber": 1}},
            ),
            ("volcengine", "vlist", {"Result": {}}),
        ]:
            api = Reader(provider, lambda *args: bad)
            with self.assertRaises(Incomplete):
                if key == "bdetail":
                    api.detail(key, "i-1")
                else:
                    list(api.rows(key))

    def test_fixed_host_and_path(self):
        with self.assertRaises(Incomplete):
            CloudHTTP("baidu", "bj.invalid", "demo", "demo")
        client = CloudHTTP("baidu", "bj", "demo", "demo")
        with self.assertRaises(Incomplete):
            client.prepare("bdetail", {"instanceId": "../../other"})
        with self.assertRaises(Incomplete):
            client.prepare("vlist", {})
