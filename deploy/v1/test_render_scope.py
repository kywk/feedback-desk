"""Synthetic application renders only. No Docker, network or existing runs."""
from pathlib import Path
import json
import secrets
import tempfile
import unittest

import render


class ScopeTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        r = self.run_config = render.Run.__new__(render.Run)
        r.private = Path(tmp.name)
        r.config, r.env, r.tls, r.secrets = (r.private / d for d in ("config", "env", "tls", "secrets"))
        for directory in (r.config, r.env, r.tls, r.secrets):
            directory.mkdir(mode=0o700)
        r.services = render.LAYOUT["services"]
        r.sites = {"airedale", "collie"}
        r.scenario = {"nativeIngress": "direct"}
        r.metrics_enabled = False
        r.state = {"endpoints": {}}
        binary = r.private / "stub"
        binary.touch(mode=0o755)
        binary.chmod(0o755)
        r.release_path = lambda _: binary
        for name in ("airedale-app", "collie-app", "collie-vault", "receiver-app", "airedale-attachments"):
            r.secret(name + ".txt")
        self.marker = secrets.token_hex(24) + "$#=="

    def application(self, name):
        service = {"volumes": [], "tmpfs": []}
        self.run_config.application(name, self.run_config.services[name], service)
        self.assertFalse(self.marker in str(service))
        path = self.run_config.env / (name + ".env")
        self.assertEqual(service["env_file"], [{"path": str(path), "format": "raw"}])
        self.assertEqual(path.stat().st_mode & 0o077, 0)
        values = dict(line.split("=", 1) for line in path.read_text().splitlines())
        return values, service["volumes"]

    def test_rerender(self):
        fields = {
            "collie-management": {"COLLIE_CONNECTION_ENDPOINTS", "COLLIE_EXTERNAL_VERIFIER_KEY",
                                  "COLLIE_OIDC_CLIENT_SECRET", "COLLIE_NATIVE_GRANTS",
                                  "COLLIE_RETENTION_INTERVAL", "COLLIE_RETENTION_USER"},
            "collie-worker": {"COLLIE_BINDING_ID"},
            "collie-native": set(),
            "collie-repair": {"COLLIE_REPAIR_MODE"},
            "collie-vault": set(),
            "airedale-api": {"AIREDALE_RETENTION_WORKSPACE_ID"},
            "receiver": {"RECEIVER_RETENTION_ADDR", "RECEIVER_RETENTION_SCHEDULE"},
        }
        keys = set.union(*fields.values(), {"DATABASE_URL", "COLLIE_OPS_PASSWORD", "COLLIE_WORKER_USER",
                                           "COLLIE_PUBLIC_ORIGIN", "COLLIE_UNKNOWN", "AIREDALE_OPS_USER"})
        inputs = dict.fromkeys(keys, self.marker)
        for key, filename in render.RETENTION_FILES.items():
            inputs[key] = "/run/v1/config/" + filename
            render.write_private(self.run_config.config / filename, self.marker.encode())
        for name, expected in fields.items():
            with self.subTest(service=name):
                initial, _ = self.application(name)
                self.assertNotIn("METRICS_ADDR", initial)
                self.assertFalse(set(inputs).difference({"DATABASE_URL", "COLLIE_PUBLIC_ORIGIN"}) & initial.keys())
                render.write_env(self.run_config.env / (name + ".env"), inputs)
                if name.startswith("collie-") and name != "collie-vault":
                    expected.add("COLLIE_WORKER_USER")
                files = {k for k in render.RETENTION_FILES if name.startswith(k.split("_")[0].lower())}
                for _ in range(2):
                    values, mounts = self.application(name)
                    self.assertEqual({k for k, v in values.items() if v == self.marker}, expected)
                    self.assertEqual(values.keys() & render.RETENTION_FILES.keys(), files)
                    for key in files:
                        self.assertEqual(values[key], inputs[key])
                        self.assertIn(render.bind(self.run_config.config / render.RETENTION_FILES[key], inputs[key]), mounts)

        for enabled in (True, False):
            self.run_config.metrics_enabled = enabled
            for name in fields:
                with self.subTest(service=name, metrics_enabled=enabled):
                    values, _ = self.application(name)
                    if enabled and name in {"airedale-api", "collie-management", "receiver"}:
                        self.assertEqual(values["METRICS_ADDR"], "127.0.0.1:9464")
                    else:
                        self.assertNotIn("METRICS_ADDR", values)

    def test_corgi_dispatch_switch(self):
        key = "COLLIE_CORGI_DISPATCH"
        for service in ("collie-management", "collie-worker", "collie-repair", "collie-native", "airedale-api"):
            path = self.run_config.env / (service + ".env")
            for mode in ("legacy", "rudy"):
                render.write_env(path, {key: mode})
                for _ in range(2):
                    values, _ = self.application(service)
                    self.assertEqual(values.get(key), None if service in ("collie-native", "airedale-api") else mode)
        render.write_env(self.run_config.env / "collie-worker.env", {key: "typo"})
        with self.assertRaises(render.RenderError):
            self.application("collie-worker")

    def test_ai_scope(self):
        r = self.run_config
        inputs = {"COLLIE_AI_PROBE_CIDRS": "192.0.2.1/32"}
        files = {
            "collie-management": {"COLLIE_AGENT_SERVICES": "collie-agent-services.json",
                                  "COLLIE_TRIAL_PULL": "collie-trial-pull.json"},
            "collie-worker": {"COLLIE_ANALYSIS_CONFIG": "collie-analysis.json"},
            "collie-repair": {"COLLIE_REPAIR_CONFIG": "collie-repair.json"},
        }
        for mapping in files.values():
            for key, filename in mapping.items():
                inputs[key] = "/run/v1/config/" + filename
                render.write_private(r.config / filename, b"{}")
        for name, mapping in files.items():
            path = r.env / (name + ".env")
            for enabled in (False, True, True, False):
                render.write_env(path, inputs if enabled else {})
                env, mounts = self.application(name)
                expected = set(mapping)
                if name == "collie-management":
                    expected.add("COLLIE_AI_PROBE_CIDRS")
                self.assertEqual(inputs.keys() & env.keys(), expected if enabled else set())
                for key in inputs:
                    if key != "COLLIE_AI_PROBE_CIDRS":
                        self.assertEqual(any(m["target"] == inputs[key] and m["read_only"] for m in mounts),
                                         enabled and key in mapping)
                self.assertEqual(render.bind(r.private / "journal" / name, "/run/v1/journal", False) in mounts,
                                 enabled)
                self.assertEqual(any(m["target"] == "/run/v1/agent-keys" for m in mounts),
                                 enabled and name == "collie-management")
        path = r.env / "collie-management.env"
        for invalid in ({"COLLIE_TRIAL_PULL": inputs["COLLIE_TRIAL_PULL"]},
                        {"COLLIE_AGENT_SERVICES": self.marker}):
            render.write_env(path, invalid)
            with self.assertRaises(render.RenderError):
                self.application("collie-management")
        render.write_env(path, inputs)
        (r.config / "agent-keys/bad").symlink_to(path)
        with self.assertRaises(render.RenderError):
            self.application("collie-management")

    def test_ai_inventory(self):
        r = self.run_config
        release = render.LAYOUT["release"]
        workers = {name: release["artifacts"][name]["path"] for name in release["aiWorkers"]}
        r.manifest = {"sha": "a" * 40, "files": dict.fromkeys(workers.values())}
        inputs = {"aiModules": release["aiModules"], "sha": r.manifest["sha"], "workers": workers,
                  "sha256": dict.fromkeys(["go.work", "go.work.sum", "services/collie/go.mod", "services/collie/go.sum",
                                           "contracts/agents/routing/go.mod"])}
        path = r.release_path(release["buildInputs"])
        path.write_text(json.dumps(inputs))
        r.verify_ai_inputs()
        r.manifest["sha"] = "b" * 40
        with self.assertRaises(render.RenderError):
            r.verify_ai_inputs()
        r.manifest["sha"] = inputs["sha"]
        del r.manifest["files"][workers["collie-worker"]]
        with self.assertRaises(render.RenderError):
            r.verify_ai_inputs()

    def test_trial_routes(self):
        for enabled in (True, False):
            config = render.gateway_config(["collie"], False, enabled)
            for path in ("/mcp", "/bridge", "/bridge/report"):
                self.assertIn("location = " + path + " {", config)
                self.assertEqual("location = /trial" + path + " {" in config, enabled)
                self.assertEqual("http://collie-management:8080" + path + "$is_args$args" in config, enabled)

    def test_reject_unsafe_inputs(self):
        r = self.run_config
        path = r.env / "airedale-api.env"
        key = "AIREDALE_RETENTION_SESSION_FILE"
        render.write_env(path, {key: self.marker})
        with self.assertRaises(render.RenderError) as error:
            self.application("airedale-api")
        self.assertFalse(self.marker in str(error.exception))
        filename = render.RETENTION_FILES[key]
        render.write_env(path, {key: "/run/v1/config/" + filename})
        (r.config / filename).symlink_to(path)
        with self.assertRaises(render.RenderError):
            self.application("airedale-api")
        path.chmod(0o644)
        with self.assertRaises(render.RenderError):
            render.scoped_env(path, "airedale-api")


if __name__ == "__main__":
    unittest.main()
