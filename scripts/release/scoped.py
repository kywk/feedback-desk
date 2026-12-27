#!/usr/bin/env python3
"""Verify explicit Worker scope on a fresh synthetic Airedale installation."""

import http.client
import json
from pathlib import Path
import re
import secrets
import ssl
import subprocess
import sys
import uuid

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import local
from local_qa import LocalQA, local_call, main


def request(run, path, *, body=None, token=None):
    origin = run.state["endpoints"]["gateway/airedale"]
    match = re.fullmatch(r"https://127\.0\.0\.1:(\d+)", origin)
    local.require(match, "必須使用本機迴環入口")
    context = ssl.create_default_context(cafile=str(run.private / "tls/ca.crt"))
    connection = http.client.HTTPSConnection("127.0.0.1", int(match[1]), context=context, timeout=15)
    try:
        if body is not None:
            connection.request("POST", path, json.dumps(body), {
                "Content-Type": "application/json", "Idempotency-Key": secrets.token_hex(16)})
        else:
            connection.request("GET", path, headers={"Authorization": "Bearer " + token})
        response = connection.getresponse()
        local.require(response.status == 200, "合成登入或工作區查詢失敗")
        return json.loads(response.read(65536))
    finally:
        connection.close()


class QA(LocalQA):
    scenario = "airedale"
    title = "U9-01 Airedale Worker"
    unverified = ["實際工作進度、來源同步、派工與外送"]

    def up(self, name, enabled):
        self.stage = name
        local_call(self.env, "up", self.run_id)
        run = self.load("ready")
        self.check(name + " 驗庫", ["airedale"], run.state["initializedDatabases"])
        self.check(name + " Worker", enabled, "airedale-worker" in run.resources["containers"])
        return run

    def workspace(self, run, password, org):
        session = request(run, "/api/v1/auth/local", body={"login": "scoped-admin", "password": password})
        page = request(run, f"/api/v1/organizations/{org}/workspaces", token=session["accessToken"])
        item, = page["items"]
        local.require(item["organizationId"] == org and item["state"] == "active", "工作區歸屬不符")
        return str(uuid.UUID(item["workspaceId"]))

    def test(self):
        self.new()
        run = self.up("新裝", False)
        self.stage = "初始化管理員"
        password = secrets.token_hex(32)
        result = subprocess.run(["scripts/ops/v1.sh", "bootstrap", run.id, "scoped-admin"],
                                cwd=local.ROOT, env=run.env, input=password + "\n",
                                capture_output=True, text=True, timeout=120)
        local.require(result.returncode == 0, "初始化失敗")
        org = str(uuid.UUID(result.stdout.strip()))
        self.stage = "確認工作區授權"
        workspace = self.workspace(run, password, org)
        self.stop("啟用前停止")
        with run.lock():
            path = run.private / "env/airedale-worker.env"
            local.private_file(path)
            entries = dict(line.split("=", 1) for line in path.read_text().splitlines())
            entries.update(AIREDALE_ORGANIZATION_ID=org, AIREDALE_WORKSPACE_ID=workspace)
            path.write_text("".join(f"{key}={value}\n" for key, value in entries.items()))
        self.report["profiles"] = [*self.report["profiles"], "worker"]
        for phase in ("啟用", "同版復工"):
            run = self.up(phase, True)
            worker = run.resources["containers"]["airedale-worker"]["id"]
            env = run.inspect("container", worker)["Config"]["Env"]
            self.check(phase + " Worker 身分", True, f"AIREDALE_ORGANIZATION_ID={org}" in env
                       and f"AIREDALE_WORKSPACE_ID={workspace}" in env)
            self.check(phase + " 保留工作區", True, self.workspace(run, password, org) == workspace)
            self.report["pending"] = run.state["pending"]
            self.stop(phase + " 後停止")
        self.report["result"] = "passed"
        self.save()


if __name__ == "__main__":
    sys.exit(main(QA))
