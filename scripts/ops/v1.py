"""Controlled, offline maintenance for a local V1 run."""

import csv
from contextlib import ExitStack
import datetime
import fcntl
import hashlib
import io
import ipaddress
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
from urllib.parse import quote
import uuid


ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent
UID = os.getuid()
sys.dont_write_bytecode = True
sys.path.insert(0, str(ROOT))
from scripts.release import local

LAYOUT = local.LAYOUT
LOCAL = LAYOUT["local"]
DATABASES = LAYOUT["databases"]
USAGE = """Usage:
  scripts/ops/v1.sh init RUN_ID DB
  scripts/ops/v1.sh bootstrap RUN_ID LOGIN < password-file
  scripts/ops/v1.sh recover-account RUN_ID issue-recovery LOGIN CODE_FILE
  scripts/ops/v1.sh recover-account RUN_ID recover LOGIN < recovery-input
  scripts/ops/v1.sh backup RUN_ID
  scripts/ops/v1.sh restore NEW_RUN_ID BACKUP_DIR
  scripts/ops/v1.sh backup RUN_ID --review BACKUP_DIR
  scripts/ops/v1.sh restore NEW_RUN_ID BACKUP_DIR --review
  scripts/ops/v1.sh backup RUN_ID --resume BACKUP_DIR PROOF_FILE
  scripts/ops/v1.sh restore NEW_RUN_ID BACKUP_DIR --resume PROOF_FILE"""


class Refused(Exception):
    def __init__(self, reason, result="denied", status=1):
        self.reason = reason
        self.result = result
        self.status = status


def require(condition, reason, status=1):
    if not condition:
        raise Refused(reason, status=status)


def timestamp():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def private_dir(path, *, create=False, private=True):
    if create:
        try:
            path.mkdir(mode=0o700)
        except FileExistsError:
            pass
    info = path.lstat()
    forbidden = 0o077 if private else 0o022
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == UID
            and not info.st_mode & forbidden, "unsafe-directory")


def private_file(path, flags=os.O_RDONLY):
    fd = os.open(path, flags | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1
                and info.st_uid == UID and not info.st_mode & 0o077, "unsafe-file")
        return fd
    except BaseException:
        os.close(fd)
        raise


def read_private_json(path):
    with os.fdopen(private_file(path), "rb") as stream:
        return json.load(stream)


def write_new_json(path, value):
    with os.fdopen(private_file(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL), "w") as stream:
        json.dump(value, stream)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def bind_mount(source, target, *, readonly=True):
    fields = ["type=bind", f"source={source}", f"target={target}"]
    if readonly:
        fields.append("readonly")
    buffer = io.StringIO()
    csv.writer(buffer).writerow(fields)
    return buffer.getvalue().rstrip("\r\n")


class Audit:
    def __init__(self, fd, request_id, action, run_id, target, operation):
        self.fd = fd
        self.event = {
            "requestId": request_id, "operatorId": f"uid:{UID}",
            "runId": run_id, "sha": None, "action": action, "target": target,
            "operation": operation, "startedAt": timestamp(),
        }

    def append(self, result, reason, status, *, finished=True):
        event = dict(self.event, finishedAt=timestamp() if finished else None,
                     result=result, reasonCode=reason, exitCode=status)
        line = (json.dumps(event, separators=(",", ":")) + "\n").encode()
        fcntl.flock(self.fd, fcntl.LOCK_EX)
        try:
            require(os.write(self.fd, line) == len(line), "audit-write-failed")
            os.fsync(self.fd)
        finally:
            fcntl.flock(self.fd, fcntl.LOCK_UN)


class Docker:
    def __init__(self, run):
        self.env = run.env

    def call(self, args, *, extra_env=None, data=None, timeout=180):
        env = dict(self.env, **(extra_env or {}))
        try:
            return subprocess.run(
                ["docker", *args], env=env, input=data,
                stdin=subprocess.DEVNULL if data is None else None,
                stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout,
            )
        except (OSError, subprocess.TimeoutExpired):
            raise Refused("docker-unavailable-or-timeout", "failed") from None


class Run:
    def __init__(self, private, run_id, request_id, audit):
        self.private = private
        self.run_id = run_id
        self.request_id = request_id
        self.project = LOCAL["project"].format(runId=run_id)
        self.state = read_private_json(private / "state.json")
        sha = self.state.get("sha")
        require(isinstance(sha, str) and re.fullmatch(r"[0-9a-f]{40}", sha), "invalid-sha")
        require(type(self.state.get("ownerUid")) is int and self.state["ownerUid"] == UID,
                "owner-mismatch")
        require(self.state.get("runId") == run_id and self.state.get("project") == self.project,
                "run-mismatch")
        initialized = self.state.get("initializedDatabases")
        require(self.state.get("layoutVersion") == LAYOUT["layoutVersion"] == 2
                and self.state.get("scenario") in ("airedale", "dmz")
                and isinstance(initialized, list) and len(initialized) == len(set(initialized))
                and set(initialized) <= set(LAYOUT["scenarios"][self.state["scenario"]]["databases"])
                and self.state.get("databaseOperators") == {"airedale": DATABASES["airedale"]["roles"]["ops"]}
                and self.state.get("platform") == LAYOUT["release"]["platform"]
                and isinstance(self.state.get("resources"), dict), "invalid-state")
        release = Path(self.state["releaseDir"])
        require(release.is_absolute(), "invalid-release-path")
        self.release = release.resolve(strict=True)
        manifest_path = self.release / LAYOUT["release"]["manifest"]
        require(manifest_path.is_file() and not manifest_path.is_symlink(), "invalid-release-manifest")
        raw = manifest_path.read_bytes()
        require(hashlib.sha256(raw).hexdigest() == self.state.get("manifestSha256"),
                "release-manifest-mismatch")
        self.manifest = json.loads(raw)
        require(self.manifest.get("sha") == sha
                and self.manifest.get("platform") == self.state["platform"]
                and self.manifest.get("layoutVersion") == LAYOUT["layoutVersion"]
                and isinstance(self.manifest.get("files"), dict)
                and isinstance(self.manifest.get("images"), dict), "release-version-mismatch")
        audit.event["sha"] = sha

    def file(self, relative):
        path = self.release / relative
        require(path.is_file() and path.resolve() == path, "invalid-release-file")
        require(sha256(path) == self.manifest["files"].get(relative), "release-file-mismatch")
        return path

    def artifact(self, name):
        return self.file(LAYOUT["release"]["artifacts"][name]["path"])

    def image(self, name):
        locked = LAYOUT["release"]["images"][name]
        require(self.manifest["images"].get(name) == locked["id"], "release-image-mismatch")
        return locked["id"]

    def database(self, db):
        require(db in LAYOUT["scenarios"][self.state["scenario"]]["databases"], "database-out-of-scope")
        run = local.Run(self.run_id, self.state)
        path, manifest, digest = local.verify_release(run.release, self.state["scenario"])
        require(path == self.release and manifest == self.manifest and digest == self.state["manifestSha256"],
                "release-manifest-mismatch")
        run.verify_db_inputs()
        run.docker_setup()
        run.verify_images()
        run.verify_resources()
        service = DATABASES[db]["service"]
        identifier = run.resources["containers"][service]["id"]
        require(re.fullmatch(r"[0-9a-f]{64}", identifier), "invalid-container-id")
        container = run.inspect("container", identifier)
        require(container["Id"] == identifier and run.container_service(container) == service,
                "database-container-mismatch")
        run.verify_container(service, container, running=True)
        self.attach_database(run, db, container, create_journal=db not in self.state["initializedDatabases"])

    def attach_database(self, run, db, container, *, create_journal=False):
        self.db = db
        definition = DATABASES[db]
        self.service, self.db_release = definition["service"], definition["releaseDir"]
        self.docker = Docker(run)
        require(container["State"].get("Health", {}).get("Status") == "healthy",
                "database-not-healthy")
        network = run.resources["networks"][f"{db}-data"]
        networks = container["NetworkSettings"]["Networks"]
        require(set(networks) == {network["name"]} and network["internal"]
                and not any((container["NetworkSettings"].get("Ports") or {}).values()),
                "database-network-mismatch")
        peer = networks[network["name"]]
        address = ipaddress.IPv4Address(peer["IPAddress"])
        self.network_id = network["id"]
        require(peer["NetworkID"] == self.network_id and address in ipaddress.ip_network(network["subnet"])
                and self.service in (peer.get("Aliases") or []), "database-network-mismatch")
        self.db_ip = str(address)
        volume = run.resources["volumes"][definition["volume"]]
        mount = LAYOUT["storage"]["postgresMount"]
        mounts = [m for m in container["Mounts"] if m["Destination"] == mount]
        require(len(mounts) == 1 and mounts[0]["Type"] == "bind"
                and mounts[0]["Source"] == volume["name"] and mounts[0]["RW"]
                and not any(m["Type"] == "volume" for m in container["Mounts"])
                and not any(m["Destination"].startswith(mount + "/") for m in container["Mounts"]),
                "database-volume-mismatch")
        self.binding = {
            "runId": self.run_id, "sha": self.state["sha"],
            "manifestSha256": self.state["manifestSha256"], "db": db,
            "volume": volume, "networkId": self.network_id,
        }
        journal = self.private / "journal"
        private_dir(journal, create=create_journal)
        self.started = journal / f"{db}-init.started.json"
        self.verified = journal / f"{db}-init.verified.json"

    def initialization(self, *, required):
        started = os.path.lexists(self.started)
        verified = os.path.lexists(self.verified)
        if not started and not verified:
            require(not required, "database-not-initialized")
            return None
        require(started and verified, "init-incomplete")
        first = read_private_json(self.started)
        last = read_private_json(self.verified)
        system_id = first.get("systemIdentifier")
        require(isinstance(system_id, str) and system_id.isdecimal()
                and first == last == dict(self.binding, systemIdentifier=system_id), "init-identity-mismatch")
        return system_id

    def passwords(self, roles):
        directory = self.private / "secrets"
        private_dir(directory)
        passwords = {}
        for role in roles:
            with os.fdopen(private_file(directory / f"{self.db}-{role}.txt"), "rb") as stream:
                value = stream.read(4099).removesuffix(b"\n").removesuffix(b"\r")
            require(12 <= len(value) <= 4096 and value.strip()
                    and not any(c in value for c in (b"\r", b"\n", b"\0")), "invalid-db-secret")
            passwords[role] = value.decode()
        require(len(set(passwords.values())) == len(passwords), "shared-db-secret")
        return passwords

    def job(self, image, args, env, *, entrypoint=None, mounts=(), data=None):
        command = [
            "run", "--dns=127.0.0.1", "--rm", "-i", "--pull=never", "--network", self.network_id,
            "--add-host", f"{self.service}:{self.db_ip}",
            "--name", f"{self.project}-{self.db}-ops",
            "--label", f"{LOCAL['ownerLabel']}={self.run_id}",
            "--label", f"io.airedale.v1.ops-request={self.request_id}",
            "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
            "--log-driver", "none", "--user", f"{UID}:{os.getgid()}",
            "--tmpfs", "/tmp:rw,nosuid,nodev,mode=1777",
            "--env", "HOME=/tmp",
        ]
        if image == "postgres":
            command += ["--tmpfs", LAYOUT["storage"]["postgresMount"]]
        for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "FTP_PROXY"):
            command += ["--env", key + "=", "--env", key.lower() + "="]
        for key in env:
            command += ["--env", key]
        for mount in mounts:
            command += ["--mount", mount]
        if entrypoint:
            command += ["--entrypoint", entrypoint]
        return self.docker.call([*command, self.image(image), *args], extra_env=env, data=data)

    def psql(self, sql, role, password, *, reason, env=None):
        roles = DATABASES[self.db]["roles"]
        variables = {
            "db": self.db, "migrator": roles["migrator"], "app": roles["app"],
            "vault": roles.get("vault", ""), "group": "airedale_account_ops",
            "operator": roles.get("ops", ""), "primary_db": str(self.db == "airedale").lower(),
            "pg_mount": LAYOUT["storage"]["postgresMount"],
        }
        args = ["-X", "-w", "-qAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=terse",
                "-h", self.service, "-U", role, "-d", self.db]
        for key, value in variables.items():
            args += ["-v", f"{key}={value}"]
        result = self.job("postgres", args, {
            "PGPASSWORD": password, "PGREQUIREAUTH": "scram-sha-256",
            "PGSSLMODE": "disable", "PGCONNECT_TIMEOUT": "10", **(env or {}),
        }, entrypoint="psql", data=sql)
        if result.returncode:
            raise Refused(reason, "failed")
        return result.stdout.decode().strip()

    def dsn(self, password):
        return f"postgresql://{self.db}_app:{quote(password, safe='')}@{self.service}:5432/{self.db}?sslmode=disable"

    def flyway(self, action, migration, password):
        result = self.job("flyway", [action], {
            "FLYWAY_URL": f"jdbc:postgresql://{self.service}:5432/{self.db}",
            "FLYWAY_USER": DATABASES[self.db]["roles"]["migrator"], "FLYWAY_PASSWORD": password,
            "FLYWAY_DEFAULT_SCHEMA": "public", "FLYWAY_SCHEMAS": "public",
            "FLYWAY_LOCATIONS": "filesystem:/flyway/sql", "FLYWAY_TABLE": "flyway_schema_history",
            "FLYWAY_TARGET": str(len(migration)), "FLYWAY_CREATE_SCHEMAS": "false",
            "FLYWAY_BASELINE_ON_MIGRATE": "false", "FLYWAY_CLEAN_DISABLED": "true",
            "FLYWAY_VALIDATE_ON_MIGRATE": "true", "FLYWAY_VALIDATE_MIGRATION_NAMING": "true",
            "FLYWAY_IGNORE_MIGRATION_PATTERNS": "",
        }, mounts=[bind_mount(file, f"/flyway/sql/{file.name}") for file in migration])
        if result.returncode:
            raise Refused(f"flyway-{action}-failed", "failed")

    def database_files(self):
        db_manifest = self.file(f"{self.db_release}/manifest.json")
        scripts = LAYOUT["ops"]["dbJobs"]["flyway"]["migrations"][self.db]
        target = 2 if "flywayV2Checksum" in json.loads(db_manifest.read_bytes()) else 1
        migration = [self.file(f"{self.db_release}/migrations/{name}") for name in scripts[:target]]
        require(len(migration) == target and set(migration[0].parent.iterdir()) == set(migration),
                "migration-set-mismatch")
        dbcheck = self.artifact("dbcheck")
        for image in ("flyway", "go-service"):
            self.image(image)
        return migration, db_manifest, dbcheck

    def database_passwords(self):
        roles = ("postgres", "migrator", "app")
        if self.db == "airedale":
            roles += ("vault", "ops")
        return self.passwords(roles)

    def create_roles(self, passwords):
        env = {f"V1_{key.upper()}_PASSWORD": value for key, value in passwords.items() if key != "postgres"}
        self.psql((HERE / "v1-roles.sql").read_bytes(), DATABASES[self.db]["roles"]["admin"],
                  passwords["postgres"], reason="role-creation-failed", env=env)

    def verify_existing(self):
        require(self.db in self.state["initializedDatabases"], "database-not-initialized")
        system_id = self.initialization(required=True)
        passwords = self.database_passwords()
        catalog = self.psql((HERE / "v1-preflight.sql").read_bytes(), DATABASES[self.db]["roles"]["admin"],
                            passwords["postgres"], reason="preflight-failed")
        require(catalog == f"{system_id}|history", "existing-history-mismatch")
        self.verify_database(*self.database_files(), passwords)
        return passwords

    def init(self):
        system_id = self.initialization(required=False)
        migration, db_manifest, dbcheck = self.database_files()
        passwords = self.database_passwords()
        admin = DATABASES[self.db]["roles"]["admin"]
        catalog = self.psql((HERE / "v1-preflight.sql").read_bytes(), admin, passwords["postgres"],
                            reason="preflight-failed")
        live_id, _, classification = catalog.partition("|")
        require(live_id.isdecimal(), "preflight-result-invalid")
        require(classification not in ("wrong-postgres", "wrong-database", "wrong-data-directory", "unmanaged"),
                f"catalog-{classification}")
        target = len(migration)
        if system_id is None:
            require(self.db not in self.state["initializedDatabases"] and classification == "empty",
                    "first-init-requires-empty")
            marker = dict(self.binding, systemIdentifier=live_id)
            write_new_json(self.started, marker)
            self.create_roles(passwords)
            self.flyway("migrate", migration[:1], passwords["migrator"])
            installed = 1
        else:
            require(live_id == system_id and classification == "history", "existing-history-mismatch")
            installed = 1
            if target == 2:
                # This only selects the verifier. Never authorize migration by row count.
                count = self.psql(b"BEGIN READ ONLY; SELECT count(*) FROM public.flyway_schema_history; COMMIT;",
                                  DATABASES[self.db]["roles"]["app"], passwords["app"], reason="history-check-failed")
                require(count in ("1", "2"), "existing-history-mismatch")
                installed = int(count)
                if installed < target:
                    require(self.state["phase"] == "db-init" and self.db in self.state["initializedDatabases"],
                            "upgrade-not-in-db-init")
        if installed < target:
            prefix = self.file(f"{self.db_release}/manifest-v1.json")
            self.verify_database(migration[:1], prefix, dbcheck, passwords)
            self.flyway("migrate", migration, passwords["migrator"])
        self.verify_database(migration, db_manifest, dbcheck, passwords)
        if system_id is None:
            write_new_json(self.verified, marker)

    def verify_database(self, migration, db_manifest, dbcheck, passwords):
        admin = DATABASES[self.db]["roles"]["admin"]
        self.flyway("validate", migration, passwords["migrator"])
        manifest_mount = f"/opt/v1/{self.db_release}/manifest.json"
        result = self.job("go-service", ["verify", self.db, manifest_mount],
                          {"DATABASE_URL": self.dsn(passwords["app"])},
                          entrypoint="/opt/v1/ops/dbcheck",
                          mounts=[bind_mount(dbcheck, "/opt/v1/ops/dbcheck"),
                                  bind_mount(db_manifest, manifest_mount)])
        if result.returncode:
            raise Refused("dbcheck-failed", "failed")
        require(self.psql((HERE / "v1-role-check.sql").read_bytes(), admin, passwords["postgres"],
                          reason="role-check-failed") == "t", "role-check-mismatch")
        if self.db != "airedale":
            return
        for role in ("ops", "vault"):
            login = DATABASES[self.db]["roles"][role]
            require(self.psql(b"SELECT current_user;", login, passwords[role],
                              reason=f"{role}-login-failed") == login, f"{role}-login-mismatch")

    def account(self, operation, login, code_file):
        require(self.db == "airedale", "invalid-account-database")
        passwords = self.verify_existing()
        artifact = (LAYOUT["ops"]["bootstrap"][self.db]["artifact"] if operation == "bootstrap"
                    else LAYOUT["ops"]["recoverAccount"][self.db])
        binary = self.artifact(artifact)
        manifest = self.file(f"{self.db_release}/manifest.json")
        manifest_mount = f"/opt/v1/{self.db_release}/manifest.json"
        entrypoint = f"/opt/v1/ops/{artifact}"
        env = {
            "AIREDALE_DATABASE_URL": self.dsn(passwords["app"]),
            "AIREDALE_OPS_USER": DATABASES[self.db]["roles"]["ops"],
            "AIREDALE_OPS_PASSWORD": passwords["ops"],
            "DB_MANIFEST": manifest_mount,
        }
        mounts = [bind_mount(binary, entrypoint), bind_mount(manifest, manifest_mount)]
        output_file = None
        data = None
        if operation == "issue-recovery":
            directory = self.private / "recovery"
            private_dir(directory, create=True)
            output_file = Path(code_file).absolute()
            require(output_file.parent == directory and not os.path.lexists(output_file),
                    "recovery-file-must-be-new", status=2)
            env["AIREDALE_RECOVERY_FILE"] = f"/run/v1/recovery/{output_file.name}"
            mounts.append(bind_mount(directory, "/run/v1/recovery", readonly=False))
        else:
            data = account_input(operation)
        result = self.job("go-service", [operation, login], env,
                          entrypoint=entrypoint, mounts=mounts, data=data)
        if result.returncode == 2:
            raise Refused("account-input-rejected", status=2)
        if result.returncode:
            if result.stderr.strip() == b"account operation refused":
                raise Refused("account-refused")
            raise Refused("account-job-failed", "failed")
        if output_file:
            with os.fdopen(private_file(output_file), "rb") as stream:
                require(os.fstat(stream.fileno()).st_size > 0, "recovery-file-empty")
        if operation == "bootstrap":
            value = result.stdout.decode().strip()
            require(re.fullmatch(r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}", value),
                    "account-result-invalid")
            return value
        require(not result.stdout, "account-result-invalid")
        return None


def account_input(operation):
    info = os.fstat(sys.stdin.fileno())
    if stat.S_ISREG(info.st_mode):
        require(info.st_uid == UID and not info.st_mode & 0o077, "unsafe-password-file", status=2)
    else:
        require(stat.S_ISFIFO(info.st_mode), "stdin-required", status=2)
    data = sys.stdin.buffer.read(4201)
    lines = data.removesuffix(b"\n").split(b"\n")
    require(len(data) <= 4200 and len(lines) == (2 if operation == "recover" else 1),
            "invalid-account-input", status=2)
    lines = [line.removesuffix(b"\r") for line in lines]
    require(all(line and b"\r" not in line and b"\0" not in line for line in lines)
            and 12 <= len(lines[-1]) <= 4096 and lines[-1].strip(), "invalid-account-input", status=2)
    return data


def recovery_held(private):
    # Fail closed even for an invalid or dangling marker.
    try:
        (private / "recovery-hold.json").lstat()
    except FileNotFoundError:
        private_dir(private)
        return False
    return True


def execute(run, args):
    action, _, *rest = args
    if action in ("backup", "restore"):
        # -I excludes the script directory. Only load the repository-owned
        # implementation, using this module's refusal and run types.
        sys.path.insert(0, str(HERE))
        sys.dont_write_bytecode = True
        sys.modules["v1"] = sys.modules[__name__]
        import recovery
        return recovery.execute(run, action, rest)
    require(not recovery_held(run.private), "recovery-held")
    if action == "init":
        require(len(rest) == 1 and rest[0] in ("airedale", "receiver"), "invalid-usage", status=2)
        run.database(rest[0])
        run.init()
        return None
    require(action in ("bootstrap", "recover-account"), "invalid-usage", status=2)
    parameters = rest
    operation = "bootstrap"
    if action == "recover-account":
        require(parameters and parameters[0] in ("issue-recovery", "recover"), "invalid-usage", status=2)
        operation, *parameters = parameters
    require(len(parameters) == (2 if operation == "issue-recovery" else 1), "invalid-usage", status=2)
    login = parameters[0]
    require(login.strip() and "\n" not in login and "\r" not in login, "invalid-login", status=2)
    require(run.state["phase"] == "ready" and run.state["storageInitialized"] is True, "run-not-ready")
    run.database("airedale")
    return run.account(operation, login, parameters[1] if operation == "issue-recovery" else None)


def main(args):
    os.umask(0o077)
    request_id = str(uuid.uuid4())
    audit = None
    run = None
    output = None
    status, result, reason = 0, "success", "ok"
    locks = ExitStack()
    try:
        require(Path.cwd() == ROOT, "repository-root-required", status=2)
        require(len(args) >= 2 and re.fullmatch(LOCAL["runIdPattern"], args[1]), "invalid-run-id", status=2)
        action, run_id = args[:2]
        run_root = ROOT / LOCAL["root"].format(runId=run_id)
        for directory in (run_root.parent.parent, run_root.parent, run_root):
            private_dir(directory, private=False)
        evidence = run_root / "evidence"
        private_dir(evidence, create=True)
        target = "airedale" if action in ("bootstrap", "recover-account") else "run"
        if action == "init" and len(args) >= 3 and args[2] in DATABASES:
            target = args[2]
        operation = None
        if action == "recover-account" and len(args) >= 3 and args[2] in ("issue-recovery", "recover"):
            operation = args[2]
        if action in ("backup", "restore") and "--resume" in args[2:]:
            operation = "resume"
        elif action in ("backup", "restore") and "--review" in args[2:]:
            operation = "review"
        audit = Audit(private_file(run_root / LOCAL["paths"]["audit"], os.O_WRONLY | os.O_CREAT | os.O_APPEND),
                      request_id, action if action in LAYOUT["ops"]["actions"] else "unknown",
                      run_id, target, operation)
        private = run_root / "private"
        private_dir(private)
        # Local up already holds local.lock while invoking init.
        lock_names = ["ops.lock"] if action == "init" else ["local.lock", "ops.lock"]
        for name in lock_names:
            lock_fd = private_file(private / name, os.O_WRONLY | os.O_CREAT)
            locks.callback(os.close, lock_fd)
            try:
                fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                # Read-only snapshot for audit only. Never execute against
                # unlocked state or replace the busy denial if validation fails.
                try:
                    Run(private, run_id, request_id, audit)
                except Exception:
                    pass
                raise Refused("local-busy" if name == "local.lock" else "ops-busy") from None
        run = Run(private, run_id, request_id, audit)
        audit.append("started", "pending", None, finished=False)
        output = execute(run, args)
    except Refused as err:
        status, result, reason = err.status, err.result, err.reason
    except Exception:
        status, result, reason = 1, "failed", "invalid-state-or-io"
    except KeyboardInterrupt:
        status, result, reason = 1, "failed", "interrupted"
    if audit is not None:
        try:
            audit.append(result, reason, status)
            if not status and run is not None and hasattr(run, "after_audit"):
                try:
                    run.after_audit()
                except (OSError, Refused):
                    status, reason = 1, "recovery-release-failed"
                    audit.append("failed", reason, status)
        except (OSError, Refused):
            status, reason = 1, "audit-write-failed"
        finally:
            os.close(audit.fd)
    locks.close()
    if status:
        print(f"v1 ops: {reason} (request {request_id})", file=sys.stderr)
        if reason in ("invalid-run-id", "invalid-usage"):
            print(USAGE, file=sys.stderr)
    elif output is not None:
        print(output)
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
