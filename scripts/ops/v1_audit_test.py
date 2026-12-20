"""Offline lock contention against a synthetic V1 run."""

import fcntl
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import v1


# A separate process makes a blocking lock regression fail on timeout.
CONTENDER = """
from pathlib import Path
import sys
sys.path.insert(0, sys.argv[1])
import v1
v1.ROOT = Path.cwd()
def unexpected(*args):
    raise SystemExit(99)
v1.execute = v1.Docker = unexpected
sys.exit(v1.main(sys.argv[2:]))
"""


class AuditTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.run_id = "1" * 24
        run = self.root / v1.LOCAL["root"].format(runId=self.run_id)
        self.private = run / "private"
        self.private.mkdir(mode=0o700, parents=True)
        self.audit = run / v1.LOCAL["paths"]["audit"]
        self.manifest = self.root / v1.LAYOUT["release"]["manifest"]
        self.sha = "a" * 40
        platform = v1.LAYOUT["release"]["platform"]
        v1.write_new_json(self.manifest, {
            "sha": self.sha, "platform": platform, "layoutVersion": v1.LAYOUT["layoutVersion"],
            "files": {}, "images": {},
        })
        self.state = {
            "runId": self.run_id, "ownerUid": v1.UID, "scenario": "all",
            "project": v1.LOCAL["project"].format(runId=self.run_id),
            "resources": {}, "sha": self.sha, "platform": platform,
            "releaseDir": str(self.root), "manifestSha256": hashlib.sha256(self.manifest.read_bytes()).hexdigest(),
        }
        self.path = self.private / "state.json"
        v1.write_new_json(self.path, self.state)

    def denied(self, reason, sha, action="bootstrap", *args):
        before = self.audit.read_bytes() if self.audit.exists() else b""
        result = subprocess.run(
            [sys.executable, "-I", "-B", "-c", CONTENDER, str(v1.HERE), action, self.run_id, *args],
            cwd=self.root, stdin=subprocess.DEVNULL, capture_output=True, timeout=5)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(result.stdout, b"")
        data = self.audit.read_bytes()
        self.assertTrue(data.startswith(before))
        event = json.loads(data[len(before):])
        self.assertEqual((event["result"], event["exitCode"], event["reasonCode"], event["sha"]),
                         ("denied", 1, reason, sha))
        self.assertEqual(result.stderr.decode(), f'v1 ops: {reason} (request {event["requestId"]})\n')
        self.assertEqual(event["action"], action)
        self.assertEqual(event["runId"], self.run_id)

    def test_busy(self):
        for lock, action, args in (("local", "backup", ()), ("ops", "restore", ("synthetic",)),
                                   ("ops", "bootstrap", ("airedale", "synthetic"))):
            with self.subTest(lock=lock, action=action), (self.private / f"{lock}.lock").open("a") as held:
                Path(held.name).chmod(0o600)
                fcntl.flock(held, fcntl.LOCK_EX)
                self.denied(f"{lock}-busy", self.sha, action, *args)
                self.assertFalse((self.private / "recovery-hold.json").exists())
                self.assertEqual(json.loads(self.path.read_bytes()), self.state)
                if lock == "local":
                    self.assertFalse((self.private / "ops.lock").exists())

    def test_untrusted_version(self):
        for change, reason in (({"ownerUid": v1.UID + 1}, "owner-mismatch"),
                               ({"project": "other"}, "run-mismatch"),
                               ({"manifestSha256": "0" * 64}, "release-manifest-mismatch"),
                               ({"sha": "b" * 40}, "release-version-mismatch")):
            with self.subTest(reason=reason):
                self.path.write_text(json.dumps(dict(self.state, **change)))
                self.denied(reason, None)
                with (self.private / "ops.lock").open() as held:
                    fcntl.flock(held, fcntl.LOCK_EX)
                    self.denied("ops-busy", None)
        self.path.write_text("{")
        local = self.private / "local.lock"
        local.touch(mode=0o600)
        with local.open() as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            self.denied("local-busy", None, "backup")
        with (self.private / "ops.lock").open() as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            self.denied("ops-busy", None)


if __name__ == "__main__":
    unittest.main()
