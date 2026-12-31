#!/usr/bin/env python3
"""Run T07 against an entirely fresh local PostgreSQL, Silo and Airedale."""

from collections import Counter
from datetime import datetime, timezone
import http.client
import io
import ipaddress
import json
import os
from pathlib import Path
import platform
import re
import runpy
import secrets
import shutil
import signal
import socket
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import traceback

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
from qa_api import CheckFailed, Checks, run_api, sha256
from qa_s3 import run_s3


POSTGRES = "postgres:16.16-alpine"
FLYWAY = "flyway/flyway:13.15.0"
ROOT = Path(__file__).resolve().parents[3]
load_layout = runpy.run_path(str(ROOT / "scripts/release/layout.py"))["load_layout"]

RELEASE = load_layout(ROOT)["release"]
SILO = RELEASE["images"]["s3"]
LABEL = "io.airedale.acceptance.project"
REGION = "us-east-1"
FIXTURES = Path(__file__).resolve().parent
FORBIDDEN_PREFIXES = ("AIREDALE_", "COLLIE_", "R2_", "PG", "POSTGRES_", "FLYWAY_",
                      "MINIO_", "MC_", "S3_", "AWS_", "DOCKER_", "COMPOSE_")
MC_SETUP = """umask 077
export MC_CONFIG_DIR=/tmp/acceptance-mc
mkdir -p "$MC_CONFIG_DIR"
export MC_HOST_lab="http://${MINIO_ROOT_USER}:${MINIO_ROOT_PASSWORD}@127.0.0.1:9000"
mc() { command mc --config-dir "$MC_CONFIG_DIR" --no-color "$@"; }
"""
MC_PROVISION = MC_SETUP + """mc mb "lab/$QA_BUCKET"
mc anonymous set none "lab/$QA_BUCKET"
printf '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":["arn:aws:s3:::%s/*"]}]}\n' "$QA_BUCKET" > "$MC_CONFIG_DIR/policy.json"
mc admin policy create lab acceptance-objects "$MC_CONFIG_DIR/policy.json"
mc admin user add lab "$QA_ACCESS" "$QA_SECRET"
mc admin policy attach lab acceptance-objects --user "$QA_ACCESS"
"""


class CommandFailed(Exception):
    def __init__(self, label, code):
        self.label = label
        self.code = code


class Lab:
    def __init__(self, repo, state, project, checks):
        self.repo = repo
        self.state = state
        self.private = state / "private"
        self.private.mkdir()
        self.source = self.private / "source"
        self.project = project
        self.checks = checks
        self.phase = "setup"
        self.metadata = {"project": project, "platform": platform.system() + "/" + platform.machine(),
                         "startedAt": datetime.now(timezone.utc).isoformat()}
        # Only discovery and offline build need the actual tool cache/home.
        # No inherited endpoint, proxy, Go, Compose or cloud configuration.
        self.env = {"PATH": os.environ.get("PATH", os.defpath), "HOME": str(Path.home()),
                    "LANG": "C", "TZ": "UTC"}
        self.docker_args = []
        self.images = {}
        self.containers = {}
        self.volumes = {}
        self.network = ""
        self.server = None
        self.save_resources()

    def save_resources(self):
        path = self.private / "resources.json"
        temporary = path.with_suffix(".tmp")
        temporary.write_text(json.dumps({
            "project": self.project, "docker": self.docker_args, "network": self.network,
            "containers": self.containers, "volumes": self.volumes,
            "apiPid": self.server.pid if self.server is not None else None,
        }, indent=2) + "\n")
        temporary.replace(path)

    def command(self, label, args, *, env=None, cwd=None, data=None, timeout=120, required=True):
        result = subprocess.run(args, input=data, capture_output=True, cwd=cwd or self.private,
                                env=self.env if env is None else env, timeout=timeout)
        if result.returncode != 0 and required:
            # Raw diagnostics are private. Never include command arguments or env in evidence.
            with (self.private / "errors.log").open("ab") as stream:
                stream.write(label.encode() + b"\n" + result.stdout + b"\n" + result.stderr + b"\n")
            raise CommandFailed(label, result.returncode)
        return result

    def output(self, label, args, **kwargs):
        return self.command(label, args, **kwargs).stdout.decode().strip()

    def docker(self, label, *args, **kwargs):
        return self.output(label, self.docker_args + list(args), **kwargs)

    def ok(self, label, condition, *, fatal=True):
        self.checks.ok(self.phase, label, condition, fatal=fatal)

    def env_file(self, name, values):
        path = self.private / name
        with path.open("x") as stream:
            stream.write("".join(f"{key}={value}\n" for key, value in values.items()))
        self.ok("private file " + name, stat.S_IMODE(path.stat().st_mode) == 0o600)
        return str(path)

    def build(self):
        print("固定 HEAD、契約並離線建置 API", flush=True)
        sha = self.output("Git HEAD", ["git", "rev-parse", "HEAD"], cwd=self.repo)
        self.ok("full source SHA", bool(re.fullmatch("[0-9a-f]{40}", sha)))
        paths = ["services/airedale", "services/dbcheck", "contracts/airedale/openapi.yaml",
                 "deploy/r2/init-roles.sh", "deploy/r2/preflight.sql"]
        archive = self.command("Git archive", ["git", "archive", sha, *paths], cwd=self.repo).stdout
        self.source.mkdir()
        with tarfile.open(fileobj=io.BytesIO(archive)) as snapshot:
            snapshot.extractall(self.source, filter="data")
        self.service = self.source / "services/airedale"
        self.migration = self.service / "db/migrations/V1__init.sql"
        self.manifest = self.service / "db/manifest.json"
        contract = (self.source / "contracts/airedale/openapi.yaml").read_bytes()
        sql = [p for p in self.migration.parent.rglob("*") if p.suffix.lower() == ".sql"]
        self.ok("sole committed V1 and trusted manifest",
                sql == [self.migration] and self.migration.is_file() and not self.migration.is_symlink()
                and self.manifest.is_file() and not self.manifest.is_symlink())
        self.ok("Airedale OpenAPI 1.1.0", bool(re.search(rb"(?m)^  version: 1\.1\.0$", contract)))
        self.metadata.update(sourceSHA=sha, contractVersion="1.1.0", contractSHA256=sha256(contract),
                             migrationSHA256=sha256(self.migration.read_bytes()),
                             manifestSHA256=sha256(self.manifest.read_bytes()))
        go_bin = Path.home() / ".local/share/mise/installs/go/1.27/bin/go"
        go = str(go_bin) if go_bin.is_file() else "go"
        cache = self.private / "go-cache"
        temp = self.private / "go-tmp"
        cache.mkdir()
        temp.mkdir()
        env = dict(self.env, GOWORK="off", GOENV="off", GOTOOLCHAIN="local", GOPROXY="off",
                   GOSUMDB="off", GOVCS="*:off", GOTELEMETRY="off", CGO_ENABLED="0",
                   GOCACHE=str(cache), GOTMPDIR=str(temp))
        version = self.output("Go version", [go, "version"], env=env)
        self.ok("Go 1.27.5", bool(re.fullmatch(r"go version go1\.27\.5 \S+", version)))
        self.metadata["goVersion"] = version
        self.api_bin = self.private / "airedale"
        self.dbcheck_bin = self.private / "dbcheck"
        for binary, source, command in ((self.api_bin, self.service, "./cmd/airedale"),
                                        (self.dbcheck_bin, self.source / "services/dbcheck", "./cmd/dbcheck")):
            self.command("offline Go build", [go, "build", "-mod=readonly", "-trimpath",
                         "-buildvcs=false", "-o", str(binary), command], cwd=source, env=env, timeout=300)
        self.metadata["apiSHA256"] = sha256(self.api_bin.read_bytes())
        self.ok("offline builds complete", True)

    def docker_setup(self):
        # Inspect the selected context locally, then pin its Unix socket.
        # An empty client config also prevents Docker injecting saved proxies.
        context = self.output("Docker context", ["docker", "context", "show"])
        endpoint = self.output("Docker context endpoint", ["docker", "context", "inspect", context,
                               "--format", "{{.Endpoints.docker.Host}}"])
        local = endpoint.startswith("unix:///")
        if local:
            local = stat.S_ISSOCK(Path(endpoint.removeprefix("unix://")).stat().st_mode)
        self.ok("local Unix Docker socket", local)
        config = self.private / "docker-config"
        config.mkdir()
        (config / "config.json").write_text("{}\n")
        self.docker_args = ["docker", "--config", str(config), "--host", endpoint]
        self.metadata["dockerVersion"] = self.docker("Docker version", "version", "--format",
                                                     "{{.Client.Version}} / {{.Server.Version}}")
        for image in (POSTGRES, FLYWAY, SILO["ref"]):
            ident = self.docker("cached image", "image", "inspect", "--format", "{{.Id}}", image)
            self.ok("cached pinned " + image, bool(re.fullmatch(r"sha256:[0-9a-f]{64}", ident)))
            if image == SILO["ref"]:
                target = self.docker("storage platform", "image", "inspect", "--format",
                                     "{{.Os}}/{{.Architecture}}", ident)
                self.ok("locked Silo image", ident == SILO["id"] and target == RELEASE["platform"])
            self.images[image] = ident
        self.metadata["images"] = self.images
        for kind, listing in (("volume", ["volume", "ls", "--format", "{{.Name}}"]),
                              ("network", ["network", "ls", "--format", "{{.Name}}"]),
                              ("container", ["ps", "-a", "--format", "{{.Names}}"])):
            names = self.docker("check new " + kind, *listing).splitlines()
            self.ok("no existing project " + kind,
                    not any(n == self.project or n.startswith(self.project + "-") for n in names))
        self.save_resources()

    def host_routes(self):
        if sys.platform == "darwin":
            rows = self.output("host IPv4 routes", ["netstat", "-rn", "-f", "inet"]).splitlines()
            routes = []
            for row in rows:
                destination = row.split()[0] if row.split() else ""
                if re.fullmatch(r"\d+(?:\.\d+){0,3}(?:/\d+)?", destination):
                    address, _, prefix = destination.partition("/")
                    octets = address.split(".")
                    address = ".".join(octets + ["0"] * (4 - len(octets)))
                    routes.append(f"{address}/{prefix or str(8 * len(octets))}")
        elif sys.platform.startswith("linux"):
            result = self.output("host IPv4 routes", ["ip", "-j", "-4", "route", "show", "table", "all"])
            routes = [row["dst"] for row in json.loads(result) if row.get("dst", "default") != "default"]
        else:
            raise RuntimeError("unsupported host")
        return [ipaddress.ip_network(route, strict=False) for route in routes]

    def new_network(self):
        # Explicit /28 avoids Docker's exhausted default-address-pools.
        identifiers = self.docker("Docker network inventory", "network", "ls", "-q").splitlines()
        existing = self.docker("Docker IPAM", "network", "inspect", "--format",
                               "{{range .IPAM.Config}}{{println .Subnet}}{{end}}", *identifiers)
        occupied = [ipaddress.ip_network(line) for line in existing.splitlines() if line.strip()]
        occupied = [net for net in occupied + self.host_routes() if net.version == 4 and net.prefixlen != 0]
        subnet = next((sub for pool in ("10.240.0.0/12", "172.16.0.0/12", "192.168.0.0/16")
                       for sub in ipaddress.ip_network(pool).subnets(new_prefix=28)
                       if not any(sub.overlaps(net) for net in occupied)), None)
        self.ok("free explicit IPv4 subnet", subnet is not None)
        self.network = self.docker("create isolated network", "network", "create", "--driver", "bridge",
                                   "--subnet", str(subnet), "--ipv6=false", "--opt",
                                   "com.docker.network.bridge.enable_ip_masquerade=false",
                                   "--label", LABEL + "=" + self.project, self.project + "-net")
        self.ok("new network identifier", bool(re.fullmatch("[0-9a-f]{64}", self.network)))
        self.save_resources()
        info = self.docker("verify new network", "network", "inspect", "--format",
                           '{{.Driver}}|{{index .Labels "' + LABEL + '"}}|'
                           '{{index .Options "com.docker.network.bridge.enable_ip_masquerade"}}|'
                           '{{range .IPAM.Config}}{{.Subnet}}{{end}}|{{len .Containers}}', self.network)
        self.ok("owned unused bridge with masquerade disabled", info == f"bridge|{self.project}|false|{subnet}|0")
        self.metadata["subnet"] = str(subnet)

    def volume_info(self, name):
        return self.docker("verify volume ownership", "volume", "inspect", "--format",
                           '{{.Driver}}|{{len .Options}}|{{index .Labels "' + LABEL + '"}}', name)

    def new_volume(self, role):
        name = self.project + "-" + role
        existing = self.docker("new volume collision", "volume", "ls", "--format", "{{.Name}}").splitlines()
        self.ok("volume name available " + role, name not in existing)
        created = self.docker("create volume", "volume", "create", "--driver", "local",
                              "--label", LABEL + "=" + self.project, name)
        self.ok("owned fresh volume " + role, created == name
                and self.volume_info(name) == f"local|0|{self.project}"
                and not self.docker("volume consumers", "ps", "-aq", "--filter", "volume=" + name))
        self.volumes[role] = name
        self.save_resources()
        return name

    def container_owner(self, container):
        return self.docker("verify container ownership", "container", "inspect", "--format",
                           '{{.Name}}|{{index .Config.Labels "' + LABEL + '"}}', container)

    def create(self, role, image, args, command=(), *, volume=None, shared_network=None):
        name = self.project + "-" + role
        network = "container:" + shared_network if shared_network else self.network
        options = ["--network", network]
        if not shared_network:
            options += ["--dns", "127.0.0.1"]
        ident = self.docker("create " + role, "create", "--pull=never", "--name", name,
                            "--label", LABEL + "=" + self.project, *options, *args,
                            self.images[image], *command)
        self.ok("new container identifier " + role, bool(re.fullmatch("[0-9a-f]{64}", ident)))
        self.containers[role] = ident
        self.save_resources()
        self.ok("owned container " + role, self.container_owner(ident) == f"/{name}|{self.project}")
        placement = self.docker("verify container image and network", "container", "inspect",
                                "--format", "{{.Image}}|{{.HostConfig.NetworkMode}}", ident)
        self.ok("pinned image and own network " + role, placement == f"{self.images[image]}|{network}")
        mounts = json.loads(self.docker("inspect new mounts", "container", "inspect",
                                       "--format", "{{json .Mounts}}", ident))
        self.ok("only fresh data volume " + role,
                [m["Name"] for m in mounts if m["Type"] == "volume"] == ([volume] if volume else []))
        if volume:
            consumers = self.docker("mounted volume consumers", "ps", "-aq", "--no-trunc",
                                    "--filter", "volume=" + volume)
            self.ok("exclusive owned volume mount " + role,
                    consumers == ident and self.volume_info(volume) == f"local|0|{self.project}")
        return ident

    def published_port(self, container, port):
        address = self.docker("bound local port", "port", container, f"{port}/tcp")
        match = re.fullmatch(r"127\.0\.0\.1:(\d+)", address)
        self.ok("dynamic loopback port " + str(port), bool(match and 0 < int(match[1]) < 65536))
        return int(match[1])

    def wait_for(self, label, probe, timeout=90):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            if probe():
                self.ok(label, True)
                return
            time.sleep(0.5)
        self.ok(label, False)

    def postgres_sql(self, label, data, *, password=None):
        args = ["exec", "-i"]
        env = self.env
        if password is not None:
            args += ["-e", "AIREDALE_OPS_PASSWORD"]
            env = dict(env, AIREDALE_OPS_PASSWORD=password)
        return self.docker(label, *args, self.containers["pg"], "psql", "-X", "--no-password",
                           "-qAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=terse",
                           "-U", "postgres", "-d", "airedale", data=data, env=env)

    def postgres(self):
        volume = self.new_volume("pgdata")
        app_password = secrets.token_hex(32)
        migrator_password = secrets.token_hex(32)
        env = self.env_file("postgres.env", {
            "POSTGRES_DB": "airedale", "POSTGRES_USER": "postgres",
            "POSTGRES_PASSWORD": secrets.token_hex(32),
            "POSTGRES_INITDB_ARGS": "--encoding=UTF8 --locale=C --auth-host=scram-sha-256",
            "POSTGRES_HOST_AUTH_METHOD": "scram-sha-256", "TZ": "UTC",
            "R2_MIGRATOR_PASSWORD": migrator_password, "R2_APP_PASSWORD": app_password,
            "R2_VAULT_PASSWORD": secrets.token_hex(32),
        })
        init = self.source / "deploy/r2/init-roles.sh"
        pg = self.create("pg", POSTGRES, ["--env-file", env, "-p", "127.0.0.1::5432",
                         "--mount", f"type=volume,source={volume},target=/var/lib/postgresql/data,volume-nocopy",
                         "--mount", f"type=bind,source={init},target=/docker-entrypoint-initdb.d/01-roles.sh,readonly"],
                         volume=volume)
        self.docker("start PostgreSQL", "start", pg)
        port = self.published_port(pg, 5432)
        self.wait_for("PostgreSQL ready", lambda: self.command(
            "pg_isready", self.docker_args + ["exec", pg, "pg_isready", "-h", "127.0.0.1",
                                             "-U", "postgres", "-d", "airedale"],
            required=False, timeout=10).returncode == 0)
        preflight = self.postgres_sql("empty database preflight",
                                      (self.source / "deploy/r2/preflight.sql").read_bytes())
        self.ok("new PostgreSQL 16.16 catalog is empty", preflight == "empty")
        ops_password = secrets.token_hex(32)
        self.postgres_sql("provision synthetic account operator", (FIXTURES / "account-ops.sql").read_bytes(),
                          password=ops_password)
        self.ok("dedicated account operator and NOLOGIN group created", True)
        fly_env = self.env_file("flyway.env", {
            "FLYWAY_URL": "jdbc:postgresql://127.0.0.1:5432/airedale",
            "FLYWAY_USER": "airedale_migrator", "FLYWAY_PASSWORD": migrator_password,
            "FLYWAY_DEFAULT_SCHEMA": "public", "FLYWAY_SCHEMAS": "public",
            "FLYWAY_LOCATIONS": "filesystem:/flyway/sql", "FLYWAY_TABLE": "flyway_schema_history",
            "FLYWAY_TARGET": "1", "FLYWAY_CREATE_SCHEMAS": "false", "FLYWAY_BASELINE_ON_MIGRATE": "false",
            "FLYWAY_CLEAN_DISABLED": "true", "FLYWAY_VALIDATE_ON_MIGRATE": "true",
            "FLYWAY_VALIDATE_MIGRATION_NAMING": "true", "FLYWAY_IGNORE_MIGRATION_PATTERNS": "",
        })
        for action in ("migrate", "validate"):
            fly = self.create("flyway-" + action, FLYWAY, ["--env-file", fly_env, "--mount",
                              f"type=bind,source={self.migration},target=/flyway/sql/V1__init.sql,readonly"],
                              [action], shared_network=pg)
            log = self.docker("Flyway " + action, "start", "-a", fly, timeout=180)
            (self.private / ("flyway-" + action + ".log")).write_text(log + "\n")
            self.ok("Flyway " + action + " exited successfully",
                    self.docker("Flyway exit", "inspect", "--format",
                                "{{.State.ExitCode}}|{{.State.Running}}", fly) == "0|false")
        self.db_env = {
            "DATABASE_URL": f"postgres://airedale_app:{app_password}@127.0.0.1:{port}/airedale?sslmode=disable",
            "DB_MANIFEST": str(self.manifest),
        }
        self.command("trusted manifest verify", [str(self.dbcheck_bin), "verify", "airedale", str(self.manifest)],
                     env=dict(self.db_env, TZ="UTC"), cwd=self.service)
        self.ok("app-role history, fingerprint, schema and permissions verified", True)
        return {"AIREDALE_OPS_USER": "airedale_qa_ops", "AIREDALE_OPS_PASSWORD": ops_password}

    def silo(self):
        volume = self.new_volume("objects")
        self.bucket = self.project + "-files"
        self.access = "app" + secrets.token_hex(7)
        self.secret = secrets.token_hex(20)
        root = self.env_file("silo.env", {"MINIO_ROOT_USER": "root" + secrets.token_hex(6),
                             "MINIO_ROOT_PASSWORD": secrets.token_hex(20), "MINIO_UPDATE": "off",
                             "MINIO_BROWSER": "off", "MINIO_REGION_NAME": REGION})
        self.mc_env = self.env_file("silo-app.env", {"QA_BUCKET": self.bucket,
                                    "QA_ACCESS": self.access, "QA_SECRET": self.secret})
        self.silo_id = self.create("silo", SILO["ref"], ["--env-file", root, "-p", "127.0.0.1::9000",
                                    "--mount", f"type=volume,source={volume},target=/data,volume-nocopy"],
                                    ["silo", "server", "/data", "--address", ":9000", "--console-address", ":9001"],
                                    volume=volume)
        self.docker("start Silo", "start", self.silo_id)
        self.s3_port = self.published_port(self.silo_id, 9000)
        self.wait_for("Silo ready", lambda: health(self.s3_port, "/minio/health/ready"))
        self.mc("create private bucket and object-only principal", MC_PROVISION)
        self.ok("new private bucket and dedicated app identity created", True)
        self.s3_env = {"AIREDALE_S3_ENDPOINT": f"http://127.0.0.1:{self.s3_port}",
                       "AIREDALE_S3_REGION": REGION, "AIREDALE_S3_BUCKET": self.bucket,
                       "AIREDALE_S3_ACCESS_KEY": self.access, "AIREDALE_S3_SECRET_KEY": self.secret}

    def mc(self, label, script):
        return self.docker(label, "exec", "-i", "--env-file", self.mc_env,
                           self.silo_id, "/bin/sh", "-se", data=script.encode())

    def start_api(self, ops_env):
        accounts = [{"login": "qa-" + name, "displayName": "Synthetic " + name,
                     "password": secrets.token_hex(24)} for name in ("team", "customer-a", "customer-b")]
        setup = {"organization": "Synthetic QA", "project": "Synthetic QA", "slug": self.project,
                 "keyPrefix": "QA", "publicReporting": True, "admin": accounts[0],
                 "members": accounts[1:] + [{"displayName": "Synthetic source", "service": True}]}
        data = json.dumps(setup).encode()
        (self.private / "bootstrap.json").write_bytes(data)
        env = dict(self.db_env, **self.s3_env, TZ="UTC")
        bootstrap_env = dict(self.db_env, **ops_env, TZ="UTC")
        denied = self.command("bootstrap without account_ops membership", [str(self.api_bin), "bootstrap"],
                              cwd=self.service, env=bootstrap_env, data=data, timeout=45, required=False)
        self.ok("bootstrap refused before direct group grant", denied.returncode == 1 and not denied.stdout
                and denied.stderr.rstrip().endswith(b"bootstrap refused"))
        self.postgres_sql("authorize account operator", b"GRANT airedale_account_ops TO airedale_qa_ops;")
        initialized = json.loads(self.command("bootstrap fresh project", [str(self.api_bin), "bootstrap"],
                                              cwd=self.service, env=bootstrap_env, data=data, timeout=45).stdout)
        (self.private / "bootstrap-result.json").write_text(json.dumps(initialized) + "\n")
        self.ok("fresh workspace and actors initialized", bool(initialized["workspaceId"])
                and len(initialized["memberIds"]) == 4)
        self.ok("bootstrap denial and success audited with operator identity",
                self.postgres_sql("verify bootstrap audit", (FIXTURES / "bootstrap-audit.sql").read_bytes()) == "t")
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        env["AIREDALE_ADDR"] = f"127.0.0.1:{port}"
        self.env_file("api.env", env)
        with (self.private / "api.log").open("wb") as stream:
            self.server = subprocess.Popen([str(self.api_bin)], cwd=self.service, env=env,
                                           stdout=stream, stderr=stream)
        self.save_resources()

        def ready():
            if self.server.poll() is not None:
                self.ok("API process exited before readiness", False)
            # The ephemeral port is released just before exec. Prove the
            # listener belongs to our child before making any HTTP request.
            result = self.command("API listener identity", ["lsof", "-nP", "-a", "-p", str(self.server.pid),
                                  f"-iTCP:{port}", "-sTCP:LISTEN", "-Fn"], required=False, timeout=10)
            owned = result.returncode == 0 and f"n127.0.0.1:{port}" in result.stdout.decode().splitlines()
            return owned and health(port, "/readyz")

        self.wait_for("own loopback API /readyz", ready)
        return port, initialized, accounts

    def stop(self):
        self.phase = "cleanup"
        if self.server is not None:
            try:
                if self.server.poll() is None:
                    self.server.terminate()
                    try:
                        self.server.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        self.server.kill()
                        self.server.wait(timeout=10)
                self.ok("own API process stopped", self.server.poll() is not None, fatal=False)
            except (OSError, subprocess.TimeoutExpired):
                self.ok("API stop completed", False, fatal=False)
        for role, ident in reversed(list(self.containers.items())):
            try:
                owned = self.container_owner(ident) == f"/{self.project}-{role}|{self.project}"
                self.ok("cleanup owner " + role, owned)
                if self.docker("container running", "inspect", "--format", "{{.State.Running}}", ident) == "true":
                    self.docker("stop " + role, "stop", "--time", "10", ident)
                self.ok("own container stopped " + role,
                        self.docker("verify stopped", "inspect", "--format", "{{.State.Running}}", ident) == "false")
            except (CheckFailed, CommandFailed, OSError, subprocess.TimeoutExpired):
                self.ok("cleanup completed " + role, False, fatal=False)
        for role, name in self.volumes.items():
            try:
                self.ok("owned volume retained " + role, self.volume_info(name) == f"local|0|{self.project}")
            except (CheckFailed, CommandFailed, OSError, subprocess.TimeoutExpired):
                self.ok("retention verified " + role, False, fatal=False)


def health(port, path):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path)
        response = conn.getresponse()
        response.read()
        return response.status == 200
    except (OSError, http.client.HTTPException):
        return False
    finally:
        conn.close()


def interrupt(_signum, _frame):
    raise KeyboardInterrupt


def main():
    if len(sys.argv) != 1:
        print("本驗收入口不接受外部目標或參數。", file=sys.stderr)
        return 2
    forbidden = sorted(k for k, v in os.environ.items() if v and
                       (k.startswith(FORBIDDEN_PREFIXES) or k in ("DATABASE_URL", "DB_MANIFEST")))
    if forbidden:
        print("拒絕外部環境設定 " + ", ".join(forbidden), file=sys.stderr)
        return 2
    for executable in ("docker", "git", "lsof"):
        if not shutil.which(executable):
            print("缺少本機工具 " + executable, file=sys.stderr)
            return 2
    os.umask(0o077)
    signal.signal(signal.SIGTERM, interrupt)
    project = "airedale-t07-" + secrets.token_hex(12)
    state = Path(tempfile.mkdtemp(prefix=project + "-", dir="/tmp")).resolve()
    evidence = state / "evidence"
    evidence.mkdir()
    checks = Checks(evidence)
    repo = Path(__file__).resolve().parents[3]
    lab = Lab(repo, state, project, checks)
    print(f"全新 T07 專案 {project}\n私有執行目錄 {state}", flush=True)
    completed_groups = set()
    try:
        lab.ok("private run directory", stat.S_IMODE(state.stat().st_mode) == 0o700
               and stat.S_IMODE(lab.private.stat().st_mode) == 0o700)
        lab.docker_setup()
        lab.build()
        print("建立獨立網路、PG V1 及私有 Silo 桶", flush=True)
        lab.new_network()
        ops_env = lab.postgres()
        lab.silo()
        port, initialized, accounts = lab.start_api(ops_env)
        completed_groups.add("setup")
        lab.phase = "api"
        print("執行附件、留言及權限 API 回歸", flush=True)
        run_api(port, checks, initialized, accounts, lab.server)
        completed_groups.add("api")
        lab.phase = "s3"
        print("核對原生 S3 物件與匿名拒絕", flush=True)
        listing = lab.mc("list actual objects", MC_SETUP + 'mc --json ls --recursive "lab/$QA_BUCKET"\n')
        objects = [json.loads(line) for line in listing.splitlines() if line.strip()]
        run_s3(lab.s3_port, checks, lab.bucket, lab.access, lab.secret, REGION, objects)
        completed_groups.add("s3")
    except CheckFailed:
        pass
    except CommandFailed as error:
        checks.equal(lab.phase, error.label + " exit", 0, error.code, fatal=False)
    except KeyboardInterrupt:
        checks.ok(lab.phase, "run interrupted", False, fatal=False)
    except Exception as error:
        # Only exception type and stack locations; exception text may contain input/URLs.
        (lab.private / "exception.log").write_text(type(error).__name__ + "\n" +
                                                   "".join(traceback.format_tb(error.__traceback__)))
        checks.ok(lab.phase, type(error).__name__ + " during run", False, fatal=False)
    finally:
        print("停止本次 API 與容器，保留卷", flush=True)
        try:
            lab.stop()
            completed_groups.add("cleanup")
        except Exception:
            checks.ok("cleanup", "cleanup completed", False, fatal=False)
        counts = {}
        for group in ("setup", "api", "s3", "cleanup"):
            tally = Counter(item["result"] for item in checks.results if item["group"] == group)
            outcome = ("FAIL" if tally["FAIL"] else "PASS" if group in completed_groups
                       else "PARTIAL" if tally["PASS"] else "NOT_RUN")
            counts[group] = {"result": outcome, "pass": tally["PASS"], "fail": tally["FAIL"]}
        passed = all(group["result"] == "PASS" for group in counts.values())
        http_checks = [item for item in checks.results
                       if item["group"] == "api" and item["check"].endswith(" HTTP")]
        http_summary = {"requests": len(http_checks),
                        "observedStatuses": dict(sorted(Counter(item["observed"] for item in http_checks).items()))}
        report = dict(lab.metadata, scope="R3 T07 / V07 local API and S3 integration",
                      endedAt=datetime.now(timezone.utc).isoformat(),
                      result="PASS" if passed else "FAIL", checks=counts, apiHTTP=http_summary,
                      assets=checks.assets, retainedVolumes=list(lab.volumes.values()),
                      notRun=["V07 UI and T08 manual workflow", "V08 CLI, inspection and MCP",
                              "external S3/HTTPS and controlled external integrations"])
        (evidence / "report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
        for group, tally in counts.items():
            print(f"{group} {tally['result']} {tally['pass']} pass / {tally['fail']} fail")
        for item in checks.results:
            if item["result"] == "FAIL":
                print(f"FAIL {item['group']} {item['check']} (expected {item['expected']}, observed {item['observed']})")
        print(f"{report['result']} {evidence / 'report.json'}", flush=True)
    return 0 if passed else 1


if __name__ == "__main__":
    sys.exit(main())
