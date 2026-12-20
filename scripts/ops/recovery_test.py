"""Focused offline recovery checks. Every file belongs to a new temporary tree."""

import copy
import fcntl
import hmac
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
from contextlib import redirect_stderr, redirect_stdout

sys.path.insert(0, str(Path(__file__).resolve().parent))
sys.dont_write_bytecode = True
import v1
import recovery as r
from restore import check_proof, restore_objects


class PrivateTest(unittest.TestCase):
    def setUp(self):
        os.umask(0o077)
        self.temp = tempfile.TemporaryDirectory(prefix="v1-recovery-check-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()

    def test_manifest_authentication_and_files(self):
        run_id = "1" * 24
        project = r.LOCAL["project"].format(runId=run_id)
        release = b'{"synthetic":true}\n'
        source = {"runId": run_id, "project": project, "scenario": "all",
                  "sha": "a" * 40, "platform": "linux/arm64",
                  "manifestSha256": r.digest(release), "ownerUid": os.getuid()}
        labels = {r.LOCAL["ownerLabel"]: run_id}
        resources = {"labels": labels, "volumes": {}, "networks": {}, "containers": {}}
        systems = {}
        for name in ("db", "config", "objects", "journal/run"):
            (self.root / name).mkdir(parents=True)
        for db, spec in r.DATABASES.items():
            volume = project + "_" + spec["volume"]
            network = db + "-data"
            systems[db] = str(len(systems) + 10)
            resources["volumes"][spec["volume"]] = {"name": volume, "createdAt": "synthetic", "labels": labels}
            resources["networks"][network] = {"name": project + "_" + network, "id": r.digest(network.encode()), "labels": labels}
            marker = {"runId": run_id, "sha": source["sha"], "manifestSha256": source["manifestSha256"],
                      "db": db, "volume": volume, "volumeCreatedAt": "synthetic",
                      "networkId": resources["networks"][network]["id"], "systemIdentifier": systems[db]}
            for stage in ("started", "verified"):
                r.write_new_json(self.root / "journal/run" / f"{db}-init.{stage}.json", marker)
            r.new_bytes(self.root / f"db/{db}.dump", b"synthetic dump")
        for name in ("keys.enc", "external-refs.json", "objects/index.json", "config/index.json",
                     "journal/reconciliation.json"):
            r.new_bytes(self.root / name, b"synthetic")
        r.new_bytes(self.root / "config/release-manifest.json", release)
        run = SimpleNamespace(state=dict(source), manifest={"images": {}, "contractVersions": {}})
        metadata = {"source": source, "backupId": "2" * 24, "layoutVersion": r.LAYOUT["layoutVersion"],
                    "resources": resources, "systems": systems, **run.manifest}
        key = os.urandom(32)
        r.publish_manifest(self.root, key, metadata)
        r.load_manifest(self.root, key, run)
        with self.assertRaises(v1.Refused):
            r.load_manifest(self.root, os.urandom(32), run)
        run.state["sha"] = "b" * 40
        with self.assertRaises(v1.Refused):
            r.load_manifest(self.root, key, run)
        run.state["sha"] = source["sha"]
        (self.root / "db/collie.dump").write_bytes(b"changed")
        with self.assertRaises(v1.Refused):
            r.load_manifest(self.root, key, run)

    def test_links_and_gate(self):
        for name in ("../escape", ".", "x/../../escape", "/absolute"):
            with self.assertRaises(v1.Refused):
                r.safe_path(self.root, name)
        self.assertFalse(v1.recovery_held(self.root))
        (self.root / r.HOLD).symlink_to(self.root / "missing")
        self.assertTrue(v1.recovery_held(self.root))
        with self.assertRaises(v1.Refused):
            r.tree(self.root)

    def test_existing_target_refused_before_volume_probe(self):
        resources = {"volumes": {}, "networks": {}, "containers": {"collie-db": {"id": "old"}}}
        recovery = r.RecoveryRun.__new__(r.RecoveryRun)
        recovery.private = self.root
        recovery.hold = self.root / r.HOLD
        recovery.journal = self.root / "journal"
        recovery.journal.mkdir()
        recovery.run = SimpleNamespace(run_id="1" * 24, state={
            "phase": "new", "initializedDatabases": [], "endpoints": {}})
        recovery.local = SimpleNamespace(resources=resources)
        with self.assertRaises(v1.Refused):
            recovery.require_new({"source": {"runId": "2" * 24}})

    def test_mc_private_config_and_stream(self):
        probe = self.root / "mc"
        probe.write_text("""#!/bin/sh
set -eu
test "$MC_HOST_v1" = "$EXPECTED"
test -z "${MINIO_ROOT_PASSWORD-}${MINIO_ROOT_USER-}"
test -d "$MC_CONFIG_DIR"
echo "$MC_CONFIG_DIR"
touch "$MC_CONFIG_DIR/config.json"
cat
exit "$STATUS"
""")
        probe.chmod(0o700)
        paths = set()
        for principal, status in (("", 0), ("bucket", 9)):
            env = dict(PATH=f"{self.root}:{os.defpath}", MC_CONFIG_DIR="/tmp/mc",
                       MINIO_ROOT_USER="admin", MINIO_ROOT_PASSWORD="fixture",
                       MC_HOST_v1="admin-alias", STATUS=str(status),
                       EXPECTED="https://bucket:fixture@storage:9000" if principal else "admin-alias")
            payload = b"binary\x00\n"
            result = subprocess.run(["/bin/sh", "-ec", r.MC_SCRIPT, "sh", principal, "storage", "pipe"],
                                    env=env, input=(b"fixture\n" if principal else b"") + payload,
                                    capture_output=True)
            self.assertEqual(result.returncode, status)
            path, data = result.stdout.split(b"\n", 1)
            self.assertEqual(data, payload)
            self.assertTrue(path.startswith(b"/tmp/v1-mc."))
            self.assertFalse(os.path.exists(path))
            paths.add(path)
        self.assertEqual(len(paths), 2)

    def test_restore_content_type_after_pipe(self):
        client = Mock(buckets={"bucket": "storage"})
        client.bucket_inventory.return_value = {}
        r.new_bytes(self.root / "payload", b"fixture")
        objects = {"bucket": [{"key": "sample", "file": "payload", "contentType": "text/plain"}]}
        with patch("restore.verify_objects") as verify:
            restore_objects(client, self.root, objects)
        target = "v1/bucket/sample"
        self.assertEqual(client.mc.call_args_list[0].args, ("storage", "pipe", target))
        client.mc.assert_called_with("storage", "cp", "--attr", "Content-Type=text/plain", target, target)
        verify.assert_called_once_with(client, objects)

    def test_storage_denial_is_not_missing_object(self):
        result = SimpleNamespace(returncode=1, stderr=b"", stdout=r.canonical({
            "status": "error", "error": {"cause": {"message": "Insufficient permissions to access this path fixture"}}}))
        self.assertTrue(r.storage_access_denied(result))
        result.stdout = r.canonical({"status": "error", "error": {"cause": {"message": "Object does not exist"}}})
        self.assertFalse(r.storage_access_denied(result))
        result.returncode = 0
        self.assertFalse(r.storage_access_denied(result))

    def test_reconciliation_gates(self):
        evidence = b"synthetic read-only lookup proof"
        reference = r.digest(evidence)
        r.new_bytes(self.root / reference, evidence)
        row_id = "01900000-0000-7000-8000-000000000016"
        item_id = "collie/operation_receipts/" + row_id
        old_row = {"id": row_id, "identity": "a" * 64, "fingerprint": "b" * 64, "terminal": False,
                   "unstarted": False, "state": "reconciling", "lease": 1}
        old = {"databases": {"collie": {"ledgers": {"operation_receipts": [old_row]}}}, "journals": {}}
        after = copy.deepcopy(old)
        current = after["databases"]["collie"]["ledgers"]["operation_receipts"][0]
        proof = {"items": {item_id: {"before": old_row["fingerprint"], "after": current["fingerprint"],
                                    "outcome": "terminal", "evidenceSha256": reference}}, "journals": {}}
        with self.assertRaises(v1.Refused):
            check_proof(old, after, proof, self.root)
        proof["items"][item_id]["outcome"] = "never-dispatched"
        with self.assertRaises(v1.Refused):
            check_proof(old, after, proof, self.root)
        current.update(state="recorded", terminal=True, fingerprint="c" * 64)
        proof["items"][item_id].update(outcome="terminal", after=current["fingerprint"])
        check_proof(old, after, proof, self.root)
        current["identity"] = "d" * 64
        with self.assertRaises(v1.Refused):
            check_proof(old, after, proof, self.root)

    def test_audit_and_lock_order(self):
        run_id = "1" * 24
        run_root = self.root / r.LOCAL["root"].format(runId=run_id)
        private = run_root / "private"
        private.mkdir(parents=True)
        fake = SimpleNamespace(private=private)
        audit_file = run_root / r.LOCAL["paths"]["audit"]

        def assert_locked(name):
            fd = v1.private_file(private / name, os.O_RDONLY)
            try:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            finally:
                os.close(fd)

        def execute(run, _args):
            assert_locked("local.lock")
            assert_locked("ops.lock")
            r.write_new_json(private / r.HOLD, {"synthetic": True})
            def after_audit():
                assert_locked("local.lock")
                assert_locked("ops.lock")
                events = [json.loads(line) for line in audit_file.read_text().splitlines()]
                self.assertEqual([event["result"] for event in events], ["started", "success"])
                (private / r.HOLD).unlink()
            run.after_audit = after_audit

        cwd = Path.cwd()
        try:
            os.chdir(self.root)
            with patch.object(v1, "ROOT", self.root), patch.object(v1, "Run", return_value=fake), \
                    patch.object(v1, "execute", side_effect=execute), redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
                self.assertEqual(v1.main(["restore", run_id, "synthetic-backup"]), 0)
            self.assertFalse(v1.recovery_held(private))
        finally:
            os.chdir(cwd)

    def test_crypto_and_historical_vault(self):
        with r.crypto_helper() as crypto:
            key = os.urandom(32)
            binding = {"runId": "synthetic", "backupId": "synthetic"}
            encrypted = r.envelope(crypto, "seal", key, binding, b"synthetic configuration")
            self.assertEqual(r.envelope(crypto, "open", key, binding, encrypted), b"synthetic configuration")
            with self.assertRaises(v1.Refused):
                r.envelope(crypto, "open", key, {"runId": "wrong"}, encrypted)
            with self.assertRaises(v1.Refused):
                r.envelope(crypto, "open", key, binding, encrypted[:-1] + bytes([encrypted[-1] ^ 1]))
            old_key, new_key, mac, dek = (os.urandom(32) for _ in range(4))
            org, secret, version = "org-fixture", "secret-fixture", "version-fixture"
            aad = f"{org}/{secret}/builtin/{version}".encode()
            def seal(key_bytes, value):
                return r.encode(crypto("seal", {"Key": r.encode(key_bytes), "AAD": r.encode(aad), "Data": r.encode(value)}))
            blob = r.canonical({"Master": "v1", "Wrapped": seal(old_key, dek), "Data": seal(dek, b"synthetic value")})
            external = b"synthetic external version"
            ref = "fixture/v1"
            ref_mac = hmac.digest(mac, r.canonical(["external", f"{org}/{secret}/external/v2", ref, r.encode(external)]) + b"\n", "sha256")
            data = {"Config": {"MAC": r.encode(mac), "Keys": {"v1": r.encode(old_key), "v2": r.encode(new_key)},
                               "External": {org: {ref: "/run/v1/vault-external/fixture/v1"}}}, "Master": "v2",
                    "External": {org: {ref: r.encode(external)}}, "Records": [
                        {"Organization": org, "ID": secret, "Provider": "builtin", "Version": version,
                         "Ciphertext": r.encode(blob), "Reference": None},
                        {"Organization": org, "ID": secret, "Provider": "external", "Version": "v2",
                         "Ciphertext": None, "Reference": json.dumps({"Ref": ref, "MAC": r.encode(ref_mac)})}]}
            self.assertEqual(crypto("verify-vault", data), b"")
            changed = copy.deepcopy(data)
            changed["Config"]["Keys"]["v1"] = r.encode(os.urandom(32))
            with self.assertRaises(v1.Refused):
                crypto("verify-vault", changed)
            changed = copy.deepcopy(data)
            changed["External"][org][ref] = r.encode(b"changed version")
            with self.assertRaises(v1.Refused):
                crypto("verify-vault", changed)


if __name__ == "__main__":
    unittest.main()
