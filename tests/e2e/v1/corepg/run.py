"""R11-01. Run original Linux test binaries in a new networkless PG namespace."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[4]
PG = "postgres:16.16-alpine"
FLY = "flyway/flyway:13.15.0"
# Each entry gets an empty database. Only explicitly selected tests count.
CASES = {
    "scope": {"internal/platform": "TestSynthetic TestMissingScope"},
    "accounts": {},
}


def run(*args, env=None, data=None):
    result = subprocess.run(args, cwd=ROOT, env=env, input=data, capture_output=True,
                            text=True, check=True)
    return result.stdout.strip()


def docker(*args, **kw):
    return run("docker", *args, **kw)


def heredocs(path, marker):
    return re.findall(r"<<'" + marker + r"'\n(.*?)^" + marker + "$",
                      (ROOT / path).read_text(), re.M | re.S)


def verify(output, names):
    passed = re.findall(r"^--- PASS: (\w+) ", output, re.M)
    if (sorted(passed) != sorted(names.split()) or not output.endswith("\nPASS")
            or re.search(r"--- (SKIP|FAIL):", output)):
        raise ValueError("incomplete")


def prepare(group, svc, dest, arch):
    env = dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0",
               GOPROXY="off", GOTOOLCHAIN="go1.27.5", GOENV="off",
               GOWORK=str(ROOT / "go.work"), GOFLAGS="-mod=readonly")
    env.pop("GOROOT", None)
    for pkg in CASES[group]:
        run("go", "test", "-c", "-o", dest / Path(pkg).name, f"./services/{svc}/{pkg}", env=env)
    builds = {
        "accounts": {"admin": f"cmd/{svc}-admin"},
    }.get(group, {})
    if group == "accounts" and svc == "airedale":
        builds["server"] = "cmd/airedale"
    for name, pkg in builds.items():
        run("go", "build", "-o", dest / name, f"./services/{svc}/{pkg}", env=env)


def exercise(group, svc, dest, cid, env, report):
    def execute(*args, data=None, variables=None, cwd="/tmp"):
        exports = [arg for k in (variables or {}) for arg in ("-e", k)]
        return docker("exec", "-i", "-w", cwd, *exports, cid, *args,
                      env={**os.environ, **(variables or {})}, data=data)

    def sql(statement, user="postgres"):
        return execute("psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-U", user,
                       "-d", svc, data=statement)

    db = ROOT / "services" / svc / "db"
    for attempt in range(2 if group in ("scope",) else 1):
        report["stage"] = "startup"
        if attempt:
            docker("restart", cid)
        for _ in range(60):
            try:
                execute("pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", svc)
                break
            except subprocess.CalledProcessError:
                time.sleep(1)
        else:
            raise TimeoutError
        if sql("show server_version_num;") != "160011":
            raise ValueError
        report["stage"] = "flyway"
        log = docker("run", "--pull=never", "--network", "container:" + cid,
                     "-e", "FLYWAY_PASSWORD", "-v", f"{db}/migrations:/flyway/sql:ro",
                     FLY, f"-url=jdbc:postgresql://127.0.0.1:5432/{svc}",
                     f"-user={svc}_migrator", "-cleanDisabled=true", "-target=1",
                     "migrate", "validate", env=dict(env, FLYWAY_PASSWORD=env["R2_MIGRATOR_PASSWORD"]))
        if "13.15.0" not in log or sql("select version,success from flyway_schema_history where type='SQL';") != "1|t":
            raise ValueError
    report["stage"] = "fixtures"
    docker("cp", f"{dest}/.", cid + ":/tmp/")
    docker("cp", str(db / "manifest.json"), cid + ":/tmp/manifest.json")
    if group == "accounts":
        check, = heredocs("services/airedale/cmd/airedale-admin/test-postgres.sh", "CHECK")
        report["stage"] = "account-check"
        if execute("sh", "-eu", data=check) != svc + " passed":
            raise ValueError
        report["passed"].append("CHECK")
        return

    app = env["R2_APP_PASSWORD"]
    variables = dict(PGUSER=svc+"_app", PGDATABASE=svc, PGHOST="127.0.0.1",
                     PGPASSWORD=app, PGSSLMODE="disable", DB_MANIFEST="/tmp/manifest.json",
                     PATH="/tmp:/usr/local/bin:/usr/bin:/bin", AIREDALE_SYNTHETIC="1")
    for pkg, names in CASES[group].items():
        report["stage"] = pkg
        cwd = f"/tmp/services/{svc}/{pkg}"
        execute("mkdir", "-p", cwd)
        output = execute("/tmp/" + Path(pkg).name, "-test.v", "-test.count=1",
                         "-test.timeout=5m", "-test.run=^(" + names.replace(" ", "|") + ")$",
                         cwd=cwd, variables=variables)
        verify(output, names)
        report["passed"].extend(names.split())


def main(group, svc):
    report = dict(group=group, service=svc, passed=[], stage="tools", result="FAIL")
    try:
        report["sha"] = run("git", "rev-parse", "HEAD")
        report["go"] = run("go", "version")
        arch = docker("version", "--format", "{{.Server.Arch}}")
        for image in (PG, FLY):
            report[image] = docker("image", "inspect", "--format", "{{.Id}}", image)
        report["stage"] = "build"
        with tempfile.TemporaryDirectory() as tmp:
            prepare(group, svc, Path(tmp), arch)
            report["stage"] = "create"
            passwords = {k: secrets.token_hex(24) for k in (
                "POSTGRES_PASSWORD", "R2_APP_PASSWORD", "R2_MIGRATOR_PASSWORD",
                "R2_VAULT_PASSWORD", "OPS_PASSWORD")}
            env = {**os.environ, **passwords}
            cid = docker("create", "--pull=never", "--network", "none",
                         "-e", "POSTGRES_DB=" + svc,
                         "-e", "POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C --auth-host=scram-sha-256",
                         *(arg for k in passwords for arg in ("-e", k)),
                         "-v", f"{ROOT}/deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro",
                         PG, env=env)
            report["container"] = cid[:12]
            try:
                report["volume"] = docker("inspect", "--format",
                    '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}', cid)
                if not report["volume"]:
                    raise ValueError
                docker("start", cid)
                exercise(group, svc, Path(tmp), cid, env, report)
            finally:
                docker("stop", cid)
                report["stopped"] = docker("inspect", "--format", "{{.State.Status}}", cid) == "exited"
            if report["stopped"]:
                report.update(stage="done", result="PASS")
    except (OSError, subprocess.CalledProcessError, ValueError, TimeoutError) as error:
        report["error"] = type(error).__name__
    print(json.dumps(report), flush=True)
    return report["result"] == "PASS"


if __name__ == "__main__":
    os.environ.pop("GOROOT", None)
    os.environ.update(GOPROXY="off", GOTOOLCHAIN="go1.27.5")
    parser = argparse.ArgumentParser()
    parser.add_argument("groups", nargs="+", choices=CASES)
    for group in parser.parse_args().groups:
        for svc in ("airedale",):
            if not main(group, svc):
                raise SystemExit(1)
