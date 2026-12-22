#!/usr/bin/env python3
"""V21 configured Collie smoke. Always create a new local run."""

import argparse
import base64
from datetime import datetime, timezone
import hashlib
import http.client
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
from urllib.parse import quote, urlsplit
import uuid

# -I excludes the script directory; reuse the local resource checks.
sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import local


SOURCE = "https://source-fixture:9443"
BRIDGE = SOURCE + "/bridge"
CA = "/run/v1/tls/ca.crt"
SUMMARY = "scoped synthetic ticket"
DESCRIPTION = "synthetic smoke"
UNVERIFIED = [
    "實際外部來源、Agent、模型及資料外送",
    "其他 V21 部署組合、錯版及維運操作，V22",
]


def require(condition, reason):
    local.require(condition, reason)


def uuid7():
    raw = bytearray(secrets.token_bytes(16))
    raw[:6] = (time.time_ns() // 1_000_000).to_bytes(6, "big")
    raw[6] = (raw[6] & 15) | 0x70
    raw[8] = (raw[8] & 63) | 0x80
    return str(uuid.UUID(bytes=bytes(raw)))


def b64(raw):
    return base64.urlsafe_b64encode(raw).decode().rstrip("=")


def utc():
    return datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def call(args, env, *, data=None, timeout=300):
    # Keep subprocess output, credentials and SQL parameters out of the report.
    return subprocess.run(args, cwd=local.ROOT, env=env, input=data,
                          capture_output=True, timeout=timeout)


class Smoke:
    def __init__(self, directory, archive_sha):
        self.env = dict(local.base_env(), DOCKER_HOST=local.discover_docker())
        self.release, manifest, digest = local.verify_release(directory, "collie")
        if archive_sha:
            require(not (local.ROOT / ".git").exists(), "archive 模式須為獨立原始碼快照")
            head = archive_sha
        else:
            head = local.command(["git", "rev-parse", "HEAD"], "查核 HEAD", self.env).stdout.strip()
        require(manifest["sha"] == head, "發行 SHA 與受測來源不符")
        self.report = {
            "acceptance": "V21 Collie scoped", "sha": head, "manifestSha256": digest,
            "platform": manifest["platform"], "layoutVersion": manifest["layoutVersion"],
            "images": manifest["images"], "contractVersions": manifest["contractVersions"],
            "profiles": local.LAYOUT["scenarios"]["collie"]["profiles"], "checks": [],
            "unverified": list(UNVERIFIED), "result": "running",
        }
        self.run_id = self.report_path = self.run = None
        self.resources = None
        self.stage = "new collie"

    def save(self):
        if self.report_path is not None:
            local.write_state(self.report_path, self.report)

    def check(self, name, expected, observed):
        self.stage = name
        passed = expected == observed
        self.report["checks"].append({"name": name, "expected": expected,
                                      "observed": observed, "passed": passed})
        self.save()
        print(f"{'PASS' if passed else 'FAIL'} {name}", flush=True)
        require(passed, f"{name} 驗收失敗")

    def local_call(self, *args):
        result = call(["scripts/release/local.sh", *args], self.env, timeout=900)
        if result.returncode:
            # Local state and local.jsonl contain the sanitized failure details.
            require(False, f"local.sh {args[0]} 退出碼 {result.returncode}")
        return result.stdout.decode().strip()

    def load(self, phase):
        root = local.run_root(self.run_id)
        for path in (root, root / "private", root / "evidence"):
            local.private_dir(path)
        path = root / local.LOCAL["paths"]["state"]
        local.private_file(path)
        run = local.Run(self.run_id, json.loads(path.read_text()))
        require(run.state["scenario"] == "collie" and run.state["phase"] == phase
                and run.release == self.release and run.state["sha"] == self.report["sha"]
                and run.state["manifestSha256"] == self.report["manifestSha256"], "run 狀態不符")
        run.docker_setup()
        run.verify_resources()
        resources = {key: run.resources[key] for key in ("volumes", "networks")}
        if self.resources is None:
            self.resources = resources
        require(self.resources == resources, "run 原始卷或網路已變更")
        for name, record in run.resources["containers"].items():
            info = run.inspect("container", record["id"])
            require(run.container_service(info) == name, "容器所有權不符")
            run.verify_container(name, info, running=phase == "ready")
            if phase == "stopped":
                require(not info["State"]["Running"], "容器尚未停止")
        self.run = run
        if phase == "ready":
            origin = urlsplit(run.state["endpoints"]["gateway/collie"])
            require(origin.scheme == "https" and origin.hostname == "127.0.0.1"
                    and origin.port and not origin.path and not origin.username, "非本機 Collie origin")
            self.port = origin.port
            self.ssl = ssl.create_default_context(cafile=str(run.private / "tls/ca.crt"))
        return run

    def openssl(self, *args):
        result = call(["openssl", *map(str, args)], self.env)
        require(result.returncode == 0, "合成驗證金鑰操作失敗")
        return result.stdout

    def scope_env(self, service, values):
        path = self.run.private / "env" / (service + ".env")
        local.private_file(path)
        entries = dict(line.split("=", 1) for line in path.read_text().splitlines())
        entries.update(values)
        require(all("\n" not in value and "\r" not in value for value in entries.values()), "環境值不符")
        path.write_text("".join(f"{key}={value}\n" for key, value in entries.items()))

    def new(self):
        self.run_id = self.local_call("new", "collie", str(self.release))
        print(f"V21 scoped run {self.run_id}", flush=True)
        root = local.run_root(self.run_id)
        local.private_dir(root / "evidence")
        self.report_path = root / local.LOCAL["paths"]["report"]
        require(not os.path.lexists(self.report_path), "新 run 已有報告")
        self.report["runId"] = self.run_id
        run = self.load("new")
        require(not run.resources["containers"] and not run.state["initializedDatabases"], "run 並非全新")
        self.fixture_dir = run.private / "scoped"
        self.fixture_dir.mkdir()
        self.verifier = self.fixture_dir / "verifier.pem"
        self.verifier.write_bytes(self.openssl("genpkey", "-algorithm", "ED25519"))
        public = self.openssl("pkey", "-in", self.verifier, "-pubout", "-outform", "DER")
        require(public[:12] == bytes.fromhex("302a300506032b6570032100") and len(public) == 44,
                "合成驗證公鑰格式不符")
        with run.lock():
            self.scope_env("collie-management", {"COLLIE_CONNECTION_ENDPOINTS": SOURCE + "," + BRIDGE,
                                                 "COLLIE_EXTERNAL_VERIFIER_KEY": b64(public[12:])})
        self.check("new collie", True, True)

    def up(self, phase):
        self.stage = phase
        self.local_call("up", self.run_id)
        run = self.load("ready")
        self.check(phase + " 驗庫與 HTTPS", ["collie"], run.state["initializedDatabases"])
        self.report["pending"] = run.state["pending"]
        self.save()

    def request(self, name, method, path, expect, *, token=None, body=None, tag=None, headers=None):
        self.stage = name
        fields = dict(headers or {})
        if token:
            fields["Authorization"] = "Bearer " + token
        if body is not None:
            fields["Content-Type"] = "application/json"
        if method == "POST" and path.startswith("/api/v1/"):
            fields["Idempotency-Key"] = uuid7()
        if tag:
            fields["If-Match"] = tag
        conn = http.client.HTTPSConnection("127.0.0.1", self.port, context=self.ssl, timeout=30)
        try:
            conn.request(method, path, json.dumps(body).encode() if body is not None else None, fields)
            response = conn.getresponse()
            raw = response.read(1 << 20)
            self.check(name, expect, response.status)
            return json.loads(raw), response.getheader("ETag")
        finally:
            conn.close()

    def api(self, name, method, path, body=None, *, token=None, tag=None, expect=200):
        return self.request(name, method, "/api/v1" + path, expect,
                            token=self.admin_token if token is None else token, body=body, tag=tag)

    def post(self, name, path, body, **kwargs):
        return self.api(name, "POST", path, body, **kwargs)[0]

    def login(self, name, password):
        return self.request("登入 " + name, "POST", "/api/v1/auth/local", 200,
                            body={"login": name, "password": password})[0]

    def accounts(self):
        self.stage = "受控 bootstrap"
        password = secrets.token_hex(32)
        result = call(["scripts/ops/v1.sh", "bootstrap", self.run_id, "collie", "scoped-admin"],
                      self.run.env, data=(password + "\n").encode())
        self.check(self.stage, 0, result.returncode)
        self.org = result.stdout.decode().strip()
        require(uuid.UUID(self.org).version == 7, "bootstrap 組織 ID 不符")
        self.o = "/organizations/" + self.org
        admin = self.login("scoped-admin", password)
        self.admin = admin["userId"]
        self.admin_token = admin["accessToken"]
        self.workspace = self.post("建立工作區", self.o + "/workspaces",
                                   {"name": "Scoped smoke", "slug": "scoped"})["workspaceId"]
        self.w = "/workspaces/" + self.workspace
        password = secrets.token_hex(32)
        self.native_user = self.post("建立來源工作人員", self.o + "/users",
                                     {"displayName": "Synthetic developer", "login": "scoped-dev",
                                      "password": password})["userId"]
        self.worker = self.post("建立分析服務帳號", self.o + "/service-accounts",
                                {"displayName": "Synthetic worker"})["userId"]
        for label, user in (("來源人員", self.native_user), ("分析服務", self.worker)):
            path = self.w + "/members/" + user
            _, tag = self.api(label + "候選成員", "GET", path)
            self.api(label + "授予 developer", "PUT", path, {"roles": ["developer"]}, tag=tag)
        ordinary = self.login("scoped-dev", password)
        require(ordinary["userId"] == self.native_user, "登入身分不符")
        self.dev_token = ordinary["accessToken"]

    def vault(self):
        self.source_token, self.staff_token, self.hook_token, bridge_secret = (
            secrets.token_hex(32) for _ in range(4))
        path = self.o + "/secrets"
        refs = []
        for label, secret in (("來源 API", self.source_token), ("Webhook", self.hook_token),
                              ("Bridge", bridge_secret)):
            result = self.post("Vault 建立 " + label, path, {"provider": "builtin", "value": secret})
            ref = result["secretId"]
            meta, _ = self.api("Vault 讀取 " + label, "GET", path + "/" + ref)
            self.check("Vault 只回 metadata " + label, True, meta == result and
                       set(meta) <= {"secretId", "provider", "keyVersion", "rotatedAt"} and
                       secret not in json.dumps(meta) and meta["provider"] == "builtin")
            refs.append(ref)
        self.api_secret, self.hook_secret, self.bridge_secret = refs
        self.api("Vault 拒絕一般人員", "GET", path + "/" + refs[0], token=self.dev_token, expect=403)

    def connect(self, kind, endpoint, secret_ref, resource, actions, mode):
        conn = self.post("建立 " + kind + " 連線", self.o + "/connections",
                         {"kind": kind, "name": "scoped-" + kind, "endpoint": endpoint,
                          "secretRef": secret_ref, "privateWorkspaceId": self.workspace})
        grant = self.post("授權 " + kind, self.w + "/connection-grants",
                          {"connectionId": conn["connectionId"], "resourceRef": resource,
                           "actions": actions, "mode": mode})
        return conn, grant["grantId"]

    def bind_external(self, conn, user, actor, token):
        stamp = str(int(time.time()))
        payload = self.fixture_dir / ("proof-" + actor + ".json")
        payload.write_text(json.dumps(["collie.external.v1", self.org, self.workspace, user,
                                       conn["connectionId"], conn["instanceKey"], actor, stamp],
                                      separators=(",", ":")))
        proof = stamp + "." + b64(self.openssl("pkeyutl", "-sign", "-rawin", "-inkey",
                                               self.verifier, "-in", payload))
        self.post("驗證合成來源帳號 " + actor, self.w + "/external-accounts",
                  {"connectionId": conn["connectionId"], "externalUserId": actor, "proof": proof},
                  token=token)

    def db_instruction(self):
        self.stage = "預置核准的合成 PM 指引"
        # The agent registration contract references a pre-existing instruction.
        # Use only the application role, scoped to this newly bootstrapped workspace.
        secret = self.run.private / "secrets/collie-app.txt"
        local.private_file(secret)
        self.instruction = uuid7()
        args = ["docker", "exec", "-i", "--user", "postgres",
                self.run.resources["containers"]["collie-db"]["id"], "sh", "-ec",
                'IFS= read -r PGPASSWORD; export PGPASSWORD PGREQUIREAUTH=scram-sha-256 '
                'PGSSLMODE=disable PGCONNECT_TIMEOUT=10; exec psql -X -w -qAt -v ON_ERROR_STOP=1 '
                '-h 127.0.0.1 -d collie -U collie_app "$@"', "sh"]
        for key, value in {"org": self.org, "ws": self.workspace, "admin": self.admin,
                           "instruction": self.instruction}.items():
            args += ["-v", f"{key}={value}"]
        sql = """BEGIN;
SELECT set_config('app.organization_id', :'org', true),
       set_config('app.workspace_id', :'ws', true), set_config('app.user_id', :'admin', true);
INSERT INTO instructions(id,organization_id,workspace_id,role,version,body,knowledge_refs,allowed_tools,allowed_commands)
VALUES (:'instruction', :'org', :'ws', 'pm', 1, 'synthetic smoke', '{}', '{}', '{}');
COMMIT;
"""
        result = call(args, self.run.env, data=(secret.read_text() + sql).encode())
        self.check(self.stage, 0, result.returncode)

    def register_agent(self, grant):
        self.db_instruction()
        self.provider = self.post("登記 Bridge provider", self.w + "/agent-providers",
                                  {"kind": "external", "grantId": grant, "protocol": "bridge"})["resourceId"]
        self.definition = self.post("登記 PM 定義", self.w + "/agents",
                                    {"providerId": self.provider, "role": "pm", "capabilities": ["text"],
                                     "instructionRevision": 1})["resourceId"]
        path = self.w + "/agents/" + self.definition
        _, tag = self.api("讀取 PM 定義", "GET", path)
        pair = self.post("核發合成配對", path + "/pairings",
                         {"instanceName": "scoped-agent", "concurrency": 1}, tag=tag)
        self.instance = pair["resourceId"]
        self.agent_token = self.request("合成配對兌換", "POST", "/api/v1/agent-pairings/exchange", 200,
                                        body={"instanceRef": self.instance, "code": pair["code"]})[0]["credential"]
        policy_path = self.w + "/analysis-policy"
        view, tag = self.api("讀取分析政策", "GET", policy_path)
        policy = view["policy"]
        policy.update(enabled=True, mode="observe", tokenBudget=2048, costLimit="1.00", maxParallel=1,
                      routes=[{"role": "pm", "priority": 0, "definitionId": self.definition, "enabled": True}])
        self.api("啟用合成分析政策", "PUT", policy_path, policy, tag=tag)
        sources, _ = self.api("讀取內建來源", "GET", self.w + "/sources")
        self.builtin = next(item["connectionId"] for item in sources["items"] if item["kind"] == "builtin")
        receipt = self.post("建立內建合成單", self.w + "/tickets",
                            {"summary": SUMMARY, "description": DESCRIPTION}, expect=202)
        self.trace = hashlib.sha256(receipt["operationId"].encode()).hexdigest()
        path = self.w + "/tickets/" + receipt["resourceId"]
        _, tag = self.api("讀取內建合成單", "GET", path)
        self.post("建立分析佇列", path + "/actions", {"action": "analyze"}, tag=tag, expect=202)

    def docker_args(self, network, name):
        return ["docker", "run", "--pull=never", "--platform", self.report["platform"],
                "--name", self.run.project + "-scoped-" + name,
                "--label", f"{local.OWNER_LABEL}={self.run_id}",
                "--label", f"io.airedale.v1.scoped={self.run_id}",
                "--network", self.run.resources["networks"][network]["id"],
                "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                "--log-driver", "none", "--user", f"{os.getuid()}:{os.getgid()}",
                "--tmpfs", "/tmp:rw,nosuid,nodev,mode=1777"]

    def health(self, token, *, denied=False):
        secret = self.run.private / "secrets/collie-app.txt"
        local.private_file(secret)
        dsn = "postgresql://collie_app:" + quote(secret.read_text().strip(), safe="") + "@collie-db:5432/collie?sslmode=disable"
        env = dict(self.run.env, DATABASE_URL=dsn, DB_MANIFEST="/opt/v1/db/collie/manifest.json",
                   COLLIE_ORG_ID=self.org, COLLIE_WORKSPACE_ID=self.workspace)
        args = self.docker_args("collie-data", "health-" + secrets.token_hex(4)) + ["--rm", "-i"]
        for key in ("DATABASE_URL", "DB_MANIFEST", "COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID"):
            args += ["--env", key]
        for item in ("ops/collie-health", "db/collie/manifest.json"):
            args += ["--mount", f"type=bind,source={self.release / item},target=/opt/v1/{item},readonly"]
        args += ["--entrypoint", "/opt/v1/ops/collie-health", self.report["images"]["go-service"]]
        result = call(args, env, data=(token + "\n").encode(), timeout=30)
        if denied:
            self.check("collie-health 拒絕非管理員", True, result.returncode == 1 and not result.stdout
                       and result.stderr.strip() == b"health check unavailable")
            return None
        require(result.returncode == 0, "collie-health 授權查核失敗")
        return json.loads(result.stdout)

    def start_fixture(self):
        self.stage = "啟動隔離 GitLab 讀取替身"
        self.at = utc()
        issue = {"id": 101, "iid": 1, "project_id": 7, "author": {"id": 8}, "title": "Synthetic source",
                 "description": "Synthetic only", "state": "opened", "confidential": False, "labels": [],
                 "created_at": self.at, "updated_at": self.at}
        project = {"id": 7, "issues_access_level": "enabled", "archived": False,
                   "permissions": {"project_access": {"access_level": 30}}}
        routes = {"/api/v4/projects/7": project, "/api/v4/issues/101": issue,
                  "/api/v4/projects/7/issues/1": issue, "/api/v4/projects/7/issues/1/notes": []}
        config = f"""pid /tmp/nginx.pid;
error_log stderr crit;
events {{}}
http {{
    access_log off;
    default_type application/json;
    map_hash_bucket_size 128;
    client_body_temp_path /tmp/client_body;
    proxy_temp_path /tmp/proxy;
    fastcgi_temp_path /tmp/fastcgi;
    uwsgi_temp_path /tmp/uwsgi;
    scgi_temp_path /tmp/scgi;
    map $http_private_token $actor {{
        default 0;
        {self.source_token} 9;
        {self.staff_token} 8;
    }}
    server {{
        listen 9443 ssl;
        ssl_certificate /run/v1/tls/server.crt;
        ssl_certificate_key /run/v1/tls/server.key;
        if ($request_method != GET) {{ return 405; }}
        if ($actor = 0) {{ return 401; }}
        location = /api/v4/user {{ return 200 '{{"id":$actor,"state":"active"}}'; }}
"""
        for path, data in routes.items():
            config += f"        location = {path} {{ return 200 '{json.dumps(data)}'; }}\n"
        config += "        location / { return 404; }\n    }\n}\n"
        path = self.fixture_dir / "source.conf"
        path.write_text(config)
        args = self.docker_args("collie-edge", "source") + ["-d", "--network-alias", "source-fixture"]
        for src, target in ((path, "/etc/nginx/scoped.conf"),
                            (self.run.private / "tls/source-fixture/server.crt", "/run/v1/tls/server.crt"),
                            (self.run.private / "tls/source-fixture/server.key", "/run/v1/tls/server.key")):
            args += ["--mount", f"type=bind,source={src},target={target},readonly"]
        args += ["--entrypoint", "nginx", self.report["images"]["proxy"], "-c", "/etc/nginx/scoped.conf", "-g", "daemon off;"]
        result = call(args, self.run.env)
        self.check(self.stage, 0, result.returncode)
        cid = result.stdout.decode().strip()
        info = self.run.inspect("container", cid)
        network = self.run.resources["networks"]["collie-edge"]
        self.check("GitLab 替身僅連內部 edge", True, info["Id"] == cid and info["State"]["Running"]
                   and set(info["NetworkSettings"]["Networks"]) == {network["name"]}
                   and info["NetworkSettings"]["Networks"][network["name"]]["NetworkID"] == network["id"]
                   and not info["HostConfig"].get("PortBindings"))
        # Verify the fixture independently before interpreting native failures.
        self.stage = "GitLab 替身 TLS 與合成身分"
        args = ["docker", "exec", "-i", self.run.resources["containers"]["collie-management"]["id"],
                "curl", "-q", "--silent", "--show-error", "--noproxy", "*", "--max-time", "5",
                "--cacert", CA, "--url", SOURCE + "/api/v4/user", "--config", "-"]
        config = "header = " + json.dumps("PRIVATE-TOKEN: " + self.source_token) + "\n"
        for _ in range(5):
            result = call(args, self.run.env, data=config.encode(), timeout=10)
            if result.returncode == 0:
                break
            time.sleep(1)
        self.check(self.stage, True, result.returncode == 0 and
                   json.loads(result.stdout) == {"id": 9, "state": "active"})

    def configure(self, conn, grant):
        pin = {grant: {"Endpoint": SOURCE, "SecretRef": self.api_secret, "Deployment": "gitlab_self_managed",
                       "VerifySecretRefs": [self.hook_secret], "Capabilities": {"level": "read"}}}
        with self.run.lock():
            self.scope_env("collie-management", {"COLLIE_NATIVE_GRANTS": json.dumps(pin, separators=(",", ":"))})
        self.up("載入原生授權設定")
        source = self.post("建立 direct 原生綁定", self.w + "/sources",
                           {"connectionRef": conn["connectionId"], "projectRef": "7", "mode": "webhook",
                            "trigger": {"kind": "manual"}, "permissions": {"level": "read"},
                            "native": {"deployment": "gitlab_self_managed", "ingress": "direct",
                                       "verifySecretRef": self.hook_secret}})
        self.binding = source["connectionId"]
        self.webhook_path = "/webhooks/gitlab/" + self.binding
        self.check("公告 direct Webhook", True,
                   source["webhookUrl"] == f"https://127.0.0.1:{self.port}" + self.webhook_path)
        scope = {"COLLIE_ORG_ID": self.org, "COLLIE_WORKSPACE_ID": self.workspace}
        native_scope = dict(scope, COLLIE_WORKER_USER=self.native_user,
                            COLLIE_NATIVE_CONFIG="/run/v1/config/collie-native.json")
        native_dir = self.run.private / "config/native"
        route = {"Binding": self.binding, "Grant": grant, "Connection": conn["connectionId"],
                 "Instance": conn["instanceKey"], "Epoch": 1, "SecretRef": self.api_secret,
                 "Provider": "gitlab", "Deployment": "gitlab_self_managed", "Endpoint": SOURCE,
                 "Project": "7", "Mode": "webhook", "Ingress": "direct", "VerifySecretRef": self.hook_secret,
                 "VerifyFile": "/run/v1/native/hook", "EvidenceFile": "/run/v1/native/evidence.json",
                 "ServiceActor": "9", "Delegates": {
                     "9": {"User": self.native_user, "CredentialFile": "/run/v1/native/api"},
                     "8": {"User": self.admin, "CredentialFile": "/run/v1/native/staff"}}}
        analysis = {"Binding": self.builtin, "Provider": self.provider, "Definition": self.definition,
                    "Connection": self.bridge_connection["connectionId"], "ConnectionVersion": 1,
                    "Grant": self.bridge_grant, "GrantVersion": 1,
                    "Instruction": self.instruction, "Version": 1, "Target": "scoped-pm", "Protocol": "bridge",
                    "Endpoint": BRIDGE, "Currency": "USD", "Instance": self.instance, "Listen": "127.0.0.1:8087",
                    "SummarySHA256": [hashlib.sha256((SUMMARY + "\n" + DESCRIPTION).encode()).hexdigest()]}
        with self.run.lock():
            for name, value in (("hook", self.hook_token), ("api", self.source_token), ("staff", self.staff_token)):
                local.write_new(native_dir / name, value + "\n")
            local.write_state(native_dir / "evidence.json", {})
            local.write_state(self.run.private / "config/collie-native.json", [route])
            local.write_state(self.run.private / "config/collie-analysis.json", analysis)
            self.scope_env("collie-management", native_scope)
            self.scope_env("collie-native", native_scope)
            self.scope_env("collie-worker", dict(scope, COLLIE_WORKER_USER=self.worker,
                                                COLLIE_ANALYSIS_CONFIG="/run/v1/config/collie-analysis.json"))
        self.up("啟動 worker 與 native")
        self.check("scoped 程序啟動", True, {"collie-worker", "collie-native"} <= self.run.resources["containers"].keys())
        # local.up verifies exclusive ownership of its networks. Join the
        # read-only synthetic source only after that verification completes.
        self.start_fixture()

    def webhook(self):
        event = uuid7()
        body = {"object_kind": "issue", "project": {"id": 7},
                "object_attributes": {"id": 101, "iid": 1, "action": "open", "updated_at": self.at}}
        headers = {"X-Gitlab-Event": "Issue Hook", "X-Gitlab-Event-UUID": event}
        self.request("direct 拒絕錯誤密鑰", "POST", self.webhook_path, 401, body=body,
                     headers=dict(headers, **{"X-Gitlab-Token": "synthetic-wrong"}))
        headers["X-Gitlab-Token"] = self.hook_token
        first, _ = self.request("direct 合成通知", "POST", self.webhook_path, 202, body=body, headers=headers)
        second, _ = self.request("direct 通知重送", "POST", self.webhook_path, 202, body=body, headers=headers)
        self.check("direct 同一收據", True, first == second and first["state"] == "recorded")
        tickets, _ = self.api("重讀來源工單清單", "GET", self.w + "/tickets")
        imported = [item for item in tickets["items"] if item.get("summary") == "Synthetic source"]
        self.check("合成來源僅一張工單", 1, len(imported))

    def bridge(self, tool, arguments):
        self.stage = "Bridge " + tool
        # Curl receives the synthetic bearer and request through stdin. Only
        # the worker's internal loopback listener is used.
        payload = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                              "params": {"name": tool, "arguments": arguments}})
        config = ("header = " + json.dumps("Authorization: Bearer " + self.agent_token) + "\n"
                  'header = "Content-Type: application/json"\n' + "data-binary = " + json.dumps(payload) + "\n")
        args = ["docker", "exec", "-i", self.run.resources["containers"]["collie-worker"]["id"],
                "curl", "-q", "--silent", "--show-error", "--noproxy", "*", "--max-time", "10",
                "--url", "http://127.0.0.1:8087/bridge", "--write-out", "\n%{http_code}", "--config", "-"]
        result = call(args, self.run.env, data=config.encode(), timeout=15)
        require(result.returncode == 0, "Bridge 回環請求失敗")
        raw, code = result.stdout.rsplit(b"\n", 1)
        self.check(self.stage, 200, int(code))
        return json.loads(raw)["result"]["structuredContent"]

    def observe(self, conn):
        self.stage = "collie-health 佇列觀測"
        deadline = time.monotonic() + 25
        while True:
            snapshot = self.health(self.admin_token)
            rows = snapshot["queue"]
            completed = sum(row["total"] for row in rows if row["state"] == "completed")
            tasks = snapshot["tasks"]
            if completed and tasks:
                break
            if time.monotonic() >= deadline:
                break
            time.sleep(2)
        self.check("worker 完成分析前置佇列", True, completed > 0)
        self.check("Agent 任務已落盤", True, bool(tasks))
        self.check("trace SHA-256 對應操作收據", True,
                   any(row["trace_hash"] == self.trace for row in snapshot["requests"]))
        tasks = self.bridge("task_list", {"cursor": ""})["taskIds"]
        self.check("合成 Agent 可領一件工作", 1, len(tasks))
        claimed = self.bridge("task_claim", {"taskId": tasks[0], "operationKey": uuid7()})
        beat = self.bridge("task_heartbeat", {"attemptId": claimed["attemptId"], "leaseToken": claimed["leaseToken"]})
        self.check("Agent 任務心跳", "continue", beat["decision"])
        last = self.health(self.admin_token)
        agent = next((row for row in last["agents"] if row["id"] == self.instance), {})
        self.check("collie-health Agent 配對", True, agent.get("paired") is True)
        # Save the heartbeat observation immediately; source probes run on a
        # separate minute interval and can finish after the Agent lease.
        heartbeat_recorded = agent.get("last_seen_at") is not None
        self.report["observation"] = {"queue": last["queue"], "tasks": last["tasks"],
                                      "agentPaired": True, "agentLastSeenRecorded": heartbeat_recorded,
                                      "traceMatched": True}
        self.save()
        self.stage = "collie-health 原生來源觀測"
        # Native's periodic probe runs every minute; the fixture joins after up.
        deadline = time.monotonic() + 90
        while True:
            snapshot = self.health(self.admin_token)
            source = next((r for r in snapshot["sources"] if r["id"] == self.binding), {})
            link = next((r for r in snapshot["connections"] if r["connection_id"] == conn["connectionId"]), {})
            healthy = source.get("errors") == 0 and link.get("health") == "healthy" and link.get("checked_at") is not None
            if healthy or time.monotonic() >= deadline:
                break
            time.sleep(2)
        self.report["observation"].update(sourceErrors=source.get("errors"), connectionHealth=link.get("health"))
        self.check("native 來源探測", True, healthy)
        self.check("collie-health Agent 心跳時間", True, heartbeat_recorded)

    def exercise(self):
        self.new()
        self.up("up-collie")
        self.accounts()
        self.vault()
        self.health(self.dev_token, denied=True)
        conn, grant = self.connect("gitlab", SOURCE, self.api_secret, "7", ["read", "webhook"], "webhook")
        self.bind_external(conn, self.admin, "8", self.admin_token)
        self.bind_external(conn, self.native_user, "9", self.dev_token)
        self.bridge_connection, self.bridge_grant = self.connect("bridge", BRIDGE, self.bridge_secret, "scoped-pm", ["invoke"], "api")
        self.register_agent(self.bridge_grant)
        self.stage = "collie-health 初始佇列與 trace"
        initial = self.health(self.admin_token)
        self.check("collie-health 待辦", True, any(r["state"] == "pending" and r["total"] > 0 for r in initial["queue"]))
        self.check("初始 trace", True, any(r["trace_hash"] == self.trace for r in initial["requests"]))
        self.configure(conn, grant)
        self.webhook()
        self.observe(conn)

    def stop(self):
        if not self.run_id:
            return
        # Auxiliary containers carry both the unique run and smoke labels.
        # Stop only verified IDs from this freshly allocated run.
        try:
            if self.run is not None:
                for cid in self.run.docker("ps", "-q", "--no-trunc", "--filter",
                                           f"label=io.airedale.v1.scoped={self.run_id}").splitlines():
                    info = self.run.inspect("container", cid)
                    require(info["Id"] == cid and info["Config"]["Labels"].get(local.OWNER_LABEL) == self.run_id
                            and info["Name"].startswith("/" + self.run.project + "-scoped-"), "替身容器所有權不符")
                    self.run.docker("stop", cid, label="停止 scoped 替身")
        finally:
            self.local_call("stop", self.run_id)
        self.load("stopped")
        self.report["stopped"] = True
        self.report["volumes"] = {key: value["name"] for key, value in self.resources["volumes"].items()}
        self.save()
        print(f"STOPPED {self.run_id}，保留卷與證據", flush=True)


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, local.interrupt)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("release", type=Path)
    parser.add_argument("--archive-sha", help="獨立 git archive 的完整 SHA")
    args = parser.parse_args()
    require(Path.cwd().resolve() == local.ROOT, "請從儲存庫根目錄執行")
    require(args.archive_sha is None or re.fullmatch(r"[0-9a-f]{40}", args.archive_sha), "archive SHA 格式不符")
    smoke = Smoke(args.release, args.archive_sha)
    try:
        smoke.exercise()
        smoke.report["result"] = "passed"
    except (Exception, KeyboardInterrupt) as exc:
        smoke.report["result"] = "failed"
        smoke.report["failure"] = {"stage": smoke.stage,
                                   "reason": str(exc) if isinstance(exc, local.LocalError) else type(exc).__name__}
        print(f"FAIL {smoke.stage} ({smoke.report['failure']['reason']})", file=sys.stderr, flush=True)
    finally:
        try:
            try:
                smoke.save()
            finally:
                smoke.stop()
        except (Exception, KeyboardInterrupt):
            smoke.report["result"] = "failed"
            smoke.report["stopped"] = False
            smoke.save()
            print("停止或資源查核失敗，請依 run ID 核查現場", file=sys.stderr)
    return 0 if smoke.report["result"] == "passed" else 1


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (Exception, KeyboardInterrupt) as exc:
        print(str(exc) if isinstance(exc, local.LocalError) else type(exc).__name__, file=sys.stderr)
        sys.exit(1)
