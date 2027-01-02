"""Native query fixtures. No network, root access or system changes."""
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "playbooks" / "library"))
import cmdb_system_inspection as inspection


class PackageTests(unittest.TestCase):
    @patch.object(inspection.os.path, "isfile", return_value=True)
    @patch.object(inspection.subprocess, "run")
    def test_ubuntu(self, query, exists):
        query.return_value.stdout = (
            "ii \tbin\t1:1~a-1\tamd64\tsrc\t1:1~a\n"
            "hi \tbin\t1:1~a-1\ti386\tsrc\t1:1~a\n"
            "rc \tremoved\t1\tall\tremoved\t1\n"
        )
        manager, packages = inspection.package_inventory()
        self.assertEqual((manager, len(packages)), ("dpkg", 2))
        self.assertEqual(packages[0]["source_version"], "1:1~a")
        query.return_value.stdout = "bin:amd64: /boot/vmlinuz-test\n"
        self.assertEqual(inspection.kernel_owner(manager, "test", packages)["arch"], "amd64")
        query.return_value.stdout = "bin: /boot/vmlinuz-test\n"
        self.assertIsNone(inspection.kernel_owner(manager, "test", packages))

    @patch.object(inspection.os.path, "isfile", side_effect=lambda path: "dpkg" not in path)
    @patch.object(inspection.subprocess, "run")
    def test_rocky(self, query, exists):
        query.return_value.stdout = (
            "(none)\tkernel-core\t5.14\tx86_64\t1.el9\tkernel.src.rpm\t(none)\n"
            "0\tkernel-core\t5.14\tx86_64\t2.el9\tkernel.src.rpm\t(none)\n"
            "2\ttest\t1.2\ti686\t3.el9\ttest.src.rpm\ttest:1:2020:abc\n"
        )
        manager, packages = inspection.package_inventory()
        self.assertEqual((manager, len(packages)), ("rpm", 3))
        self.assertEqual(packages[-1]["module"], "test:1:2020:abc")
        self.assertEqual(packages[-1]["version"], "2:1.2-3.el9")
        query.return_value.stdout = "kernel-core\t5.14-2.el9\tx86_64\n"
        owner = inspection.kernel_owner(manager, "5.14-2.el9.x86_64", packages)
        self.assertEqual(owner["version"], "0:5.14-2.el9")
        query.return_value.stdout = "kernel-core\t5.14-3.el9\tx86_64\n"
        self.assertIsNone(inspection.kernel_owner(manager, "test", packages))


if __name__ == "__main__":
    unittest.main()
