#!/usr/bin/env python3
"""Orchestrate only a new, identified V1 local Compose project."""

import fcntl
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import runpy
import secrets
import signal
import ssl
import stat
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from datetime import datetime, timezone


ROOT = Path(__file__).resolve().parents[2]
layout = runpy.run_path(str(ROOT / "scripts/release/layout.py"))
LAYOUT = layout["load_layout"](ROOT)
LOCAL = LAYOUT["local"]
OWNER_LABEL = LOCAL["ownerLabel"]
PUBLISH_NETWORKS = set(LOCAL["publishNetworks"])
MASQUERADE = "com.docker.network.bridge.enable_ip_masquerade"
HOST_BINDING = "com.docker.network.bridge.host_binding_ipv4"
LOOPBACK = LOCAL["publish"]["host"]
DB_SECRETS = {db: tuple("postgres" if role == "admin" else role for role in spec["roles"])
              for db, spec in LAYOUT["databases"].items()}
WAIT_SECONDS = 120


class LocalError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise LocalError(message)


def command(args, label, env, *, timeout=WAIT_SECONDS, check=True):
    try:
        result = subprocess.run(args, cwd=ROOT, env=env, capture_output=True,
                                text=True, timeout=timeout, stdin=subprocess.DEVNULL)
    except (OSError, subprocess.TimeoutExpired):
        raise LocalError(f"{label} 無法執行或逾時") from None
    # Compose, inspect, Flyway and the renderer may contain secrets in output.
    if check and result.returncode:
        raise LocalError(f"{label} 失敗（退出碼 {result.returncode}）")
    return result


def base_env():
    # Do not inherit service targets, proxies, Compose profiles, or Go settings.
    return {
        LOCAL["dockerRootEnv"]: os.environ.get(LOCAL["dockerRootEnv"], ""),
        "PATH": os.environ.get("PATH", os.defpath), "HOME": str(Path.home()),
        "LANG": "C", "TZ": "UTC", "GOPROXY": "off", "GOSUMDB": "off",
        "GOTOOLCHAIN": "local", "GOTELEMETRY": "off",
        "COMPOSE_DISABLE_ENV_FILE": "1", "COMPOSE_REMOVE_ORPHANS": "false",
        "COMPOSE_IGNORE_ORPHANS": "true",
    }


def local_socket(endpoint):
    require(endpoint.startswith("unix:///"), "需要本機 Unix Docker socket")
    require(stat.S_ISSOCK(Path(endpoint[7:]).stat().st_mode), "Docker socket 不可用")
    return endpoint


def discover_docker():
    env = base_env()
    for key in ("DOCKER_CONFIG", "DOCKER_CONTEXT", "DOCKER_HOST"):
        if key in os.environ:
            env[key] = os.environ[key]
    if env.get("DOCKER_HOST") and not env.get("DOCKER_CONTEXT"):
        return local_socket(env["DOCKER_HOST"])
    context = command(["docker", "context", "show"], "Docker context", env).stdout.strip()
    endpoint = command(["docker", "context", "inspect", context, "--format",
                        "{{.Endpoints.docker.Host}}"], "Docker endpoint", env).stdout.strip()
    return local_socket(endpoint)


def private_file(path):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid()
            and stat.S_IMODE(info.st_mode) == 0o600, "私有檔案的類型、所有人或權限不符")


def private_dir(path, *, parent=False):
    info = path.lstat()
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == os.getuid()
            and (not info.st_mode & 0o022 if parent else stat.S_IMODE(info.st_mode) == 0o700),
            "私有目錄的類型、所有人或權限不符")


def write_new(path, content):
    with path.open("x", encoding="utf-8") as stream:
        stream.write(content)


def write_state(path, state):
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, prefix="state-",
                                     encoding="utf-8", delete=False) as stream:
        json.dump(state, stream, indent=2, ensure_ascii=False)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(stream.name, path)


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def service_plan(scenario):
    profiles = [*LAYOUT["scenarios"][scenario]["profiles"], "worker"]
    names = {name for profile in profiles for name in LAYOUT["profiles"][profile]}
    return {name: service for name, service in LAYOUT["services"].items() if name in names}


def image_for(service):
    return service.get("image", "go-service")


def required_images(scenario):
    return {image_for(service) for service in service_plan(scenario).values()} | {"flyway"}


def verify_release(directory, scenario):
    require(scenario in LAYOUT["scenarios"], "未知部署組合")
    path = directory.resolve(strict=True)
    manifest_path = path / LAYOUT["release"]["manifest"]
    require(manifest_path.is_file() and not manifest_path.is_symlink(), "缺少發行 manifest")
    digest = sha256(manifest_path)
    try:
        manifest = layout["verify_release"](path, LAYOUT)
    except ValueError:
        raise LocalError("發行包與單站契約不符") from None
    require(sha256(manifest_path) == digest, "發行清單已變更")
    head = command(["git", "rev-parse", "HEAD"], "查核 HEAD", base_env()).stdout.strip()
    require(manifest["sha"] == head, "發行 SHA 必須等於本工作樹 HEAD")
    return path, manifest, digest


def volume_identity(run_id, logical):
    path = layout["docker_path"](run_id, logical)
    info = path.lstat()
    require(stat.S_ISDIR(info.st_mode), "持久化掛載不是目錄")
    return {"name": str(path), "device": info.st_dev, "inode": info.st_ino}


def db_env(db, password):
    return (f"POSTGRES_DB={db}\nPOSTGRES_USER=postgres\nPOSTGRES_PASSWORD={password}\n"
            "POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C\n"
            "POSTGRES_HOST_AUTH_METHOD=scram-sha-256\nTZ=UTC\n")


def free_subnet(occupied):
    for pool in ("10.240.0.0/12", "172.16.0.0/12", "192.168.0.0/16"):
        network = ipaddress.IPv4Network(pool)
        count = 1 << (28 - network.prefixlen)
        offset = secrets.randbelow(count)
        for index in range(count):
            subnet = ipaddress.IPv4Network((int(network.network_address) + 16 * ((offset + index) % count), 28))
            if not any(subnet.overlaps(other) for other in occupied):
                occupied.append(subnet)
                return str(subnet)
    raise LocalError("沒有可用的隔離 IPv4 子網")


def host_ipv4_routes(env):
    if sys.platform == "darwin":
        rows = command(["netstat", "-rn", "-f", "inet"], "主機 IPv4 路由", env).stdout.splitlines()
        routes = []
        for row in rows:
            destination = row.split()[0] if row.split() else ""
            if re.fullmatch(r"\d+(?:\.\d+){0,3}(?:/\d+)?", destination):
                address, _, prefix = destination.partition("/")
                octets = address.split(".")
                address = ".".join(octets + ["0"] * (4 - len(octets)))
                routes.append(f"{address}/{prefix or 8 * len(octets)}")
    elif sys.platform.startswith("linux"):
        result = command(["ip", "-j", "-4", "route", "show", "table", "all"], "主機 IPv4 路由", env)
        routes = [row["dst"] for row in json.loads(result.stdout) if row.get("dst", "default") != "default"]
    else:
        raise LocalError("本機部署需要 macOS 或 Linux")
    return [ipaddress.ip_network(route, strict=False) for route in routes]


class Run:
    def __init__(self, run_id, state):
        require(re.fullmatch(LOCAL["runIdPattern"], run_id), "run ID 格式不符")
        self.id = run_id
        self.root = ROOT / LOCAL["root"].format(runId=run_id)
        self.private = self.root / "private"
        self.state_path = self.root / LOCAL["paths"]["state"]
        self.project = LOCAL["project"].format(runId=run_id)
        self.state = state
        require(state.get("layoutVersion") == LAYOUT["layoutVersion"]
                and isinstance(state.get("storageInitialized"), bool)
                and state.get("dockerRoot") and state["dockerRoot"] == os.environ.get(LOCAL["dockerRootEnv"]),
                "run 版號、儲存狀態或 Docker 根目錄不符")
        require(state["runId"] == run_id and state["project"] == self.project
                and state["ownerUid"] == os.getuid() and state["scenario"] in LAYOUT["scenarios"],
                "run 狀態或所有人不符")
        self.scenario = LAYOUT["scenarios"][state["scenario"]]
        self.services = service_plan(state["scenario"])
        self.dbs = self.scenario["databases"]
        self.resources = state["resources"]
        self.labels = {OWNER_LABEL: self.id}
        require(self.resources["labels"] == self.labels, "run 資源標籤不符")
        self.release = Path(state["releaseDir"])
        require(self.release.is_absolute(), "發行路徑必須為絕對路徑")

    def save(self):
        write_state(self.state_path, self.state)

    def phase(self, phase):
        self.state["phase"] = phase
        self.save()

    def failure(self, exc):
        # Record the stage and sanitized reason only. Keep all data and logs in place.
        reason = str(exc) if isinstance(exc, LocalError) else type(exc).__name__
        failure = {"at": datetime.now(timezone.utc).isoformat(),
                   "phase": self.state["phase"], "reason": reason}
        self.state["failure"] = failure
        self.state["endpoints"] = {}
        self.phase("failed")
        # A later retry must not erase earlier failure evidence.
        path = self.root / "evidence/local.jsonl"
        fd = os.open(path, os.O_APPEND | os.O_CREAT | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "a", encoding="utf-8") as stream:
            private_file(path)
            stream.write(json.dumps(failure, ensure_ascii=False) + "\n")
        print(f"run {self.id} 已保留現場（{reason}）", file=sys.stderr)

    @contextmanager
    def lock(self):
        path = self.private / "local.lock"
        fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "r+") as stream:
            private_file(path)
            try:
                fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                raise LocalError("run 正在執行其他 local 操作") from None
            yield

    def docker_setup(self, *, new=False):
        directory = self.private / "docker-config"
        if new:
            directory.mkdir()
            # Retain discovery of a locally installed Compose plugin, but never
            # load the user's Docker proxies, auth or context configuration.
            plugins = Path(os.environ.get("DOCKER_CONFIG", str(Path.home() / ".docker"))) / "cli-plugins"
            write_new(directory / "config.json", json.dumps({"cliPluginsExtraDirs": [str(plugins.resolve())]}))
        private_dir(directory)
        private_file(directory / "config.json")
        config = json.loads((directory / "config.json").read_text())
        require(set(config) == {"cliPluginsExtraDirs"}, "Docker client 設定不符")
        self.env = dict(base_env(), DOCKER_HOST=local_socket(self.state["dockerHost"]),
                        DOCKER_CONFIG=str(directory))

    def docker(self, *args, label="Docker 操作", **kwargs):
        return command(["docker", *args], label, self.env, **kwargs).stdout.strip()

    def compose(self, *args, **kwargs):
        profiles = [flag for profile in ["infra", *self.scenario["profiles"], "worker"]
                    for flag in ("--profile", profile)]
        return self.docker("compose", "-p", self.project, "-f", str(self.private / "compose.yaml"),
                           "--env-file", "/dev/null", *profiles, *args, **kwargs)

    def verify_images(self):
        for name in required_images(self.state["scenario"]):
            image = LAYOUT["release"]["images"][name]
            actual = self.docker("image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}",
                                 image["id"], label=f"映像 {name} 查核")
            require(actual == f"{image['id']} {self.state['platform']}", f"映像 {name} 版本或架構不符")

    def volume_names(self):
        return {LAYOUT["databases"][db]["volume"] for db in self.dbs} | {
            service["volume"] for service in self.services.values() if "volume" in service}

    def network_names(self, service):
        return set(self.services[service]["networks"])

    def all_networks(self):
        return set().union(*(self.network_names(name) for name in self.services))

    def resource_name(self, kind, logical):
        return LOCAL[f"{kind}Name"].format(project=self.project, **{kind: logical})

    def inspect(self, kind, identifier):
        return json.loads(self.docker(kind, "inspect", identifier, label=f"{kind} 查核"))[0]

    def volume_identity(self, logical):
        require(logical in self.volume_names(), "未知持久化掛載")
        return volume_identity(self.id, logical)

    def network_identity(self, logical, identifier, subnet):
        name = self.resource_name("network", logical)
        info = self.inspect("network", identifier)
        internal = logical not in PUBLISH_NETWORKS
        require(info["Name"] == name and info["Id"] == identifier and info["Labels"] == self.labels
                and info["Driver"] == "bridge" and info["Internal"] == internal and not info["EnableIPv6"]
                and [item["Subnet"] for item in info["IPAM"]["Config"]] == [subnet]
                and info["Options"].get(MASQUERADE) == "false"
                and (internal or info["Options"].get(HOST_BINDING) == LOOPBACK), "網路識別或隔離設定不符")
        return {"name": name, "id": identifier, "subnet": subnet, "internal": internal, "labels": self.labels}

    def create_resources(self):
        for args in (("network", "ls", "--format", "{{.Name}}"), ("ps", "-a", "--format", "{{.Names}}")):
            names = self.docker(*args).splitlines()
            require(not any(name == self.project or name.startswith((self.project + "_", self.project + "-"))
                            for name in names), "新 run 資源名稱已存在")
        require(not self.project_ids(), "新 run 已有 Compose 容器")
        paths = {key: layout["docker_path"](self.id, key) for key in sorted(self.volume_names())}
        (Path(self.state["dockerRoot"]) / self.id).mkdir(mode=0o700)
        for logical, path in paths.items():
            path.mkdir(mode=0o700)
            self.resources["volumes"][logical] = self.volume_identity(logical)
            self.save()
        occupied = host_ipv4_routes(self.env)
        identifiers = self.docker("network", "ls", "-q").splitlines()
        if identifiers:
            rows = self.docker("network", "inspect", "--format", "{{json .IPAM.Config}}", *identifiers)
            for row in rows.splitlines():
                for item in json.loads(row) or []:
                    if item.get("Subnet"):
                        network = ipaddress.ip_network(item["Subnet"])
                        if network.version == 4:
                            occupied.append(network)
        for logical in sorted(self.all_networks()):
            subnet = free_subnet(occupied)
            flags = ["--internal"] if logical not in PUBLISH_NETWORKS else ["--opt", f"{HOST_BINDING}={LOOPBACK}"]
            identifier = self.docker("network", "create", "--driver", "bridge", "--ipv6=false",
                                     "--subnet", subnet, "--opt", f"{MASQUERADE}=false", *flags,
                                     "--label", f"{OWNER_LABEL}={self.id}", self.resource_name("network", logical))
            require(re.fullmatch(r"[0-9a-f]{64}", identifier), "網路 ID 格式不符")
            self.resources["networks"][logical] = self.network_identity(logical, identifier, subnet)
            self.save()
        self.verify_resources()

    def project_ids(self):
        return self.docker("ps", "-aq", "--no-trunc", "--filter",
                           f"label=com.docker.compose.project={self.project}").splitlines()

    def container_service(self, info):
        labels = info["Config"]["Labels"]
        name = labels.get("com.docker.compose.service")
        require(labels.get(OWNER_LABEL) == self.id and labels.get("com.docker.compose.project") == self.project
                and name in self.services and labels.get("com.docker.compose.oneoff", "False").lower() == "false",
                "Compose 容器所有權或服務不符")
        return name

    def record_containers(self, changes=()):
        previous = self.resources["containers"]
        current = {}
        for identifier in self.project_ids():
            info = self.inspect("container", identifier)
            name = self.container_service(info)
            require(name not in current, "同服務出現多個容器")
            current[name] = {"id": info["Id"], "labels": dict(self.labels, **{
                "com.docker.compose.project": self.project, "com.docker.compose.service": name})}
        for name in (previous.keys() | current.keys()) - set(changes):
            require(previous.get(name) == current.get(name), "容器 ID 與保存的 run 不符")
        self.resources["containers"] = current
        self.save()

    def verify_resources(self):
        require(set(self.resources["volumes"]) == self.volume_names()
                and set(self.resources["networks"]) == self.all_networks(), "run 資源清單不完整")
        known = {record["id"] for record in self.resources["containers"].values()}
        for logical, volume in self.resources["volumes"].items():
            require(volume == self.volume_identity(logical), "原始掛載識別不符")
            consumers = self.docker("ps", "-aq", "--no-trunc", "--filter", "volume=" + volume["name"])
            require(set(consumers.splitlines()) <= known, "掛載已由其他容器使用")
        for logical, network in self.resources["networks"].items():
            require(network == self.network_identity(logical, network["id"], network["subnet"]), "原始網路識別不符")
            info = self.inspect("network", network["id"])
            require(set(info.get("Containers") or {}) <= known, "網路已有其他容器連入")

    def create_db_inputs(self):
        for directory in ("env", "secrets"):
            (self.private / directory).mkdir()
        for db in self.dbs:
            passwords = {role: secrets.token_hex(32) for role in DB_SECRETS[db]}
            for role, password in passwords.items():
                write_new(self.private / "secrets" / f"{db}-{role}.txt", password + "\n")
            write_new(self.private / "env" / f"{db}-db.env", db_env(db, passwords["postgres"]))

    def verify_db_inputs(self):
        for directory in ("env", "secrets"):
            private_dir(self.private / directory)
        used = set()
        for db in self.dbs:
            for role in DB_SECRETS[db]:
                path = self.private / "secrets" / f"{db}-{role}.txt"
                private_file(path)
                password = path.read_text()
                require(re.fullmatch(r"[0-9a-f]{64}\n", password) and password not in used, "DB 密碼檔格式或隔離不符")
                used.add(password)
            path = self.private / "env" / f"{db}-db.env"
            private_file(path)
            postgres = (self.private / "secrets" / f"{db}-postgres.txt").read_text().strip()
            require(path.read_text() == db_env(db, postgres), "DB 環境設定與密碼檔不符")

    def render(self, *args):
        command(["python3", "-I", "deploy/v1/render.py", self.id, *args],
                "storage 初始化" if args else "render", self.env, timeout=240)

    def published_ports(self, name):
        return {key: port for key, port in self.services[name]["ports"].items()
                if port.get("publish") and ("profile" not in port or port["profile"] in self.scenario["profiles"])}

    def service_volume(self, name):
        service = self.services[name]
        if service["stage"] != "infra":
            return None
        if "database" in service:
            return LAYOUT["databases"][service["database"]]["volume"]
        return service.get("volume")

    def compose_config(self):
        private_file(self.private / "compose.yaml")
        config = json.loads(self.compose("config", "--format", "json", label="Compose 設定查核"))
        require(not config.get("volumes") and set(config["services"]) == set(self.services),
                "Compose 不得建立卷或增減服務")
        for logical, record in self.resources["networks"].items():
            spec = config["networks"][logical]
            require(spec.get("external") is True and spec.get("name") == record["name"], "Compose 外部網路名稱不符")
        for name in self.services:
            service = config["services"].get(name)
            require(service is not None, f"Compose 缺少 {name}")
            image = LAYOUT["release"]["images"][image_for(self.services[name])]
            require(service.get("image") in (image["id"], image["ref"]) and service.get("pull_policy") == "never"
                    and not service.get("build"), f"{name} 映像未鎖定")
            require(service.get("labels", {}).get(OWNER_LABEL) == self.id
                    and set(service.get("networks", {})) == self.network_names(name)
                    and not service.get("network_mode") and not service.get("privileged")
                    and service.get("pid") != "host" and service.get("ipc") != "host"
                    and not service.get("devices") and not service.get("volumes_from")
                    and not service.get("external_links"), f"{name} 容器隔離設定不符")
            ports = service.get("ports", [])
            expected = {port["port"] for port in self.published_ports(name).values()}
            require(len(ports) == len(expected) and {port["target"] for port in ports} == expected
                    and all(port.get("host_ip") == LOOPBACK and port.get("published") in (None, "", "0", 0)
                            and port.get("protocol", "tcp") == "tcp" for port in ports), f"{name} 發布埠不符")
            self.verify_mounts(name, service.get("volumes", []))
        return config["services"]

    def verify_mounts(self, name, mounts):
        volume = self.service_volume(name)
        expected = None
        if volume:
            key = "postgresMount" if name.endswith("-db") else "s3Mount"
            expected = (self.resources["volumes"][volume]["name"], LAYOUT["storage"][key])
        found = []
        targets = [mount["target"] for mount in mounts]
        require(len(set(targets)) == len(targets), f"{name} 重複掛載目標")
        for mount in mounts:
            require(mount["type"] in ("bind", "tmpfs"), f"{name} 掛載類型不符")
            if mount["type"] == "tmpfs":
                continue
            source = Path(mount["source"])
            require(source.resolve(strict=True) == source, f"{name} 掛載路徑不符")
            if (str(source), mount["target"]) == expected:
                require(not mount.get("read_only"), f"{name} 持久化掛載唯讀")
                found.append(expected)
            else:
                require(source.is_relative_to(self.private) or
                        (source.is_relative_to(self.release) and mount.get("read_only") is True),
                        f"{name} 掛載超出私有 run 或唯讀發行包")
        require(found == ([expected] if volume else []), f"{name} 持久化掛載不符")

    def stop_recorded(self, names):
        running = []
        unavailable = []
        for name in names:
            if name in self.resources["containers"]:
                identifier = self.resources["containers"][name]["id"]
                try:
                    info = self.inspect("container", identifier)
                    require(self.container_service(info) == name and info["Id"] == identifier, "拒絕停止未知容器")
                except (LocalError, OSError, ValueError, KeyError):
                    unavailable.append(name)
                    continue
                if info["State"]["Running"]:
                    running.append(identifier)
        if running:
            self.docker("stop", "--time", "20", *running, label="停止本 run 容器")
        require(not unavailable, "無法確認部分容器的原始識別")

    def verify_container(self, name, info, *, running=False):
        image = LAYOUT["release"]["images"][image_for(self.services[name])]
        require((not running or info["State"]["Running"]) and info["Image"] == image["id"],
                f"{name} 程序或映像不符")
        networks = info["NetworkSettings"]["Networks"]
        expected = {self.resources["networks"][key]["name"]: self.resources["networks"][key]["id"]
                    for key in self.network_names(name)}
        require(set(networks) == set(expected) and all(
            value["NetworkID"] == expected[key] or (not info["State"]["Running"] and not value["NetworkID"])
            for key, value in networks.items()), f"{name} 實際網路不符")
        self.verify_mounts(name, [{"type": mount["Type"], "source": mount.get("Source"),
                                   "target": mount["Destination"], "read_only": not mount["RW"]}
                                  for mount in info["Mounts"]])
        bindings = info["HostConfig"].get("PortBindings") or {}
        require(set(bindings) == {f"{port['port']}/tcp" for port in self.published_ports(name).values()}
                and all(len(ports) == 1 and ports[0]["HostIp"] == LOOPBACK for ports in bindings.values()),
                f"{name} 實際發布設定不符")

    def start(self, names, *, wait=True, preserve=False):
        if not names:
            return
        args = ["up", "-d", "--no-deps", "--no-build", "--pull", "never"]
        if wait:
            args += ["--wait", "--wait-timeout", str(WAIT_SECONDS)]
        if preserve:
            args.append("--no-recreate")
        changes = [name for name in names if not preserve or name not in self.resources["containers"]]
        try:
            self.compose(*args, *names, label="啟動 " + ", ".join(names), timeout=WAIT_SECONDS + 30)
        finally:
            # Capture containers even when Compose has only partially succeeded.
            self.record_containers(changes=changes)
        for name in names:
            record = self.resources["containers"].get(name)
            require(record is not None, f"缺少 {name} 容器")
            self.verify_container(name, self.inspect("container", record["id"]), running=True)

    def verify_pgdata(self):
        # PostgreSQL's image entrypoint would otherwise initialize an empty
        # damaged volume on restart. Probe only the identified volume, read-only.
        image = LAYOUT["release"]["images"]["postgres"]["id"]
        mount = LAYOUT["storage"]["postgresMount"]
        for db in self.dbs:
            database = LAYOUT["databases"][db]
            volume = self.resources["volumes"][database["volume"]]["name"]
            existing = database["service"] in self.resources["containers"] or db in self.state["initializedDatabases"]
            probe = ('test "$(cat "$PGDATA/PG_VERSION")" = 16 && test -s "$PGDATA/global/pg_control"'
                     if existing else 'entries=$(ls -A "$PGDATA"); test -z "$entries"')
            self.docker("run", "--rm", "--pull=never", "--network", "none", "--read-only",
                        "--label", f"{OWNER_LABEL}={self.id}", "--mount",
                        f"type=bind,source={volume},target={mount},readonly",
                        "--entrypoint", "/bin/sh", image, "-ec", probe, label=f"{db} 原始資料目錄查核")

    def wait_for(self, label, probe):
        deadline = time.monotonic() + WAIT_SECONDS
        while time.monotonic() < deadline:
            if probe():
                return
            time.sleep(1)
        raise LocalError(f"{label} 未就緒")

    def exec_probe(self, name, *args):
        try:
            result = command(["docker", "exec", self.resources["containers"][name]["id"], *args],
                             f"{name} 探針", self.env, timeout=10, check=False)
        except LocalError:
            return False
        return result.returncode == 0

    def refresh_endpoints(self, *names):
        for name in names:
            for key, port in self.published_ports(name).items():
                published = self.compose("port", name, str(port["port"]), label=f"{name} 動態埠")
                match = re.fullmatch(r"127\.0\.0\.1:(\d+)", published)
                require(match and 0 < int(match[1]) < 65536, f"{name} 動態埠未限定回環")
                self.state["endpoints"][f"{name}/{key}"] = f"https://{published}"
        self.save()

    def https_ready(self, endpoint, path, status=200, content_type=None):
        port = int(self.state["endpoints"][endpoint].rsplit(":", 1)[1])
        ca = self.private / "tls/ca.crt"
        context = ssl.create_default_context(cafile=str(ca))
        connection = http.client.HTTPSConnection(LOOPBACK, port, context=context, timeout=10)
        try:
            connection.request("GET", path)
            response = connection.getresponse()
            return response.status == status and (content_type is None or
                       response.getheader("Content-Type", "").lower().startswith(content_type))
        except (OSError, http.client.HTTPException):
            return False
        finally:
            connection.close()

    def configured_routes(self, name):
        path = self.private / "config" / (name + ".json")
        if not path.exists():
            return False
        private_file(path)
        routes = json.loads(path.read_text())
        require(isinstance(routes, list), f"{name} 路由設定格式不符")
        return bool(routes)

    def configured_scope(self, config, name):
        env = config[name].get("environment", {})
        scope = [env.get(key) for key in ("AIREDALE_ORGANIZATION_ID", "AIREDALE_WORKSPACE_ID")]
        if not any(scope):
            require(env.get("AIREDALE_SOURCE_SYNC") != "1", "來源同步缺少工作區身分")
            return False
        require(all(value and re.fullmatch(r"[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}", value)
                    for value in scope), f"{name} 工作區身分設定不完整")
        return True

    def verify_dmz(self):
        self.wait_for("DMZ TLS 轉接", lambda: self.exec_probe("airedale-api", "curl", "-q", "--noproxy", "*", "-fsS",
            "--max-time", "5", "--cacert", "/run/v1/tls/ca.crt", "https://dmz-egress:8443/readyz"))
        require(self.exec_probe("dmz-egress", "sh", "-ec", 'test "$(cat /proc/sys/net/ipv4/ip_forward)" = 0'),
                "DMZ 轉接仍允許 IP forwarding")
        for name, network, port in (("dmz-egress", "dmz-edge", 8443), ("dmz-egress", "dmz-edge", 9443),
                                    ("gateway", "airedale-edge", 8443), ("airedale-api", "airedale-edge", 8080),
                                    ("airedale-db", "airedale-data", 5432)):
            info = self.inspect("container", self.resources["containers"][name]["id"])
            actual = self.resources["networks"][network]
            address = ipaddress.IPv4Address(info["NetworkSettings"]["Networks"][actual["name"]]["IPAddress"])
            require(address in ipaddress.ip_network(actual["subnet"]), "DMZ 反向探針位址不符")
            # Count TCP connects. An HTTP error or invalid TLS response is not
            # evidence of a blocked reverse connection.
            result = command(["docker", "exec", self.resources["containers"]["receiver"]["id"], "curl",
                              "-q", "--noproxy", "*", "--silent", "--output", "/dev/null", "--write-out", "%{num_connects}",
                              "--connect-timeout", "3", "--max-time", "5", f"http://{address}:{port}/"],
                             "DMZ 反向探針", self.env, timeout=10, check=False)
            require(result.returncode in (7, 28) and result.stdout == "0", "DMZ 反向連線未被拒絕")

    def up(self):
        self.state["endpoints"] = {}
        self.state["pending"] = {}
        self.state.pop("failure", None)
        self.phase("preflight")
        self.record_containers()
        self.verify_resources()
        for name, record in self.resources["containers"].items():
            self.verify_container(name, self.inspect("container", record["id"]))
        # Block old service writes before validating the databases again.
        self.stop_recorded(name for name, service in self.services.items() if service["stage"] != "infra")
        path, manifest, digest = verify_release(self.release, self.state["scenario"])
        require(path == self.release and manifest["sha"] == self.state["sha"]
                and manifest["platform"] == self.state["platform"] and digest == self.state["manifestSha256"],
                "同一 run 的發行版本或摘要已變更")
        self.verify_db_inputs()
        self.verify_images()
        self.verify_pgdata()
        self.render()
        config = self.compose_config()
        for name in LAYOUT["profiles"]["worker"]:
            self.configured_scope(config, name)

        self.phase("infra")
        infra = [name for name, service in self.services.items() if service["stage"] == "infra"]
        self.start(infra, preserve=True)
        for db in self.dbs:
            name = LAYOUT["databases"][db]["service"]
            self.wait_for(name, lambda: self.exec_probe(name, *self.services[name]["health"]["exec"]))
        for name in infra:
            if name.endswith("-s3"):
                info = self.inspect("container", self.resources["containers"][name]["id"])
                require(info["State"].get("Health", {}).get("Status") == "healthy", f"{name} TLS 健康檢查未通過")

        self.phase("db-init")
        for db in self.dbs:
            command(["scripts/ops/v1.sh", "init", self.id, db], f"{db} 受控驗庫", self.env, timeout=300)
            if db not in self.state["initializedDatabases"]:
                self.state["initializedDatabases"].append(db)
                self.save()
        self.phase("storage")
        self.render("storage")
        self.state["storageInitialized"] = True
        self.phase("gateway")
        self.start(["gateway"], wait=False)
        self.refresh_endpoints("gateway")

        # Receiver requires a separate, provisioned route even in a fresh DMZ.
        receiver = "receiver" in self.services and self.configured_routes("receiver")
        if receiver:
            self.start(["receiver"])
            self.refresh_endpoints("receiver")
        # Render actual public origins before starting the business APIs.
        self.render()
        config = self.compose_config()
        self.phase("api")
        self.start([name for name, service in self.services.items() if service["stage"] == "api"])
        for endpoint in self.state["endpoints"]:
            if endpoint.startswith("gateway/"):
                for path, status, content in (("/healthz", 200, None), ("/readyz", 200, None),
                                              ("/", 200, "text/html"), ("/api/v1/auth/session", 401, "application/json")):
                    self.wait_for(f"{endpoint} {path}", lambda: self.https_ready(endpoint, path, status, content))
            elif endpoint == "receiver/https":
                self.wait_for("receiver /readyz", lambda: self.https_ready(endpoint, "/readyz"))

        pending = self.state["pending"]
        self.phase("scoped")
        if "receiver" in self.services:
            if receiver:
                self.start(["dmz-egress"])
                self.verify_dmz()
                pending["dmz-egress"] = "待驗實際取件與 ACK"
            else:
                pending["receiver"] = "尚無受控路由"
                pending["dmz-egress"] = "尚無 Receiver 路由"
        for name in LAYOUT["profiles"]["worker"]:
            if self.configured_scope(config, name):
                self.start([name])
                pending[name] = "待以工作進度與收據查驗實際工作"
            else:
                pending[name] = "尚無完整工作區身分"
        self.verify_resources()
        self.phase("ready")
        print(f"run {self.id} 已完成基礎與啟用的 HTTP 就緒檢查，待驗項目見 private/state.json")


def run_root(run_id):
    require(re.fullmatch(LOCAL["runIdPattern"], run_id), "run ID 格式不符")
    return ROOT / LOCAL["root"].format(runId=run_id)


def new_run(scenario, directory):
    require(scenario in LAYOUT["scenarios"], "未知部署組合")
    require((ROOT / "deploy/v1/render.py").is_file(), "尚缺 deploy/v1/render.py")
    release, manifest, digest = verify_release(Path(directory), scenario)
    run_id = secrets.token_hex(12)
    docker_root = layout["docker_path"](run_id, LAYOUT["databases"]["airedale"]["volume"]).parent.parent
    require(docker_root.is_dir(), "請先建立本卡 Docker 根目錄")
    endpoint = discover_docker()
    root = run_root(run_id)
    for parent in (root.parent.parent, root.parent):
        parent.mkdir(exist_ok=True)
        private_dir(parent, parent=True)
    root.mkdir()
    for name in ("private", "evidence"):
        (root / name).mkdir()
    state = {"layoutVersion": LAYOUT["layoutVersion"], "dockerRoot": str(docker_root), "storageInitialized": False,
             "runId": run_id, "project": LOCAL["project"].format(runId=run_id), "scenario": scenario,
             "sha": manifest["sha"], "platform": manifest["platform"], "manifestSha256": digest,
             "releaseDir": str(release), "ownerUid": os.getuid(), "dockerHost": endpoint,
             "phase": "allocating", "endpoints": {}, "initializedDatabases": [],
             "databaseOperators": {"airedale": LAYOUT["databases"]["airedale"]["roles"]["ops"]},
             "resources": {"labels": {OWNER_LABEL: run_id}, "volumes": {}, "networks": {}, "containers": {}}}
    run = Run(run_id, state)
    with run.lock():
        run.save()
        try:
            run.docker_setup(new=True)
            run.verify_images()
            run.create_db_inputs()
            run.create_resources()
            run.phase("render")
            run.render()
            run.compose_config()
            run.phase("new")
        except (Exception, KeyboardInterrupt) as exc:
            run.failure(exc)
            raise
    print(run_id)


def check_recovery_hold(run):
    hold = run.private / "recovery-hold.json"
    try:
        if not os.path.lexists(hold):
            # lexists also returns False on lookup errors. Only ENOENT permits up.
            try:
                hold.lstat()
            except FileNotFoundError:
                private_dir(run.private)
                return
    except OSError:
        raise LocalError("無法確認復原停領狀態，拒絕啟動並保留現場") from None
    raise LocalError("復原停領中，拒絕啟動並保留現場")


def existing_run(action, run_id):
    root = run_root(run_id)
    for parent in (root.parent.parent, root.parent):
        private_dir(parent, parent=True)
    for path in (root, root / "private", root / "evidence"):
        private_dir(path)
    state_path = root / LOCAL["paths"]["state"]
    private_file(state_path)
    # Acquire the lock before reading mutable state a second time.
    run = Run(run_id, json.loads(state_path.read_text()))
    with run.lock():
        private_file(state_path)
        run = Run(run_id, json.loads(state_path.read_text()))
        if action == "up":
            check_recovery_hold(run)
        run.docker_setup()
        if action == "stop":
            try:
                run.state["endpoints"] = {}
                run.phase("stopping")
                run.record_containers()
                run.stop_recorded(run.services)
                run.phase("stopped")
                print(f"run {run_id} 已停止，保留私有狀態、容器、掛載與網路")
            except (Exception, KeyboardInterrupt) as exc:
                run.failure(exc)
                raise
            return
        try:
            require((ROOT / "scripts/ops/v1.sh").is_file(), "尚缺 scripts/ops/v1.sh")
            run.up()
        except (Exception, KeyboardInterrupt) as exc:
            try:
                run.stop_recorded(run.services)
            except (Exception, KeyboardInterrupt):
                print(f"run {run_id} 未能確認全部自有容器已停止", file=sys.stderr)
            run.failure(exc)
            raise


def interrupt(_signum, _frame):
    raise KeyboardInterrupt


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, interrupt)
    require(Path.cwd().resolve() == ROOT, "請從儲存庫根目錄執行")
    args = sys.argv[1:]
    if len(args) == 3 and args[0] == "new":
        new_run(args[1], args[2])
    elif len(args) == 2 and args[0] in ("up", "stop"):
        existing_run(args[0], args[1])
    else:
        raise LocalError("用法 local.sh new <airedale|dmz> <release-dir> | up <runId> | stop <runId>")


if __name__ == "__main__":
    try:
        main()
    except (Exception, KeyboardInterrupt) as exc:
        reason = str(exc) if isinstance(exc, LocalError) else type(exc).__name__
        print(f"local 停止（{reason}）", file=sys.stderr)
        sys.exit(1)
