"""Synthetic single-release checks. No Docker, service, or network access."""
from contextlib import closing
import io
import json
import os
from pathlib import Path
import sqlite3
import tempfile
import unittest
import zlib
from unittest.mock import patch

import build
from layout import load_layout, verify_release

ROOT = Path(__file__).resolve().parents[2]


class InputsTest(unittest.TestCase):
    def setUp(self):
        local = ROOT / "local"
        self.assertTrue(ROOT.is_relative_to(Path.home() / "workspace") and not local.is_symlink())
        local.mkdir(exist_ok=True)
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory(dir=local)))
        self.source = self.root / "source"
        self.source.mkdir()

    def fixture(self):
        layout = json.loads((ROOT / "deploy/v1/layout.json").read_text())
        layout["layoutVersion"] = 2
        release = layout["release"]
        artifacts = release["artifacts"]
        release["artifacts"] = {k: artifacts[k] for k in
                                ("airedale-web", "airedale-cli", *build.COMMANDS) if k in artifacts}
        release["artifacts"]["airedale-worker"] = {
            "source": "services/airedale/dist/airedale-worker",
            "path": "bin/airedale-worker", "target": "build-airedale-worker"}
        release["aiWorkers"] = ["airedale-api", "airedale-worker"]
        release["contractFiles"] = [build.CONTRACT]
        layout["databases"] = {k: layout["databases"][k] for k in ("airedale", "receiver")}
        for path in [*layout["entrypoints"].values(), "Makefile", "scripts/build/check-sdk.mjs",
                     "deploy/v1/render.py", "pnpm-workspace.yaml", "go.work.sum", "pnpm-lock.yaml",
                     "apps/airedale-cli/package.json", "apps/airedale-web/package.json",
                     "apps/airedale-web/index.html", "apps/airedale-web/public/theme.js",
                     "apps/airedale-web/src/index.ts", "apps/airedale-cli/src/index.ts",
                     *(f"{folder}/main.go" for folder in build.COMMANDS.values())]:
            target = self.source / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text("package main\nfunc main() {}\n" if path.endswith("main.go") else "fixture")
        layout["services"] = {}
        services = {}
        for name, port in (("airedale-api", 8080), ("receiver", 8443), ("airedale-worker", None)):
            database = "receiver" if name == "receiver" else "airedale"
            layout["services"][name] = {"artifact": name, "database": database, "ports": {"https": {"port": port}}}
            key = "command" if name == "receiver" else "entrypoint"
            services[name] = {key: ["/opt/v1/" + release["artifacts"][name]["path"]]}
            if port:
                cmd = f"curl --cacert /run/v1/tls/ca.crt https://{name}:{port}/readyz"
                services[name]["healthcheck"] = {"test": ["CMD-SHELL", cmd]}
        (self.source / "deploy/v1/compose.yaml").write_text(json.dumps({"services": services}))
        (self.source / "deploy/v1/layout.json").write_text(json.dumps(layout))
        (self.source / "package.json").write_bytes((ROOT / "package.json").read_bytes())
        contract = self.source / build.CONTRACT
        contract.parent.mkdir(parents=True)
        contract.write_text("info:\n  version: 2.0.0\n")
        (self.source / "go.work").write_text("go 1.27.5\ntoolchain go1.27.5\nuse (\n" +
                                            "".join(f"  ./{m}\n" for m in sorted(build.MODULES)) + ")\n")
        for module in build.MODULES:
            folder = self.source / module
            folder.mkdir(parents=True, exist_ok=True)
            (folder / "go.mod").write_bytes((ROOT / module / "go.mod").read_bytes())
            if module.startswith("services/"):
                (folder / "go.sum").write_bytes((ROOT / module / "go.sum").read_bytes())
        for db in layout["databases"].values():
            names = ["manifest.json", "migrations/V1__init.sql"]
            if db["releaseDir"] == "db/airedale":
                names.append("manifest-v1.json")
                if (ROOT / db["sourceDir"] / "migrations/V2__duke.sql").exists():
                    names.append("migrations/V2__duke.sql")
            for name in names:
                path = Path(db["sourceDir"]) / name
                build.copy_file(ROOT / path, self.source / path)
        return layout

    def test_pnpm(self):
        with tempfile.TemporaryDirectory(dir=self.root) as tmp:
            root = Path(tmp)
            store, cache = root / "store/v11", root / "cache/pnpm/v12"
            (store / "files").mkdir(parents=True)
            with closing(sqlite3.connect(store / "index.db")) as db:
                db.execute("create table fixture (id integer)")
            for name in ("metadata", "metadata-full"):
                (cache / name).mkdir(parents=True)
                (cache / name / "entry").touch()
            (cache / "lockfile-verified.jsonl").touch()
            for number, (s, c) in enumerate(((store, cache), (store.parent, cache.parent))):
                with patch.dict(os.environ, AIREDALE_V1_PNPM_STORE=str(s), AIREDALE_V1_PNPM_CACHE=str(c)):
                    dest, meta = build.seed_pnpm(root / str(number))
                self.assertTrue((dest / "v11/index.db").is_file())
                self.assertTrue((dest / "v11/files").is_dir())
                self.assertEqual({f.name for f in (meta / "v12").iterdir()}, {"metadata", "metadata-full"})

    def test_reject_other_contract_versions(self):
        layout = self.fixture()
        for version in ("1.0.0", "2.0.1", "2.0.0-rc.1"):
            with self.subTest(version=version):
                (self.source / build.CONTRACT).write_text(f"info:\n  version: {version}\n")
                with self.assertRaisesRegex(build.BuildError, "OpenAPI 版本不符"):
                    build.validate_source(layout, self.source)
                with patch.object(build, "output", return_value=json.dumps(version)):
                    with self.assertRaisesRegex(build.BuildError, "OpenAPI 版本不符"):
                        build.contract_versions(self.source, self.source, {})

    def duke(self):
        db = self.source / "services/airedale/db"
        script = db / "migrations/V2__duke.sql"
        script.write_bytes(b"\xef\xbb\xbfSELECT 2;\r\n")
        crc = zlib.crc32(b"SELECT 2;")
        manifest = json.loads((db / "manifest-v1.json").read_bytes())
        del manifest["sha256"]
        manifest.update(flywayV2Checksum=crc if crc < 2**31 else crc - 2**32, sha256="a" * 64)
        (db / "manifest.json").write_text(json.dumps(manifest))
        return db

    def test_invalid_duke(self):
        layout = self.fixture()
        db = self.duke()
        for path in (db / "migrations/V2__duke.sql", db / "migrations/V3__future.sql",
                     db / "manifest-v1.json", self.source / "services/webhook-receiver/db/migrations/V2__duke.sql"):
            original = path.read_bytes() if path.exists() else None
            path.write_bytes(b"wrong")
            with self.assertRaises(build.BuildError):
                list(build.database_inputs(self.source, layout["databases"]))
            if original is None:
                path.unlink()
            else:
                path.write_bytes(original)
        (db / "migrations/V2__duke.sql").unlink()
        with self.assertRaises(build.BuildError):
            list(build.database_inputs(self.source, layout["databases"]))

    def test_package_v1(self):
        self.check_package(False)

    def test_package_duke(self):
        self.check_package(True)

    def check_package(self, duke):
        layout = self.fixture()
        if duke:
            self.duke()
        else:
            db = self.source / "services/airedale/db"
            (db / "migrations/V2__duke.sql").unlink(missing_ok=True)
            (db / "manifest.json").write_bytes((db / "manifest-v1.json").read_bytes())
        release = layout["release"]
        inputs, settings = build.validate_source(layout, self.source)
        self.assertEqual(set(inputs["workers"]), {"airedale-api", "airedale-worker"})
        self.assertEqual(len(inputs["sha256"]), 12)
        self.assertIn("deploy/v1/compose.yaml", settings)
        theme = self.source / "apps/airedale-web/public/theme.js"
        self.assertEqual(settings["apps/airedale-web/public/theme.js"], build.sha256(theme))
        for name, spec in release["artifacts"].items():
            origin = self.source / spec["source"]
            if name not in build.COMMANDS:
                origin /= "index.html" if name == "airedale-web" else "index.js"
            origin.parent.mkdir(parents=True, exist_ok=True)
            origin.write_text(name)
        web = self.source / release["artifacts"]["airedale-web"]["source"]
        build.copy_file(theme, web / "theme.js")
        (web / "assets").mkdir()
        (web / "assets/index-12345678.js").write_text("fixture")
        stage = self.root / "stage"
        sha = "a" * 40
        images = {name: image["id"] for name, image in release["images"].items()}

        def describe(args, cwd, env):
            if args[0] == "node":
                return json.dumps("2.0.0")
            package = build.COMMANDS[Path(args[-1]).read_text()].split("/", 1)[1]
            return (f"binary: go1.27.5\n\tpath\t{package}\n\tbuild\tGOOS=linux\n"
                    "\tbuild\tGOARCH=arm64\n\tbuild\tCGO_ENABLED=0")
        with patch.object(build, "output", describe):
            build.assemble(layout, sha, self.source, stage, "go", {}, images, inputs)
        manifest = json.loads((stage / "manifest.json").read_text())
        self.assertEqual(manifest["sha"], sha)
        self.assertEqual(manifest["contractVersions"], {build.CONTRACT: "2.0.0"})
        self.assertEqual(manifest["images"], images)
        self.assertEqual(json.loads((stage / release["buildInputs"]).read_text()), dict(sha=sha, **inputs))
        self.assertEqual(len(manifest["files"]), 19 if duke else 17)
        for path, digest in manifest["files"].items():
            self.assertEqual(digest, build.sha256(stage / path))
        self.assertTrue((stage / "bin/airedale-worker").stat().st_mode & 0o111)
        trusted = load_layout(ROOT)
        self.assertEqual(verify_release(stage, trusted), manifest)
        for versions in ({build.CONTRACT: "1.0.0"}, {build.CONTRACT: "2.0.0", "extra": "2.0.0"}):
            (stage / "manifest.json").write_text(json.dumps(dict(manifest, contractVersions=versions)))
            with self.assertRaisesRegex(ValueError, "發行契約版本不符"):
                verify_release(stage, trusted)
        (stage / "manifest.json").write_text(json.dumps(manifest))

        extra = "web/airedale/extra.js"
        (stage / extra).write_text("fixture")
        manifest["files"][extra] = build.sha256(stage / extra)
        (stage / "manifest.json").write_text(json.dumps(manifest))
        with self.assertRaisesRegex(ValueError, "非白名單"):
            verify_release(stage, trusted)
        (stage / extra).unlink()
        del manifest["files"][extra]

        script = "web/airedale/theme.js"
        (stage / script).unlink()
        del manifest["files"][script]
        (stage / "manifest.json").write_text(json.dumps(manifest))
        with self.assertRaisesRegex(ValueError, "缺少必要檔案"):
            verify_release(stage, trusted)

        (web / "theme.js").write_text("changed")
        with patch.object(build, "output", describe), self.assertRaisesRegex(build.BuildError, "theme.js"):
            build.assemble(layout, sha, self.source, self.root / "changed", "go", {}, images, inputs)

    def test_missing_or_changed(self):
        layout = self.fixture()
        for name in ("services/airedale/cmd/airedale-worker/main.go", "deploy/v1/compose.yaml",
                     "services/airedale/go.sum", "services/airedale/db/migrations/V1__init.sql",
                     "pnpm-lock.yaml", "go.work", build.CONTRACT):
            with self.subTest(name=name):
                path = self.source / name
                original = path.read_bytes()
                if name.endswith("compose.yaml"):
                    path.write_bytes(original.replace(b"/opt/v1/bin/airedale-worker", b"/wrong"))
                elif name.endswith((".sql", ".sum", "openapi.yaml")):
                    path.write_bytes(b"wrong")
                else:
                    path.write_bytes(b"")
                with self.assertRaises(build.BuildError):
                    build.validate_source(layout, self.source)
                path.write_bytes(original)
        with patch.dict(layout["services"]["airedale-worker"], database="receiver"):
            with self.assertRaisesRegex(build.BuildError, "指紋路徑"):
                build.validate_source(layout, self.source)
        layout["release"]["toolchain"]["pnpm"] = "latest"
        with self.assertRaises(build.BuildError):
            build.validate_source(layout, self.source)

    def test_storage_image_lock(self):
        layout = self.fixture()
        release = layout["release"]
        storage = release["images"]["s3"]
        release["images"] = {"s3": storage}
        for ident, platform in ((storage["id"], release["platform"]),
                                ("sha256:" + "0" * 64, release["platform"]),
                                (storage["id"], "linux/amd64")):
            with self.subTest(ident=ident, platform=platform), tempfile.TemporaryDirectory(dir=self.root) as work, \
                    patch.object(build.stat, "S_ISSOCK", return_value=True), \
                    patch.object(build, "output", side_effect=[f"unix://{work}", f"{ident} {platform}"]) as call:
                if (ident, platform) == (storage["id"], release["platform"]):
                    self.assertEqual(build.image_ids(layout, Path(work), {}), {"s3": ident})
                else:
                    with self.assertRaisesRegex(build.BuildError, "s3"):
                        build.image_ids(layout, Path(work), {})
                self.assertEqual(call.call_args.args[0][-1], storage["ref"])
                self.assertIn("inspect", call.call_args.args[0])

    def test_nonpublishing_modes(self):
        layout = self.fixture()
        sha = "a" * 40
        for name in ("layout.py", "build.py", "build.sh"):
            # The verifier belongs to the layout card. Stub its interface in this isolated test.
            path = self.source / "scripts/release" / name
            path.write_text("fixture")
        with (patch.object(build, "snapshot", return_value=self.source),
              patch.object(build, "__file__", str(self.source / "scripts/release/build.py")),
              patch.object(build.runpy, "run_path", return_value={"load_layout": lambda source: layout}),
              patch.object(build, "image_ids", side_effect=AssertionError("Docker")),
              patch.object(build, "output", return_value=str(self.root)),
              patch.object(build, "compile_targets") as compile_targets,
              patch.object(build, "check_commands") as check_commands,
              patch("sys.stdout", new_callable=io.StringIO) as stdout):
            build.build(self.root, sha, self.root, True, False)
            compile_targets.assert_not_called()
            self.assertEqual(json.loads(stdout.getvalue())["sha"], sha)
            stdout.seek(0)
            stdout.truncate()

            def compile_go(source, work, env, layout, cross_only):
                self.assertTrue(cross_only)
                self.assertNotIn("GOROOT", env)
                for name in build.COMMANDS:
                    binary = source / layout["release"]["artifacts"][name]["source"]
                    binary.parent.mkdir(parents=True, exist_ok=True)
                    binary.write_text(name)
                return "go"
            compile_targets.side_effect = compile_go
            build.build(self.root, sha, self.root, False, True)
            check_commands.assert_called_once()
            self.assertEqual(set(json.loads(stdout.getvalue())["sha256"]), set(build.COMMANDS))
            self.assertFalse((self.root / "dist").exists())

    def test_short_sha(self):
        with self.assertRaises(build.BuildError):
            build.snapshot(ROOT, "fcd6a7d", self.root, {})

    def test_wrong_architecture(self):
        binary = self.root / "binary"
        binary.write_text("fixture")
        with patch.object(build, "output", return_value=(
                "binary: go1.27.5\n\tpath\tapp\n\tbuild\tGOOS=linux\n\tbuild\tGOARCH=amd64")):
            with self.assertRaisesRegex(build.BuildError, "平台"):
                build.check_binary("go", binary, self.source, {}, "app")


if __name__ == "__main__":
    unittest.main()
