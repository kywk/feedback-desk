"""Read-only diagnosis of an explicitly selected V1 local run."""

from collections import Counter
from contextlib import ExitStack
from datetime import datetime
import fcntl
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import ssl
import stat
import sys
import uuid

# The Make target uses isolated Python and disables bytecode writes.
ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from scripts.ops import v1 as ops
from scripts.release import local


LAYOUT = local.LAYOUT
UUID = r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}"
FULL_ID = r"[0-9a-f]{64}"
ERRORS = (ops.Refused, local.LocalError, OSError, ValueError, KeyError, TypeError,
          AttributeError, IndexError, http.client.HTTPException)
USAGE = """用法
  make doctor RUN_ID=<runId>
  make doctor RUN_ID=<runId> COLLIE_HEALTH=1 COLLIE_ORG_ID=<uuid> COLLIE_WORKSPACE_ID=<uuid> < session-file
選配診斷須以私有檔（0600）或管線從 stdin 傳入人員工作階段。
診斷程式退出碼 0 為必要查核通過，1 為查核失敗，2 為輸入錯誤。"""
DB_HINT = "查核原庫識別、init journal、Flyway V1、dbcheck 與角色權限，保留現場。"
DB_HINTS = {
    "database-not-initialized": "依維運契約核對初始化狀態，確認當次原庫與私有紀錄。",
    "init-incomplete": "初始化紀錄未完整，保留現場並由維運人員對帳。",
    "init-identity-mismatch": "核對兩份 init journal 與原始卷、網路及發行摘要。",
    "existing-history-mismatch": "原庫識別或 V1 歷史不符，保留原庫及故障證據。",
    "flyway-validate-failed": "Flyway validate 未通過，請核對已驗證的同版 V1 遷移與歷史。",
    "dbcheck-failed": "dbcheck 未通過，請核對 V1 校驗碼、指紋、結構與應用權限。",
    "role-check-mismatch": "維運角色或跨庫權限異常，請交受控維運流程查核。",
}


class Report:
    def __init__(self):
        self.failed = False

    def ok(self, name, detail=""):
        print(f"OK {name} {detail}".rstrip())

    def pending(self, name, detail):
        print(f"PENDING {name} {detail}")

    def warn(self, name, detail):
        print(f"WARN {name} {detail}")

    def fail(self, name, detail):
        self.failed = True
        print(f"FAIL {name} {detail}")

    def check(self, name, action, hint):
        try:
            action()
        except ERRORS:
            # Commands, state and exceptions may contain credentials or URLs.
            self.fail(name, hint)
            return False
        self.ok(name)
        return True


def lock_existing(stack, path, *, required=True):
    try:
        stream = os.fdopen(ops.private_file(path), "rb")
    except FileNotFoundError:
        ops.require(not required, "missing-lock")
        return False
    stack.enter_context(stream)
    fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
    return True


class RunDocker(ops.Docker):
    def __init__(self, run):
        # Use the recorded local socket and the run's isolated client config.
        self.env = run.env

    def call(self, args, **kwargs):
        if args[0] == "run":
            args = ["run", "--dns=127.0.0.1", *args[1:]]
        return super().call(args, **kwargs)


class DatabaseCheck(ops.Run):
    """Reuse only the maintenance read and one-off job helpers."""

    def __init__(self, run, manifest, db, container):
        self.private, self.run_id, self.project = run.private, run.id, run.project
        self.state, self.release, self.manifest = run.state, run.release, manifest
        self.request_id = uuid.uuid4().hex
        self.db = db
        definition = LAYOUT["databases"][db]
        self.service, self.db_release = definition["service"], definition["releaseDir"]
        self.docker = RunDocker(run)
        self.images = local.required_images(run.state["scenario"])
        network = run.resources["networks"][f"{db}-data"]
        volume = run.resources["volumes"][definition["volume"]]
        self.network_id = network["id"]
        peer = container["NetworkSettings"]["Networks"][network["name"]]
        address = ipaddress.IPv4Address(peer["IPAddress"])
        ops.require(network["internal"] and address in ipaddress.ip_network(network["subnet"])
                    and self.service in (peer.get("Aliases") or []), "database-network-mismatch")
        self.db_ip = str(address)
        mount = LAYOUT["storage"]["postgresMount"]
        mounts = [m for m in container["Mounts"] if m["Destination"] == mount]
        ops.require(len(mounts) == 1 and mounts[0]["Type"] == "volume"
                    and mounts[0]["Name"] == volume["name"] and mounts[0]["RW"]
                    and not any(m["Destination"].startswith(mount + "/") for m in container["Mounts"]),
                    "database-volume-mismatch")
        self.binding = {
            "runId": run.id, "sha": run.state["sha"], "manifestSha256": run.state["manifestSha256"],
            "db": db, "volume": volume["name"], "volumeCreatedAt": volume["createdAt"],
            "networkId": self.network_id,
        }
        journal = run.private / "journal"
        ops.private_dir(journal)
        self.started = journal / f"{db}-init.started.json"
        self.verified = journal / f"{db}-init.verified.json"

    def job(self, image, args, env, **kwargs):
        if image == "flyway":
            ops.require(args == ["validate"], "diagnostic-validation-only")
            # JDBC session defaults to read-only as well as the validation action.
            env = dict(env, FLYWAY_URL=env["FLYWAY_URL"] + "?options=-c%20default_transaction_read_only%3Don")
        return super().job(image, args, env, **kwargs)

    def verify(self):
        ops.require(self.db in self.state["initializedDatabases"], "database-not-initialized")
        system_id = self.initialization(required=True)
        migration = self.file(f"{self.db_release}/migrations/V1__init.sql")
        ops.require(list(migration.parent.iterdir()) == [migration], "migration-set-mismatch")
        passwords = self.passwords(("postgres", "migrator", "app", "vault", "ops"))
        readonly = {"PGOPTIONS": "-c default_transaction_read_only=on"}
        admin = LAYOUT["databases"][self.db]["roles"]["admin"]
        catalog = self.psql((ops.HERE / "v1-preflight.sql").read_bytes(), admin, passwords["postgres"],
                            reason="preflight-failed", env=readonly)
        ops.require(catalog == f"{system_id}|history", "existing-history-mismatch")
        self.flyway("validate", migration, passwords["migrator"])
        manifest_mount = f"/opt/v1/{self.db_release}/manifest.json"
        result = self.job("go-service", ["verify", self.db, manifest_mount],
                          {"DATABASE_URL": self.dsn(passwords["app"])},
                          entrypoint="/opt/v1/ops/dbcheck",
                          mounts=[ops.bind_mount(self.artifact("dbcheck"), "/opt/v1/ops/dbcheck"),
                                  ops.bind_mount(self.file(f"{self.db_release}/manifest.json"), manifest_mount)])
        ops.require(result.returncode == 0, "dbcheck-failed")
        ops.require(self.psql((ops.HERE / "v1-role-check.sql").read_bytes(), admin, passwords["postgres"],
                              reason="role-check-failed", env=readonly) == "t", "role-check-mismatch")
        roles = {"ops": f"{self.db}_operator"}
        if "vault" in LAYOUT["databases"][self.db]["roles"]:
            roles["vault"] = LAYOUT["databases"][self.db]["roles"]["vault"]
        for role, login in roles.items():
            ops.require(self.psql(b"SELECT current_user;", login, passwords[role],
                                  reason="maintenance-login-failed", env=readonly) == login,
                        "maintenance-login-mismatch")

    def snapshot(self, scope, session):
        manifest_mount = f"/opt/v1/{self.db_release}/manifest.json"
        entrypoint = "/opt/v1/ops/collie-health"
        result = self.job("go-service", [], {
            "DATABASE_URL": self.dsn(self.passwords(("app",))["app"]),
            "DB_MANIFEST": manifest_mount, "COLLIE_ORG_ID": scope[0], "COLLIE_WORKSPACE_ID": scope[1],
        }, entrypoint=entrypoint, data=session,
            mounts=[ops.bind_mount(self.artifact("collie-health"), entrypoint),
                    ops.bind_mount(self.file(f"{self.db_release}/manifest.json"), manifest_mount)])
        ops.require(result.returncode == 0, "health-unavailable")
        return summarize_health(json.loads(result.stdout))


def session_input():
    info = os.fstat(sys.stdin.fileno())
    if stat.S_ISREG(info.st_mode):
        ops.require(info.st_uid == os.getuid() and not info.st_mode & 0o077, "unsafe-session-file", status=2)
    else:
        ops.require(stat.S_ISFIFO(info.st_mode), "session-stdin-required", status=2)
    raw = sys.stdin.buffer.read(512)
    ops.require(len(raw) < 512 and re.fullmatch(rb"[A-Za-z0-9_-]+(?:\r?\n)?", raw),
                "invalid-session-input", status=2)
    return raw


def count(value):
    ops.require(type(value) is int and value >= 0, "invalid-health-count")
    return value


def instant(value):
    parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    ops.require(parsed.tzinfo is not None, "invalid-health-time")
    return parsed


def rows(snapshot, name):
    items = snapshot[name]
    ops.require(isinstance(items, list) and all(isinstance(row, dict) for row in items), "invalid-health-rows")
    return items


def summarize_health(snapshot):
    # Publish only fixed metric names and numbers. Source IDs, trace hashes,
    # agent identities and any unexpected fields remain in the child output.
    states = ("pending", "leased", "completed", "failed", "cancelled", "reconciling", "quarantined")
    queue = dict.fromkeys(states, 0)
    expired = wait = 0
    seen = set()
    now = instant(snapshot["at"])
    for row in rows(snapshot, "queue"):
        state = row["state"]
        ops.require(state in queue and state not in seen, "invalid-queue-state")
        seen.add(state)
        queue[state] = count(row["total"])
        leases = count(row["expired"])
        ops.require(leases <= queue[state] and (state == "leased" or leases == 0), "invalid-expired-count")
        expired += leases
        if state == "pending" and queue[state]:
            wait = max(0, int((now - instant(row["earliest"])).total_seconds()))
    sources = rows(snapshot, "sources")
    ops.require(all(row["kind"] in ("builtin", "airedale", "jira", "gitlab") for row in sources),
                "invalid-source-kind")
    errors = sum(count(row["errors"]) for row in sources)
    unseen = sum(row["kind"] != "builtin" and row["last_success_at"] is None for row in sources)
    connections = Counter(row["health"] for row in rows(snapshot, "connections"))
    health = ("healthy", "unknown", "degraded", "unhealthy")
    ops.require(set(connections) <= set(health), "invalid-connection-health")
    overdue = sum(count(row["overdue"]) for row in rows(snapshot, "tasks"))
    receipts = sum(count(row["total"]) for row in rows(snapshot, "receipts")
                   if row["state"] in ("pending", "reconciling", "failed"))
    agents = rows(snapshot, "agents")
    return (
        "queue " + " ".join(f"{name}={queue[name]}" for name in states)
        + f" expired={expired} oldest_wait_seconds={wait}",
        f"sources visible={len(sources)} cursor_errors={errors} without_success={unseen}",
        "connections " + " ".join(f"{name}={connections[name]}" for name in health),
        f"tasks overdue={overdue} receipts_to_review={receipts} agents_seen={sum(row['last_seen_at'] is not None for row in agents)}"
        + f" agents_total={len(agents)}",
        bool(expired or errors or unseen or connections["unknown"] or connections["degraded"]
             or connections["unhealthy"] or overdue or receipts or queue["failed"]
             or queue["reconciling"] or queue["quarantined"]),
    )


def bound_ports(run, name, info):
    published = run.published_ports(name)
    bindings = info["NetworkSettings"].get("Ports") or {}
    active = {key: value for key, value in bindings.items() if value}
    ops.require(set(active) == {f"{port['port']}/tcp" for port in published.values()},
                "publication-mismatch")
    endpoints = {}
    for key, port in published.items():
        binding, = active[f"{port['port']}/tcp"]
        host_port = binding["HostPort"]
        ops.require(binding["HostIp"] == local.LOOPBACK and re.fullmatch(r"[0-9]{1,5}", host_port)
                    and 0 < int(host_port) < 65536, "non-loopback-publication")
        endpoints[f"{name}/{key}"] = int(host_port)
    return endpoints


def verify_mounts(run, name, info):
    spec = run.services[name]
    for mount in info["Mounts"]:
        if mount["Type"] == "bind":
            source = Path(mount["Source"]).resolve(strict=True)
            ops.require(source.is_relative_to(run.private) or
                        (source.is_relative_to(run.release) and not mount["RW"]), "foreign-bind")
    expected = []
    if "artifact" in spec:
        expected.append(LAYOUT["release"]["artifacts"][spec["artifact"]]["path"])
        if spec["role"] != "vault":
            expected.append(LAYOUT["databases"][spec["database"]]["releaseDir"] + "/manifest.json")
    if name == "gateway":
        expected.extend(LAYOUT["routes"][site]["webRoot"].rstrip("/") for site in ("airedale", "collie")
                        if site in run.dbs)
    for relative in expected:
        path = run.release / relative
        mount, = [m for m in info["Mounts"] if m["Destination"] == "/opt/v1/" + relative]
        ops.require(mount["Type"] == "bind" and not mount["RW"]
                    and Path(mount["Source"]).resolve(strict=True) == path
                    and ((path / "index.html").is_file() if name == "gateway" else path.is_file()),
                    "release-mount-mismatch")


def https_probe(ca, port, path, status, content_type):
    ops.private_dir(ca.parent)
    os.close(ops.private_file(ca))
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    context.load_verify_locations(cafile=str(ca))
    connection = http.client.HTTPSConnection(local.LOOPBACK, port, context=context, timeout=10)
    try:
        connection.request("GET", path)
        response = connection.getresponse()
        ops.require(response.status == status and (content_type is None or
                    response.getheader("Content-Type", "").lower().startswith(content_type)), "unexpected-http")
    finally:
        connection.close()


def routes(run, name):
    try:
        value = ops.read_private_json(run.private / "config" / (name + ".json"))
    except FileNotFoundError:
        return False
    ops.require(isinstance(value, list), "invalid-routes")
    return bool(value)


def configured(run, name):
    if run.services[name]["stage"] != "scoped":
        return True
    ops.private_dir(run.private / "config")
    if name in ("receiver", "dmz-egress"):
        return routes(run, "receiver")
    ops.private_dir(run.private / "env")
    keys = ("COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID", "COLLIE_WORKER_USER")
    env = {}
    with os.fdopen(ops.private_file(run.private / "env" / f"{name}.env"), "r") as stream:
        for line in stream:
            key, sep, value = line.rstrip("\n").partition("=")
            if sep and key in keys:
                env[key] = value
    scope = run.configured_scope({name: {"environment": env}}, name)
    if name == "collie-native":
        return scope and routes(run, name) and ("receiver" not in run.services or routes(run, "receiver"))
    return scope


class Doctor:
    def __init__(self, report):
        self.report = report
        self.containers = {}
        self.endpoints = {}

    def select_run(self, run_id, stack):
        root = local.run_root(run_id)
        for directory in (root.parent.parent, root.parent):
            ops.private_dir(directory, private=False)
        for directory in (root, root / "private"):
            ops.private_dir(directory)
        private = root / "private"
        lock_existing(stack, private / "local.lock")
        self.ops_locked = lock_existing(stack, private / "ops.lock", required=False)
        state = ops.read_private_json(private / "state.json")
        ops.require(type(state.get("ownerUid")) is int, "invalid-owner")
        self.run = local.Run(run_id, state)
        initialized = state["initializedDatabases"]
        ops.require(isinstance(initialized, list) and set(initialized) <= set(self.run.dbs)
                    and len(set(initialized)) == len(initialized)
                    and state["databaseOperators"] == {db: f"{db}_operator" for db in self.run.dbs},
                    "invalid-db-state")

    def verify_version(self):
        run = self.run
        release, self.manifest, digest = local.verify_release(run.release, run.state["scenario"])
        ops.require(release == run.release and self.manifest["sha"] == run.state["sha"]
                    and self.manifest["platform"] == run.state["platform"]
                    and digest == run.state["manifestSha256"], "version-mismatch")
        run.docker_setup()
        run.verify_images()

    def verify_resources(self):
        run = self.run
        records = run.resources["containers"]
        ops.require(set(records) <= set(run.services)
                    and all(re.fullmatch(FULL_ID, record["id"]) for record in records.values())
                    and all(re.fullmatch(FULL_ID, record["id"]) for record in run.resources["networks"].values()),
                    "invalid-resource-id")
        run.verify_resources()
        ids = {record["id"] for record in records.values()}
        ops.require(len(ids) == len(records) and set(run.project_ids()) == ids, "container-set-mismatch")
        for name, record in records.items():
            info = run.inspect("container", record["id"])
            ops.require(info["Id"] == record["id"] and run.container_service(info) == name
                        and record["labels"] == dict(run.labels, **{
                            "com.docker.compose.project": run.project, "com.docker.compose.service": name}),
                        "container-mismatch")
            host = info["HostConfig"]
            ops.require(not host.get("Privileged") and host.get("ReadonlyRootfs")
                        and host.get("PidMode") != "host" and host.get("IpcMode") != "host"
                        and not host.get("Devices") and not host.get("VolumesFrom"), "container-isolation-mismatch")
            run.verify_container(name, info)
            verify_mounts(run, name, info)
            if info["State"]["Running"]:
                self.endpoints.update(bound_ports(run, name, info))
            self.containers[name] = info

    def check_services(self):
        run, report = self.run, self.report
        healthy = set()
        for name in run.services:
            info = self.containers.get(name)
            running = bool(info and info["State"]["Running"])
            try:
                enabled = configured(run, name)
            except ERRORS:
                report.fail(name, "查核私有工作區身分與來源路由設定。")
                continue
            if not enabled:
                if running:
                    report.fail(name, "程序與受控設定不一致，請查核當次 run。")
                else:
                    report.pending(name, "尚無完整受控身分或路由，請依部署契約配置。")
                continue
            if not running:
                report.fail(name, "程序缺少或已停止，請查核故障紀錄並依同版復工流程處理。")
                continue
            if name not in ("collie-worker", "collie-native", "dmz-egress"):
                if info["State"].get("Health", {}).get("Status") != "healthy":
                    report.fail(name, "容器健康探針未通過，請查核對應服務及依賴。")
                    continue
            healthy.add(name)
            report.ok(name, "程序運作" if name in ("collie-worker", "collie-native", "dmz-egress") else "容器健康探針")
        return healthy

    def probes(self, healthy):
        run, report = self.run, self.report
        expected = {key: f"https://{local.LOOPBACK}:{port}" for key, port in self.endpoints.items()}
        if run.state["endpoints"] != expected:
            report.fail("endpoints", "已公布端點與實際回環發布埠不符，請查核同版復工狀態。")
        ca = run.private / "tls/ca.crt"
        for name, port in self.endpoints.items():
            checks = (("/readyz", 200, None),) if name == "receiver/https" else (
                ("/healthz", 200, None), ("/readyz", 200, None), ("/", 200, "text/html"),
                ("/api/v1/auth/session", 401, "application/json"),
            )
            for path, status, content in checks:
                report.check(f"{name} {path}", lambda: https_probe(ca, port, path, status, content),
                             "查核當次 TLS CA、代理、API 與驗庫狀態。")
        if "collie-vault" in healthy and "collie-management" in healthy:
            socket = LAYOUT["storage"]["vaultSocket"]
            report.check("vault/socket", lambda: ops.require(run.exec_probe("collie-management", "sh", "-ec",
                'test -S "$1" && test "$(stat -c %a "$1")" = 660 && test -w "$1"', "sh", socket),
                "vault-socket"), "查核 Vault socket 歸屬及 0660 權限。")
            report.pending("vault/authorization", "待具身分的 Vault 操作驗收。")
        if {"dmz-egress", "receiver", "collie-management"} <= healthy:
            report.check("dmz/probes", run.verify_dmz, "查核 DMZ TLS 轉接、網路隔離及反向連線拒絕。")
            report.pending("dmz/receipts", "待受控取件與 ACK 對帳。")
        for name in ("collie-worker", "collie-native"):
            if name in healthy:
                report.pending(name + "/progress", "待查核佇列、來源與收據的實際進度。")

    def databases(self, healthy):
        run, report = self.run, self.report
        verified = {}
        for db in run.dbs:
            service = LAYOUT["databases"][db]["service"]
            if service not in healthy or not self.ops_locked:
                report.fail(db + "/verify", "需當次健康 DB 與既有維運鎖，請查核初始化及故障紀錄。")
                continue
            try:
                check = DatabaseCheck(run, self.manifest, db, self.containers[service])
                check.verify()
            except ops.Refused as err:
                report.fail(db + "/verify", DB_HINTS.get(err.reason, DB_HINT))
                continue
            except ERRORS:
                report.fail(db + "/verify", DB_HINT)
                continue
            verified[db] = check
            report.ok(db + "/verify", "原庫、Flyway V1、指紋、結構及角色")
        return verified

    def health(self, verified, scope):
        report = self.report
        if scope is None:
            if "collie" in self.run.dbs:
                report.pending("collie-health", "可用 COLLIE_HEALTH=1、工作區範圍及受保護的 stdin 工作階段查核。")
            return
        started = ops.timestamp()
        scope_hash = hashlib.sha256(("\0".join(scope)).encode()).hexdigest()
        result = "failed"
        try:
            ops.require("collie" in verified, "collie-not-verified")
            *metrics, attention = verified["collie"].snapshot(scope, session_input())
            report.ok("collie-health", "已取得授權健康快照")
            for metric in metrics:
                print(f"  {metric}")
            if attention:
                report.warn("collie-health/review", "請依核准流程查核來源、等待與逾期工作及收據。")
            result = "success"
        except ops.Refused as err:
            report.fail("collie-health", "查核驗庫、工作區管理員工作階段及同版健康命令。")
            if err.status == 2:
                raise
        except ERRORS:
            report.fail("collie-health", "無法取得有效健康快照，請查核受控輸入及部署。")
        finally:
            print(f"collie-health audit uid={os.getuid()} scope_sha256={scope_hash}"
                  f" started={started} finished={ops.timestamp()} result={result}")

    def diagnose(self, run_id, scope):
        report = self.report
        with ExitStack() as stack:
            if not report.check("run", lambda: self.select_run(run_id, stack),
                                "查核 run ID、私有狀態、所有人及 local/ops 鎖。"):
                return
            if scope is not None and "collie" not in self.run.dbs:
                report.fail("collie-health", "選配診斷需要包含 Collie 的組合。")
                return
            if not report.check("version", self.verify_version, "查核同版發行 SHA、manifest、檔案及快取映像。"):
                return
            report.ok("release", f"run={run_id} scenario={self.run.state['scenario']} sha={self.manifest['sha']}")
            if not report.check("resources", self.verify_resources, "查核原始卷、網路、容器、掛載及回環發布，保留現場。"):
                return
            if self.run.state["phase"] != "ready":
                report.fail("phase", "run 未達 ready，請查核私有故障紀錄。")
            try:
                self.run.private.joinpath("recovery-hold.json").lstat()
            except FileNotFoundError:
                pass
            else:
                report.fail("recovery-hold", "復原停領中，需完成受控對帳。")
            healthy = self.check_services()
            self.probes(healthy)
            self.health(self.databases(healthy), scope)


def main(args):
    try:
        ops.require(Path.cwd() == ROOT and len(args) == 4, "invalid-usage", status=2)
        run_id, health, org, workspace = args
        ops.require(re.fullmatch(local.LOCAL["runIdPattern"], run_id)
                    and health in ("", "0", "1"), "invalid-usage", status=2)
        scope = None
        if health == "1":
            ops.require(re.fullmatch(UUID, org) and re.fullmatch(UUID, workspace), "invalid-scope", status=2)
            scope = (org, workspace)
        report = Report()
        Doctor(report).diagnose(run_id, scope)
        return int(report.failed)
    except ops.Refused as err:
        if err.status == 2:
            print(USAGE, file=sys.stderr)
            return 2
    except (Exception, KeyboardInterrupt):
        # Last-resort output must also be safe for malformed or interrupted runs.
        pass
    print("FAIL doctor 診斷無法完成，請查核本機 run 及受控輸入。", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
