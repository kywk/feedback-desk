#!/usr/bin/env python3
"""U9-01 Receiver deployment check. Always allocate a new DMZ run."""

from datetime import datetime, timezone
import hashlib
import hmac
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import time
import uuid

# -I excludes the script directory. Import the local orchestrator from this
# checkout without producing a bytecode artifact.
sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import local
from local_qa import LocalQA, local_call, main


CA = "/run/v1/tls/ca.crt"
UNVERIFIED = [
    "Airedale 原生來源重讀、接單交易及 ACK，完整工作區與來源授權",
    "實際 Jira／GitLab 站台及 GitLab 通知格式",
    "V21 其他組合、錯版停用、特權操作及觀測、V22",
]


def uuid7():
    raw = bytearray(secrets.token_bytes(16))
    raw[:6] = (time.time_ns() // 1_000_000).to_bytes(6, "big")
    raw[6] = (raw[6] & 0x0f) | 0x70
    raw[8] = (raw[8] & 0x3f) | 0x80
    return str(uuid.UUID(bytes=bytes(raw)))


def docker_input(run, args, data, label):
    # Credentials and synthetic payloads go through stdin. Do not emit Docker
    # stderr, response bodies, command arguments or environment on failure.
    result = subprocess.run(["docker", *args], cwd=local.ROOT, env=run.env,
                            input=data, capture_output=True, text=True, timeout=45)
    local.require(result.returncode == 0, f"{label} 退出碼 {result.returncode}")
    return result.stdout


class QA(LocalQA):
    scenario = "dmz"
    title = "U9-01 DMZ"
    unverified = UNVERIFIED

    def new(self):
        run = super().new()
        with run.lock():
            route_path = run.private / "config/receiver.json"
            local.private_file(route_path)
            local.require(json.loads(route_path.read_text()) == [], "Receiver 路由並非空白")
            self.route = {
                "Binding": uuid7(), "Provider": "jira", "Endpoint": "https://source-fixture:9443",
                "Project": "7", "Consumer": "dmz-qa-" + run.id, "SecretRef": uuid7(),
                "Secret": secrets.token_hex(32), "PullToken": secrets.token_hex(32),
                "OpsToken": secrets.token_hex(32),
            }
            local.write_state(route_path, [self.route])
        self.check("local.sh new dmz", "空白獨立資源與新路由", "空白獨立資源與新路由")

    def up(self, name):
        self.stage = name
        local_call(self.env, "up", self.run_id)
        run = self.load("ready")
        self.check(name + " 驗庫", ["airedale", "receiver"], sorted(run.state["initializedDatabases"]))
        local.require({"receiver", "dmz-egress", "airedale-api"} <= run.resources["containers"].keys(),
                      "DMZ 必要服務未啟動")
        # local.up verifies both published HTTPS readiness and the internal TLS
        # hop, IP forwarding=0 and all five reverse TCP probes (0 connects).
        self.check(name + " 反向 TCP", "拒絕轉接雙埠、閘道、API 與主庫", "拒絕轉接雙埠、閘道、API 與主庫")
        self.report["pending"] = run.state["pending"]
        self.save()
        return run

    def provision(self, run):
        self.stage = "建立 Receiver 合成 DB 路由"
        # T13 routes are provisioned by the schema owner. The application role
        # retains its read-only access to routes. Require a fresh empty table.
        secret = run.private / "secrets/receiver-migrator.txt"
        local.private_file(secret)
        route_id = uuid7()
        args = ["exec", "-i", "--user", "postgres", run.resources["containers"]["receiver-db"]["id"],
                "sh", "-ec", 'IFS= read -r PGPASSWORD; export PGPASSWORD PGREQUIREAUTH=scram-sha-256 '
                'PGSSLMODE=disable PGCONNECT_TIMEOUT=10; exec psql -X -w -qAt -v ON_ERROR_STOP=1 '
                '-h 127.0.0.1 -d receiver -U receiver_migrator "$@"', "sh"]
        for key, value in {"id": route_id, "binding": self.route["Binding"],
                           "provider": self.route["Provider"], "ref": self.route["SecretRef"],
                           "consumer": self.route["Consumer"]}.items():
            args += ["-v", f"{key}={value}"]
        sql = """INSERT INTO routes(id, connection_ref, provider, verify_secret_ref, consumer_ref, enabled)
SELECT :'id'::uuid, :'binding', :'provider', :'ref', :'consumer', true
WHERE NOT EXISTS (SELECT FROM routes) RETURNING id;
"""
        with run.lock():
            result = docker_input(run, args, secret.read_text() + sql, self.stage).strip()
        self.check(self.stage, True, result == route_id)

    def request(self, run, name, method, path, status, headers=None, body=None, *, dmz=False):
        self.stage = name
        # Each synthetic client joins only its own side of the relay.
        network = "dmz-edge" if dmz else "airedale-edge"
        origin = "https://receiver:8443" if dmz else "https://dmz-egress:8443"
        ca = run.private / "tls/ca.crt"
        args = ["run", "--rm", "-i", "--pull=never", "--platform", run.state["platform"],
                "--name", run.project + "-dmz-qa-sender", "--label", f"{local.OWNER_LABEL}={run.id}",
                "--network", run.resources["networks"][network]["id"],
                "--network-alias", "source-fixture" if dmz else "pull-fixture", "--dns", "127.0.0.1",
                "--sysctl", "net.ipv4.ip_forward=0", "--sysctl", "net.ipv6.conf.all.disable_ipv6=1",
                "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                "--log-driver", "none", "--user", f"{os.getuid()}:{os.getgid()}",
                "--mount", f"type=bind,source={ca},target={CA},readonly", "--entrypoint", "curl",
                local.LAYOUT["release"]["images"]["proxy"]["id"]]
        config = "".join(f"header = {json.dumps(key + ': ' + value)}\n"
                         for key, value in (headers or {}).items())
        if body is not None:
            config += f"data-binary = {json.dumps(body)}\n"
        args += ["-q", "--silent", "--show-error", "--noproxy", "*", "--proto", "=https",
                 "--connect-timeout", "5", "--max-time", "15", "--max-filesize", "1048576",
                 "--cacert", CA, "--request", method, "--url", origin + path,
                 "--write-out", "\n%{http_code}", "--config", "-"]
        with run.lock():
            raw, code = docker_input(run, args, config, name).rsplit("\n", 1)
        self.check(name, status, int(code))
        return json.loads(raw)

    def webhook(self, run, name, event, body, status=202, *, valid=True):
        raw = json.dumps(body, separators=(",", ":"))
        signature = hmac.new(self.route["Secret"].encode(), raw.encode(), hashlib.sha256).hexdigest()
        result = self.request(run, name, "POST", "/webhooks/jira/" + self.route["Binding"], status,
                              {"Content-Type": "application/json", "X-Atlassian-Webhook-Identifier": event,
                               "X-Hub-Signature": "sha256=" + (signature if valid else "0" * 64)}, raw, dmz=True)
        if status == 202:
            receipt = result.get("resourceId", "")
            local.require(uuid.UUID(receipt).version == 7 and result == {
                "operationId": receipt, "resourceId": receipt, "state": "accepted"}, "Webhook 收據無效")
            return receipt
        return None

    def issue(self, number, project="7", summary="V21 synthetic only"):
        at = datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")
        return {"webhookEvent": "jira:issue_created", "issue": {"id": number,
                "self": self.route["Endpoint"] + "/rest/api/3/issue/" + number,
                "fields": {"project": {"id": project}, "created": at, "summary": summary}}}

    def deliveries(self, run, name, token, status=200, receipt=None):
        path = "/api/v1/connections/" + self.route["Binding"] + "/deliveries"
        if receipt is not None:
            path += "/" + receipt
        headers = {"Authorization": "Bearer " + token} if token else {}
        return self.request(run, name, "GET", path, status, headers)

    def verify_hint(self, item, event, receipt, issue):
        at = issue["issue"]["fields"]["created"]
        hint = {"externalId": issue["issue"]["id"], "kind": "issue", "occurredAt": at,
                "changeRef": "created-" + at}
        local.require(set(item) == {"deliveryId", "eventId", "provider", "leaseToken", "leaseUntil", "payload"}
                      and item["deliveryId"] == receipt and item["eventId"] == event
                      and item["provider"] == "jira" and item["payload"] == hint
                      and item["leaseToken"] and datetime.fromisoformat(item["leaseUntil"].replace("Z", "+00:00"))
                      > datetime.now(timezone.utc), "內網取件識別、租約或去敏提示不符")

    def test(self):
        self.new()
        run = self.up("首次 up")
        self.provision(run)
        event, pending = uuid7(), uuid7()
        first, second = self.issue("101"), self.issue("102")
        self.webhook(run, "錯誤 HMAC", event, first, 401, valid=False)
        self.webhook(run, "錯誤專案", event, self.issue("101", project="8"), 422)
        receipt = self.webhook(run, "Webhook 簽收", event, first)
        self.check("Webhook 重送", receipt, self.webhook(run, "同事件同內容", event, first))
        conflict = json.loads(json.dumps(first))
        conflict["issue"]["fields"]["summary"] = "V21 conflicting synthetic"
        self.webhook(run, "同事件異內容", event, conflict, 409)
        self.deliveries(run, "未驗權取件", "", 401)
        self.deliveries(run, "維運權杖拒取件", self.route["OpsToken"], 401)
        items = self.deliveries(run, "內網 TLS 取件", self.route["PullToken"])["items"]
        self.check("通知去重", 1, len(items))
        self.verify_hint(items[0], event, receipt, first)
        self.check("內網交付識別、去敏提示及有效租約", True, True)
        lease = items[0]["leaseToken"]
        self.deliveries(run, "取件權杖拒維運讀取", self.route["PullToken"], 401, receipt)
        state = self.deliveries(run, "維運查租約狀態", self.route["OpsToken"], receipt=receipt)["state"]
        self.check("租約已落盤", "leased", state)
        deferred = self.webhook(run, "待取件 Webhook 簽收", pending, second)
        self.stop("首次停止並保留資源")
        run = self.up("同版重啟 up")
        self.check("重啟後原簽收保留", receipt, self.webhook(run, "重啟後重送", event, first))
        state = self.deliveries(run, "重啟後查待取件", self.route["OpsToken"], receipt=deferred)["state"]
        self.check("待取通知跨重啟保存", "pending", state)
        items = self.deliveries(run, "重啟後內網 TLS 取件", self.route["PullToken"])["items"]
        ids = [item["deliveryId"] for item in items]
        local.require(ids.count(deferred) == 1 and len(ids) == len(set(ids)) and set(ids) <= {receipt, deferred},
                      "重啟後取件重複或遺失")
        for item in items:
            if item["deliveryId"] == deferred:
                self.verify_hint(item, pending, deferred, second)
            else:
                # The first unacknowledged lease may have expired while down.
                self.verify_hint(item, event, receipt, first)
                local.require(item["leaseToken"] != lease, "重領沿用舊租約")
        self.check("重啟後交付識別及租約", True, True)
        self.stop("驗收結束停止並保留資源")
        self.report["result"] = "passed"
        self.save()


if __name__ == "__main__":
    sys.exit(main(QA))
