"""使用合成發行目錄及假 Docker，離線測試部署入口。"""
import hashlib
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


class Preflight(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        base = Path(tmp.name)
        self.root = base / "release"
        self.runtime = base / "runtime"
        self.runtime.write_text("DATABASE_URL=postgresql://airedale_app@db/support\n")
        flyway = base / "migration"
        flyway.write_text("FLYWAY_URL=jdbc:postgresql://db/support\nFLYWAY_PASSWORD=synthetic-only\n")
        for path in (self.runtime, flyway):
            path.chmod(0o600)
        config = base / "config"
        config.write_text('{"database":"support"}')
        self.calls = base / "calls"
        docker = base / "docker"
        docker.write_text('#!/bin/sh\necho "$1" >> "$CALLS"\nexit 1\n')
        docker.chmod(0o700)
        self.env = dict(PATH=f"{base}:{Path(sys.executable).parent}:/usr/bin:/bin",
                        CALLS=str(self.calls), AIREDALE_RELEASE=str(self.root),
                        DB_CONFIG=str(config), RUNTIME_ENV=str(self.runtime), FLYWAY_ENV=str(flyway),
                        AIREDALE_USER="101:101", AIREDALE_IMAGE="synthetic", AIREDALE_PROJECT="sample",
                        DB_NETWORK="db", EDGE_NETWORK="edge", AIREDALE_EXPECTED_SHA="a" * 40)
        lines = []
        for name in ("REVISION", "bin/airedale", "bin/dbcheck", "bin/airedale-admin",
                     "db/manifest.json", "db/migrations/V1__init.sql", "web/index.html", "web/assets/a.js"):
            file = self.root / name
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("a" * 40 if name == "REVISION" else "fixture")
            file.chmod(0o755)
            lines.append(hashlib.sha256(file.read_bytes()).hexdigest() + "  " + name)
        (self.root / "SHA256SUMS").write_text("\n".join(lines) + "\n")

    def invoke(self, code, *args):
        result = subprocess.run(["/bin/bash", str(Path(__file__).with_name("deploy.sh")), *args],
                                env=self.env, capture_output=True, text=True)
        self.assertEqual(result.returncode, code, result.stderr)
        self.assertNotIn("synthetic-only", result.stdout + result.stderr)
        self.assertFalse(self.calls.exists())

    def test_read_only(self):
        self.invoke(0)
        self.invoke(0, "preflight")
        self.invoke(2, "up", "extra")
        self.invoke(2, "unknown")

    def test_identity(self):
        self.env["AIREDALE_USER"] = "0:0"
        self.invoke(1, "up")

    def test_secrets(self):
        self.runtime.chmod(0o644)
        self.invoke(1, "check")

    def test_runtime(self):
        for suffix in ("AIREDALE_S3_BUCKET=x", "DATABASE_URL=x", "OTHER=synthetic-only"):
            self.runtime.write_text("DATABASE_URL=postgresql://airedale_app@db/support\n" + suffix)
            self.invoke(1)
        self.runtime.write_text("DATABASE_URL=postgresql://airedale_app@db/other")
        self.invoke(1)

    def test_override(self):
        self.runtime.write_text("DATABASE_URL=postgresql://airedale_app@db/support?user=other")
        self.invoke(1)

    def test_revision(self):
        self.env["AIREDALE_EXPECTED_SHA"] = "b" * 40
        self.invoke(1)

    def test_integrity(self):
        (self.root / "web/index.html").write_text("changed")
        self.invoke(1, "up")

    def test_inventory(self):
        (self.root / "web/assets/extra.js").write_text("unexpected")
        self.invoke(1)

    def test_link(self):
        (self.root / "web/assets/link.js").symlink_to(self.runtime)
        self.invoke(1)


if __name__ == "__main__":
    unittest.main()
