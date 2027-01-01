"""Offline synthetic renderer checks. No daemon, network or existing runs."""
import json
import os
from pathlib import Path
import secrets
import tempfile
import unittest
from unittest.mock import Mock, patch

import render


SCOPE = {"AIREDALE_ORGANIZATION_ID": "00000000-0000-7000-8000-000000000001",
         "AIREDALE_WORKSPACE_ID": "00000000-0000-7000-8000-000000000002"}


class ScopeTest(unittest.TestCase):
    def setUp(self):
        local = render.ROOT / "local"
        local.mkdir(mode=0o700, exist_ok=True)
        self.assertEqual(local.resolve(), local)
        tmp = tempfile.TemporaryDirectory(dir=local)
        self.addCleanup(tmp.cleanup)
        r = self.run_config = render.Run.__new__(render.Run)
        r.private = Path(tmp.name).resolve()
        r.config, r.env, r.tls, r.secrets = (r.private / d for d in ("config", "env", "tls", "secrets"))
        for directory in (r.config, r.env, r.tls, r.secrets):
            directory.mkdir(mode=0o700)
        r.services = dict(render.LAYOUT["services"])
        r.metrics_enabled = False
        r.state = {"storageInitialized": False, "platform": "linux/arm64"}
        r.release_path = lambda path: r.private / "release" / path
        for name in ("airedale-app", "airedale-vault", "receiver-app", "airedale-attachments"):
            r.secret(name + ".txt")
        r.prepare_vault()
        render.write_json(r.config / "receiver.json", [])
        self.marker = secrets.token_hex(24) + "$#=="

    def application(self, name, inputs=None):
        r = self.run_config
        path = r.env / (name + ".env")
        if inputs is not None:
            render.write_env(path, inputs)
        service = {"volumes": []}
        r.application(name, r.services[name], service)
        self.assertFalse(self.marker in str(service))
        self.assertEqual(service["env_file"], [{"path": str(path), "format": "raw"}])
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        values = dict(line.split("=", 1) for line in path.read_text().splitlines())
        self.assertTrue(all(m["read_only"] for m in service["volumes"]))
        targets = {m["target"] for m in service["volumes"]}
        db = "receiver" if name == "receiver" else "airedale"
        self.assertTrue(values["DATABASE_URL"].startswith(f"postgresql://{db}_app:"))
        self.assertEqual(values["DB_MANIFEST"], f"/opt/v1/db/{db}/manifest.json")
        self.assertIn(values["DB_MANIFEST"], targets)
        return values, targets

    def test_scoped_rerender(self):
        fields = {"airedale-api": {"AIREDALE_OIDC_CLIENT_SECRET", "AIREDALE_WEBHOOK_KEY_fixture",
                                   "AIREDALE_SCHEDULE_WORKSPACES", "AIREDALE_CONNECTION_ENDPOINTS"},
                  "airedale-worker": {"AIREDALE_CONNECTION_ENDPOINTS"},
                  "receiver": {"RECEIVER_RETENTION_SCHEDULE"}}
        inputs = dict.fromkeys(set.union(*fields.values(), {
            "AIREDALE_OPS_PASSWORD", "AIREDALE_DATABASE_URL", "AIREDALE_VAULT_DATABASE_URL",
            "DATABASE_URL", "AIREDALE_S3_SECRET_KEY", "AIREDALE_UNKNOWN", "METRICS_ADDR",
        }), self.marker)
        for name, expected in fields.items():
            with self.subTest(service=name):
                env, _ = self.application(name, {**inputs, **SCOPE})
                for enabled in (True, False):
                    self.run_config.metrics_enabled = enabled
                    env, mounts = self.application(name)
                    self.assertEqual({k for k, v in env.items() if v == self.marker}, expected)
                    self.assertEqual("METRICS_ADDR" in env, enabled and name != "airedale-worker")
                    self.assertEqual("AIREDALE_S3_SECRET_KEY" in env, name == "airedale-api")
                    self.assertEqual("AIREDALE_VAULT_DATABASE_URL" in env, name == "airedale-api")
                    self.assertEqual("/run/v1/config/vault.json" in mounts, name == "airedale-api")
                    self.assertEqual("/run/v1/tls/server.key" in mounts, name != "airedale-worker")
                    self.assertEqual(env.keys() & SCOPE.keys(), SCOPE.keys() if name == "airedale-worker" else set())

    def test_worker_mode_and_pull(self):
        r = self.run_config
        render.write_private(r.config / "receiver-pull-tokens.json", self.marker.encode())
        target = "/run/v1/config/receiver-pull-tokens.json"
        inputs = {**SCOPE, "AIREDALE_SOURCE_SYNC": "1", "AIREDALE_RECEIVER_PULL_TOKENS_FILE": target,
                  "AIREDALE_GATEWAY_CONFIG": self.marker}
        env, mounts = self.application("airedale-worker", inputs)
        self.assertIn(target, mounts)
        self.assertTrue(env["AIREDALE_VAULT_DATABASE_URL"].startswith("postgresql://airedale_vault:"))
        self.assertEqual(env["AIREDALE_RECEIVER_URL"], "https://dmz-egress:8443")
        self.assertNotIn("AIREDALE_GATEWAY_CONFIG", env)
        env, mounts = self.application("airedale-worker", {**env, "AIREDALE_SOURCE_SYNC": "0"})
        self.assertNotIn(target, mounts)
        self.assertFalse(any("VAULT" in k or "RECEIVER" in k for k in env))
        del r.services["receiver"]
        for bad in (inputs, {"AIREDALE_SOURCE_SYNC": "1"}, {**SCOPE, "AIREDALE_SOURCE_SYNC": "2"},
                    {"AIREDALE_WORKSPACE_ID": SCOPE["AIREDALE_WORKSPACE_ID"]}):
            with self.assertRaises(render.RenderError):
                self.application("airedale-worker", bad)

    def test_private_retention(self):
        r = self.run_config
        inputs = {"AIREDALE_RETENTION_WORKSPACE_ID": SCOPE["AIREDALE_WORKSPACE_ID"],
                  "RECEIVER_RETENTION_ADDR": "127.0.0.1:9001"}
        for key, filename in render.RETENTION_FILES.items():
            inputs[key] = "/run/v1/config/" + filename
            render.write_private(r.config / filename, self.marker.encode())
        for name in ("receiver", "airedale-api", "airedale-worker"):
            values, mounts = self.application(name, inputs)
            for key in render.RETENTION_FILES:
                expected = name != "airedale-worker" and key.startswith(name.split("-")[0].upper())
                self.assertEqual(key in values, expected)
                self.assertEqual(inputs[key] in mounts, expected)
        key = "AIREDALE_RETENTION_SESSION_FILE"
        for bad in ({key: inputs[key]}, {**inputs, key: self.marker}):
            with self.assertRaises(render.RenderError) as error:
                self.application("airedale-api", bad)
            self.assertFalse(self.marker in str(error.exception))
        file = r.config / render.RETENTION_FILES[key]
        file.unlink()
        file.symlink_to(r.env / "airedale-api.env")
        with self.assertRaises(render.RenderError):
            self.application("airedale-api", inputs)
        (r.env / "airedale-api.env").chmod(0o644)
        with self.assertRaises(render.RenderError):
            self.application("airedale-api")

    def test_resume_secrets(self):
        r = self.run_config
        path = r.config / "airedale-vault.json"
        before = path.read_bytes()
        r.state["storageInitialized"] = True
        r.prepare_vault()
        self.assertTrue(before == path.read_bytes())
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        path.unlink()
        with self.assertRaises(render.RenderError):
            r.prepare_vault()
        with self.assertRaises(render.RenderError):
            r.secret("missing.txt")

    def test_routes(self):
        for direct in (True, False):
            config = render.gateway_config(direct)
            self.assertEqual(config.count("listen "), 1)
            self.assertEqual([line.strip() for line in config.splitlines()
                              if "location " in line and ("/api/" in line or "/oauth" in line)], [
                "location ^~ /api/v1/ {",
                "location ^~ /api/v2/ {",
                "location = /api/client-capabilities {",
                "location = /oauth/authorize {",
                "location = /oauth/token {",
                "location = /api/v2 { return 404; }",
                "location /api/ { return 404; }",
                "location = /oauth { return 404; }",
                "location /oauth/ { return 404; }",
            ])
            for rule in ("access_log off;", "proxy_buffering off;", "proxy_request_buffering off;",
                         "~^/api/v2/organizations/[^/]+/me/events$ $args;"):
                self.assertIn(rule, config)
            for route, method in (("= /api/client-capabilities", "GET"), ("= /oauth/authorize", "GET"),
                                  ("= /oauth/token", "POST"), ("^~ /api/v2/", None)):
                block = config.split(f"location {route} {{")[1].split("\n        }")[0]
                for rule in ("set $backend https://airedale-api:8080;", "proxy_pass $backend;",
                             "add_header Cache-Control no-store always;", "add_header Referrer-Policy no-referrer always;",
                             "proxy_next_upstream off;"):
                    self.assertIn(rule, block)
                if method:
                    self.assertIn(f"if ($request_method != {method}) {{ return 405; }}", block)
                else:
                    self.assertIn("proxy_pass_header X-Accel-Buffering;", block)
                    self.assertIn('if ($event_query != "") { return 400; }', block)
                if method == "POST":
                    self.assertIn('if ($args != "") { return 400; }', block)
            self.assertEqual(config.count("$request_method"), 3)
            for path in ("/readyz", "/mcp"):
                self.assertIn("location = " + path + " {", config)
            for path in ("jira", "gitlab"):
                self.assertEqual("location ^~ /webhooks/" + path + "/" in config, direct)
            self.assertEqual(config.count("proxy_ssl_name airedale-api;"), 9 if direct else 7)
            self.assertEqual(config.count("proxy_ssl_verify on;"), 9 if direct else 7)
            self.assertNotIn("http://", config)
            # API replies keep strong ETags, so only static files are compressed.
            self.assertEqual(config.count("gzip on;"), 1)
            assets = config.split("location /assets/ {")[1].split("}")[0]
            for rule in ("try_files $uri =404;", "gzip on;", "immutable"):
                self.assertIn(rule, assets)

    def test_storage_resume(self):
        r = self.run_config
        r.buckets = render.LAYOUT["storage"]["buckets"]
        r.project, r.run_id = "synthetic", "a" * 24
        render.write_private(r.private / "compose.yaml", b"{}")
        image = render.LAYOUT["release"]["images"]["s3"]["id"]
        r.mounts = {"airedale-objects": r.private}
        info = {"Image": image, "Mounts": [
            {"Destination": "/data", "Type": "bind", "Source": str(r.private), "RW": True},
        ]}
        for initialized, action in ((False, "init"), (True, "verify")):
            r.state["storageInitialized"] = initialized
            r.storage_job = Mock()
            with patch.object(render, "docker", side_effect=[b"id", json.dumps([info])]):
                r.storage()
            self.assertEqual(r.storage_job.call_args.args[3], ["/run/v1/storage.sh", action, "airedale-attachments"])

        info["Mounts"][0]["Source"] = str(r.private / "other")
        r.storage_job.reset_mock()
        with patch.object(render, "docker", side_effect=[b"id", json.dumps([info])]):
            with self.assertRaises(render.RenderError):
                r.storage()
        r.storage_job.assert_not_called()

    def test_reject_wrong_template_before_prepare(self):
        r = self.run_config
        render.write_json(r.private / "compose.yaml", {"services": {"gateway": {}}})
        with patch.object(render, "HERE", r.private), patch.object(r, "prepare") as prepare:
            with self.assertRaises(render.RenderError):
                r.render()
            prepare.assert_not_called()

    def test_reject_wrong_mount_before_docker(self):
        r = self.run_config
        r.run_id, r.volumes = "b" * 24, ["airedale-pgdata"]
        r.contract = {"docker_path": lambda *_: r.private}
        r.state["resources"] = {"labels": {render.OWNER_LABEL: r.run_id}, "volumes": {
            r.volumes[0]: {"name": str(r.private), "device": r.private.stat().st_dev, "inode": -1}}}
        with patch.object(render, "docker", side_effect=AssertionError), self.assertRaises(render.RenderError):
            r.check_resources()

    def test_reject_wrong_version_before_docker(self):
        root = self.run_config.private
        run_id = "a" * 24
        private = render.private_dir(root / "local/v1" / run_id / "private")
        contract = {"load_layout": lambda _: render.LAYOUT, "verify_release": Mock()}
        manifest = render.write_json(root / "manifest.json", {})
        state = {"layoutVersion": 2, "scenario": "airedale", "ownerUid": os.getuid(), "storageInitialized": False,
                 "dockerRoot": str(root), "releaseDir": str(root), "manifestSha256": render.digest(manifest),
                 "runId": run_id, "project": render.LAYOUT["local"]["project"].format(runId=run_id),
                 "sha": "a" * 40, "platform": "linux/arm64"}
        with patch.object(render, "ROOT", root), patch.object(Path, "cwd", return_value=root), \
                patch.object(render.runpy, "run_path", return_value=contract), \
                patch.dict(os.environ, AIREDALE_DOCKER_ROOT=str(root)), patch.object(render, "docker", side_effect=AssertionError):
            for version, scenario in ((1, "airedale"), (2, "all"), (2, "airedale")):
                render.write_json(private / "state.json", {**state, "layoutVersion": version, "scenario": scenario})
                contract["verify_release"].return_value = {**state, "layoutVersion": 1}
                with self.assertRaises(render.RenderError):
                    render.Run(run_id)
            contract["verify_release"].assert_called_once()


if __name__ == "__main__":
    unittest.main()
