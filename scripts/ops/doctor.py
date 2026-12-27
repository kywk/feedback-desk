"""Read-only diagnosis of an explicitly selected V1 local run."""

from contextlib import ExitStack
import fcntl
import http.client
import os
from pathlib import Path
import re
import ssl
import sys
import uuid

# The Make target uses isolated Python and disables bytecode writes.
ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from scripts.ops import v1 as ops
from scripts.release import local


LAYOUT = local.LAYOUT
FULL_ID = r"[0-9a-f]{64}"
ERRORS = (ops.Refused, local.LocalError, OSError, ValueError, KeyError, TypeError,
          AttributeError, IndexError, http.client.HTTPException)
USAGE = """用法
  make doctor RUN_ID=<runId>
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


class DatabaseCheck(ops.Run):
    """Reuse only the maintenance read and one-off job helpers."""

    def __init__(self, run, manifest, db, container):
        self.private, self.run_id, self.project = run.private, run.id, run.project
        self.state, self.release, self.manifest = run.state, run.release, manifest
        self.request_id = uuid.uuid4().hex
        self.attach_database(run, db, container)

    def job(self, image, args, env, **kwargs):
        if image == "flyway":
            ops.require(args == ["validate"], "diagnostic-validation-only")
            # JDBC session defaults to read-only as well as the validation action.
            env = dict(env, FLYWAY_URL=env["FLYWAY_URL"] + "?options=-c%20default_transaction_read_only%3Don")
        return super().job(image, args, env, **kwargs)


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
            volume = run.service_volume(name)
            storage = volume and source == Path(run.resources["volumes"][volume]["name"])
            ops.require(storage or source.is_relative_to(run.private) or
                        (source.is_relative_to(run.release) and not mount["RW"]), "foreign-bind")
    expected = []
    if "artifact" in spec:
        expected.append(LAYOUT["release"]["artifacts"][spec["artifact"]]["path"])
        expected.append(LAYOUT["databases"][spec["database"]]["releaseDir"] + "/manifest.json")
    if name == "gateway":
        expected.append(LAYOUT["routes"]["airedale"]["webRoot"].rstrip("/"))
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


def configured(run, name, info):
    if run.services[name]["stage"] != "scoped":
        return True
    ops.private_dir(run.private / "config")
    if name in ("receiver", "dmz-egress"):
        return run.configured_routes("receiver")
    ops.private_dir(run.private / "env")
    keys = ("AIREDALE_ORGANIZATION_ID", "AIREDALE_WORKSPACE_ID")
    env = {}
    with os.fdopen(ops.private_file(run.private / "env" / f"{name}.env"), "r") as stream:
        for line in stream:
            key, sep, value = line.rstrip("\n").partition("=")
            if sep and key in keys:
                ops.require(key not in env, "duplicate-scope")
                env[key] = value
    enabled = run.configured_scope({name: {"environment": env}}, name)
    if enabled and info and info["State"]["Running"]:
        actual = dict(entry.split("=", 1) for entry in info["Config"]["Env"])
        ops.require(all(actual.get(key) == env[key] for key in keys), "worker-scope-mismatch")
    return enabled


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
        ops.require(state.get("layoutVersion") == LAYOUT["layoutVersion"] == 2, "invalid-layout")
        self.run = local.Run(run_id, state)
        initialized = state["initializedDatabases"]
        ops.require(isinstance(initialized, list) and set(initialized) <= set(self.run.dbs)
                    and len(set(initialized)) == len(initialized)
                    and state["databaseOperators"] == {"airedale": "airedale_operator"},
                    "invalid-db-state")

    def verify_version(self):
        run = self.run
        release, self.manifest, digest = local.verify_release(run.release, run.state["scenario"])
        ops.require(release == run.release and self.manifest["sha"] == run.state["sha"]
                    and self.manifest["platform"] == run.state["platform"]
                    and digest == run.state["manifestSha256"], "version-mismatch")
        run.verify_db_inputs()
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
                enabled = configured(run, name, info)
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
            if name not in ("airedale-worker", "dmz-egress"):
                if info["State"].get("Health", {}).get("Status") != "healthy":
                    report.fail(name, "容器健康探針未通過，請查核對應服務及依賴。")
                    continue
            healthy.add(name)
            report.ok(name, "程序運作" if name in ("airedale-worker", "dmz-egress") else "容器健康探針")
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
        if "airedale-api" in healthy:
            report.pending("vault/authorization", "待具身分的 Vault 操作驗收。")
            report.pending("airedale/health", "待授權查核來源、逾期工作、收據與實站整合。")
        if {"dmz-egress", "receiver", "airedale-api"} <= healthy:
            report.check("dmz/probes", run.verify_dmz, "查核 DMZ TLS 轉接、網路隔離及反向連線拒絕。")
            report.pending("dmz/receipts", "待受控取件與 ACK 對帳。")
        if "airedale-worker" in healthy:
            report.pending("airedale-worker/progress", "待查核佇列、來源與收據的實際進度。")

    def databases(self, healthy):
        run, report = self.run, self.report
        for db in run.dbs:
            service = LAYOUT["databases"][db]["service"]
            if service not in healthy or not self.ops_locked:
                report.fail(db + "/verify", "需當次健康 DB 與既有維運鎖，請查核初始化及故障紀錄。")
                continue
            try:
                check = DatabaseCheck(run, self.manifest, db, self.containers[service])
                check.verify_existing()
            except ops.Refused as err:
                report.fail(db + "/verify", DB_HINTS.get(err.reason, DB_HINT))
                continue
            except ERRORS:
                report.fail(db + "/verify", DB_HINT)
                continue
            report.ok(db + "/verify", "原庫、Flyway V1、指紋、結構及角色")

    def diagnose(self, run_id):
        report = self.report
        with ExitStack() as stack:
            if not report.check("run", lambda: self.select_run(run_id, stack),
                                "查核 run ID、私有狀態、所有人及 local/ops 鎖。"):
                return
            if not report.check("version", self.verify_version, "查核同版發行 SHA、manifest、檔案及快取映像。"):
                return
            report.ok("release", f"run={run_id} scenario={self.run.state['scenario']} sha={self.manifest['sha']}")
            if not report.check("resources", self.verify_resources, "查核原始卷、網路、容器、掛載及回環發布，保留現場。"):
                return
            if self.run.state["phase"] != "ready" or self.run.state["storageInitialized"] is not True:
                report.fail("phase", "run 未達 ready，請查核私有故障紀錄。")
            try:
                self.run.private.joinpath("recovery-hold.json").lstat()
            except FileNotFoundError:
                pass
            else:
                report.fail("recovery-hold", "復原停領中，需完成受控對帳。")
            healthy = self.check_services()
            self.probes(healthy)
            self.databases(healthy)


def main(args):
    try:
        ops.require(Path.cwd() == ROOT and len(args) == 1 and re.fullmatch(local.LOCAL["runIdPattern"], args[0]),
                    "invalid-usage", status=2)
        report = Report()
        Doctor(report).diagnose(args[0])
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
