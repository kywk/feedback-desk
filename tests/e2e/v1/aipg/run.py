"""R11-01 offline Collie fixtures. Print only allowlisted evidence to stdout."""
import argparse
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import tempfile
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
COLLIE = ROOT / "services/collie"
V1 = COLLIE / "db/migrations/V1__init.sql"
FLY = "flyway/flyway:13.13.0"
# Pin critical cases even if a future package silently drops its integration test.
CASES = {
    "native": ("native", "TestNativeAnalysis"),
    "worker": ("source/worker", "TestFreshWorker/jira TestFreshWorker/gitlab"),
    "admin": ("agentadmin", "TestAdminPG"),
    "agent": ("agent", "TestPostgresRecovery"),
    "authority": ("agent/authority", "TestAuthority"),
    "hosted": ("integration/openai", "TestHosted/chat_completions TestHosted/responses TestManagedAuthority/revoked"),
    "mcp": ("integration/mcp", "TestPostgres/process TestPostgres/complete TestPostgres/revoke "
            "TestPostgres/mismatch TestPostgres/expired TestPostgres/lost"),
    "bridge": ("bridge", "TestRunner/stop TestRunner/disconnect TestRunner/renew"),
    "corgi": ("integration/corgi", "TestAuthorization TestUnknown TestUnknownMessageRecovery "
              "TestReceipts TestRestart TestRecoveryIsolation"),
    "api": ("analysisapi", "TestFresh"),
    "repository": ("repository", "TestFresh"),
    "policy": ("policy", "TestV16"),
    "analysis": ("analysis", "TestPostgresEngine"),
}
# Each batch gets its own migrated database. Direct fixtures also initdb per case.
GROUPS = {"r5": ["native", "worker"], "r6": ["admin agent authority hosted mcp bridge corgi"],
          "r7": ["api", "repository policy analysis"], "dry": ["dry"]}
DIRECT = {"agent", "authority", "hosted", "mcp", "policy", "analysis"}
STEP = "setup"


def call(*args, data=None, env=None):
    # No raw output or command lines in the evidence stream, including failures.
    return subprocess.run(args, input=data, env=env, cwd=ROOT, check=True,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True).stdout.strip()


def docker(*args, **kw):
    return call("docker", *args, **kw)


def stage(tmp, cases, arch):
    env = dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0", GOPROXY="off",
               GOENV="off", GOFLAGS="-mod=readonly", GOWORK="off", GOTOOLCHAIN="go1.27.4")
    env.pop("GOROOT", None)
    binary = tmp / "bin"
    binary.mkdir()
    for tool in ("docker", "go"):
        shutil.copy(HERE / (tool + ".sh"), binary / tool)
    for path in (V1, COLLIE / "db/manifest.json", ROOT / "contracts/agents/examples.json"):
        dest = tmp / path.relative_to(ROOT)
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, dest)
    for name, directory in (("worker", "services/collie/cmd/collie-native"),
                            ("mcp", "runtimes/agent-bridge")):
        if name in cases:
            (tmp / directory).mkdir(parents=True, exist_ok=True)
            call("go", "-C", ROOT / directory, "build", "-o",
                 binary / ("native" if name == "worker" else "bridge"), ".", env=env)
    for name in cases:
        path = "runtimes/agent-bridge" if name == "bridge" else "services/collie/internal/" + CASES[name][0]
        (tmp / path).mkdir(parents=True, exist_ok=True)
        call("go", "-C", ROOT / path, "test", "-c", "-o", tmp / path / "check", ".", env=env)
        yield name, "/qa/" + path


def check(name, output, dry):
    required = set(CASES[name][1].split())
    if dry:
        required = {s.split("/")[0] for s in required}
        seen = set(output.splitlines())
    else:
        seen = set(re.findall(r"^\s*--- PASS: (\S+) ", output, re.M))
        if "--- SKIP:" in output or "--- FAIL:" in output or not output.endswith("\nPASS"):
            raise ValueError("skip or incomplete")
    if not required <= seen:
        raise ValueError("missing case")
    mode = "direct-V1" if name in DIRECT else "synthetic" if name in ("bridge", "corgi") else "flyway"
    print(name, mode, "LIST" if dry else "PASS", len(seen), *sorted(required), flush=True)


def run(group, tmp):
    global STEP
    dry = group == "dry"
    cases = list(CASES) if dry else group.split()
    image = "postgres:16.11-bookworm"
    arch = docker("image", "inspect", "-f", "{{.Architecture}}", image)
    print(group, call("git", "rev-parse", "HEAD"), image, FLY, arch, flush=True)
    STEP = "offline-build"
    paths = dict(stage(tmp, cases, arch))
    passwords = {k: secrets.token_hex(24) for k in
                 ("POSTGRES_PASSWORD", "R2_APP_PASSWORD", "R2_MIGRATOR_PASSWORD", "R2_VAULT_PASSWORD")}
    app = passwords["R2_APP_PASSWORD"]
    STEP = "create"
    cid = docker("create", "--pull=never", "--network", "none",
                 "-e", "PGDATA=/var/lib/postgresql/data/main", "-e", "POSTGRES_DB=collie",
                 "-e", "POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C",
                 *(v for k in passwords for v in ("-e", k)),
                 "-v", f"{ROOT}/deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro",
                 image, env={**os.environ, **passwords})
    if not re.fullmatch("[0-9a-f]{64}", cid):
        raise ValueError("container")
    print("pg", cid, flush=True)
    try:
        STEP = "init"
        docker("start", cid)
        for _ in range(60):
            try:
                docker("exec", cid, "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "collie")
                break
            except subprocess.CalledProcessError:
                time.sleep(1)
        else:
            raise TimeoutError()
        STEP = "flyway"
        log = docker("run", "--pull=never", "--network", "container:" + cid,
                     "-e", "FLYWAY_PASSWORD", "-e", "FLYWAY_CLEAN_DISABLED=true",
                     "-v", f"{V1}:/flyway/sql/{V1.name}:ro", FLY,
                     "-url=jdbc:postgresql://127.0.0.1:5432/collie", "-user=collie_migrator",
                     "-locations=filesystem:/flyway/sql", "-target=1", "migrate", "validate",
                     env={**os.environ, "FLYWAY_PASSWORD": passwords["R2_MIGRATOR_PASSWORD"]})
        sql = ("exec", "-i", cid, "psql", "-XAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "collie")
        history = docker(*sql, data="select current_setting('server_version_num'),version,success,checksum from flyway_schema_history;")
        if "13.13.0" not in log or not re.fullmatch(r"160011\|1\|t\|-?\d+", history):
            raise ValueError("versions")
        print("V1", history, flush=True)
        STEP = "fixtures"
        docker("cp", str(tmp), cid + ":/qa")
        docker("exec", cid, "chmod", "-R", "a+rX", "/qa")
        docker("exec", cid, "install", "-d", "-o", "postgres", "/var/lib/postgresql/data/fixtures")
        if "worker" in cases:
            docker("exec", cid, "openssl", "version")
        if dry:
            STEP = "cluster-probe"
            docker("exec", "-u", "postgres", cid, "sh", "-ec", """
                id=$(/qa/bin/docker run --pull=never --rm -d --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD="$POSTGRES_PASSWORD" -p 127.0.0.1::5432 postgres:16.11-alpine)
                test "$(/qa/bin/docker port "$id" 5432/tcp)" = 127.0.0.1:55432
                PGPASSWORD="$POSTGRES_PASSWORD" psql -X -h 127.0.0.1 -p 55432 -d postgres -c 'select 1'
                /qa/bin/docker stop -t 1 "$id"
            """)
        flags = dict(R5_FRESH=cid, R5_PORT="5432", PGPASSWORD=app, R7_NATIVE_FRESH="1",
                     T17_FRESH=app, T17_VAULT=passwords["R2_VAULT_PASSWORD"], T18_REPOSITORY_FRESH=app,
                     R6_POSTGRES="1", T18_POSTGRES="1", R7_POSTGRES="1",
                     R6_ADMIN_TEST_URL="postgres://postgres:" + passwords["POSTGRES_PASSWORD"] +
                     "@127.0.0.1:5432/collie?sslmode=disable")
        for name, path in paths.items():
            STEP = name
            if not dry and name in ("native", "worker"):
                docker(*sql, data=(HERE / "seed.sql").read_text())
            args = ["-test.list=^Test"] if dry else ["-test.v", "-test.timeout=180s"]
            if name == "hosted":
                args.append("-test.run=^(TestHosted|TestManagedAuthority)$")
            output = docker("exec", "-u", "postgres", "-w", path,
                            *(v for k in flags for v in ("-e", k)), cid,
                            "sh", "-ec", 'PATH=/qa/bin:$PATH exec ./check "$@"', "check", *args,
                            env={**os.environ, **flags})
            check(name, output, dry)
    finally:
        docker("stop", cid)
        fmt = '{{.State.Status}} {{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}'
        state = docker("inspect", "-f", fmt, cid)
        if not re.fullmatch(r"exited [0-9a-f]{64}", state):
            raise ValueError("stop or volume")
        print(state)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("group", choices=[*GROUPS, *CASES])
    choice = parser.parse_args().group
    try:
        for batch in GROUPS.get(choice, [choice]):
            with tempfile.TemporaryDirectory() as scratch:
                run(batch, Path(scratch))
    except (OSError, subprocess.CalledProcessError, ValueError) as err:
        raise SystemExit(f"FAIL {STEP} {type(err).__name__}") from None
