"""Offline R13 Corgi smoke. Run with python3 -B from the worktree."""
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import signal
import subprocess
import sys
import tempfile
import time

PIN = "df0f16328cf4b87452bf1d6907dce1f186fe3e79"
HERE = Path(__file__).resolve().parent
WORK = Path.home() / "workspace"
ROOT = WORK / "tests/airedale/r13/10"


def check(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def docker(*args):
    return output("docker", *args)


def build_adapter(run):
    root = run / "airedale"
    root.mkdir()
    archive = run / "collie.tar"
    subprocess.run(["git", "archive", "-o", archive, "HEAD", "services/collie",
                    "contracts/agents", "runtimes/agent-runtime", "services/dbcheck"], check=True)
    subprocess.run(["tar", "-xf", archive, "-C", root], check=True)
    module = root / "services/collie"
    shutil.copytree(HERE / "adapter", module / "cmd/r13-smoke")
    cache = Path(os.environ.get("AIREDALE_V1_GO_MODCACHE", ROOT.parent / "tools/mod"))
    proxy = (cache / "cache/download").as_uri()
    subprocess.run(["go", "build", "-mod=readonly", "-o", run / "adapter", "./cmd/r13-smoke"],
                   cwd=module, env=dict(os.environ, GOPROXY=proxy), check=True)
    shutil.copy(root / "contracts/agents/examples.json", run / "examples.json")


def build(run):
    src = run / "src"
    src.mkdir()
    archive = run / "source.tar"
    subprocess.run(["git", "-C", WORK / "corgi", "archive", "-o", archive,
                    PIN, "cmd", "db", "internal", "sdks/go", "go.mod", "go.sum"],
                   check=True)
    subprocess.run(["tar", "-xf", archive, "-C", src], check=True)
    for test in (HERE / "r13_gateway_test.go", HERE / "r13_worker_test.go", HERE / "r13_receipt_test.go",
                 HERE / "r13_cross_test.go"):
        shutil.copy(test, src / "cmd/corgi-gateway" / test.name)
    subprocess.run(["go", "test", "-mod=readonly", "-c", "-o", run / "gateway.test",
                    "./cmd/corgi-gateway"], check=True, cwd=src)


def service(run, stack, name, image, port, target, *opts):
    path = run / "docker" / name
    path.mkdir(parents=True)
    check(path.resolve() == path, "unexpected bind path")
    cid = docker("run", "--pull=never", "--rm", "-d", "--label", f"r13.run={run.name}", *opts,
                 "-p", f"127.0.0.1::{port}", "--mount",
                 f"type=bind,source={path},target={target}", image)
    stack.callback(docker, "stop", cid)
    mounts = json.loads(docker("inspect", "--format", "{{json .Mounts}}", cid))
    check([(m["Type"], m["Source"], m["Destination"]) for m in mounts]
          == [("bind", str(path), target)], "unexpected mounts")
    addr = docker("port", cid, f"{port}/tcp")
    check(re.fullmatch(r"127\.0\.0\.1:\d+", addr), "nonlocal port")
    return cid, addr


def read_report(path, collie):
    report = json.loads(path.read_text())
    check((report.get("adapter") == "collie") == collie, "wrong smoke mode")
    return report


def exercise(run, stack):
    password = secrets.token_hex(24)
    os.environ["POSTGRES_PASSWORD"] = password
    pg, addr = service(run, stack, "pg", "postgres:17-alpine", 5432,
                       "/var/lib/postgresql/data", "-e", "POSTGRES_PASSWORD")
    cache, redis = service(run, stack, "redis", "redis:7-alpine", 6379, "/data")
    for _ in range(60):
        if subprocess.call(["docker", "exec", pg, "pg_isready", "-h", "127.0.0.1",
                            "-U", "postgres"], stdout=subprocess.DEVNULL) == 0:
            break
        time.sleep(.5)
    else:
        raise RuntimeError("PG readiness")
    check(docker("exec", cache, "redis-cli", "ping") == "PONG", "Redis readiness")
    docker("exec", pg, "createdb", "-U", "postgres", "baseline")
    os.environ.update(FLYWAY_USER="postgres", FLYWAY_PASSWORD=password,
                      FLYWAY_URL="jdbc:postgresql://127.0.0.1:5432/baseline")
    db = run / "src/db"
    check(db.resolve() == db, "unexpected migration path")
    docker("run", "--rm", "--pull=never", "--label", f"r13.run={run.name}",
           "--network", "container:" + pg,
           "-e", "FLYWAY_URL", "-e", "FLYWAY_USER", "-e", "FLYWAY_PASSWORD",
           "--mount", f"type=bind,source={db},target=/fixture,readonly",
           "flyway/flyway:13.13.0", "-configFiles=/fixture/flyway.toml",
           "-locations=filesystem:/fixture/migrations", "-reportEnabled=false",
           "migrate", "validate")
    docker("exec", pg, "createdb", "-U", "postgres", "-T", "baseline", "smoke")
    os.environ.update(GATEWAY_TEST_REDIS_ADDR=redis,
                      GATEWAY_TEST_DATABASE_URL=f"postgres://postgres:{password}@{addr}/smoke?sslmode=disable",
                      R13_REPORT=str(run / "report.json"))
    subprocess.run([run / "gateway.test", "-test.run=^TestR13$", "-test.timeout=60s"],
                   cwd=run, check=True)
    report = read_report(run / "report.json", sys.argv[1:] == ["--collie"])
    report.update(corgi=PIN, airedale=output("git", "rev-parse", "HEAD"),
                  harness={p.name: hashlib.sha256(p.read_bytes()).hexdigest()
                           for p in [Path(__file__), *HERE.glob("*_test.go"), HERE / "adapter/main.go"]})
    if sys.argv[1:]:
        report["dispatch"] = "rudy"  # adapter receives TMPDIR only and verifies the evidence prefix
        report["airedaleTree"] = output("git", "rev-parse", "HEAD^{tree}")
    return report


def cleanup(name):
    check(re.fullmatch(r"smoke-[a-z0-9_]{8}", name), "invalid run name")
    run = ROOT / name
    check(run.resolve(strict=True) == run and (run / "FAILED").read_text() == PIN,
          "only stopped failed runs can be removed")
    check(not docker("ps", "-aq", "--filter", f"label=r13.run={name}"), "container exists")
    for service_name in ("pg", "redis"):
        source = run / "docker" / service_name
        check(not docker("ps", "-aq", "--filter", f"volume={source}"), "still mounted")
    shutil.rmtree(run)


def interrupt(*_):
    raise KeyboardInterrupt


def main():
    check(ROOT.resolve(strict=True) == ROOT and HERE.is_relative_to(WORK / "worktrees")
          and Path.cwd().resolve() == HERE.parents[3], "check worktree and task paths")
    os.umask(0o077)
    os.environ["TMPDIR"] = str(ROOT)
    for key in list(os.environ):
        if key.startswith(("GATEWAY_", "CORGI_", "PG", "GO", "FLYWAY_")):
            del os.environ[key]
    check(not os.getenv("DOCKER_HOST") and docker("context", "inspect", "--format",
          "{{.Endpoints.docker.Host}}").startswith("unix://"), "local Docker only")
    if len(sys.argv) == 3 and sys.argv[1] == "--cleanup":
        return cleanup(sys.argv[2])
    check(sys.argv[1:] in ([], ["--collie"]), "unexpected arguments")
    signal.signal(signal.SIGTERM, interrupt)
    run = Path(tempfile.mkdtemp(prefix="smoke-", dir=ROOT))
    print(run.name, flush=True)
    os.environ.update(TMPDIR=str(run), GOPATH=str(run / "go"), GOCACHE=str(run / "build"),
                      GOMODCACHE=str(run / "mod"), GOENV="off", GOWORK="off",
                      GOTOOLCHAIN="local", GOPROXY=(Path.home() / "go/pkg/mod/cache/download").as_uri(),
                      GOTELEMETRY="off", GOFLAGS="-modcacherw", XDG_CACHE_HOME=str(run))
    try:
        if sys.argv[1:]:
            build_adapter(run)
        build(run)
        with ExitStack() as stack:
            report = exercise(run, stack)
    except BaseException:
        (run / "FAILED").write_text(PIN)
        (run / "KEEP.md").write_text("R13-10 保留失敗現場，完成診斷並核對已解除掛載後再清理。")
        raise
    evidence = ROOT / (run.name + ".json")
    evidence.write_text(json.dumps(report, indent=2) + "\n")
    shutil.rmtree(run)
    print(evidence.name)


if __name__ == "__main__":
    main()
