"""Offline lock contention against a synthetic V1 run."""

import fcntl
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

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
            "runId": self.run_id, "ownerUid": v1.UID, "scenario": "airedale",
            "initializedDatabases": [], "layoutVersion": v1.LAYOUT["layoutVersion"],
            "databaseOperators": {"airedale": "airedale_operator"},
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
                                   ("local", "recover-account", ("recover", "synthetic")),
                                   ("ops", "bootstrap", ("synthetic",))):
            with self.subTest(lock=lock, action=action), (self.private / f"{lock}.lock").open("a") as held:
                Path(held.name).chmod(0o600)
                fcntl.flock(held, fcntl.LOCK_EX)
                self.denied(f"{lock}-busy", self.sha, action, *args)
                self.assertFalse((self.private / "recovery-hold.json").exists())
                self.assertEqual(json.loads(self.path.read_bytes()), self.state)
                if lock == "local" and action == "backup":
                    self.assertFalse((self.private / "ops.lock").exists())

    def test_untrusted_version(self):
        for change, reason in (({"layoutVersion": 0}, "invalid-state"),
                               ({"scenario": "all"}, "invalid-state"),
                               ({"databaseOperators": {}}, "invalid-state"),
                               ({"ownerUid": v1.UID + 1}, "owner-mismatch"),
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


class MaintenanceTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        run = self.run_ops = object.__new__(v1.Run)
        run.private = Path(temp.name).resolve()
        run.state = {"phase": "ready", "storageInitialized": True, "initializedDatabases": []}
        run.started = run.private / "started"
        run.verified = run.private / "verified"
        run.db = "airedale"
        run.binding = {"volume": {"name": "synthetic", "device": 3, "inode": 1}}
        run.passwords = Mock(side_effect=lambda roles: {role: "synthetic-" + role for role in roles})
        run.database_files = Mock(return_value=(["migration"], "manifest", "dbcheck"))
        run.verify_database = Mock()
        run.psql = Mock(return_value="42|empty")
        run.flyway = Mock()
        run.job = Mock()

    def test_new_and_resume_do_not_repeat_migration(self):
        run = self.run_ops
        run.init()
        self.assertEqual(set(run.psql.call_args.kwargs["env"]),
                         {"V1_MIGRATOR_PASSWORD", "V1_APP_PASSWORD", "V1_VAULT_PASSWORD", "V1_OPS_PASSWORD"})
        self.assertEqual(run.initialization(required=True), "42")
        run.state["initializedDatabases"].append(run.db)
        run.psql.return_value = "42|history"
        run.init()
        run.flyway.assert_called_once_with("migrate", ["migration"], "synthetic-migrator")
        self.assertEqual(run.verify_database.call_count, 2)
        run.binding["volume"]["inode"] += 1
        with self.assertRaisesRegex(v1.Refused, "init-identity-mismatch"):
            run.init()

    def test_fresh_duke_checks_v1_before_v2(self):
        run = self.run_ops
        run.db_release = "db/airedale"
        run.file = Mock(return_value="prefix")
        run.database_files.return_value = (["one", "two"], "target", "check")
        order = []
        run.flyway.side_effect = lambda action, files, password: order.append((action, files))
        run.verify_database.side_effect = lambda files, manifest, *args: order.append((manifest, files))
        run.init()
        self.assertEqual(order, [("migrate", ["one"]), ("prefix", ["one"]),
                                 ("migrate", ["one", "two"]), ("target", ["one", "two"])])

    def test_upgrade_only_from_verified_prefix(self):
        run = self.run_ops
        run.init()
        run.flyway.reset_mock()
        run.verify_database.reset_mock()
        run.state.update(phase="db-init", initializedDatabases=["airedale"])
        run.db_release = "db/airedale"
        run.file = Mock(return_value="prefix")
        run.database_files.return_value = (["one", "two"], "target", "check")
        for count in ("0", "3", "bad"):
            run.psql.side_effect = ["42|history", count]
            with self.assertRaisesRegex(v1.Refused, "existing-history-mismatch"):
                run.init()
        run.psql.side_effect = ["42|history", "1"]
        run.verify_database.side_effect = v1.Refused("dbcheck-failed")
        with self.assertRaisesRegex(v1.Refused, "dbcheck-failed"):
            run.init()
        run.flyway.assert_not_called()
        run.verify_database.side_effect = None
        run.psql.side_effect = ["42|history", "1", "42|history", "2"]
        run.init()
        run.init()
        run.flyway.assert_called_once_with("migrate", ["one", "two"], "synthetic-migrator")
        self.assertEqual([call.args[:2] for call in run.verify_database.call_args_list],
                         [(["one"], "prefix")] * 2 + [(["one", "two"], "target")] * 2)

    def test_flyway_mounts_only_selected_files(self):
        run = self.run_ops
        run.service = "synthetic"
        run.job.return_value.returncode = 0
        for count in (1, 2):
            files = [Path("V1__init.sql"), Path("V2__duke.sql")][:count]
            v1.Run.flyway(run, "validate", files, "synthetic")
            self.assertEqual(run.job.call_args.args[2]["FLYWAY_TARGET"], str(count))
            self.assertEqual(run.job.call_args.kwargs["mounts"],
                             [v1.bind_mount(f, f"/flyway/sql/{f.name}") for f in files])

    def test_receiver_uses_only_migration_and_app_credentials_for_creation(self):
        run = self.run_ops
        run.db = "receiver"
        run.init()
        self.assertEqual(set(run.psql.call_args.kwargs["env"]), {"V1_MIGRATOR_PASSWORD", "V1_APP_PASSWORD"})

    def test_first_install_refuses_unmanaged_and_unbound_history(self):
        run = self.run_ops
        for catalog in ("42|unmanaged", "42|history", "42|wrong-postgres", "malformed"):
            run.psql.return_value = catalog
            with self.assertRaises(v1.Refused):
                run.init()
        run.psql.return_value = "42|empty"
        run.state["initializedDatabases"].append(run.db)
        with self.assertRaises(v1.Refused):
            run.init()
        run.flyway.assert_not_called()
        self.assertFalse(run.started.exists())

    def test_failed_verification_leaves_incomplete_journal(self):
        run = self.run_ops
        run.verify_database.side_effect = v1.Refused("role-check-mismatch")
        with self.assertRaisesRegex(v1.Refused, "role-check-mismatch"):
            run.init()
        with self.assertRaisesRegex(v1.Refused, "init-incomplete"):
            run.init()
        self.assertTrue(run.started.exists())
        self.assertFalse(run.verified.exists())

    def test_wrong_live_identity_and_privileges_block_recovery_before_job(self):
        run = self.run_ops
        run.init()
        run.state["initializedDatabases"].append(run.db)
        run.psql.return_value = "43|history"
        with self.assertRaisesRegex(v1.Refused, "existing-history-mismatch"):
            run.account("issue-recovery", "synthetic", None)
        run.psql.return_value = "42|history"
        run.verify_database.side_effect = v1.Refused("role-check-mismatch")
        with self.assertRaisesRegex(v1.Refused, "role-check-mismatch"):
            run.account("recover", "synthetic", None)
        run.job.assert_not_called()

    def test_single_account_entry_and_hold(self):
        run = self.run_ops
        with patch.object(run, "database") as database, patch.object(run, "account") as account:
            for args in (["init", "id", "other"], ["bootstrap", "id", "airedale", "login"],
                         ["recover-account", "id", "receiver", "recover", "login"]):
                with self.assertRaises(v1.Refused) as error:
                    v1.execute(run, args)
                self.assertEqual(error.exception.status, 2)
            run.state["phase"] = "failed"
            with self.assertRaisesRegex(v1.Refused, "run-not-ready"):
                v1.execute(run, ["bootstrap", "id", "login"])
            database.assert_not_called()
            run.state["phase"] = "ready"
            v1.execute(run, ["recover-account", "id", "recover", "login"])
            database.assert_called_once_with("airedale")
            account.assert_called_once_with("recover", "login", None)
            (run.private / "recovery-hold.json").touch()
            with self.assertRaisesRegex(v1.Refused, "recovery-held"):
                v1.execute(run, ["bootstrap", "id", "login"])


if __name__ == "__main__":
    unittest.main()
