#!/usr/bin/env python3
"""V21 metrics and trace check using one new, same-version all run."""

import copy
from datetime import datetime, timezone
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import signal
import ssl
import subprocess
import sys
import time
import uuid

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import metrics
from metrics import local, render


ENDPOINTS = {"airedale-api": "gateway/airedale", "collie-management": "gateway/collie", "receiver": "receiver/https"}
TRACE_FIELDS = {"service", "at", "trace_id", "span_id", "request_id", "status", "duration_us"}


def request(run, service, path, headers=None):
    origin = run.state["endpoints"][ENDPOINTS[service]]
    match = re.fullmatch(r"https://127\.0\.0\.1:(\d+)", origin)
    local.require(match, "驗收入口須為本 run 回環 HTTPS")
    context = ssl.create_default_context(cafile=str(run.private / "tls/ca.crt"))
    connection = http.client.HTTPSConnection("127.0.0.1", int(match[1]), context=context, timeout=10)
    try:
        connection.request("GET", path, headers=headers or {})
        response = connection.getresponse()
        return response.status, response.getheader("X-Trace-ID"), response.getheader("X-Request-ID"), response.read(65536)
    finally:
        connection.close()


def trace(run, service, identifier):
    marker = "synthetic-" + secrets.token_hex(12)
    incoming = secrets.token_hex(16)
    incoming_span = secrets.token_hex(8)
    path = "/" + marker if service == "receiver" else "/api/v1/auth/session"
    # Airedale rejects unknown query keys before authentication. Collie
    # rejects the synthetic credential and Receiver rejects the unknown route.
    expected = {"airedale-api": 400, "collie-management": 401, "receiver": 404}[service]
    status, trace_id, request_id, _ = request(run, service, path + "?probe=" + marker, {
        "Authorization": "Bearer " + marker, "X-Request-ID": marker, "X-Trace-ID": incoming,
        "traceparent": f"00-{incoming}-{incoming_span}-01",
    })
    local.require(status == expected, f"{service} HTTP 狀態 {status}，預期 {expected}")
    local.require(re.fullmatch("[0-9a-f]{32}", trace_id or "")
                  and re.fullmatch("[0-9a-f]{16}", request_id or "") and trace_id != incoming
                  and int(trace_id, 16) != 0 and int(request_id, 16) != 0, f"{service} HTTP trace 回應不符")
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        logs = local.command(["docker", "logs", identifier], f"{service} trace 查核", run.env, timeout=10)
        local.require(all(value not in logs.stdout + logs.stderr for value in (marker, incoming, incoming_span)),
                      f"{service} trace 洩漏合成請求欄位")
        rows = []
        for line in logs.stdout.splitlines():
            try:
                row = json.loads(line)
            except ValueError:
                continue
            if isinstance(row, dict) and row.get("trace_id") == trace_id:
                rows.append(row)
        if rows:
            local.require(len(rows) == 1 and set(rows[0]) == TRACE_FIELDS, f"{service} trace 欄位不符")
            row = rows[0]
            local.require(row["service"] == service and row["request_id"] == request_id and row["status"] == status
                          and re.fullmatch("[0-9a-f]{16}", row["span_id"]) and int(row["span_id"], 16) != 0
                          and isinstance(row["duration_us"], int) and row["duration_us"] >= 0
                          and datetime.fromisoformat(row["at"].replace("Z", "+00:00")).utcoffset() == timezone.utc.utcoffset(None),
                          f"{service} trace 內容未通過")
            return row
        time.sleep(1)
    raise local.LocalError(f"{service} 未找到回應對應的 stdout trace")


def verify_private_ports(run, service, target):
    info = run.inspect("container", target)
    metrics.verify_target(run, service, info)
    raw = run.docker("exec", target, "curl", "-q", "-fsS", "--noproxy", "*", "--max-time", "5",
                     f"http://{render.METRICS_ADDR}/metrics", label=f"{service} 私有 listener 查核")
    lines = raw.splitlines()
    samples = [re.fullmatch(r'http_requests_total\{status_class="([1-5]xx)"\} \d+', line) for line in lines[1:]]
    local.require(len(lines) == 6 and lines[0] == "# TYPE http_requests_total counter" and all(samples)
                  and {match[1] for match in samples} == metrics.STATUS_CLASSES, f"{service} exposition 不符")
    networks = {row["name"]: row for row in run.resources["networks"].values()}
    for name, attachment in info["NetworkSettings"]["Networks"].items():
        address = ipaddress.IPv4Address(attachment["IPAddress"])
        local.require(address in ipaddress.ip_network(networks[name]["subnet"]), "探針位址超出本 run")
        for port in (9464, 9090):
            result = local.command(["docker", "exec", target, "curl", "-q", "--noproxy", "*", "--silent",
                                    "--output", "/dev/null", "--write-out", "%{num_connects}", "--connect-timeout", "2",
                                    "--max-time", "3", f"http://{address}:{port}/"],
                                   f"{service} 非回環觀測埠", run.env, timeout=10, check=False)
            local.require(result.returncode in (7, 28) and result.stdout == "0", f"{service} 觀測埠可從非回環連入")


class QA:
    def __init__(self, directory):
        self.env = dict(local.base_env(), DOCKER_HOST=local.discover_docker())
        self.release, manifest, digest = local.verify_release(directory, "all")
        head = local.command(["git", "rev-parse", "HEAD"], "查核 HEAD", self.env).stdout.strip()
        local.require(manifest["sha"] == head, "發行 SHA 必須等於本工作樹 HEAD")
        self.run_id = None
        self.report_path = None
        self.stage = "new all"
        self.report = {
            "acceptance": "V21 T24 HTTP observability", "sha": head, "manifestSha256": digest,
            "platform": manifest["platform"], "layoutVersion": manifest["layoutVersion"],
            "images": manifest["images"], "contractVersions": manifest["contractVersions"],
            "profiles": [*local.LAYOUT["scenarios"]["all"]["profiles"], "observability"],
            "checks": [], "scrapes": {}, "traces": {}, "result": "running",
            "unverified": ["其他部署組合及完整 V21/V22", "佇列、Agent、來源健康與外部整合"],
        }

    def save(self):
        if self.report_path is not None:
            local.write_state(self.report_path, self.report)

    def check(self, name, expected, observed):
        self.stage = name
        passed = expected == observed
        self.report["checks"].append({"name": name, "expected": expected, "observed": observed, "passed": passed})
        self.save()
        print(f"{'PASS' if passed else 'FAIL'} {name}", flush=True)
        local.require(passed, f"{name} 驗收失敗")

    def new(self):
        result = subprocess.run(["scripts/release/local.sh", "new", "all", str(self.release)], cwd=local.ROOT,
                                env=self.env, stdout=subprocess.PIPE, text=True, check=False, timeout=300)
        local.require(result.returncode == 0, "local.sh new all 失敗")
        self.run_id = result.stdout.strip()
        root = local.run_root(self.run_id)
        local.private_dir(root / "evidence")
        self.report_path = root / "evidence/metrics-report.json"
        local.require(not os.path.lexists(self.report_path), "新 run 已有觀測驗收報告")
        self.report["runId"] = self.run_id
        self.save()
        print(f"V21 metrics run {self.run_id}", flush=True)

    def default(self, run):
        local.require(run.state["phase"] == "new" and run.state["scenario"] == "all"
                      and run.release == self.release and run.state["sha"] == self.report["sha"]
                      and run.state["manifestSha256"] == self.report["manifestSha256"]
                      and not run.resources["containers"] and not run.state["initializedDatabases"], "run 非全新同版")
        run.verify_resources()
        model = json.loads(render.private_file(run.private / "compose.yaml").read_text())
        self.check("主 Compose 無跨區觀測網路與抓取器", True,
                   "telemetry" not in model["networks"] and "prometheus" not in model["services"] and not metrics.collectors(run))
        for service in render.METRICS_SERVICES:
            path = render.private_file(run.private / "env" / f"{service}.env")
            self.check(f"{service} 預設省略 METRICS_ADDR", False,
                       any(line.startswith("METRICS_ADDR=") for line in path.read_text().splitlines()))
        # Receiver requires a route before it can start. No actual source or
        # send is needed for HTTP readiness and synthetic rejection requests.
        route = run.private / "config/receiver.json"
        local.private_file(route)
        local.require(json.loads(route.read_text()) == [], "Receiver 路由非空白")
        local.write_state(route, [{
            "Binding": str(uuid.uuid4()), "Provider": "jira", "Endpoint": "https://source-fixture:9443",
            "Project": "7", "Consumer": "metrics-qa-" + run.id, "SecretRef": str(uuid.uuid4()),
            "Secret": secrets.token_hex(32), "PullToken": secrets.token_hex(32), "OpsToken": secrets.token_hex(32),
        }])

    def test(self):
        self.new()
        with metrics.locked_run(self.run_id) as run:
            original = copy.deepcopy({key: run.resources[key] for key in ("networks", "volumes")})
            try:
                self.default(run)
                self.stage = "同版隔離 up"
                started, before = metrics.up(run)
                self.check("三庫已驗、DMZ 反向探針通過", ["airedale", "collie", "receiver"],
                           sorted(run.state["initializedDatabases"]))
                self.check("三站 Prometheus 實際抓取", sorted(render.METRICS_SERVICES), sorted(started))
                for service, identifier in started.items():
                    self.stage = service + " 私有埠及 trace"
                    target = run.resources["containers"][service]["id"]
                    verify_private_ports(run, service, target)
                    self.check(service + " 9464/9090 非回環拒連", True, True)
                    self.stage = service + " 去敏 trace"
                    self.report["traces"][service] = trace(run, service, target)
                    self.check(service + " 去敏 trace", True, True)
                    self.stage = service + " 4xx 計數增加"
                    after = metrics.wait_snapshot(run, service, identifier, min_4xx=before[service]["4xx"] + 1)
                    self.report["scrapes"][service] = {"before": before[service], "after": after}
                    self.check(service + " 4xx 計數增加", 1, after["4xx"] - before[service]["4xx"])
                    _, _, _, body = request(run, service, "/metrics")
                    self.check(service + " 公開 HTTP 入口無指標", False, b"http_requests_total" in body)
                self.stage = "stop"
                metrics.stop(run)
                run.verify_resources()
                self.check("保留原卷與網路", True, original == {key: run.resources[key] for key in original})
                self.check("業務及觀測皆停止", True, run.state["phase"] == "stopped" and not run.state["endpoints"]
                           and not metrics.collectors(run) and all(not run.inspect("container", record["id"])["State"]["Running"]
                                                                 for record in run.resources["containers"].values()))
                self.report.update(result="passed", pending=run.state["pending"])
                self.save()
            except (Exception, KeyboardInterrupt) as error:
                self.report.update(result="failed", failure={"stage": self.stage, "reason": metrics.reason(error)})
                self.save()
                print(f"run {run.id} {self.stage} 失敗（{metrics.reason(error)}），交 Astra 查核", file=sys.stderr, flush=True)
                try:
                    if run.state["phase"] != "stopped":
                        metrics.stop(run)
                    self.report["failure"]["stopped"] = True
                    self.save()
                except (Exception, KeyboardInterrupt):
                    print(f"run {run.id} 停止或證據寫入待查核", file=sys.stderr)
                raise


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, local.interrupt)
    try:
        local.require(Path.cwd().resolve() == local.ROOT and len(sys.argv) == 2,
                      "用法：從儲存庫根目錄執行 python3 -I scripts/release/metrics_verify.py <release-dir>")
        qa = QA(Path(sys.argv[1]))
        qa.test()
        print(f"V21 metrics 通過，證據 {qa.report_path}", flush=True)
        return 0
    except (Exception, KeyboardInterrupt) as error:
        print(f"V21 metrics 停止（{metrics.reason(error)}），交 Astra 查核", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
