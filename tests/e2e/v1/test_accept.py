"""Only synthetic files, no real release, database or transport."""
from contextlib import redirect_stderr, redirect_stdout
from copy import deepcopy
from io import StringIO
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import accept


class Inventory(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.rc = dict(sha="a"*40, manifest="b"*64, contracts={"test": "1"})
        self.blank = accept.template(self.rc)
        self.report = deepcopy(self.blank)
        self.rows = self.report["cases"]
        for name, row in self.rows.items():
            row.update(dict.fromkeys(accept.FIELDS, "fixture"))
            data = f'{name} {row["sha"]} {row["manifest"]}\nsynthetic only'.encode()
            (self.folder / (name + ".md")).write_bytes(data)
            row.update(status="PASS", reason="", evidence_sha256=accept.digest(data))

    def run_check(self, expected):
        output = StringIO()
        with redirect_stdout(output), redirect_stderr(output):
            self.assertEqual(accept.check(self.folder, self.report, self.blank), expected)
        return output.getvalue()

    def test_complete(self):
        self.assertEqual(len(self.run_check(0).splitlines()), 24)
        for number in (6, 7, 9, 16, 19):
            for lane in accept.UI:
                self.assertIn(f"V{number:02}.{lane}", self.rows)
        for number in (14, 23, 24):
            self.assertIn(f"V{number}.authorized-corgi", self.rows)

    def test_missing_authorization_and_skip(self):
        self.rows["V14.authorized-corgi"]["authorization"] = ""
        self.rows["V01.contract"].update(status="SKIP", reason="fixture")
        out = self.run_check(2)
        for line in ("V01 SKIP", "V14 BLOCKED", "V23 BLOCKED", "V24 BLOCKED"):
            self.assertIn(line, out)

    def test_last_skip_also_blocks(self):
        self.rows["V24.local"].update(status="SKIP", reason="fixture")
        self.assertIn("V24 SKIP", self.run_check(2))

    def test_fail_and_missing_evidence(self):
        (self.folder / "V11.authorized-jira-dc.md").unlink()
        self.rows["V21.local-all"].update(status="FAIL", reason="fixture")
        out = self.run_check(1)
        self.assertIn("V11 BLOCKED", out)
        self.assertIn("V21 FAIL", out)
        self.assertIn("V24 BLOCKED", out)

    def test_mix_and_tamper(self):
        self.rows["V07.local"]["sha"] = "c"*40
        self.rows["V10.synthetic"]["manifest"] = "d"*64
        (self.folder / "V24.local.md").write_text("changed")
        out = self.run_check(2)
        for name in ("V07.local", "V10.synthetic", "V24.local"):
            self.assertIn(name + " BLOCKED", out)
        del self.rows["V14.authorized-corgi"]
        with self.assertRaises(ValueError):
            self.run_check(2)
        with self.assertRaises(ValueError):
            json.loads('{"x":1,"x":2}', object_pairs_hook=accept.unique)

    def test_cli_new_only(self):
        folder = self.folder / "new"
        with patch.object(accept, "identity", return_value=self.rc), patch.object(
                sys, "argv", ["accept", "init", self.rc["sha"], str(folder)]):
            self.assertEqual(accept.main(), 0)
            with self.assertRaises(FileExistsError):
                accept.main()
            sys.argv[1] = "check"
            with redirect_stdout(StringIO()):
                self.assertEqual(accept.main(), 2)

    def test_identity(self):
        sha = self.rc["sha"]
        release = self.folder / "dist/v1" / sha / "linux-arm64"
        release.mkdir(parents=True)
        (release / "c").write_bytes(b"d")
        raw = json.dumps(dict(sha=sha, platform="linux/arm64", images={"a":"b"},
                              files={"c": accept.digest(b"d")}, contractVersions={"test":"1"})).encode()
        (release / "manifest.json").write_bytes(raw)
        with patch.object(accept, "ROOT", self.folder), patch.object(
                accept.subprocess, "check_output", side_effect=[sha, "", sha, "", sha, "dirty", sha]):
            self.assertEqual(accept.identity(sha)["manifest"], accept.digest(raw))
            (release / "c").write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, "發行檔案"):
                accept.identity(sha)
            with self.assertRaises(ValueError):
                accept.identity(sha)
            with self.assertRaises(ValueError):
                accept.identity("b"*40)


if __name__ == "__main__":
    unittest.main()
