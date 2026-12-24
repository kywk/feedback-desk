"""R13 offline checks, without invoking a package build or Docker."""
from contextlib import closing
import os
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

import build
import local


class InputsTest(unittest.TestCase):
    def test_pnpm(self):
        with tempfile.TemporaryDirectory() as tmp:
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

    def test_sdk_and_workers(self):
        release = local.LAYOUT["release"]
        inputs = build.build_inputs(release, local.ROOT, os.getenv("GO", "go"), os.environ)
        self.assertEqual(inputs["aiModules"], release["aiModules"])
        self.assertIn("go.work", inputs["sha256"])
        self.assertIn("contracts/agents/routing/go.mod", inputs["sha256"])
        self.assertEqual(set(inputs["workers"]), {"collie-management", "collie-worker", "collie-repair"})
        with tempfile.TemporaryDirectory() as tmp:
            stage = Path(tmp)
            build.copy_contracts(release, local.ROOT, stage)
            self.assertFalse((stage / "contracts/agents/corgi/sdks/go").exists())
            self.assertTrue((stage / "contracts/agents/operations.json").is_file())

    def test_manual_worker(self):
        name = "collie-worker"
        env = {}
        config = {name: {"environment": env}}
        run = local.Run.__new__(local.Run)
        self.assertFalse(run.configured_scope(config, name))
        env["COLLIE_ANALYSIS_CONFIG"] = "/run/v1/config/collie-analysis.json"
        with self.assertRaises(local.LocalError):
            run.configured_scope(config, name)
        env.update(dict.fromkeys(["COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID", "COLLIE_WORKER_USER"],
                                 "01900000-0000-7000-8000-000000000001"))
        self.assertTrue(run.configured_scope(config, name))
        del env["COLLIE_ANALYSIS_CONFIG"]
        self.assertTrue(run.configured_scope(config, name))


if __name__ == "__main__":
    unittest.main()
