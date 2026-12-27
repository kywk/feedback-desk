"""Shared checks for fresh synthetic runs and same-release restarts."""

import json
import os
from pathlib import Path
import signal
import subprocess
import sys

import local


def local_call(env, *args):
    result = subprocess.run(["scripts/release/local.sh", *args], cwd=local.ROOT,
                            env=env, stdout=subprocess.PIPE, text=True, check=False)
    local.require(result.returncode == 0, f"local.sh {args[0]} 失敗")
    return result.stdout.strip()


class LocalQA:
    def __init__(self, directory):
        self.env = dict(local.base_env(), DOCKER_HOST=local.discover_docker())
        self.release, manifest, self.digest = local.verify_release(directory, self.scenario)
        self.sha = manifest["sha"]
        self.run_id = None
        self.report_path = None
        self.resources = None
        self.stage = "new " + self.scenario
        self.report = {
            "acceptance": self.title, "sha": self.sha, "manifestSha256": self.digest,
            "platform": manifest["platform"], "layoutVersion": manifest["layoutVersion"],
            "images": manifest["images"], "contractVersions": manifest["contractVersions"],
            "profiles": local.LAYOUT["scenarios"][self.scenario]["profiles"],
            "checks": [], "unverified": self.unverified, "result": "running",
        }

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
        local.require(passed, f"{name} 驗收失敗")

    def load(self, phase):
        root = local.run_root(self.run_id)
        for path in (root, root / "private", root / "evidence"):
            local.private_dir(path)
        path = root / local.LOCAL["paths"]["state"]
        local.private_file(path)
        run = local.Run(self.run_id, json.loads(path.read_text()))
        local.require(run.state["scenario"] == self.scenario and run.state["phase"] == phase
                      and run.release == self.release and run.state["sha"] == self.sha
                      and run.state["manifestSha256"] == self.digest, "run 狀態不符")
        run.docker_setup()
        run.verify_resources()
        resources = {key: run.resources[key] for key in ("networks", "volumes")}
        if self.resources is None:
            self.resources = resources
        local.require(resources == self.resources, "原始網路或掛載已變更")
        local.require(set(run.project_ids()) == {c["id"] for c in run.resources["containers"].values()},
                      "容器清單不符")
        for name, record in run.resources["containers"].items():
            info = run.inspect("container", record["id"])
            local.require(run.container_service(info) == name, "容器所有權不符")
            run.verify_container(name, info, running=phase == "ready")
            if phase == "stopped":
                local.require(not info["State"]["Running"], "容器尚未停止")
        return run

    def new(self):
        run_id = local_call(self.env, "new", self.scenario, str(self.release))
        root = local.run_root(run_id)
        self.run_id = run_id
        print(f"{self.title} run {run_id}", flush=True)
        local.private_dir(root / "evidence")
        report = root / local.LOCAL["paths"]["report"]
        local.require(not os.path.lexists(report), "新 run 已有驗收報告")
        self.report_path = report
        self.report["runId"] = run_id
        run = self.load("new")
        local.require(not run.resources["containers"] and not run.state["initializedDatabases"],
                      "run 並非全新")
        return run

    def stop(self, name):
        self.stage = name
        local_call(self.env, "stop", self.run_id)
        run = self.load("stopped")
        self.check(name, {}, run.state["endpoints"])


def main(qa_type):
    os.umask(0o077)
    signal.signal(signal.SIGTERM, local.interrupt)
    qa = None
    try:
        local.require(Path.cwd().resolve() == local.ROOT and len(sys.argv) == 2,
                      f"從儲存庫根目錄執行 python3 -I {sys.argv[0]} <release-dir>")
        qa = qa_type(Path(sys.argv[1]))
        qa.test()
        print(f"{qa_type.title} 通過，證據 {qa.report_path}", flush=True)
        return 0
    except (Exception, KeyboardInterrupt) as error:
        reason = str(error) if isinstance(error, local.LocalError) else type(error).__name__
        print(f"{qa_type.title} 停止（{reason}）", file=sys.stderr, flush=True)
        if qa is not None and qa.run_id is not None:
            qa.report.update(result="failed", failure={"stage": qa.stage, "reason": reason})
            try:
                qa.save()
                local_call(qa.env, "stop", qa.run_id)
                qa.report["failure"]["stopped"] = True
                qa.save()
            except (Exception, KeyboardInterrupt):
                print(f"run {qa.run_id} 停止或證據寫入待查核", file=sys.stderr, flush=True)
        return 1
