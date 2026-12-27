"""Focused synthetic checks: python3 -B -m unittest scripts.ops.doctor_test."""

from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from scripts.ops import doctor, v1
from scripts.release import local


class DoctorTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        docker_root = Path.home() / "workspace/tests/airedale/u9-01-ops/docker"
        environment = patch.dict(os.environ, AIREDALE_DOCKER_ROOT=str(docker_root))
        environment.start()
        self.addCleanup(environment.stop)
        replacement = patch.object(local, "ROOT", self.root)
        replacement.start()
        self.addCleanup(replacement.stop)
        self.run_id = "a" * 24
        self.private = local.run_root(self.run_id) / "private"
        self.private.mkdir(parents=True, mode=0o700)
        self.private.parent.chmod(0o700)
        self.release = self.root / "release"
        self.release.mkdir()
        self.artifact = self.release / "fixture.txt"
        self.artifact.write_text("synthetic fixture")
        sha = "b" * 40
        manifest = {
            "layoutVersion": local.LAYOUT["layoutVersion"], "sha": sha,
            "platform": local.LAYOUT["release"]["platform"], "contractVersions": {},
            "files": {"fixture.txt": local.sha256(self.artifact)},
            "images": {name: image["id"] for name, image in local.LAYOUT["release"]["images"].items()},
        }
        raw = json.dumps(manifest).encode()
        (self.release / "manifest.json").write_bytes(raw)
        self.state = {
            "runId": self.run_id, "project": local.LOCAL["project"].format(runId=self.run_id),
            "layoutVersion": local.LAYOUT["layoutVersion"], "dockerRoot": str(docker_root),
            "storageInitialized": True, "ownerUid": os.getuid(), "scenario": "airedale", "phase": "ready",
            "sha": sha, "platform": manifest["platform"],
            "manifestSha256": hashlib.sha256(raw).hexdigest(), "releaseDir": str(self.release),
            "resources": {"labels": {local.OWNER_LABEL: self.run_id}, "containers": {}, "networks": {}},
            "initializedDatabases": [], "databaseOperators": {"airedale": "airedale_operator"},
            "endpoints": {},
        }
        self.write_private("state.json", json.dumps(self.state))
        self.write_private("local.lock", "")
        self.report = doctor.Report()
        self.diagnostic = doctor.Doctor(self.report)

    def write_private(self, name, contents):
        path = self.private / name
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        path.write_text(contents)
        path.chmod(0o600)
        return path

    def test_version_mismatch_stops_before_docker_and_leaves_state(self):
        self.artifact.write_text("changed fixture")
        before = (self.private / "state.json").read_bytes()
        with patch.object(local.Run, "docker_setup") as docker, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.diagnose(self.run_id)
        docker.assert_not_called()
        self.assertTrue(self.report.failed)
        self.assertIn("FAIL version", output.getvalue())
        self.assertEqual((self.private / "state.json").read_bytes(), before)
        self.assertFalse((self.private / "ops.lock").exists())

    def test_missing_lock_is_never_created(self):
        (self.private / "local.lock").unlink()
        with patch.object(local.Run, "docker_setup") as docker, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.diagnose(self.run_id)
        docker.assert_not_called()
        self.assertIn("FAIL run", output.getvalue())
        self.assertFalse((self.private / "local.lock").exists())

    def test_unrecorded_container_is_refused(self):
        run = local.Run(self.run_id, self.state)
        self.diagnostic.run = run
        run.resources["containers"]["airedale-db"] = {"id": "c" * 64}
        with patch.object(run, "verify_resources"), patch.object(run, "project_ids", return_value=["d" * 64]), \
                patch.object(run, "inspect") as inspect:
            with self.assertRaises(v1.Refused):
                self.diagnostic.verify_resources()
        inspect.assert_not_called()

    def test_only_actual_loopback_publication_is_accepted(self):
        run = local.Run(self.run_id, self.state)
        binding = {"HostIp": "127.0.0.1", "HostPort": "28081"}
        info = {"NetworkSettings": {"Ports": {"8443/tcp": [binding]}}}
        self.assertEqual(doctor.bound_ports(run, "gateway", info), {"gateway/airedale": 28081})
        binding["HostIp"] = "0.0.0.0"
        with self.assertRaises(v1.Refused):
            doctor.bound_ports(run, "gateway", info)

    def test_probe_diagnoses_stale_saved_endpoint_using_owned_port(self):
        self.state["endpoints"] = {"gateway/airedale": "https://synthetic.invalid/hidden-path"}
        self.diagnostic.run = local.Run(self.run_id, self.state)
        self.diagnostic.endpoints = {"gateway/airedale": 28081}
        with patch.object(doctor, "https_probe") as probe, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.probes(set())
        self.assertTrue(self.report.failed)
        self.assertNotIn("hidden-path", output.getvalue())
        self.assertEqual([(call.args[1], call.args[2], call.args[3]) for call in probe.call_args_list], [
            (28081, "/healthz", 200), (28081, "/readyz", 200), (28081, "/", 200),
            (28081, "/api/v1/auth/session", 401),
        ])
        self.assertEqual(self.state["endpoints"]["gateway/airedale"], "https://synthetic.invalid/hidden-path")

    def test_optional_unconfigured_services_are_pending(self):
        self.diagnostic.run = local.Run(self.run_id, self.state)
        self.diagnostic.run.services["airedale-worker"] = {"stage": "scoped"}
        (self.private / "config").mkdir(mode=0o700)
        self.write_private("env/airedale-worker.env", "")
        for name in self.diagnostic.run.services:
            if name != "airedale-worker":
                self.diagnostic.containers[name] = {"State": {"Running": True, "Health": {"Status": "healthy"}}}
        with redirect_stdout(io.StringIO()) as output:
            self.diagnostic.check_services()
        self.assertFalse(self.report.failed)
        self.assertIn("PENDING airedale-worker", output.getvalue())

    def test_unconfigured_running_worker_is_refused(self):
        self.diagnostic.run = local.Run(self.run_id, self.state)
        self.diagnostic.run.services = {"airedale-worker": {"stage": "scoped"}}
        (self.private / "config").mkdir(mode=0o700)
        self.write_private("env/airedale-worker.env", "")
        self.diagnostic.containers["airedale-worker"] = {"State": {"Running": True}}
        with redirect_stdout(io.StringIO()) as output:
            self.diagnostic.check_services()
        self.assertTrue(self.report.failed)
        self.assertIn("FAIL airedale-worker", output.getvalue())

    def test_worker_running_with_a_different_scope_is_refused(self):
        run = local.Run(self.run_id, self.state)
        run.services["airedale-worker"] = {"stage": "scoped"}
        (self.private / "config").mkdir(mode=0o700)
        self.write_private("env/airedale-worker.env", "AIREDALE_ORGANIZATION_ID=synthetic\n"
                           "AIREDALE_WORKSPACE_ID=synthetic\n")
        info = {"State": {"Running": True}, "Config": {"Env": ["AIREDALE_WORKSPACE_ID=other"]}}
        with patch.object(run, "configured_scope", return_value=True), self.assertRaises(v1.Refused):
            doctor.configured(run, "airedale-worker", info)

    def test_process_health_is_not_progress_or_authorization(self):
        self.diagnostic.run = local.Run(self.run_id, self.state)
        with redirect_stdout(io.StringIO()) as output:
            self.diagnostic.probes({"airedale-api", "airedale-worker"})
        self.assertIn("PENDING airedale-worker/progress", output.getvalue())
        self.assertIn("PENDING vault/authorization", output.getvalue())

    def test_database_binds_and_read_only_diagnosis(self):
        run = local.Run(self.run_id, self.state)
        run.env = {}
        (self.private / "journal").mkdir(mode=0o700)
        volume = {"name": str(self.root / "synthetic"), "device": 1, "inode": 2}
        run.resources["volumes"] = {"airedale-pgdata": volume}
        run.resources["networks"]["airedale-data"] = {
            "name": "data", "id": "a" * 64, "internal": True, "subnet": "192.0.2.0/28"}
        mount = {"Type": "bind", "RW": True, "Source": volume["name"],
                 "Destination": local.LAYOUT["storage"]["postgresMount"]}
        container = {
            "State": {"Health": {"Status": "healthy"}}, "Mounts": [mount],
            "NetworkSettings": {"Networks": {"data": {
                "IPAddress": "192.0.2.2", "NetworkID": "a" * 64, "Aliases": ["airedale-db"]}}},
        }
        check = doctor.DatabaseCheck(run, {}, "airedale", container)
        self.assertEqual(check.binding["volume"], volume)
        with self.assertRaisesRegex(v1.Refused, "diagnostic-validation-only"):
            check.job("flyway", ["migrate"], {})
        for change in ({"Type": "volume"}, {"Source": "foreign"}, {"RW": False}):
            with patch.dict(mount, change), self.assertRaisesRegex(v1.Refused, "database-volume-mismatch"):
                doctor.DatabaseCheck(run, {}, "airedale", container)

    def test_rejects_extra_arguments_without_reading_run(self):
        with patch.object(doctor.Doctor, "diagnose") as diagnose, redirect_stderr(io.StringIO()):
            self.assertEqual(doctor.main([self.run_id, "1", "org", "workspace"]), 2)
        diagnose.assert_not_called()


if __name__ == "__main__":
    unittest.main()
