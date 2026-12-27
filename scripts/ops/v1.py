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
LAYOUT = json.loads((ROOT / "deploy/v1/layout.json").read_text())
LOCAL = LAYOUT["local"]
DATABASES = LAYOUT["databases"]
SITES = ("airedale", "collie")
USAGE = """Usage:
  scripts/ops/v1.sh init RUN_ID DB
  scripts/ops/v1.sh bootstrap RUN_ID SITE LOGIN < password-file
  scripts/ops/v1.sh recover-account RUN_ID SITE issue-recovery LOGIN CODE_FILE
  scripts/ops/v1.sh recover-account RUN_ID SITE recover LOGIN < recovery-input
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


def recorded(value, identifier):
    # The local entrypoint stores full resource identities in its own state.
    if isinstance(value, dict):
        return identifier in value or any(recorded(v, identifier) for v in value.values())
    if isinstance(value, list):
        return any(recorded(v, identifier) for v in value)
    return value == identifier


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
    def __init__(self):
        # Keep the selected local daemon; discard inherited service and proxy
        # environment. The Docker client may also have proxy defaults.
        keys = ("PATH", "HOME", "DOCKER_CONFIG", "DOCKER_CONTEXT",
                "DOCKER_HOST", "XDG_RUNTIME_DIR")
        self.env = {key: os.environ[key] for key in keys if key in os.environ}
        host = self.env.get("DOCKER_HOST", "")
        if self.env.get("DOCKER_CONTEXT") or not host:
            context = self.output(["context", "show"], "docker-context").decode().strip()
            host = self.output(["context", "inspect", context, "--format",
                                "{{.Endpoints.docker.Host}}"], "docker-context").decode().strip()
        require(host.startswith("unix:///"), "local-docker-required")
        self.env.pop("DOCKER_CONTEXT", None)
        self.env["DOCKER_HOST"] = host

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

    def output(self, args, reason):
        result = self.call(args, timeout=30)
        if result.returncode:
            raise Refused(reason, "failed")
        return result.stdout

    def inspect(self, kind, identifier):
        items = json.loads(self.output([kind, "inspect", identifier], f"{kind}-inspect"))
        require(isinstance(items, list) and len(items) == 1, "resource-ambiguous")
        return items[0]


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
        require(self.state.get("scenario") in LAYOUT["scenarios"]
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
        if name not in self.images:
            actual = self.docker.inspect("image", locked["ref"])
            require(actual.get("Id") == locked["id"] and actual.get("Os") == "linux"
                    and actual.get("Architecture") == "arm64", "image-mismatch")
            self.images.add(name)
        return locked["id"]

    def owns(self, resource):
        return (resource.get("Labels") or {}).get(LOCAL["ownerLabel"]) == self.run_id

    def database(self, db):
        require(db in LAYOUT["scenarios"][self.state["scenario"]]["databases"], "database-out-of-scope")
        self.db = db
        definition = DATABASES[db]
        self.service = definition["service"]
        self.db_release = definition["releaseDir"]
        self.docker = Docker()
        self.images = set()
        data_network = LOCAL["networkName"].format(project=self.project, network=f"{db}-data")
        network = self.docker.inspect("network", data_network)
        self.network_id = network["Id"]
        require(self.owns(network) and network["Name"] == data_network
                and network["Internal"] and network["Driver"] == "bridge"
                and network["Scope"] == "local"
                and recorded(self.state["resources"], self.network_id), "network-mismatch")
        volume_name = LOCAL["volumeName"].format(project=self.project, volume=definition["volume"])
        volume = self.docker.inspect("volume", volume_name)
        require(self.owns(volume) and volume["Name"] == volume_name
                and volume["Driver"] == "local" and not volume.get("Options")
                and recorded(self.state["resources"], volume_name), "volume-mismatch")

        compose = self.private / "compose.yaml"
        os.close(private_file(compose))
        ids = self.docker.output(
            ["compose", "-p", self.project, "-f", str(compose),
             "--env-file", "/dev/null", "ps", "-q", "--all", self.service],
            "compose-ps",
        ).decode().split()
        require(len(ids) == 1 and re.fullmatch(r"[0-9a-f]{12,64}", ids[0]), "database-container-missing")
        container = self.docker.inspect("container", ids[0])
        labels = container["Config"]["Labels"]
        require(labels.get(LOCAL["ownerLabel"]) == self.run_id
                and labels.get("com.docker.compose.project") == self.project
                and labels.get("com.docker.compose.service") == self.service
                and container["Image"] == self.image("postgres"), "database-container-mismatch")
        require(container["State"]["Running"]
                and container["State"].get("Health", {}).get("Status") == "healthy", "database-not-healthy")
        networks = container["NetworkSettings"]["Networks"]
        require(set(networks) == {data_network}
                and networks[data_network]["NetworkID"] == self.network_id
                and self.service in (networks[data_network].get("Aliases") or [])
                and not any((container["NetworkSettings"].get("Ports") or {}).values()),
                "database-network-mismatch")
        self.db_ip = str(ipaddress.IPv4Address(networks[data_network]["IPAddress"]))
        pg_mount = LAYOUT["storage"]["postgresMount"]
        mounts = [m for m in container["Mounts"] if m["Destination"] == pg_mount]
        require(len(mounts) == 1 and mounts[0]["Type"] == "volume"
                and mounts[0]["Name"] == volume_name and mounts[0]["RW"]
                and not any(m["Destination"].startswith(pg_mount + "/") for m in container["Mounts"]),
                "database-volume-mismatch")
        attached = self.docker.output(["ps", "-aq", "--no-trunc", "--filter", f"volume={volume_name}"],
                                      "volume-attachments").decode().split()
        require(attached == [container["Id"]], "volume-in-use")

        self.binding = {
            "runId": self.run_id, "sha": self.state["sha"],
            "manifestSha256": self.state["manifestSha256"], "db": db,
            "volume": volume_name, "volumeCreatedAt": volume["CreatedAt"],
            "networkId": self.network_id,
        }
        journal = self.private / "journal"
        private_dir(journal, create=True)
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
            "run", "--rm", "-i", "--pull=never", "--network", self.network_id,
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
            "vault": f"{self.db}_vault", "group": f"{self.db}_account_ops",
            "operator": f"{self.db}_operator", "create_vault": str("vault" in roles).lower(),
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
            "FLYWAY_TARGET": "1", "FLYWAY_CREATE_SCHEMAS": "false",
            "FLYWAY_BASELINE_ON_MIGRATE": "false", "FLYWAY_CLEAN_DISABLED": "true",
            "FLYWAY_VALIDATE_ON_MIGRATE": "true", "FLYWAY_VALIDATE_MIGRATION_NAMING": "true",
            "FLYWAY_IGNORE_MIGRATION_PATTERNS": "",
        }, mounts=[bind_mount(migration, "/flyway/sql/V1__init.sql")])
        if result.returncode:
            raise Refused(f"flyway-{action}-failed", "failed")

    def database_files(self):
        migration = self.file(f"{self.db_release}/migrations/V1__init.sql")
        require(list(migration.parent.iterdir()) == [migration], "migration-set-mismatch")
        db_manifest = self.file(f"{self.db_release}/manifest.json")
        dbcheck = self.artifact("dbcheck")
        for image in ("flyway", "go-service"):
            self.image(image)
        return migration, db_manifest, dbcheck

    def init(self):
        system_id = self.initialization(required=False)
        migration, db_manifest, dbcheck = self.database_files()
        passwords = self.passwords(("postgres", "migrator", "app", "vault", "ops"))
        admin = DATABASES[self.db]["roles"]["admin"]
        catalog = self.psql((HERE / "v1-preflight.sql").read_bytes(), admin, passwords["postgres"],
                            reason="preflight-failed")
        live_id, _, classification = catalog.partition("|")
        require(live_id.isdecimal(), "preflight-result-invalid")
        require(classification not in ("wrong-postgres", "wrong-database", "wrong-data-directory", "unmanaged"),
                f"catalog-{classification}")
        if system_id is None:
            require(classification == "empty", "first-init-requires-empty")
            marker = dict(self.binding, systemIdentifier=live_id)
            write_new_json(self.started, marker)
            roles = ("migrator", "app", "ops", "vault") if "vault" in DATABASES[self.db]["roles"] else ("migrator", "app", "ops")
            env = {f"V1_{role.upper()}_PASSWORD": passwords[role] for role in roles}
            self.psql((HERE / "v1-roles.sql").read_bytes(), admin, passwords["postgres"],
                      reason="role-creation-failed", env=env)
            self.flyway("migrate", migration, passwords["migrator"])
        else:
            require(live_id == system_id and classification == "history", "existing-history-mismatch")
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
        maintenance_roles = {"ops": f"{self.db}_operator"}
        if "vault" in DATABASES[self.db]["roles"]:
            maintenance_roles["vault"] = DATABASES[self.db]["roles"]["vault"]
        for role, login in maintenance_roles.items():
            require(self.psql(b"SELECT current_user;", login, passwords[role],
                              reason=f"{role}-login-failed") == login, f"{role}-login-mismatch")

    def account(self, operation, login, code_file):
        self.initialization(required=True)
        artifact = f"{self.db}-admin"
        binary = self.artifact(artifact)
        manifest = self.file(f"{self.db_release}/manifest.json")
        prefix = self.db.upper()
        passwords = self.passwords(("app", "ops"))
        manifest_mount = f"/opt/v1/{self.db_release}/manifest.json"
        entrypoint = f"/opt/v1/ops/{artifact}"
        env = {
            f"{prefix}_DATABASE_URL": self.dsn(passwords["app"]),
            f"{prefix}_OPS_USER": f"{self.db}_operator",
            f"{prefix}_OPS_PASSWORD": passwords["ops"],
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
            env[f"{prefix}_RECOVERY_FILE"] = f"/run/v1/recovery/{output_file.name}"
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
    require(rest and rest[0] in DATABASES, "invalid-usage", status=2)
    db, *parameters = rest
    if action == "init":
        require(not parameters, "invalid-usage", status=2)
        run.database(db)
        run.init()
        return None
    require(db in SITES and action in ("bootstrap", "recover-account"), "invalid-usage", status=2)
    operation = "bootstrap"
    if action == "recover-account":
        require(parameters and parameters[0] in ("issue-recovery", "recover"), "invalid-usage", status=2)
        operation, *parameters = parameters
    require(len(parameters) == (2 if operation == "issue-recovery" else 1), "invalid-usage", status=2)
    login = parameters[0]
    require(login.strip() and "\n" not in login and "\r" not in login, "invalid-login", status=2)
    run.database(db)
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
        target = args[2] if action in ("init", "bootstrap", "recover-account") and len(args) >= 3 and args[2] in DATABASES else "run"
        operation = args[3] if action == "recover-account" and len(args) >= 4 and args[3] in ("issue-recovery", "recover") else None
        if action in ("backup", "restore") and "--resume" in args[2:]:
            operation = "resume"
        elif action in ("backup", "restore") and "--review" in args[2:]:
            operation = "review"
        audit = Audit(private_file(run_root / LOCAL["paths"]["audit"], os.O_WRONLY | os.O_CREAT | os.O_APPEND),
                      request_id, action if action in LAYOUT["ops"]["actions"] else "unknown",
                      run_id, target, operation)
        private = run_root / "private"
        private_dir(private)
        # local up holds local.lock while invoking init. Only recovery takes
        # both locks, always in local -> ops order.
        lock_names = ["local.lock", "ops.lock"] if action in ("backup", "restore") else ["ops.lock"]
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
