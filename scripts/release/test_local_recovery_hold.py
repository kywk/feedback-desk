"""Run with python3 -B -m unittest scripts.release.test_local_recovery_hold."""

import fcntl
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from scripts.release import local


class RecoveryHoldTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.replace(local, "ROOT", root)
        self.run_id = "a" * 24
        docker_env = patch.dict(os.environ, {"AIREDALE_DOCKER_ROOT": str(root)})
        docker_env.start()
        self.addCleanup(docker_env.stop)
        run = local.Run(self.run_id, {
            "runId": self.run_id, "ownerUid": os.getuid(), "scenario": "dmz",
            "layoutVersion": local.LAYOUT["layoutVersion"], "dockerRoot": str(root), "storageInitialized": False,
            "project": local.LOCAL["project"].format(runId=self.run_id),
            "resources": {"labels": {local.OWNER_LABEL: self.run_id}},
            "releaseDir": str(root), "phase": "stopped", "failure": {"reason": "prior"},
        })
        run.private.mkdir(parents=True, mode=0o700)
        run.root.chmod(0o700)
        self.evidence = run.root / "evidence"
        self.evidence.mkdir(mode=0o700)
        run.save()
        self.state = run.state_path
        self.hold = run.private / "recovery-hold.json"
        self.docker = self.replace(local.Run, "docker_setup")
        self.up = self.replace(local.Run, "up")
        self.stop = self.replace(local.Run, "stop_recorded")
        self.replace(local.Run, "record_containers")

    def replace(self, *args):
        replacement = patch.object(*args)
        self.addCleanup(replacement.stop)
        return replacement.start()

    def assert_refused(self):
        before = self.state.read_bytes()
        with self.assertRaisesRegex(local.LocalError, "復原停領"):
            local.existing_run("up", self.run_id)
        self.assertEqual(before, self.state.read_bytes())
        self.assertEqual(list(self.evidence.iterdir()), [])
        self.docker.assert_not_called()
        self.up.assert_not_called()
        self.stop.assert_not_called()

    def test_dangling_link_checked_under_local_lock(self):
        self.hold.symlink_to("missing")
        lexists = os.path.lexists

        def check_locked(path):
            self.assertEqual(path, self.hold)
            with (self.hold.parent / "local.lock").open("r+") as lock:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return lexists(path)

        with patch.object(os.path, "lexists", side_effect=check_locked) as lookup:
            self.assert_refused()
            lookup.assert_called_once_with(self.hold)
        self.assertTrue(self.hold.is_symlink())

    def test_lookup_error_hidden_by_lexists(self):
        stat = Path.lstat

        def denied(path):
            if path == self.hold:
                raise PermissionError
            return stat(path)

        with patch.object(os.path, "lexists", return_value=False), patch.object(Path, "lstat", denied):
            self.assert_refused()

    def test_hold_blocks_up_but_allows_stop(self):
        self.hold.write_text("invalid")
        self.assert_refused()
        local.existing_run("stop", self.run_id)
        self.stop.assert_called_once()
        self.assertEqual(json.loads(self.state.read_text())["phase"], "stopped")
        self.assertEqual(self.hold.read_text(), "invalid")

    def test_absent_allows_up(self):
        ops = local.ROOT / "scripts/ops/v1.sh"
        ops.parent.mkdir(parents=True)
        ops.touch()
        local.existing_run("up", self.run_id)
        self.up.assert_called_once()
