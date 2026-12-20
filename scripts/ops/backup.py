"""Quiesced logical backup for the V1 deployment."""

import fcntl
import hmac
import os
import secrets

from recovery import (BACKUP, LAYOUT, absent, binding, capture_config, canonical, config_index,
                      copy_tree, database_inventory, derive, digest, envelope, external_refs,
                      external_values, new_bytes, private_dir, private_file, publish_manifest,
                      require, sha256, timestamp, tree, validate_config_archive, vault_config,
                      verify_object_refs, write_new_json)


def external_inventory(recovery, config, key):
    refs = external_refs(config)
    values = external_values(recovery.private, refs)
    # Version files are provided by the secret manager at recovery time. Keep
    # only their immutable references and keyed digests in the backup.
    return {"references": refs, "digests": {
        org: {ref: hmac.digest(derive(key, b"external"), value.encode(), "sha256").hex()
              for ref, value in versions.items()} for org, versions in values.items()}}


def snapshot_objects(recovery, directory):
    recovery.check_buckets()
    result = {}
    for bucket in sorted(recovery.buckets):
        target = directory / BACKUP["objects"].format(bucket=bucket)
        target.mkdir(mode=0o700, parents=True)
        inventory = recovery.bucket_inventory(bucket)
        records = []
        for key, size in sorted(inventory.items()):
            content_type = recovery.object_metadata(bucket, key, size)
            relative = (target / digest(key.encode())).relative_to(directory).as_posix()
            actual, copied = recovery.get_object(bucket, key, directory / relative)
            require(copied == size, "backup-object-size-mismatch")
            records.append({"key": key, "file": relative, "sha256": actual,
                            "bytes": copied, "contentType": content_type})
        require(recovery.bucket_inventory(bucket) == inventory, "backup-objects-changed")
        result[bucket] = records
    return result


def snapshot_audit(recovery, directory):
    target = directory / "journal/audit"
    target.mkdir(mode=0o700)
    for name in ("ops.jsonl", "local.jsonl"):
        path = recovery.private.parent / "evidence" / name
        if absent(path) and name == "local.jsonl":
            continue
        with os.fdopen(private_file(path), "rb") as stream:
            fcntl.flock(stream, fcntl.LOCK_SH)
            new_bytes(target / name, stream.read())


def runtime_journals(inventory, dbs):
    # Initialization and prior recovery markers bind the original run's
    # resources. Archive them, but do not treat them as runtime journals.
    init_markers = {f"{db}-init.{stage}.json" for db in dbs for stage in ("started", "verified")}
    return {relative: info["sha256"] for relative, info in inventory["files"].items()
            if relative not in init_markers and not relative.startswith("recovery/")}


def complete(recovery, marker, directory, systems):
    journal = recovery.journal / "recovery"
    private_dir(journal, create=True)
    record = {"hold": marker, "backupManifestSha256": sha256(directory / BACKUP["manifest"]),
              "systems": systems, "volumes": recovery.local.resources["volumes"],
              "networks": recovery.local.resources["networks"], "verifiedAt": timestamp()}
    write_new_json(journal / f"{marker['backupId']}-{marker['action']}.json", record)


def backup(recovery, key, crypto):
    run = recovery.run
    require(run.state["phase"] in ("ready", "stopped", "recovery-released")
            and set(run.state["initializedDatabases"]) == set(recovery.dbs),
            "backup-requires-initialized-run")
    backup_id = secrets.token_hex(12)
    directory = run.private.parent / BACKUP["root"].format(backupId=backup_id)
    marker = recovery.block("backup", backup_id, run.run_id)
    recovery.quiesce()
    recovery.ensure_infra()
    private_dir(directory.parent, create=True)
    directory.mkdir(mode=0o700)
    (directory / "db").mkdir(mode=0o700)
    (directory / "journal").mkdir(mode=0o700)
    (directory / "config").mkdir(mode=0o700)

    systems, ledgers = {}, {}
    for db in recovery.dbs:
        systems[db] = recovery.verify_db(db)
        ledgers[db] = database_inventory(recovery, db)
        recovery.dump(db, directory / BACKUP["database"].format(db=db))

    objects = snapshot_objects(recovery, directory)
    verify_object_refs(recovery, objects)
    write_new_json(directory / "objects/index.json", objects)
    if "collie" in recovery.dbs:
        copy_tree(run.private / "data/collie/uploads", directory / BACKUP["uploads"])
        copy_tree(run.private / "runner", directory / "files/collie/runner")
    journals = copy_tree(recovery.journal, directory / "journal/run")
    write_new_json(directory / "journal/reconciliation.json", {
        "databases": ledgers, "journals": runtime_journals(journals, recovery.dbs)})
    snapshot_audit(recovery, directory)

    archive = capture_config(run.private)
    validate_config_archive(archive)
    write_new_json(directory / "config/index.json", config_index(archive))
    new_bytes(directory / "config/release-manifest.json",
              (run.release / LAYOUT["release"]["manifest"]).read_bytes())
    refs = {"references": {}, "digests": {}}
    versions = []
    if "collie" in recovery.dbs:
        config = vault_config(archive)
        recovery.verify_vault(crypto, config)
        refs = external_inventory(recovery, config, key)
        versions = sorted(config["Keys"])
    write_new_json(directory / BACKUP["externalRefs"], refs)
    metadata = {"backupId": backup_id, "source": binding(run), "requestId": run.request_id,
                "layoutVersion": LAYOUT["layoutVersion"], "capturedAt": timestamp(),
                "resources": recovery.local.resources, "systems": systems,
                "images": run.manifest["images"], "contractVersions": run.manifest["contractVersions"],
                "vaultKeyVersions": versions}
    seal_binding = {name: metadata[name] for name in ("backupId", "source", "layoutVersion")}
    new_bytes(directory / BACKUP["keys"], envelope(crypto, "seal", key, seal_binding, canonical(archive)))

    # Detect a concurrent or unauthorized writer before publishing a manifest.
    recovery.verify()
    recovery.assert_quiescent()
    for db in recovery.dbs:
        require(recovery.verify_db(db) == systems[db] and database_inventory(recovery, db) == ledgers[db],
                "backup-database-changed")
    for bucket in objects:
        require(recovery.bucket_inventory(bucket) == {obj["key"]: obj["bytes"] for obj in objects[bucket]},
                "backup-objects-changed")
        for obj in objects[bucket]:
            require(recovery.get_object(bucket, obj["key"]) == (obj["sha256"], obj["bytes"]),
                    "backup-objects-changed")
    require(tree(recovery.journal) == journals and capture_config(run.private) == archive,
            "backup-private-files-changed")
    if "collie" in recovery.dbs:
        require(tree(run.private / "data/collie/uploads") == tree(directory / BACKUP["uploads"])
                and tree(run.private / "runner") == tree(directory / "files/collie/runner")
                and external_inventory(recovery, config, key) == refs, "backup-private-files-changed")
    publish_manifest(directory, key, metadata)
    complete(recovery, marker, directory, systems)
    # v1.sh prints only this opaque identifier. The source remains held.
    return backup_id
