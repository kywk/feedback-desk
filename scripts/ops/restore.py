"""Restore only into a new local run, then hold it for receipt reconciliation."""

import base64
import json
import os
from backup import complete, external_inventory, runtime_journals
from recovery import (BACKUP, CONTENT_TYPE, HEX, OBJECT_KEY, UUID, binding, canonical,
                      checked_directory, config_index, copy_file, copy_tree, database_inventory,
                      digest, envelope, load_manifest, materialize_config,
                      new_bytes, private_file, read_bytes, read_private_json,
                      require, safe_path, sync_directory, timestamp, tree, validate_config_archive, vault_config,
                      verify_object_refs, write_new_json)


def object_index(recovery, directory, manifest):
    objects = read_private_json(directory / "objects/index.json")
    require(set(objects) == set(recovery.buckets), "backup-object-buckets-mismatch")
    expected_files = {"objects/index.json"}
    for bucket, records in objects.items():
        seen = set()
        for obj in records:
            key = obj["key"]
            relative = f"objects/{bucket}/{digest(key.encode())}"
            require(OBJECT_KEY.fullmatch(key) and all(part not in (".", "..") for part in key.split("/"))
                    and key not in seen and obj["file"] == relative
                    and CONTENT_TYPE.fullmatch(obj["contentType"]), "backup-object-key-mismatch")
            seen.add(key)
            expected_files.add(relative)
            info = manifest["inventory"]["files"][relative]
            require(obj["sha256"] == info["sha256"] and obj["bytes"] == info["bytes"],
                    "backup-object-digest-mismatch")
    require(expected_files == {name for name in manifest["inventory"]["files"] if name.startswith("objects/")},
            "backup-object-list-mismatch")
    return objects


def restore_objects(recovery, directory, objects):
    recovery.local.render("storage")
    recovery.check_buckets()
    for bucket in objects:
        require(not recovery.bucket_inventory(bucket), "restore-bucket-not-empty")
    for bucket, records in objects.items():
        service = recovery.buckets[bucket]
        for obj in records:
            path = safe_path(directory, obj["file"])
            target = f"v1/{bucket}/{obj['key']}"
            with os.fdopen(private_file(path), "rb") as stream:
                recovery.mc(service, "pipe", target, stdin=stream)
            # The pinned mc pipe ignores Content-Type even with --attr.
            # A server-side self-copy replaces metadata on this new object.
            if obj["contentType"] != "application/octet-stream":
                recovery.mc(service, "cp", "--attr", "Content-Type=" + obj["contentType"], target, target)
    verify_objects(recovery, objects)


def verify_objects(recovery, objects):
    recovery.check_buckets()
    for bucket, records in objects.items():
        require(recovery.bucket_inventory(bucket) == {obj["key"]: obj["bytes"] for obj in records},
                "restore-object-list-mismatch")
        for obj in records:
            require(recovery.get_object(bucket, obj["key"]) == (obj["sha256"], obj["bytes"])
                    and recovery.object_metadata(bucket, obj["key"], obj["bytes"]) == obj["contentType"],
                    "restore-object-digest-mismatch")
    recovery.check_bucket_principals(objects)


def restore_files(recovery, directory):
    # Preserve the original provenance separately. The restored runtime journal
    # must not inherit the source database/volume initialization markers.
    source = recovery.private / "recovery-source"
    source.mkdir(mode=0o700)
    archived = directory / "journal/run"
    copy_tree(archived, source / "journal")
    copy_tree(directory / "journal/audit", source / "audit")
    copy_file(directory / BACKUP["manifest"], source / "manifest.json", 0o600)
    copy_file(directory / "journal/reconciliation.json", source / "reconciliation.json", 0o600)
    inventory = tree(archived)
    init_files = {f"{db}-init.{stage}.json" for db in recovery.dbs for stage in ("started", "verified")}
    for relative in inventory["directories"]:
        if relative != "recovery" and not relative.startswith("recovery/"):
            safe_path(recovery.journal, relative).mkdir(mode=0o700)
    for relative, info in inventory["files"].items():
        if relative not in init_files and not relative.startswith("recovery/"):
            copy_file(safe_path(archived, relative), safe_path(recovery.journal, relative), info["mode"])
    for relative, mode in reversed(list(inventory["directories"].items())):
        if relative != "recovery" and not relative.startswith("recovery/"):
            safe_path(recovery.journal, relative).chmod(mode)
    if "collie" in recovery.dbs:
        copy_tree(directory / BACKUP["uploads"], recovery.private / "data/collie/uploads")
        copy_tree(directory / "files/collie/runner", recovery.private / "runner")


def open_config(recovery, directory, manifest, key, crypto):
    seal_binding = {name: manifest[name] for name in ("backupId", "source", "layoutVersion")}
    archive = json.loads(envelope(crypto, "open", key, seal_binding, read_bytes(directory / BACKUP["keys"])))
    validate_config_archive(archive)
    require(config_index(archive) == read_private_json(directory / "config/index.json"), "backup-config-mismatch")
    original = json.loads(base64.b64decode(archive["deployment"]["files"]["state.json"]["data"], validate=True))
    require(all(original[name] == value for name, value in manifest["source"].items())
            and original["resources"] == manifest["resources"], "backup-config-identity-mismatch")
    config = None
    refs = read_private_json(directory / BACKUP["externalRefs"])
    if "collie" in recovery.dbs:
        config = vault_config(archive)
        require(sorted(config["Keys"]) == manifest["vaultKeyVersions"]
                and external_inventory(recovery, config, key) == refs, "external-version-mismatch")
    else:
        require(refs == {"references": {}, "digests": {}} and not manifest["vaultKeyVersions"],
                "backup-external-reference-mismatch")
    return archive, config


def restore(recovery, directory, key, crypto):
    run = recovery.run
    manifest, manifest_digest = load_manifest(directory, key, run)
    recovery.require_new(manifest)
    objects = object_index(recovery, directory, manifest)
    archive, config = open_config(recovery, directory, manifest, key, crypto)
    before = read_private_json(directory / "journal/reconciliation.json")
    require(set(before["databases"]) == set(recovery.dbs), "backup-database-list-mismatch")
    source_journal = tree(directory / "journal/run")
    require(before["journals"] == runtime_journals(source_journal, recovery.dbs),
            "backup-journal-mismatch")
    # All read-only identity and digest checks precede the first destination write.
    marker = recovery.block("restore", manifest["backupId"], manifest["source"]["runId"])
    recovery.ensure_infra()
    systems = {}
    for db in recovery.dbs:
        systems[db] = recovery.restore_db(db, directory / BACKUP["database"].format(db=db),
                                         manifest["systems"][db])
        require(database_inventory(recovery, db) == before["databases"][db], "restore-ledger-mismatch")

    restore_objects(recovery, directory, objects)
    restore_files(recovery, directory)
    verify_object_refs(recovery, objects)
    require(runtime_journals(tree(recovery.journal), recovery.dbs) == before["journals"],
            "restore-journal-mismatch")
    # Keep old route credentials and settings in a private staging directory.
    # The new run's generated DB roles, root S3 credentials, CA and endpoints
    # remain independent. Only the data-bound Vault config is activated.
    materialize_config(archive, recovery.private / "recovered-config")
    if config is not None:
        path = recovery.private / "config/collie-vault.json"
        os.close(private_file(path))
        staged = path.with_name("collie-vault.restored.json")
        new_bytes(staged, canonical(config) + b"\n")
        os.replace(staged, path)
        sync_directory(path.parent)
        recovery.verify_vault(crypto, config)
    recovery.verify()
    recovery.assert_quiescent()
    _, final_digest = load_manifest(directory, key, run)
    require(final_digest == manifest_digest, "backup-manifest-changed")
    complete(recovery, marker, directory, systems)
    # No automatic restart or delivery is permitted by restore.
    return manifest["backupId"]


def flat_ledger(inventory):
    result = {}
    for db, tables in inventory.items():
        for table, rows in tables["ledgers"].items():
            for row in rows:
                identifier = f"{db}/{table}/{row['id']}"
                require(identifier not in result and UUID.fullmatch(row["id"]), "recovery-ledger-identity")
                result[identifier] = row
    return result


def current_review(recovery, action, directory, key, crypto):
    manifest, manifest_digest = load_manifest(directory, key, recovery.run)
    marker = read_private_json(recovery.hold)
    require(all(marker[name] == value for name, value in binding(recovery.run).items())
            and marker["action"] == action and marker["backupId"] == manifest["backupId"]
            and marker["sourceRunId"] == manifest["source"]["runId"],
            "recovery-hold-mismatch")
    record = read_private_json(recovery.journal / "recovery" / f"{marker['backupId']}-{action}.json")
    require(record["hold"] == marker and record["backupManifestSha256"] == manifest_digest
            and record["volumes"] == recovery.local.resources["volumes"]
            and record["networks"] == recovery.local.resources["networks"], "recovery-completion-mismatch")
    recovery.assert_quiescent()
    recovery.ensure_infra()
    current = {}
    for db in recovery.dbs:
        require(recovery.verify_db(db) == record["systems"][db], "recovery-system-identity")
        current[db] = database_inventory(recovery, db)
    objects = object_index(recovery, directory, manifest)
    verify_objects(recovery, objects)
    verify_object_refs(recovery, objects)
    if "collie" in recovery.dbs:
        config = read_private_json(recovery.private / "config/collie-vault.json")
        _, backup_config = open_config(recovery, directory, manifest, key, crypto)
        require(config["MAC"] == backup_config["MAC"]
                and all(config["Keys"].get(name) == value for name, value in backup_config["Keys"].items()),
                "vault-key-history-mismatch")
        recovery.verify_vault(crypto, config)
    before = read_private_json(directory / "journal/reconciliation.json")
    return marker, manifest_digest, before, {
        "databases": current, "journals": runtime_journals(tree(recovery.journal), recovery.dbs)}


def evidence(directory, reference):
    require(isinstance(reference, str) and HEX.fullmatch(reference), "invalid-reconciliation-evidence")
    path = directory / reference
    require(digest(read_bytes(path)) == reference, "reconciliation-evidence-mismatch")


def check_proof(old, new, proof, evidence_dir):
    before, after = flat_ledger(old["databases"]), flat_ledger(new["databases"])
    items = proof["items"]
    required = set()
    for identifier, previous in before.items():
        current = after.get(identifier)
        require(current is not None and current["identity"] == previous["identity"],
                "reconciliation-ledger-identity")
        if previous["terminal"]:
            require(current["fingerprint"] == previous["fingerprint"], "terminal-receipt-changed")
        else:
            required.add(identifier)
    required.update(set(after) - set(before))
    require(set(items) == required, "reconciliation-items-incomplete")
    for identifier in sorted(required):
        previous, current, item = before.get(identifier), after[identifier], items[identifier]
        require(set(item) == {"before", "after", "outcome", "evidenceSha256"}
                and item["before"] == (previous["fingerprint"] if previous else None)
                and item["after"] == current["fingerprint"], "reconciliation-proof-mismatch")
        if item["outcome"] == "never-dispatched":
            require(previous is not None and previous["unstarted"] and current["unstarted"]
                    and current["fingerprint"] == previous["fingerprint"], "operation-may-have-dispatched")
        else:
            require(item["outcome"] == "terminal" and current["terminal"], "operation-still-unresolved")
        evidence(evidence_dir, item["evidenceSha256"])
    journals = proof["journals"]
    required_journals = old["journals"].keys() | new["journals"].keys()
    require(set(journals) == required_journals, "reconciliation-journals-incomplete")
    for relative, item in journals.items():
        require(set(item) == {"before", "after", "outcome", "evidenceSha256"}
                and item["before"] == old["journals"].get(relative)
                and item["after"] == new["journals"].get(relative)
                and item["outcome"] == "reconciled", "reconciliation-journal-mismatch")
        evidence(evidence_dir, item["evidenceSha256"])


def review(recovery, action, directory, key, crypto):
    marker, manifest_digest, before, after = current_review(recovery, action, directory, key, crypto)
    result = {"runId": recovery.run.run_id, "backupId": marker["backupId"],
              "backupManifestSha256": manifest_digest, "before": before, "after": after}
    name = f"{recovery.run.request_id}-review.json"
    write_new_json(recovery.journal / "recovery" / name, result)
    return name


def resume(recovery, action, directory, proof_path, key, crypto):
    marker, manifest_digest, before, after = current_review(recovery, action, directory, key, crypto)
    proof = json.loads(read_bytes(proof_path))
    require(set(proof) == {"runId", "backupId", "backupManifestSha256", "sourceFenced",
                           "postBackupReconciled", "isolatedConfig", "fenceEvidenceSha256", "items", "journals"}
            and proof["runId"] == recovery.run.run_id and proof["backupId"] == marker["backupId"]
            and proof["backupManifestSha256"] == manifest_digest and proof["sourceFenced"] is True
            and proof["postBackupReconciled"] is True and proof["isolatedConfig"] is True,
            "reconciliation-approval-mismatch")
    evidence_dir = proof_path.parent / "evidence"
    checked_directory(evidence_dir)
    evidence(evidence_dir, proof["fenceEvidenceSha256"])
    check_proof(before, after, proof, evidence_dir)
    recovery.assert_quiescent()
    recovery.verify()
    record = {"hold": marker, "proofSha256": digest(canonical(proof)),
              "backupManifestSha256": manifest_digest, "reviewSha256": digest(canonical(after)),
              "operatorId": f"uid:{os.getuid()}", "releasedAt": timestamp()}
    journal = recovery.journal / "recovery"
    write_new_json(journal / f"{recovery.run.request_id}-reconciled.json", record)
    # Preserve the exact proof and hold before considering release. The main
    # entrypoint performs the actual gate removal only after fsyncing its audit.
    write_new_json(journal / f"{recovery.run.request_id}-proof.json", proof)
    saved_evidence = journal / f"{recovery.run.request_id}-evidence"
    saved_evidence.mkdir(mode=0o700)
    references = {proof["fenceEvidenceSha256"]}
    references.update(item["evidenceSha256"] for section in ("items", "journals")
                      for item in proof[section].values())
    for reference in sorted(references):
        data = read_bytes(evidence_dir / reference)
        require(digest(data) == reference, "reconciliation-evidence-mismatch")
        new_bytes(saved_evidence / reference, data)
    recovery.local.phase("recovery-released")

    def release():
        require(read_private_json(recovery.hold) == marker, "recovery-hold-changed")
        sync_directory(saved_evidence)
        sync_directory(journal)
        recovery.hold.unlink()
        try:
            sync_directory(recovery.private)
        except OSError:
            write_new_json(recovery.hold, marker)
            raise

    recovery.run.after_audit = release
    return marker["backupId"]
