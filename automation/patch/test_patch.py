"""Exercise the trust boundary without calling a package manager."""
import base64
import json
from pathlib import Path
import platform
import tempfile
import time
import unittest
from unittest.mock import patch

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
import cmdb_patch as helper


class TestPermit(unittest.TestCase):
    def setUp(self):
        self.key = Ed25519PrivateKey.generate()
        public = self.key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)
        self.config = dict(alias="host_test", public_key=public.hex(), enable_apply=True)
        self.rows = [dict(Name="example", Arch="amd64", Current="1", Candidate="2")]
        self.data = dict(Alias="host_test", Kernel=platform.release(), Hash="a"*64,
                         Changes=self.rows, Deadline=int(time.time())+50)

    def signed(self, **kwargs):
        data = json.dumps(dict(self.data, **kwargs)).encode()
        return dict(Data=base64.b64encode(data), Signature=base64.b64encode(self.key.sign(data)))

    def test_block(self):
        for envelope, reason in [
            (dict(self.signed(), Data=b"e30="), "signature"),
            (self.signed(Deadline=1), "expired"),
            (self.signed(Alias="other"), "identity"),
            (self.signed(Changes=self.rows*2), "package"),
            (self.signed(Changes=[dict(Name="kernel", Arch="x86_64")]), "unsupported"),
        ]:
            with self.assertRaisesRegex(helper.Blocked, reason):
                helper.authorize(envelope, self.config)
        self.config["enable_apply"] = False
        with self.assertRaisesRegex(helper.Blocked, "unsupported"):
            helper.authorize(self.signed(), self.config)

    def test_only_once(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(helper, "STATE", Path(tmp)):
            data, apply = helper.authorize(dict(Check=self.data), self.config)
            self.assertFalse(apply)
            helper.approve(data, self.rows, apply)
            data, apply = helper.authorize(self.signed(), self.config)
            self.assertTrue(apply)
            with self.assertRaisesRegex(helper.Blocked, "drift"):
                helper.approve(data, [], apply)
            self.assertEqual(list(Path(tmp).iterdir()), [])
            helper.approve(data, self.rows, apply)
            with self.assertRaisesRegex(helper.Blocked, "replay"):
                helper.approve(data, self.rows, apply)


if __name__ == "__main__":
    unittest.main()
