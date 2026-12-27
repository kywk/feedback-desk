#!/usr/bin/env python3
"""Start and stop one explicitly observed V1 run, with per-service scrapers."""

from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import signal
import sys
import time

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import local

sys.path.insert(0, str(local.ROOT / "deploy/v1"))
import render


IMAGE = local.LAYOUT["release"]["images"]["prometheus"]
SERVICE_LABEL = "io.airedale.v1.metrics-service"
TARGET_LABEL = "io.airedale.v1.metrics-target"
CONFIG_MOUNT = "/etc/prometheus/prometheus.yml"
STATUS_CLASSES = {f"{number}xx" for number in range(1, 6)}


@contextmanager
def locked_run(run_id):
    root = local.run_root(run_id)
    for parent in (root.parent.parent, root.parent):
        local.private_dir(parent, parent=True)
    for path in (root, root / "private", root / "evidence"):
        local.private_dir(path)
    state = root / local.LOCAL["paths"]["state"]
    local.private_file(state)
    with local.Run(run_id, json.loads(state.read_text())).lock():
        local.private_file(state)
        run = local.Run(run_id, json.loads(state.read_text()))
        run.docker_setup()
        yield run


def collector_name(run, service):
    return f"{run.project}-metrics-{service}"


def collector_ids(run):
    # These one-shot containers have no Compose project label or network
    # endpoints of their own. The local orchestrator continues to own the
    # original project/resources; sidecars are discovered by run and service.
    return run.docker("ps", "-aq", "--no-trunc", "--filter", f"label={local.OWNER_LABEL}={run.id}",
                      "--filter", f"label={SERVICE_LABEL}").splitlines()


def collectors(run):
    result = {}
    for identifier in collector_ids(run):
        info = run.inspect("container", identifier)
        labels = info["Config"]["Labels"]
        service = labels.get(SERVICE_LABEL)
        target = labels.get(TARGET_LABEL, "")
        local.require(re.fullmatch("[0-9a-f]{64}", identifier) and info["Id"] == identifier
                      and service in render.METRICS_SERVICES and service in run.services
                      and service not in result and labels.get(local.OWNER_LABEL) == run.id
                      and not labels.get("com.docker.compose.project")
                      and info["Name"] == "/" + collector_name(run, service)
                      and info["Image"] == IMAGE["id"] and re.fullmatch("[0-9a-f]{64}", target)
                      and info["HostConfig"]["NetworkMode"] == "container:" + target,
                      "觀測容器所有權或命名空間不符")
        result[service] = info
    return result


def stop_collectors(run):
    ids = [info["Id"] for info in collectors(run).values() if info["State"]["Running"]]
    if ids:
        run.docker("stop", "--time", "10", *ids, label="停止本 run 觀測容器")
    # --rm can remove a listed container before inspect. Wait for an empty listing.
    run.wait_for("本 run 觀測容器退出", lambda: not collector_ids(run))


def verify_target(run, service, info):
    identifier = run.resources["containers"][service]["id"]
    local.require(run.container_service(info) == service and info["Id"] == identifier,
                  f"{service} 觀測目標所有權不符")
    run.verify_container(service, info, running=True)
    addresses = [value for value in info["Config"]["Env"] if value.startswith("METRICS_ADDR=")]
    local.require(addresses == [f"METRICS_ADDR={render.METRICS_ADDR}"], f"{service} 觀測 listener 不符")


def verify_collector(run, service, info):
    target = run.resources["containers"][service]["id"]
    config = run.private / "config" / f"prometheus-{service}.yml"
    host = info["HostConfig"]
    mounts = info["Mounts"]
    user = f"{os.getuid()}:{os.getgid()}"
    local.require(info["State"]["Running"] and info["Config"]["Labels"][TARGET_LABEL] == target
                  and host["NetworkMode"] == "container:" + target and not info["NetworkSettings"]["Networks"]
                  and not host.get("PortBindings") and not host.get("PublishAllPorts")
                  and info["Config"]["User"] == user and host["ReadonlyRootfs"] and host["AutoRemove"]
                  and set(host.get("CapDrop") or []) == {"ALL"} and not host.get("CapAdd")
                  and not host["Privileged"] and host.get("PidMode") != "host" and host.get("IpcMode") != "host"
                  and "no-new-privileges" in " ".join(host.get("SecurityOpt") or [])
                  and set(host.get("Tmpfs") or {}) == {"/tmp", "/prometheus"}
                  and not any(mount["Type"] not in ("bind", "tmpfs") for mount in mounts)
                  and [(mount["Source"], mount["Destination"], mount["RW"])
                       for mount in mounts if mount["Type"] == "bind"] == [(str(config), CONFIG_MOUNT, False)],
                  f"{service} 觀測容器隔離不符")


def start_collector(run, service):
    target = run.resources["containers"][service]["id"]
    verify_target(run, service, run.inspect("container", target))
    config = render.private_file(run.private / "config" / f"prometheus-{service}.yml")
    local.require(json.loads(config.read_text()) == render.prometheus_config(service), f"{service} 抓取設定不符")
    uid, gid = os.getuid(), os.getgid()
    args = [
        "run", "-d", "--rm", "--pull=never", "--platform", run.state["platform"],
        "--name", collector_name(run, service), "--label", f"{local.OWNER_LABEL}={run.id}",
        "--label", f"{SERVICE_LABEL}={service}", "--label", f"{TARGET_LABEL}={target}",
        "--network", "container:" + target, "--user", f"{uid}:{gid}", "--read-only",
        "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--log-driver", "local",
        "--tmpfs", render.TMP, "--tmpfs", f"/prometheus:rw,nosuid,nodev,noexec,uid={uid},gid={gid},mode=0700",
        "--mount", f"type=bind,source={config},target={CONFIG_MOUNT},readonly",
    ]
    for key, value in render.BASE_ENV.items():
        args += ["--env", f"{key}={value}"]
    identifier = run.docker(*args, "--entrypoint", "/bin/prometheus", IMAGE["id"],
                            f"--config.file={CONFIG_MOUNT}", "--storage.tsdb.path=/prometheus",
                            f"--web.listen-address={render.PROMETHEUS_ADDR}", label=f"啟動 {service} 觀測容器")
    info = collectors(run).get(service)
    local.require(info is not None and info["Id"] == identifier, f"{service} 觀測容器未啟動")
    verify_collector(run, service, info)
    return identifier


def get(run, identifier, path):
    result = local.command(["docker", "exec", identifier, "wget", "-q", "-O", "-",
                            f"http://{render.PROMETHEUS_ADDR}{path}"], "Prometheus 探針", run.env,
                           timeout=10, check=False)
    return result.stdout if result.returncode == 0 else None


def query(run, identifier, name):
    raw = get(run, identifier, "/api/v1/query?query=" + name)
    if raw is None:
        return []
    result = json.loads(raw)
    local.require(result["status"] == "success" and result["data"]["resultType"] == "vector",
                  "Prometheus 查詢失敗")
    return result["data"]["result"]


def snapshot(run, service, identifier):
    if get(run, identifier, "/-/ready") is None:
        return None
    up = query(run, identifier, "up")
    if not up:
        return None
    labels = {"job": service, "instance": render.METRICS_ADDR}
    local.require(len(up) == 1 and up[0]["metric"] == {"__name__": "up", **labels},
                  f"{service} Prometheus 目標不符")
    if up[0]["value"][1] != "1":
        return None
    rows = query(run, identifier, "http_requests_total")
    if not rows:
        return None
    values = {}
    for row in rows:
        metric = row["metric"]
        status = metric.get("status_class")
        number = float(row["value"][1])
        local.require(status in STATUS_CLASSES and status not in values
                      and metric == {"__name__": "http_requests_total", **labels, "status_class": status}
                      and number >= 0 and number.is_integer(), f"{service} 指標或標籤不符")
        values[status] = int(number)
    local.require(values.keys() == STATUS_CLASSES, f"{service} 指標狀態類別不完整")
    return values


def wait_snapshot(run, service, identifier, *, min_4xx=0):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        local.require(run.inspect("container", identifier)["State"]["Running"], f"{service} 觀測容器已停止")
        values = snapshot(run, service, identifier)
        if values is not None and values["4xx"] >= min_4xx:
            return values
        time.sleep(1)
    raise local.LocalError(f"{service} 未取得實際抓取指標")


def up(run):
    local.check_recovery_hold(run)
    try:
        # Run.docker_setup supplies a restricted environment. Only this
        # explicit entry enables the listener in each of local.up's renders.
        local.require(set(render.METRICS_SERVICES) == {"airedale-api", "receiver"}, "觀測服務清單不符")
        stop_collectors(run)
        run.env[render.OBSERVABILITY_ENV] = "1"
        run.up()
        started = {}
        for service in render.METRICS_SERVICES:
            if service not in run.services:
                continue
            if service == "receiver" and "receiver" in run.state["pending"]:
                continue
            started[service] = start_collector(run, service)
        values = {name: wait_snapshot(run, name, identifier) for name, identifier in started.items()}
        run.verify_resources()
        for name in started:
            print(f"{name} Prometheus 已抓取 5 組狀態類別", flush=True)
        return started, values
    except (Exception, KeyboardInterrupt) as error:
        for cleanup in (lambda: stop_collectors(run), lambda: run.stop_recorded(run.services)):
            try:
                cleanup()
            except (Exception, KeyboardInterrupt):
                print(f"run {run.id} 部分容器停止待查核", file=sys.stderr)
        run.failure(error)
        raise


def stop(run):
    try:
        run.state["endpoints"] = {}
        run.phase("stopping")
        try:
            stop_collectors(run)
        finally:
            run.record_containers()
            run.stop_recorded(run.services)
        run.phase("stopped")
        print(f"run {run.id} 已停止觀測及業務程序，保留掛載與私有狀態", flush=True)
    except (Exception, KeyboardInterrupt) as error:
        run.failure(error)
        raise


def reason(error):
    return str(error) if isinstance(error, (local.LocalError, render.RenderError)) else type(error).__name__


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, local.interrupt)
    try:
        local.require(Path.cwd().resolve() == local.ROOT and len(sys.argv) == 3
                      and sys.argv[1] in ("up", "stop"),
                      "用法：從儲存庫根目錄執行 python3 -I scripts/release/metrics.py up|stop <runId>")
        with locked_run(sys.argv[2]) as run:
            (up if sys.argv[1] == "up" else stop)(run)
        return 0
    except (Exception, KeyboardInterrupt) as error:
        print(f"觀測停止（{reason(error)}）", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
