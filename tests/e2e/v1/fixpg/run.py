"""R11-01 offline Collie integration suites. Run from the repository root."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import signal
import subprocess
import tempfile
import time
import uuid

ROOT = Path(__file__).resolve().parents[4]
COLLIE = ROOT / "services/collie"
PG = "postgres:16.11-alpine"
FLYWAY = "flyway/flyway:13.13.0"
PATHS = ("builtin", "revoked", "external", "unresolved")
# package, environment prefix, expected top-level tests
SUITES = {
    "repair": ("repair", "T20", "TestT20"),
    "git": ("git", "T21_GIT", "TestGitWorker"),
    "review": ("review", "T21", "TestT21Delivery"),
    "delivery": ("repair", "T21", "TestT21 TestT21Receipt"),
    "verification": ("verification", "T21", "TestV19"),
    "cases": ("cases", "T22", "TestV20"),
    "invitation": ("invitation", "INVITE", "TestDelivery TestAiredale TestGitLab"),
    **{p: ("resolution", "T21", "TestComposition") for p in PATHS},
    "resume": ("resolution", "T21", "TestVerificationResume"),
}
GROUPS = {"all": tuple(SUITES), "t21": ("review", "delivery"), "composition": PATHS}
CHILDREN = {
    "TestT20": "pass multi drift limit revoked unknown cancel takeover scope",
    "TestT21Delivery": "disconnect blocked changes_requested finding self tamper missing deny",
    "TestT21": "disconnect deny blocked self revoke R0 R1 R3 R4 R3waiver cancel path conflict",
    "TestV19": "proof_substitution authorization usage lease grant",
}


def command(*args, env=None, data=None, timeout=180):
    return subprocess.run(args, cwd=COLLIE, env=env, input=data, capture_output=True,
                          text=True, timeout=timeout, check=True).stdout.strip()


def docker(*args, **kwargs):
    return command("docker", *args, **kwargs)


def check_events(raw, expected):
    passed = set()
    for line in raw.splitlines():
        event = json.loads(line)
        if event["Action"] in ("skip", "fail", "build-fail"):
            raise RuntimeError(event["Action"])
        if event["Action"] == "pass":
            passed.add(event.get("Test"))
    if not (expected | {None}) <= passed:
        raise RuntimeError("missing-pass")
    return len(passed) - 1


def failure_events(raw, expected, package):
    source = COLLIE / "internal" / package / "delivery_test.go"
    limit = len(source.read_bytes().splitlines())
    locations = {}
    failures = []
    for line in raw.splitlines():
        try:
            event = json.loads(line)
        except (ValueError, RecursionError):
            continue
        if not isinstance(event, dict):
            continue
        name, action = event.get("Test"), event.get("Action")
        if name is not None and (not isinstance(name, str) or name not in expected):
            continue
        output = event.get("Output")
        if action == "output" and name and isinstance(output, str):
            match = re.match(r"^[ 	]+delivery_test[.]go:([1-9][0-9]{0,5}): ", output)
            if match and int(match[1]) <= limit:
                locations[name] = int(match[1])
        elif action in ("fail", "build-fail", "skip"):
            item = {"action": action}
            if name:
                item["test"] = name
                if name in locations:
                    item["file"] = source.name
                    item["line"] = locations[name]
            if item not in failures:
                failures.append(item)
    return failures


def test(package, names, env, seed=False, record=None):
    expected = set(names.split())
    pattern = "^(" + "|".join(names.split()) + ")$"
    if seed:
        pattern += "/^disconnect$"
        expected.add("TestT21/disconnect")
    else:
        for parent in names.split():
            expected.update(parent + "/" + s for s in CHILDREN.get(parent, "").split())
    try:
        raw = command("go", "test", "-count=1", "-json", "-run", pattern,
                      "./internal/" + package, env=env, timeout=660)
    except subprocess.CalledProcessError as error:
        if record is not None and record.get("suite") in ("review", "delivery"):
            try:
                events = failure_events(error.stdout or "", expected, package)
                if events:
                    record["events"] = events
            except Exception:
                pass  # Diagnostics must never replace the Go exit status.
        raise
    return check_events(raw, expected)


def run(name, network, record):
    package, prefix, names = SUITES[name]
    record["stage"] = "create"
    secrets_env = {k: secrets.token_hex(24) for k in (
        "POSTGRES_PASSWORD", "R2_APP_PASSWORD", "R2_VAULT_PASSWORD", "R2_MIGRATOR_PASSWORD")}
    flags = [arg for key in secrets_env for arg in ("-e", key)]
    cid = docker("create", "--pull=never", "--network", network, "-p", "127.0.0.1::5432",
                 *flags, "-e", "POSTGRES_DB=collie", "-e", "POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C",
                 "-v", f"{ROOT}/deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro",
                 PG, env={**os.environ, **secrets_env})
    record["pg"] = cid

    def stop():
        record["stopped"] = False
        docker("stop", cid)
        record["stopped"] = docker("inspect", "-f", "{{.State.Status}}", cid) == "exited"
        if not record["stopped"]:
            raise RuntimeError("stop")

    try:
        record["stage"] = "start"
        docker("start", cid)
        record["volume"] = docker("inspect", "-f",
            '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}', cid)
        if not record["volume"]:
            raise RuntimeError("volume")
        for _ in range(60):
            try:
                docker("exec", cid, "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "collie")
                break
            except subprocess.CalledProcessError:
                time.sleep(1)
        else:
            raise RuntimeError("readiness")

        def sql(query):
            return docker("exec", "-i", cid, "psql", "-XAtq", "-v", "ON_ERROR_STOP=1",
                          "-U", "postgres", "-d", "collie", data=query)

        record["stage"] = "migrate"
        docker("run", "--pull=never", "--rm", "--network", "container:" + cid,
               "-e", "FLYWAY_PASSWORD", "-e", "JAVA_ARGS=-Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=1",
               "-v", f"{COLLIE}/db/migrations:/flyway/sql:ro", FLYWAY,
               "-url=jdbc:postgresql://127.0.0.1:5432/collie", "-user=collie_migrator",
               "-defaultSchema=public", "-schemas=public", "-createSchemas=false",
               "-cleanDisabled=true", "-target=1", "migrate", "validate",
               env={**os.environ, "FLYWAY_PASSWORD": secrets_env["R2_MIGRATOR_PASSWORD"]})
        if sql("show server_version_num; select version,success from flyway_schema_history;") != "160011\n1|t":
            raise RuntimeError("history")
        addr = docker("port", cid, "5432/tcp")
        if not re.fullmatch(r"127\.0\.0\.1:\d+", addr):
            raise RuntimeError("binding")
        env = {k: os.environ[k] for k in ("HOME", "PATH", "TMPDIR", "GOPATH", "GOCACHE") if k in os.environ}
        env.update(GOPROXY="off", GOENV="off", GOFLAGS="-mod=readonly", GOWORK=str(ROOT / "go.work"),
                   GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull, GIT_TERMINAL_PROMPT="0")
        env[prefix + "_FRESH"] = cid
        env[prefix + "_URL"] = f"postgres://collie_app:{secrets_env['R2_APP_PASSWORD']}@{addr}/collie?sslmode=disable"
        if package in ("verification", "resolution"):
            record["stage"] = "disconnect"
            record["seed"] = test("repair", "TestT21", env, seed=True)
            scope = sql("select distinct organization_id,workspace_id,actor_ref from operation_receipts where action='repair.mr'")
            if len(scope.split("|")) != 3:
                raise RuntimeError("scope")
            env["T23_SCOPE"] = "|".join(str(uuid.UUID(x)) for x in scope.split("|"))
        if package == "resolution":
            record["stage"] = "fixture"
            sql((Path(__file__).with_name("fixture.sql")).read_text())
            env.update(R9_COMPOSE="1", R9_PATH=name if name in PATHS[1:] else "")
        record["stage"] = names
        record["passed"] = test(package, names, env, record=record)
    except BaseException:
        try:
            stop()
        except Exception:
            record["stopped"] = False
        raise
    stop()
    record["stage"] = "complete"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("suite", choices=[*GROUPS, *SUITES])
    choice = parser.parse_args().suite
    os.environ.pop("GOROOT", None)
    os.environ["GOPROXY"] = "off"
    index = Path(tempfile.mkdtemp(prefix="fixpg-")) / "index.jsonl"
    print(index, flush=True)
    base = {"sha": command("git", "rev-parse", "HEAD"), "go": command("go", "version")}
    for image in (PG, FLYWAY):
        base[image] = docker("image", "inspect", "-f", "{{.Id}}", image)
    subnet = f"10.{secrets.randbelow(256)}.{secrets.randbelow(256)}.0/28"
    network = docker("network", "create", "--subnet", subnet, "fixpg-" + secrets.token_hex(10))
    for name in GROUPS.get(choice, (choice,)):
        record = dict(base, suite=name, network=network, subnet=subnet)
        try:
            run(name, network, record)
        except (Exception, KeyboardInterrupt) as error:
            record["error"] = str(error) if type(error) is RuntimeError else type(error).__name__
            if isinstance(error, subprocess.CalledProcessError):
                record["exit"] = error.returncode
            raise SystemExit(f"{name} failed at {record['stage']}") from None
        finally:
            with index.open("a") as out:
                print(json.dumps(record), file=out)
        print(name, record["passed"], flush=True)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    main()
