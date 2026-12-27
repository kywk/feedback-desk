"""Offline release orchestration tests. No Docker daemon or service required."""

import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

from scripts.release import local


class UnifiedTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.enterContext(patch.object(local, "ROOT", root))
        self.enterContext(patch.dict(os.environ, {"AIREDALE_DOCKER_ROOT": str(root)}))
        self.identifier = "a" * 24
        self.state = {
            "layoutVersion": 2, "storageInitialized": False, "dockerRoot": str(root),
            "runId": self.identifier, "ownerUid": os.getuid(), "scenario": "dmz",
            "project": local.LOCAL["project"].format(runId=self.identifier),
            "resources": {"labels": {local.OWNER_LABEL: self.identifier}, "volumes": {}, "containers": {}},
            "initializedDatabases": [], "releaseDir": str(root / "release"),
        }
        self.run = local.Run(self.identifier, self.state)
        self.run.docker = Mock()

    def test_single_site_with_optional_receiver(self):
        base = {"airedale-db", "airedale-s3", "gateway", "airedale-api", "airedale-worker"}
        self.assertEqual(set(local.service_plan("airedale")), base)
        self.assertEqual(set(self.run.services), base | {"receiver-db", "receiver", "dmz-egress"})
        self.assertEqual(set(self.run.published_ports("gateway")), {"airedale"})
        self.assertEqual(self.run.volume_names(), {"airedale-pgdata", "receiver-pgdata", "airedale-objects"})
        with patch.object(local, "discover_docker") as discover:
            for scenario in ("collie", "all"):
                with self.assertRaises(local.LocalError):
                    local.new_run(scenario, ".")
            discover.assert_not_called()

    def test_reject_old_state_and_docker_root_change(self):
        for change in ({"layoutVersion": 1}, {"dockerRoot": "elsewhere"}, {"storageInitialized": "true"}):
            with self.assertRaises(local.LocalError):
                local.Run(self.identifier, {**self.state, **change})

    def test_worker_is_opt_in_and_both_ids_are_required(self):
        env = {}

        def enabled():
            return self.run.configured_scope({"airedale-worker": {"environment": env}}, "airedale-worker")

        self.assertFalse(enabled())
        env["AIREDALE_ORGANIZATION_ID"] = "018eef12-3456-7890-8000-123456789abc"
        with self.assertRaises(local.LocalError):
            enabled()
        env["AIREDALE_WORKSPACE_ID"] = "018eef12-3456-4890-8000-123456789abc"
        with self.assertRaises(local.LocalError):
            enabled()
        env["AIREDALE_WORKSPACE_ID"] = "018eef12-3456-7890-8000-123456789abd"
        self.assertTrue(enabled())

    def test_only_exact_writable_data_bind(self):
        root = local.ROOT / "data"
        root.mkdir()
        self.run.resources["volumes"]["airedale-pgdata"] = {"name": str(root)}
        mount = {"type": "bind", "source": str(root), "target": local.LAYOUT["storage"]["postgresMount"]}
        self.run.verify_mounts("airedale-db", [mount])
        for change in ({"type": "volume"}, {"read_only": True}, {"source": str(local.ROOT)}, {"target": "/data"}):
            with self.assertRaises(local.LocalError):
                self.run.verify_mounts("airedale-db", [{**mount, **change}])
        with self.assertRaises(local.LocalError):
            self.run.verify_mounts("airedale-api", [mount])

    def test_restart_rejects_empty_pgdata(self):
        for key in self.run.volume_names():
            self.run.resources["volumes"][key] = {"name": str(local.ROOT / key)}
        self.state["initializedDatabases"] = ["airedale"]
        self.run.verify_pgdata()
        first, second = self.run.docker.call_args_list
        for call in (first, second):
            self.assertIn("--pull=never", call.args)
            self.assertTrue(any(arg.startswith("type=bind,") and arg.endswith(",readonly") for arg in call.args))
        self.assertIn("pg_control", first.args[-1])
        self.assertIn('test -z "$entries"', second.args[-1])

    def test_only_main_database_has_vault_and_operations_credentials(self):
        self.run.private.mkdir(parents=True)
        old = os.umask(0o077)
        try:
            self.run.create_db_inputs()
        finally:
            os.umask(old)
        self.run.verify_db_inputs()
        names = {path.name for path in (self.run.private / "secrets").iterdir()}
        self.assertEqual(len(names), 8)
        self.assertIn("airedale-vault.txt", names)
        self.assertIn("airedale-ops.txt", names)
        self.assertNotIn("receiver-vault.txt", names)
        self.assertNotIn("receiver-ops.txt", names)

    def test_replaced_bind_stops_before_docker(self):
        logical = "airedale-pgdata"
        path = local.ROOT / logical
        path.mkdir()
        with patch.dict(local.layout, {"docker_path": lambda run_id, key: path}):
            self.run.resources["volumes"] = {logical: self.run.volume_identity(logical)}
            self.run.resources["networks"] = {}
            path.rename(local.ROOT / "original")
            path.mkdir()
            with patch.object(self.run, "volume_names", return_value={logical}), \
                    patch.object(self.run, "all_networks", return_value=set()), \
                    self.assertRaisesRegex(local.LocalError, "掛載識別"):
                self.run.verify_resources()
        self.run.docker.assert_not_called()

    def test_release_must_match_checkout(self):
        manifest = local.ROOT / local.LAYOUT["release"]["manifest"]
        manifest.write_text("{}")
        with patch.dict(local.layout, {"verify_release": lambda directory, layout: {"sha": "a" * 40}}), \
                patch.object(local, "command", return_value=Mock(stdout="b" * 40)), \
                self.assertRaisesRegex(local.LocalError, "HEAD"):
            local.verify_release(local.ROOT, "airedale")

    def test_dmz_requires_routes_and_storage_after_both_database_checks(self):
        run = self.run
        run.env = {}
        run.private.mkdir(parents=True)
        self.state.update(sha="a" * 40, platform="linux/arm64", manifestSha256="b" * 64)
        manifest = {"sha": self.state["sha"], "platform": self.state["platform"]}
        self.enterContext(patch.object(local, "verify_release", return_value=(run.release, manifest, "b" * 64)))
        for method in ("record_containers", "verify_resources", "stop_recorded", "verify_db_inputs",
                       "verify_images", "verify_pgdata", "start", "wait_for", "refresh_endpoints", "verify_dmz"):
            self.enterContext(patch.object(run, method))
        run.inspect = Mock(return_value={"State": {"Health": {"Status": "healthy"}}})
        run.compose_config = Mock(return_value={"airedale-worker": {"environment": {}}})
        run.start.side_effect = lambda names, **kwargs: run.resources["containers"].update(
            {name: {"id": name} for name in names})
        stages = []
        run.render = lambda *args: stages.append((args, list(self.state["initializedDatabases"])))
        with patch.object(local, "command") as command:
            run.up()
        self.assertEqual([call.args[0] for call in command.call_args_list],
                         [["scripts/ops/v1.sh", "init", run.id, db] for db in ("airedale", "receiver")])
        self.assertIn((("storage",), ["airedale", "receiver"]), stages)
        self.assertTrue(self.state["storageInitialized"])
        self.assertEqual(set(run.resources["containers"]),
                         {"airedale-db", "airedale-s3", "receiver-db", "gateway", "airedale-api"})
        self.assertEqual(set(self.state["pending"]), {"receiver", "dmz-egress", "airedale-worker"})
        run.verify_dmz.assert_not_called()
