"""Shared implementation for the audited V1 backup/restore entrypoints."""

import base64
from contextlib import contextmanager
import hashlib
import hmac
import importlib.util
import json
import os
from pathlib import Path, PurePosixPath
import re
import secrets
import shutil
import stat
import subprocess
import sys
import tempfile

from v1 import (DATABASES, HERE, LAYOUT, LOCAL, ROOT, UID, Refused, private_dir,
                private_file, read_private_json, require, sha256, timestamp,
                write_new_json)


FORMAT = 1
BACKUP = LAYOUT["ops"]["backup"]
HOLD = "recovery-hold.json"
HEX = re.compile(r"[0-9a-f]{64}")
UUID = re.compile(r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}")
OBJECT_KEY = re.compile(r"[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*")
CONTENT_TYPE = re.compile(r"[A-Za-z0-9!#$&^_.+/-]+")
LOCAL_SPEC = importlib.util.spec_from_file_location("v1_local", ROOT / "scripts/release/local.py")
local = importlib.util.module_from_spec(LOCAL_SPEC)
LOCAL_SPEC.loader.exec_module(local)


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=True).encode()


def digest(value):
    return hashlib.sha256(value).hexdigest()


def encode(value):
    return base64.b64encode(value).decode()


def absent(path):
    try:
        path.lstat()
    except FileNotFoundError:
        return True
    return False


def checked_directory(path):
    private_dir(path)
    require(path.resolve(strict=True) == path, "linked-recovery-directory")


def read_bytes(path):
    require(path.resolve(strict=True) == path, "linked-recovery-file")
    with os.fdopen(private_file(path), "rb") as stream:
        return stream.read()


def new_bytes(path, data, mode=0o600):
    with os.fdopen(private_file(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL), "wb") as stream:
        stream.write(data)
        stream.flush()
        os.fchmod(stream.fileno(), mode)
        os.fsync(stream.fileno())


def sync_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def safe_path(root, relative):
    require(isinstance(relative, str) and relative and "\\" not in relative
            and "\0" not in relative, "invalid-recovery-path")
    path = PurePosixPath(relative)
    require(path.parts and not path.is_absolute() and str(path) == relative
            and all(part not in (".", "..") for part in path.parts), "invalid-recovery-path")
    return root.joinpath(*path.parts)


def tree(root, *, skip=()):
    """Inventory only private ordinary files and directories, never follow links."""
    checked_directory(root)
    files, directories = {}, {}

    def visit(directory):
        for path in sorted(directory.iterdir()):
            relative = path.relative_to(root).as_posix()
            if relative in skip:
                checked_directory(path)
                continue
            info = path.lstat()
            require(info.st_uid == UID and not stat.S_IMODE(info.st_mode) & ~0o700,
                    "unsafe-recovery-tree")
            if stat.S_ISDIR(info.st_mode):
                checked_directory(path)
                directories[relative] = stat.S_IMODE(info.st_mode)
                visit(path)
            else:
                require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1,
                        "unsafe-recovery-tree")
                require(path.resolve(strict=True) == path, "linked-recovery-file")
                files[relative] = {"sha256": sha256(path), "bytes": info.st_size,
                                   "mode": stat.S_IMODE(info.st_mode)}

    visit(root)
    return {"files": files, "directories": directories}


def copy_file(source, destination, mode):
    with os.fdopen(private_file(source), "rb") as src:
        with os.fdopen(private_file(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL), "wb") as dst:
            shutil.copyfileobj(src, dst, 1024 * 1024)
            dst.flush()
            os.fsync(dst.fileno())
            os.fchmod(dst.fileno(), mode)


def copy_tree(source, destination, *, skip=()):
    inventory = tree(source, skip=skip)
    if absent(destination):
        destination.mkdir(mode=0o700, parents=True)
    checked_directory(destination)
    for relative in inventory["directories"]:
        safe_path(destination, relative).mkdir(mode=0o700, exist_ok=False)
    for relative, info in inventory["files"].items():
        copy_file(safe_path(source, relative), safe_path(destination, relative), info["mode"])
    for relative, mode in reversed(list(inventory["directories"].items())):
        safe_path(destination, relative).chmod(mode)
    require(tree(destination) == inventory, "recovery-copy-mismatch")
    return inventory


def custody_key():
    info = os.fstat(sys.stdin.fileno())
    require((stat.S_ISREG(info.st_mode) and info.st_uid == UID and not info.st_mode & 0o077)
            or stat.S_ISFIFO(info.st_mode), "private-custody-key-required", status=2)
    raw = sys.stdin.buffer.read(66).removesuffix(b"\n")
    require(re.fullmatch(rb"[0-9a-f]{64}", raw) is not None, "invalid-custody-key", status=2)
    return bytes.fromhex(raw.decode())


def derive(key, label):
    return hmac.digest(key, b"airedale/v1/recovery/" + label, "sha256")


@contextmanager
def crypto_helper():
    # Use only the installed Go standard library. No module/toolchain downloads
    # and no user Go settings or persistent build cache.
    with tempfile.TemporaryDirectory(prefix="v1-recovery-crypto-") as tmp:
        env = {"PATH": os.environ.get("PATH", os.defpath), "HOME": str(Path.home()),
               "GOENV": "off", "GO111MODULE": "off", "GOWORK": "off", "GOTOOLCHAIN": "local",
               "GOPROXY": "off", "GOSUMDB": "off", "GOTELEMETRY": "off", "CGO_ENABLED": "0",
               "GOCACHE": tmp + "/cache", "GOMODCACHE": tmp + "/modules", "TMPDIR": tmp}
        helper = Path(tmp) / "crypto"
        try:
            result = subprocess.run(["go", "build", "-trimpath", "-o", str(helper),
                                     str(HERE / "recovery_crypto.go")], env=env,
                                    stdin=subprocess.DEVNULL, capture_output=True, timeout=300)
        except (OSError, subprocess.TimeoutExpired):
            raise Refused("recovery-crypto-unavailable", "failed") from None
        require(result.returncode == 0, "recovery-crypto-build-failed")

        def call(action, data):
            try:
                result = subprocess.run([str(helper), action], input=canonical(data),
                                        capture_output=True, timeout=180)
            except (OSError, subprocess.TimeoutExpired):
                raise Refused("recovery-crypto-failed", "failed") from None
            require(result.returncode == 0, "recovery-crypto-check-failed")
            return result.stdout

        yield call


def envelope(crypto, action, key, binding, data):
    return crypto(action, {"Key": encode(derive(key, b"keys")), "AAD": encode(canonical(binding)),
                           "Data": encode(data)})


def binding(run):
    return {key: run.state[key] for key in ("runId", "project", "scenario", "sha", "platform",
                                           "manifestSha256", "ownerUid")}


def publish_manifest(directory, key, metadata):
    manifest = dict(metadata, format=FORMAT, complete=True, inventory=tree(directory))
    manifest["hmacSha256"] = hmac.digest(derive(key, b"manifest"), canonical(manifest), "sha256").hex()
    new_bytes(directory / BACKUP["manifest"], canonical(manifest) + b"\n")
    sync_directory(directory)
    return manifest


def load_manifest(directory, key, run):
    checked_directory(directory)
    raw = read_bytes(directory / BACKUP["manifest"])
    manifest = json.loads(raw)
    require(raw == canonical(manifest) + b"\n", "backup-manifest-encoding")
    mac = manifest.pop("hmacSha256", "")
    require(isinstance(mac, str) and hmac.compare_digest(
        mac, hmac.digest(derive(key, b"manifest"), canonical(manifest), "sha256").hex()),
        "backup-authentication-failed")
    require(manifest["format"] == FORMAT and manifest["complete"] is True
            and manifest["layoutVersion"] == LAYOUT["layoutVersion"]
            and re.fullmatch(LOCAL["runIdPattern"], manifest["backupId"]),
            "backup-format-mismatch")
    source = manifest["source"]
    require(re.fullmatch(LOCAL["runIdPattern"], source["runId"])
            and source["project"] == LOCAL["project"].format(runId=source["runId"])
            and type(source["ownerUid"]) is int, "backup-source-identity")
    for field in ("scenario", "sha", "platform", "manifestSha256"):
        require(source[field] == run.state[field], "backup-release-mismatch")
    require(manifest["images"] == run.manifest["images"]
            and manifest["contractVersions"] == run.manifest["contractVersions"],
            "backup-release-mismatch")
    inventory = tree(directory)
    del inventory["files"][BACKUP["manifest"]]
    require(inventory == manifest["inventory"], "backup-inventory-mismatch")
    dbs = LAYOUT["scenarios"][source["scenario"]]["databases"]
    require(set(manifest["systems"]) == set(dbs), "backup-system-identity")
    resources = manifest["resources"]
    labels = {LOCAL["ownerLabel"]: source["runId"]}
    require(resources["labels"] == labels, "backup-source-identity")
    for kind in ("volumes", "networks"):
        for logical, record in resources[kind].items():
            singular = kind.removesuffix("s")
            expected = LOCAL[f"{singular}Name"].format(project=source["project"], **{singular: logical})
            require(record["name"] == expected and record["labels"] == labels, "backup-source-resource-identity")
    for db in dbs:
        require(BACKUP["database"].format(db=db) in inventory["files"], "backup-database-missing")
        system = manifest["systems"][db]
        require(isinstance(system, str) and system.isdecimal(), "backup-system-identity")
        volume = resources["volumes"][DATABASES[db]["volume"]]
        network = resources["networks"][f"{db}-data"]
        marker = {"runId": source["runId"], "sha": source["sha"], "manifestSha256": source["manifestSha256"],
                  "db": db, "volume": volume["name"], "volumeCreatedAt": volume["createdAt"],
                  "networkId": network["id"], "systemIdentifier": system}
        for stage in ("started", "verified"):
            require(read_private_json(directory / "journal/run" / f"{db}-init.{stage}.json") == marker,
                    "backup-init-identity-mismatch")
    for required in (BACKUP["keys"], BACKUP["externalRefs"], "config/index.json",
                     "config/release-manifest.json", "objects/index.json", "journal/reconciliation.json"):
        require(required in inventory["files"], "backup-component-missing")
    require(inventory["files"]["config/release-manifest.json"]["sha256"] == source["manifestSha256"],
            "backup-release-manifest-mismatch")
    manifest["hmacSha256"] = mac
    return manifest, digest(raw)


def capture_config(private):
    # Some route/config fields are credentials. Encrypt the entire set rather
    # than guessing which JSON or env values are safe to export.
    archive = {}
    for name in ("config", "env", "secrets", "tls"):
        directory = private / name
        skip = ("vault-external",) if name == "config" and not absent(directory / "vault-external") else ()
        inventory = tree(directory, skip=skip)
        archive[name] = {"directories": inventory["directories"], "files": {
            relative: {"mode": info["mode"], "data": encode(read_bytes(safe_path(directory, relative)))}
            for relative, info in inventory["files"].items()}}
    # Preserve the original generated deployment inputs inside the sealed
    # envelope, including the run-bound compose model.
    archive["deployment"] = {"directories": {}, "files": {
        name: {"mode": 0o600, "data": encode(read_bytes(private / name))}
        for name in ("compose.yaml", "state.json")}}
    return archive


def config_index(archive):
    return {name: {"files": sorted(group["files"]), "directories": sorted(group["directories"])}
            for name, group in archive.items()}


def validate_config_archive(archive):
    require(set(archive) == {"config", "env", "secrets", "tls", "deployment"}, "backup-config-mismatch")
    for group in archive.values():
        directories, files = group["directories"], group["files"]
        require(not directories.keys() & files.keys(), "backup-config-path-conflict")
        for relative in directories.keys() | files.keys():
            safe_path(Path("/"), relative)
            parent = str(PurePosixPath(relative).parent)
            require(parent == "." or parent in directories, "backup-config-parent-missing")
            mode = directories[relative] if relative in directories else files[relative]["mode"]
            require(type(mode) is int and 0 < mode <= 0o700 and not mode & ~0o700, "invalid-private-mode")
            if relative in files:
                base64.b64decode(files[relative]["data"], validate=True)
    require(not any(name == "vault-external" or name.startswith("vault-external/")
                    for kind in ("files", "directories") for name in archive["config"][kind]),
            "external-secret-in-backup")


def materialize_config(archive, directory):
    directory.mkdir(mode=0o700)
    # Old infrastructure credentials, TLS private keys and generated envs
    # stay sealed. Only business configuration is staged for controlled rebind.
    group = archive["config"]
    root = directory / "config"
    root.mkdir(mode=0o700)
    for relative, mode in sorted(group["directories"].items()):
        require(type(mode) is int and not mode & ~0o700, "invalid-private-mode")
        safe_path(root, relative).mkdir(mode=0o700)
    for relative, item in group["files"].items():
        if relative == "collie-vault.json":
            continue
        mode = item["mode"]
        require(type(mode) is int and not mode & ~0o700, "invalid-private-mode")
        new_bytes(safe_path(root, relative), base64.b64decode(item["data"], validate=True), mode)
    for relative, mode in reversed(sorted(group["directories"].items())):
        safe_path(root, relative).chmod(mode)
    # Renderer preserves only scoped fields. Recover those for review without
    # copying source DB URLs, root passwords, TLS paths or published origins.
    renderer_spec = importlib.util.spec_from_file_location("v1_renderer", ROOT / "deploy/v1/render.py")
    renderer = importlib.util.module_from_spec(renderer_spec)
    renderer_spec.loader.exec_module(renderer)
    scoped = directory / "env"
    scoped.mkdir(mode=0o700)
    for name in ("collie-management", "collie-worker", "collie-native", "collie-repair"):
        item = archive["env"]["files"].get(name + ".env")
        if item is None:
            continue
        lines = base64.b64decode(item["data"], validate=True).decode().splitlines()
        retained = [line for line in lines if line.partition("=")[0] in renderer.SCOPE_FIELDS]
        new_bytes(scoped / (name + ".env"), ("\n".join(retained) + "\n").encode())


def vault_config(archive):
    item = archive["config"]["files"]["collie-vault.json"]
    return json.loads(base64.b64decode(item["data"], validate=True))


def external_refs(config):
    refs = config.get("External") or {}
    for organization, versions in refs.items():
        require(UUID.fullmatch(organization) and isinstance(versions, dict), "invalid-external-reference")
        for ref, path in versions.items():
            require(re.fullmatch(r"[A-Za-z0-9_./:-]+", ref)
                    and path.startswith("/run/v1/vault-external/"), "invalid-external-reference")
            safe_path(Path("/run/v1/vault-external"), path.removeprefix("/run/v1/vault-external/"))
    return refs


def external_values(private, refs):
    root = private / "config/vault-external"
    checked_directory(root)
    result = {}
    for organization, versions in refs.items():
        result[organization] = {}
        for ref, path in versions.items():
            file = safe_path(root, path.removeprefix("/run/v1/vault-external/"))
            require(file.resolve(strict=True) == file, "linked-external-version")
            with os.fdopen(private_file(file), "rb") as stream:
                value = stream.read(1024 * 1024 + 1)
            require(0 < len(value) <= 1024 * 1024, "invalid-external-version")
            result[organization][ref] = encode(value)
    return result


# The container's /tmp/mc belongs to the root healthcheck. Keep the client
# unprivileged and isolate even concurrent invocations under the same UID.
MC_SCRIPT = """
umask 077
MC_CONFIG_DIR=$(mktemp -d /tmp/v1-mc.XXXXXXXXXX)
export MC_CONFIG_DIR
trap 'rm -rf -- "$MC_CONFIG_DIR"' EXIT
unset MINIO_ROOT_USER MINIO_ROOT_PASSWORD
if [ -n "$1" ]; then
    IFS= read -r secret
    export MC_HOST_v1="https://$1:$secret@$2:9000"
fi
shift 2
mc --quiet --no-color "$@"
"""


def storage_access_denied(result):
    if result.returncode == 0:
        return False
    try:
        for line in (result.stdout + result.stderr).splitlines():
            row = json.loads(line)
            cause = row.get("error", {}).get("cause", {})
            message = cause.get("message", "").lower()
            if row.get("status") == "error" and (
                message == "access denied" or message == "access denied."
                or message.startswith("insufficient permissions to access this path ")
                or cause.get("error", {}).get("Code") == "AccessDenied"
            ):
                return True
    except (ValueError, TypeError, AttributeError):
        return False
    return False


class RecoveryRun:
    """Reuse the local orchestrator's exact resource checks and the ops DB checks.

    The caller owns local.lock followed by ops.lock throughout the operation.
    """

    def __init__(self, run):
        self.run = run
        self.private = run.private
        self.local = local.Run(run.run_id, run.state)
        self.local.docker_setup()
        os.environ["DOCKER_HOST"] = self.local.env["DOCKER_HOST"]
        os.environ["DOCKER_CONFIG"] = self.local.env["DOCKER_CONFIG"]
        os.environ.pop("DOCKER_CONTEXT", None)
        self.dbs = self.local.dbs
        self.infra = [name for name, spec in self.local.services.items() if spec["stage"] == "infra"]
        self.buckets = {name: spec["service"] for name, spec in LAYOUT["storage"]["buckets"].items()
                        if spec["service"] in self.infra}
        self.hold = self.private / HOLD
        self.journal = self.private / "journal"

    def verify(self):
        path, manifest, release_digest = local.verify_release(self.run.release, self.run.state["scenario"])
        require(path == self.run.release and manifest == self.run.manifest
                and release_digest == self.run.state["manifestSha256"], "release-manifest-mismatch")
        self.local.verify_images()
        self.local.verify_db_inputs()
        self.local.verify_resources()
        records = self.local.resources["containers"]
        known = {record["id"] for record in records.values()}
        require(set(self.local.project_ids()) == known, "recovery-container-mismatch")
        owned = self.local.docker("ps", "-aq", "--no-trunc", "--filter",
                                  f"label={LOCAL['ownerLabel']}={self.run.run_id}").splitlines()
        require(set(owned) == known, "recovery-extra-container")
        for name, record in records.items():
            info = self.local.inspect("container", record["id"])
            require(info["Id"] == record["id"] and self.local.container_service(info) == name,
                    "recovery-container-mismatch")
            self.local.verify_container(name, info)

    def block(self, action, backup_id, source_id):
        marker = dict(binding(self.run), action=action, backupId=backup_id, sourceRunId=source_id,
                      requestId=self.run.request_id, createdAt=timestamp())
        write_new_json(self.hold, marker)
        sync_directory(self.private)
        self.run.state["endpoints"] = {}
        self.local.phase(action + "-held")
        return marker

    def quiesce(self):
        self.local.stop_recorded([name for name in self.local.resources["containers"]
                                  if name not in self.infra], clean_socket=True)
        self.verify()
        self.assert_quiescent()

    def assert_quiescent(self):
        for name, record in self.local.resources["containers"].items():
            if name not in self.infra:
                require(not self.local.inspect("container", record["id"])["State"]["Running"],
                        "business-process-still-running")

    def ensure_infra(self):
        self.assert_quiescent()
        self.local.verify_pgdata()
        self.local.compose_config()
        self.local.start(self.infra, preserve=True)
        self.verify()
        for name in self.infra:
            info = self.local.inspect("container", self.local.resources["containers"][name]["id"])
            require(info["State"]["Running"] and info["State"].get("Health", {}).get("Status") == "healthy",
                    "recovery-infra-not-healthy")

    def require_new(self, manifest):
        resources = self.local.resources
        require(self.run.state["phase"] == "new" and not self.run.state["initializedDatabases"]
                and not self.run.state["endpoints"] and not resources["containers"]
                and absent(self.hold) and not list(self.journal.iterdir()),
                "restore-requires-new-run")
        source = manifest["source"]
        require(source["runId"] != self.run.run_id, "restore-source-run")
        old = manifest["resources"]
        for kind, field in (("volumes", "name"), ("networks", "id")):
            require(set(resources[kind]) == set(old[kind])
                    and not ({item[field] for item in resources[kind].values()}
                             & {item[field] for item in old[kind].values()}),
                    "restore-resource-overlap")
        require(absent(self.private / "recovered-config") and absent(self.private / "recovery-source"),
                "restore-requires-new-run")
        if "collie" in self.dbs:
            for relative in ("data/collie/uploads", "runner"):
                require(not any(self.private.joinpath(relative).iterdir()), "restore-files-not-empty")
        self.local.verify_pgdata()
        for service in sorted(set(self.buckets.values())):
            logical = LAYOUT["services"][service]["volume"]
            volume = resources["volumes"][logical]["name"]
            self.local.docker("run", "--rm", "--pull=never", "--network", "none", "--read-only",
                              "--cap-drop", "ALL", "--label", f"{LOCAL['ownerLabel']}={self.run.run_id}",
                              "--mount", f"type=volume,source={volume},target=/data,readonly,volume-nocopy",
                              "--entrypoint", "/bin/sh", LAYOUT["release"]["images"]["s3"]["id"],
                              "-ec", 'test -z "$(ls -A /data)"', label="fresh storage check")

    def exec(self, service, arguments, *, stdin=None, stdout=None, data=None, allow_failure=False, user=None):
        record = self.local.resources["containers"][service]
        info = self.local.inspect("container", record["id"])
        require(info["Id"] == record["id"] and self.local.container_service(info) == service,
                "recovery-container-mismatch")
        self.local.verify_container(service, info, running=True)
        args = ["docker", "exec", "-i"]
        if user:
            args += ["--user", user]
        args += [record["id"], *arguments]
        try:
            result = subprocess.run(args, env=self.local.env, input=data,
                                    stdin=stdin if stdin is not None else (subprocess.DEVNULL if data is None else None),
                                    stdout=stdout if stdout is not None else subprocess.PIPE,
                                    stderr=subprocess.PIPE, timeout=1800)
        except (OSError, subprocess.TimeoutExpired):
            raise Refused("recovery-transfer-failed", "failed") from None
        require(allow_failure or result.returncode == 0, "recovery-transfer-failed")
        return result

    def select_db(self, db):
        self.run.database(db)
        return self.run.passwords(("postgres", "migrator", "app", "vault", "ops"))

    def sql(self, db, statement):
        require(self.run.db == db, "recovery-database-scope")
        password = self.run.passwords(("postgres",))["postgres"]
        return self.run.psql(statement.encode(), "postgres", password, reason="recovery-query-failed")

    def catalog(self, db, password):
        raw = self.run.psql((HERE / "v1-preflight.sql").read_bytes(), "postgres", password,
                            reason="recovery-preflight-failed")
        system, _, classification = raw.partition("|")
        require(system.isdecimal(), "database-system-identity")
        require(self.sql(db, """SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
              AND backend_type='client backend' AND pid<>pg_backend_pid();""") == "0",
                "database-other-writers")
        return system, classification

    def verify_db(self, db):
        passwords = self.select_db(db)
        expected = self.run.initialization(required=True)
        require(self.catalog(db, passwords["postgres"]) == (expected, "history"),
                "backup-database-identity")
        self.run.verify_database(*self.run.database_files(), passwords)
        return expected

    def dump(self, db, path):
        service = DATABASES[db]["service"]
        with os.fdopen(private_file(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL), "wb") as stream:
            self.exec(service, ["pg_dump", "--format=custom", "--no-password", "-U", "postgres", "-d", db],
                      stdout=stream)
            stream.flush()
            os.fsync(stream.fileno())
        require(path.stat().st_size > 0, "empty-database-dump")

    def restore_db(self, db, path, source_system):
        passwords = self.select_db(db)
        require(self.run.initialization(required=False) is None, "restore-requires-empty-db")
        system, classification = self.catalog(db, passwords["postgres"])
        require(classification == "empty" and system != source_system, "restore-requires-empty-db")
        marker = dict(self.run.binding, systemIdentifier=system)
        write_new_json(self.run.started, marker)
        roles = ("migrator", "app", "ops", "vault") if "vault" in DATABASES[db]["roles"] else ("migrator", "app", "ops")
        self.run.psql((HERE / "v1-roles.sql").read_bytes(), "postgres", passwords["postgres"],
                      reason="restore-roles-failed", env={f"V1_{role.upper()}_PASSWORD": passwords[role]
                                                         for role in roles})
        with os.fdopen(private_file(path), "rb") as stream:
            self.exec(DATABASES[db]["service"], ["pg_restore", "--single-transaction", "--exit-on-error",
                                                "--no-password", "-U", "postgres", "-d", db], stdin=stream)
        require(self.catalog(db, passwords["postgres"]) == (system, "history"), "restore-history-mismatch")
        self.run.verify_database(*self.run.database_files(), passwords)
        write_new_json(self.run.verified, marker)
        self.run.state["initializedDatabases"].append(db)
        self.local.save()
        return system

    def verify_vault(self, crypto, config):
        if "collie" not in self.dbs:
            return
        self.select_db("collie")
        master = self.sql("collie", "SELECT key_version FROM vault_master;")
        rows = json.loads(self.sql("collie", """
            SELECT coalesce(jsonb_agg(r), '[]') FROM (
                SELECT organization_id::text AS "Organization", id::text AS "ID",
                    provider AS "Provider", key_version AS "Version",
                    replace(encode(ciphertext,'base64'), E'\\n','') AS "Ciphertext", secret_ref AS "Reference"
                FROM secrets
                UNION ALL
                SELECT v.organization_id::text, v.secret_id::text, s.provider, v.key_version,
                    replace(encode(v.ciphertext,'base64'), E'\\n',''), v.secret_ref
                FROM vault_versions v JOIN secrets s ON s.organization_id=v.organization_id AND s.id=v.secret_id
            ) r;
        """))
        crypto("verify-vault", {"Config": config, "Master": master,
                                "Records": rows, "External": external_values(self.private, external_refs(config))})

    def mc(self, service, *arguments, stdin=None, stdout=None, principal=None, allow_failure=False):
        root_user = read_bytes(self.private / "secrets" / f"{service}-root-user.txt").decode().strip()
        root_password = read_bytes(self.private / "secrets" / f"{service}-root-password.txt").decode().strip()
        info = self.local.inspect("container", self.local.resources["containers"][service]["id"])
        volume = self.local.resources["volumes"][LAYOUT["services"][service]["volume"]]["name"]
        mount = LAYOUT["storage"]["s3Mount"]
        data_mounts = [m for m in info["Mounts"] if m["Destination"] == mount]
        require(len(data_mounts) == 1 and data_mounts[0]["Type"] == "volume"
                and data_mounts[0]["Name"] == volume and data_mounts[0]["RW"]
                and not any(m["Destination"].startswith(mount + "/") for m in info["Mounts"])
                and any(m["Type"] == "bind" and m["Destination"] == "/run/v1/tls/ca.crt"
                        and not m["RW"] and Path(m["Source"]).resolve() == self.private / "tls/ca.crt"
                        for m in info["Mounts"]), "storage-mount-mismatch")
        env = dict(entry.split("=", 1) for entry in info["Config"]["Env"])
        require(re.fullmatch(r"[0-9a-f]+", root_user) and re.fullmatch(r"[0-9a-f]+", root_password)
                and env.get("MC_HOST_v1") == f"https://{root_user}:{root_password}@{service}:9000"
                and env.get("MINIO_ROOT_USER") == root_user and env.get("MINIO_ROOT_PASSWORD") == root_password,
                "storage-identity-mismatch")
        command = ["/bin/sh", "-ec", MC_SCRIPT, "sh", principal or "", service, *arguments]
        data = None
        if principal is not None:
            require(self.buckets[principal] == service, "storage-principal-scope")
            # Credentials arrive on stdin and are never put on a host command line.
            data = read_bytes(self.private / "secrets" / f"{principal}.txt")
        return self.exec(service, command, stdin=stdin, stdout=stdout, data=data, user=f"{UID}:{os.getgid()}",
                         allow_failure=allow_failure)

    def mc_json(self, service, *arguments):
        result = self.mc(service, "--json", *arguments)
        rows = [json.loads(line) for line in result.stdout.splitlines() if line.strip()]
        require(all(row.get("status") == "success" for row in rows), "storage-command-failed")
        return rows

    def bucket_inventory(self, bucket):
        service = self.buckets[bucket]
        target = f"v1/{bucket}"
        version = self.mc_json(service, "version", "info", target)
        require(len(version) == 1 and version[0]["versioning"]["status"] == "",
                "unsupported-storage-versioning")
        permission = self.mc_json(service, "anonymous", "get", target)
        require(len(permission) == 1 and permission[0]["permission"] == "private", "storage-not-private")
        require(not self.mc_json(service, "ls", "--incomplete", "--recursive", target + "/"),
                "storage-incomplete-upload")
        objects = {}
        for row in self.mc_json(service, "ls", "--recursive", target + "/"):
            key = row["key"]
            require(row["type"] == "file" and OBJECT_KEY.fullmatch(key)
                    and all(part not in (".", "..") for part in key.split("/"))
                    and key not in objects and type(row["size"]) is int and row["size"] >= 0,
                    "unsupported-storage-object")
            objects[key] = row["size"]
        return objects

    def check_buckets(self):
        for service in set(self.buckets.values()):
            buckets = {row["key"].removesuffix("/") for row in self.mc_json(service, "ls", "v1/")
                       if row["type"] == "folder"}
            require(buckets == {name for name, owner in self.buckets.items() if owner == service},
                    "storage-bucket-mismatch")

    def object_metadata(self, bucket, key, size):
        service = self.buckets[bucket]
        target = f"v1/{bucket}/{key}"
        rows = self.mc_json(service, "stat", target)
        require(len(rows) == 1 and rows[0]["size"] == size, "storage-object-size")
        metadata = rows[0].get("metadata", {})
        # V1 writers use ordinary unversioned objects and Content-Type.
        # Reject extensions we cannot reproduce rather than silently lose them.
        require(set(metadata) <= {"Content-Type"} and isinstance(metadata.get("Content-Type"), str)
                and CONTENT_TYPE.fullmatch(metadata["Content-Type"]),
                "unsupported-storage-metadata")
        tags = self.mc_json(service, "tag", "list", target)
        require(len(tags) == 1 and not tags[0].get("tagset"),
                "unsupported-storage-tags")
        return metadata["Content-Type"]

    def get_object(self, bucket, key, path=None, *, principal=None):
        service = self.buckets[bucket]
        args = ("cat", f"v1/{bucket}/{key}")
        if path is None:
            with tempfile.TemporaryFile() as stream:
                self.mc(service, *args, stdout=stream, principal=principal)
                stream.seek(0)
                hasher = hashlib.sha256()
                size = 0
                for block in iter(lambda: stream.read(1024 * 1024), b""):
                    hasher.update(block)
                    size += len(block)
                return hasher.hexdigest(), size
        with os.fdopen(private_file(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL), "wb") as stream:
            self.mc(service, *args, stdout=stream, principal=principal)
            stream.flush()
            os.fsync(stream.fileno())
        return sha256(path), path.stat().st_size

    def check_bucket_principals(self, objects):
        for bucket, service in self.buckets.items():
            for obj in objects[bucket]:
                require(self.get_object(bucket, obj["key"], principal=bucket) == (obj["sha256"], obj["bytes"]),
                        "storage-principal-read-failed")
            for other, owner in self.buckets.items():
                if other == bucket or service != owner:
                    continue
                key = objects[other][0]["key"] if objects[other] else "recovery-probe-" + secrets.token_hex(12)
                result = self.mc(service, "--json", "cat", f"v1/{other}/{key}", principal=bucket,
                                 allow_failure=True)
                # Distinguish authorization denial from a missing object or
                # unrelated connection failure. The output remains private.
                require(storage_access_denied(result), "storage-cross-bucket-not-denied")


# Tracked ledgers include terminal records too. Their identity digest excludes
# mutable lease/state/result fields and includes the original operation key.
RECEIPTS = ("id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest",
            "state", "NULL", "false", ("recorded", "failed"))
OUTBOX = ("id,organization_id,workspace_id,event_key,topic",
          "CASE WHEN delivered_at IS NULL THEN 'pending' ELSE 'recorded' END",
          "lease_token", "attempts=0 AND lease_token=0 AND delivered_at IS NULL", ("recorded",))
TERMINAL = ("completed", "failed", "cancelled", "quarantined")
LEDGERS = {
    "airedale": {"operation_receipts": RECEIPTS, "outbox_events": OUTBOX},
    "collie": {
        "operation_receipts": RECEIPTS, "outbox_events": OUTBOX,
        "vault_receipts": ("id,organization_id,actor_id,operation_hash,input_mac",
                           "'recorded'", "NULL", "false", ("recorded",)),
        "work_items": ("id,organization_id,workspace_id,dedup_key,writer_epoch", "state", "lease_token",
                       "state='pending' AND attempts=0 AND lease_token=0", TERMINAL),
        "agent_tasks": ("id,organization_id,workspace_id,operation_key,work_id,input_version_id", "state", "NULL",
                        "state='pending' AND NOT EXISTS (SELECT FROM agent_attempts a WHERE a.task_id=t.id)", TERMINAL),
        "agent_attempts": ("id,organization_id,workspace_id,task_id,number,definition_id,instance_id", "state",
                           "lease_token", "false", TERMINAL),
        "repair_tasks": ("id,organization_id,workspace_id,target_id,branch", "state", "NULL",
                         "state='pending' AND receipt_id IS NULL AND mr_ref IS NULL AND commit_ref IS NULL "
                         "AND NOT EXISTS (SELECT FROM repair_attempts a WHERE a.repair_id=t.id)", TERMINAL),
    },
    "receiver": {
        "deliveries": ("id,route_id,event_id,digest", "state", "lease_token",
                       "state='pending' AND lease_token=0", ("acked",)),
        "delivery_receipts": ("id,route_id,delivery_id,consumer_ref,operation_key,receipt_id,digest",
                              "outcome", "lease_token", "false", ("acked",)),
    },
}


def database_inventory(recovery, db):
    recovery.select_db(db)
    names = json.loads(recovery.sql(db, "SELECT json_agg(tablename ORDER BY tablename) FROM pg_tables WHERE schemaname='public';"))
    require(all(re.fullmatch(r"[a-z_]+", name) for name in names), "unsupported-database-table")
    counts = " UNION ALL ".join(f"SELECT '{name}' AS name, count(*) AS n FROM public.{name}" for name in names)
    result = {"counts": json.loads(recovery.sql(db, f"SELECT json_object_agg(name,n) FROM ({counts}) c;")),
              "ledgers": {}}
    for table, (identity, state, lease, unstarted, terminal) in LEDGERS[db].items():
        terminal_sql = ",".join(f"'{value}'" for value in terminal)
        raw = recovery.sql(db, f"""
            SELECT coalesce(jsonb_agg(r ORDER BY r.id), '[]') FROM (
                SELECT id, ({state}) AS state, ({lease}) AS lease,
                    ({unstarted}) AS unstarted, ({state}) IN ({terminal_sql}) AS terminal,
                    encode(sha256(convert_to(jsonb_build_array({identity})::text,'UTF8')),'hex') AS identity,
                    encode(sha256(convert_to(to_jsonb(t)::text,'UTF8')),'hex') AS fingerprint
                FROM public.{table} t
            ) r;
        """)
        result["ledgers"][table] = json.loads(raw)
    return result


def verify_object_refs(recovery, objects):
    index = {bucket: {obj["key"]: obj for obj in values} for bucket, values in objects.items()}
    for db in ("airedale", "collie"):
        if db not in recovery.dbs:
            continue
        recovery.select_db(db)
        rows = json.loads(recovery.sql(db, """
            SELECT coalesce(jsonb_agg(r), '[]') FROM (
                SELECT id, bucket, object_key, digest, bytes FROM objects
                WHERE state='available' AND deleted_at IS NULL
            ) r;
        """))
        for row in rows:
            if db == "collie" and row["bucket"] in ("local", "repair-local"):
                path = recovery.private / ("data/collie/uploads" if row["bucket"] == "local" else "runner") / row["id"]
                os.close(private_file(path))
                actual, size = sha256(path), path.stat().st_size
            else:
                obj = index.get(row["bucket"], {}).get(row["object_key"])
                require(obj is not None, "referenced-object-missing")
                actual, size = obj["sha256"], obj["bytes"]
            require(row["digest"].removeprefix("sha256:") == actual and row["bytes"] == size,
                    "referenced-object-mismatch")


def execute(run, action, rest):
    # Do not read an encryption key before validating usage and ownership.
    if action == "backup":
        require(not rest or len(rest) == 2 and rest[0] == "--review"
                or len(rest) == 3 and rest[0] == "--resume", "invalid-usage", status=2)
    else:
        require(len(rest) == 1 or len(rest) == 2 and rest[1] == "--review"
                or len(rest) == 3 and rest[1] == "--resume", "invalid-usage", status=2)
    try:
        recovery = RecoveryRun(run)
        recovery.verify()
        key = custody_key()
        with crypto_helper() as crypto:
            if action == "backup" and not rest:
                from backup import backup
                return backup(recovery, key, crypto)
            from restore import restore, resume, review
            directory = Path(rest[1] if action == "backup" else rest[0]).absolute()
            if len(rest) == 2:
                return review(recovery, action, directory, key, crypto)
            if len(rest) == 3:
                return resume(recovery, action, directory, Path(rest[2]).absolute(), key, crypto)
            return restore(recovery, directory, key, crypto)
    except local.LocalError:
        raise Refused("recovery-local-check-failed", "failed") from None
