"""Focused synthetic checks: python3 -B -m unittest scripts.ops.doctor_test."""

from contextlib import redirect_stdout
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
            "ownerUid": os.getuid(), "scenario": "collie", "phase": "ready",
            "sha": sha, "platform": manifest["platform"],
            "manifestSha256": hashlib.sha256(raw).hexdigest(), "releaseDir": str(self.release),
            "resources": {"labels": {local.OWNER_LABEL: self.run_id}, "containers": {}, "networks": {}},
            "initializedDatabases": [], "databaseOperators": {"collie": "collie_operator"},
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
            self.diagnostic.diagnose(self.run_id, None)
        docker.assert_not_called()
        self.assertTrue(self.report.failed)
        self.assertIn("FAIL version", output.getvalue())
        self.assertEqual((self.private / "state.json").read_bytes(), before)
        self.assertFalse((self.private / "ops.lock").exists())

    def test_missing_lock_is_never_created(self):
        (self.private / "local.lock").unlink()
        with patch.object(local.Run, "docker_setup") as docker, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.diagnose(self.run_id, None)
        docker.assert_not_called()
        self.assertIn("FAIL run", output.getvalue())
        self.assertFalse((self.private / "local.lock").exists())

    def test_unrecorded_container_is_refused(self):
        run = local.Run(self.run_id, self.state)
        self.diagnostic.run = run
        run.resources["containers"]["collie-db"] = {"id": "c" * 64}
        with patch.object(run, "verify_resources"), patch.object(run, "project_ids", return_value=["d" * 64]), \
                patch.object(run, "inspect") as inspect:
            with self.assertRaises(v1.Refused):
                self.diagnostic.verify_resources()
        inspect.assert_not_called()

    def test_only_actual_loopback_publication_is_accepted(self):
        run = local.Run(self.run_id, self.state)
        binding = {"HostIp": "127.0.0.1", "HostPort": "28081"}
        info = {"NetworkSettings": {"Ports": {"9443/tcp": [binding]}}}
        self.assertEqual(doctor.bound_ports(run, "gateway", info), {"gateway/collie": 28081})
        binding["HostIp"] = "0.0.0.0"
        with self.assertRaises(v1.Refused):
            doctor.bound_ports(run, "gateway", info)

    def test_probe_diagnoses_stale_saved_endpoint_using_owned_port(self):
        self.state["endpoints"] = {"gateway/collie": "https://synthetic.invalid/hidden-path"}
        self.diagnostic.run = local.Run(self.run_id, self.state)
        self.diagnostic.endpoints = {"gateway/collie": 28081}
        with patch.object(doctor, "https_probe") as probe, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.probes(set())
        self.assertTrue(self.report.failed)
        self.assertNotIn("hidden-path", output.getvalue())
        self.assertEqual([(call.args[1], call.args[2], call.args[3]) for call in probe.call_args_list], [
            (28081, "/healthz", 200), (28081, "/readyz", 200), (28081, "/", 200),
            (28081, "/api/v1/auth/session", 401),
        ])
        self.assertEqual(self.state["endpoints"]["gateway/collie"], "https://synthetic.invalid/hidden-path")

    def test_optional_unconfigured_services_are_pending(self):
        self.diagnostic.run = local.Run(self.run_id, self.state)
        self.write_private("config/collie-native.json", "[]")
        for name in ("collie-worker", "collie-native"):
            self.write_private(f"env/{name}.env", "")
        for name in self.diagnostic.run.services:
            if name not in ("collie-worker", "collie-native"):
                self.diagnostic.containers[name] = {"State": {"Running": True, "Health": {"Status": "healthy"}}}
        with redirect_stdout(io.StringIO()) as output:
            self.diagnostic.check_services()
        self.assertFalse(self.report.failed)
        self.assertIn("PENDING collie-worker", output.getvalue())
        self.assertIn("PENDING collie-native", output.getvalue())

    def test_health_snapshot_outputs_only_aggregate_metrics(self):
        snapshot = {
            "at": "2026-12-20T00:01:00+00:00",
            "queue": [{"state": "pending", "total": 2, "expired": 0, "earliest": "2026-12-20T00:00:00+00:00"},
                      {"state": "leased", "total": 1, "expired": 1, "earliest": None}],
            "sources": [{"id": "synthetic-source-id", "kind": "jira", "errors": 1, "last_success_at": None}],
            "connections": [{"connection_id": "synthetic-link-id", "health": "degraded"}],
            "tasks": [{"state": "running", "total": 1, "overdue": 1}],
            "receipts": [{"state": "reconciling", "total": 3}],
            "agents": [{"id": "synthetic-agent-id", "last_seen_at": "2026-12-20T00:00:30+00:00"}],
            "requests": [{"trace_hash": "synthetic-trace"}],
        }
        *metrics, attention = doctor.summarize_health(snapshot)
        text = "\n".join(metrics)
        self.assertTrue(attention)
        for expected in ("pending=2", "expired=1", "oldest_wait_seconds=60", "cursor_errors=1",
                         "degraded=1", "overdue=1", "receipts_to_review=3"):
            self.assertIn(expected, text)
        self.assertNotIn("synthetic-", text)
        snapshot["queue"][0]["state"] = "synthetic-invalid-state"
        with self.assertRaises(v1.Refused):
            doctor.summarize_health(snapshot)

    def test_session_input_requires_protected_single_session(self):
        path = self.write_private("session.txt", "synthetic-session\n")
        with path.open() as stream, patch.object(doctor.sys, "stdin", stream):
            self.assertEqual(doctor.session_input(), b"synthetic-session\n")
        path.chmod(0o644)
        with path.open() as stream, patch.object(doctor.sys, "stdin", stream), self.assertRaises(v1.Refused):
            doctor.session_input()
        path.chmod(0o600)
        path.write_text("synthetic.api.token\n")
        with path.open() as stream, patch.object(doctor.sys, "stdin", stream), self.assertRaises(v1.Refused):
            doctor.session_input()

    def test_missing_verified_database_does_not_read_session(self):
        scope = ("a" * 36, "b" * 36)
        with patch.object(doctor, "session_input") as session, redirect_stdout(io.StringIO()) as output:
            self.diagnostic.health({}, scope)
        session.assert_not_called()
        self.assertTrue(self.report.failed)
        self.assertIn("FAIL collie-health", output.getvalue())
        self.assertNotIn(scope[0], output.getvalue())
        self.assertNotIn(scope[1], output.getvalue())


if __name__ == "__main__":
    unittest.main()
