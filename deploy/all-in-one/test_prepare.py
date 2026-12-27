"""Regression tests using synthetic green-package files only."""
import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

import prepare


class ContextTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.archive = self.root / "uvp-gb28181-linux-amd64-1.2.14.tar.gz"
        self.files = {
            "version.json": json.dumps({"name": prepare.APP, "version": "1.2.14", "build_id": "test"}),
            "config/config.yml": ("  jwttokensignkey: fixture\n  secret: fixture\n"
                                  "  mediaserverid: fixture\n  pass: fixture\n"),
            "config/config.env": "UVP_SIP_TRACE_ENCRYPTION_KEY=fixture\nUVP_OPENAPI_MASTER_KEY=fixture\n",
            "vendor/zlm/config.ini": "secret=fixture\nmediaServerId=fixture\n",
            "resource/public/uploads/seed/admin.png": "avatar",
            "resource/public/index.html": "web",
        }
        for path in ("resource/cert/uvp.key", "vendor/zlm/default.pem", "vendor/zlm/www/rtp/a.ts",
                     "vendor/zlm/www/chat/record.mp4", "resource/public/uploads/user.jpg",
                     "resource/public/gb-channel-snapshot/a.png", "resource/public/.env",
                     "data/uvp.db", "updater/uvp-updater"):
            self.files[path] = "fixture"
        for path in ("bin/uvp-server", "bin/uvp-setup", "bin/uvp-firewall-agent", "vendor/nginx/sbin/nginx",
                     "vendor/redis/redis-server", "vendor/redis/redis-cli",
                     "vendor/zlm/MediaServer", "vendor/zlm/bin/ffmpeg"):
            self.files[path] = "\x7fELF\x02\x01" + "\0" * 12 + ">\0"

    def build(self, checksum=True):
        with tarfile.open(self.archive, "w:gz") as archive:
            for name, value in self.files.items():
                info = tarfile.TarInfo(f"{prepare.APP}/{name}")
                info.size = len(value.encode())
                archive.addfile(info, io.BytesIO(value.encode()))
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest() if checksum else "0" * 64
        self.archive.with_suffix("").with_suffix(".sha256").write_text(f"{digest}  {self.archive.name}\n")
        return prepare.prepare(self.root, self.root, "1.2.14", "amd64")

    def test_only_templates_and_public_seed_survive(self):
        self.assertEqual(self.build(), "test")
        app = self.root / "amd64"
        self.assertFalse((app / "bin/uvp-firewall-agent").exists())
        self.assertTrue((app / "host-tools/uvp-firewall-agent").exists())
        self.assertTrue((app / "host-tools/uvp-firewall.sh").exists())
        for path in self.files:
            target = app / path
            if target.is_file():
                self.assertNotIn(b"fixture", target.read_bytes(), path)
        self.assertEqual((app / "resource/public/uploads/seed/admin.png").read_text(), "avatar")
        self.assertIn("@UVP_JWT@", (app / "config/config.yml").read_text())
        self.assertIn("@UVP_ZLM_ID@", (app / "vendor/zlm/config.ini").read_text())

    def test_wrong_checksum(self):
        with self.assertRaisesRegex(ValueError, "checksum"):
            self.build(checksum=False)
        self.assertFalse((self.root / "amd64").exists())

    def test_wrong_architecture(self):
        self.files["bin/uvp-server"] = "not an amd64 executable"
        with self.assertRaisesRegex(ValueError, "architecture"):
            self.build()

    def test_ambiguous_credentials(self):
        self.files["config/config.yml"] += "  secret: second\n"
        with self.assertRaisesRegex(ValueError, "expected one match"):
            self.build()

    def test_path_traversal(self):
        self.files["resource/public/../../../outside"] = "forbidden"
        with self.assertRaisesRegex(ValueError, "invalid archive path"):
            self.build()
        self.assertFalse((self.root / "outside").exists())


if __name__ == "__main__":
    unittest.main()
