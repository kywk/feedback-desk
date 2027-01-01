#!/bin/sh
# sh services/airedale/internal/api/duke-live.sh [stop]
set -eu
unset GOROOT
umask 077
cd "$(dirname "$0")/../.."
exec python3 -B - "${1:-start}" <<'PY'
import concurrent.futures
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import sys
import time

base = Path.home() / "workspace"
root = base / "tests/duke/live/fixture"
service = Path.cwd()
if root.resolve() != root or not service.is_relative_to(base) or service.resolve() != service:
    sys.exit("Unsafe physical path")
stop = root / "stop"
if sys.argv[1] == "stop":
    if not (root / "running").is_file():
        sys.exit("No active Duke fixture")
    stop.touch(exist_ok=False)
    for _ in range(60):
        if not root.exists():
            sys.exit(0)
        time.sleep(0.5)
    sys.exit("Cleanup still pending")
if sys.argv[1] != "start":
    sys.exit("Expected start or stop")

pg = "postgres:16.16-alpine"
flyway = "flyway/flyway:13.15.0"
data = root / "docker/postgres"
out = root / "output"
address = ("127.0.0.1", 19443)
listener = socket.socket()
listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
listener.bind(address)
listener.settimeout(0.5)
root.mkdir(parents=True, exist_ok=False)
if root.resolve() != root:
    sys.exit("Unsafe fixture path")
os.environ.update(TMPDIR=str(root), GOTMPDIR=str(root), GOCACHE=str(root/"cache"),
                  GOMODCACHE=str(root/"modules"), GOTELEMETRY="off",
                  GOENV="off", GOTOOLCHAIN="local", CGO_ENABLED="0", GOOS="linux")
cid = None
stopped = False
preserve = False

def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, **kwargs)

def read(*args):
    return run(*args, stdout=subprocess.PIPE).stdout.strip()

def sql(statement):
    run("docker","exec","-i",cid,"psql","-qX","-v","ON_ERROR_STOP=1","-U","postgres",input=statement)

# Forward encrypted bytes only. PostgreSQL and the Go listener share a private
# loopback namespace without a Docker bridge, published ports or external DNS.
def relay(conn):
    with conn:
        try:
            subprocess.run(["docker","exec","-i",cid,"busybox","nc",*map(str,address)],
                           stdin=conn, stdout=conn, timeout=300)
        except subprocess.TimeoutExpired:
            pass

def interrupt(*_):
    raise KeyboardInterrupt

for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
    signal.signal(sig, interrupt)

try:
    data.mkdir(parents=True)
    out.mkdir()
    (root/"running").touch()
    os.environ["GOARCH"] = read("docker","version","--format","{{.Server.Arch}}")
    cache = Path(read("go","env","GOPATH").split(":")[0]) / "pkg/mod/cache/download"
    os.environ["GOPROXY"] = cache.as_uri()
    # Read locked modules from the local Go proxy cache. Keep the disposable copy writable.
    run("go","test","-modcacherw","-c","-o",root/"api.test","./internal/api")
    if stop.exists():
        sys.exit(0)
    cid = read("docker","run","--pull=never","-d","--network","none",
               "-v",f"{data}:/var/lib/postgresql/data","-v",f"{out}:/fixtures",
               "-e","POSTGRES_HOST_AUTH_METHOD=trust",pg,"-c","fsync=off")
    mounts = read("docker","inspect","--format","{{range .Mounts}}{{println .Source}}{{end}}",cid)
    if set(mounts.splitlines()) != {str(data),str(out)}:
        sys.exit("Unexpected Docker mounts")
    for _ in range(60):
        if not subprocess.call(["docker","exec",cid,"pg_isready","-q","-h","127.0.0.1","-U","postgres"]):
            break
        time.sleep(0.5)
    else:
        sys.exit("PostgreSQL startup timeout")
    sql("""
CREATE ROLE airedale_account_ops NOLOGIN;
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE ROLE airedale_vault LOGIN NOINHERIT;
CREATE DATABASE airedale;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
""")
    preserve = True
    print("Migrating isolated database",cid[:12],flush=True)
    run("docker","run","--rm","--pull=never","--network",f"container:{cid}",
        "-v",f"{service}/db/migrations:/flyway/sql:ro",flyway,
        "-url=jdbc:postgresql://127.0.0.1:5432/airedale","-user=airedale_migrator",
        "-connectRetries=0","-cleanDisabled=true","migrate")
    sql("""REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_vault, airedale_app;""")
    run("docker","cp","-q","db/manifest.json",f"{cid}:/tmp/manifest.json")
    run("docker","cp","-q",root/"api.test",f"{cid}:/tmp/api.test")
    preserve = False
    test = subprocess.Popen(["docker","exec","-w","/tmp","-e","DB_MANIFEST=/tmp/manifest.json",
        "-e","TMPDIR=/fixtures","-e","AIREDALE_SDLC_EMPTY_DB=1","-e","DUKE_LIVE=1",
        cid,"/tmp/api.test","-test.v","-test.timeout=245m","-test.run","^TestDukeLivePostgres$"])
    with concurrent.futures.ThreadPoolExecutor(max_workers=16) as pool:
        try:
            for _ in range(120):
                if stop.exists():
                    sys.exit(0)
                if test.poll() is not None:
                    sys.exit("Fixture failed")
                if (out/"seed.json").exists():
                    break
                time.sleep(0.5)
            else:
                sys.exit("Seed timeout")
            listener.listen(16)
            for file in ("ca.pem","seed.json"):
                (out/file).chmod(0o600)
                (out/file).replace(root/file)
            print("Duke live https://127.0.0.1:19443 (4h)", flush=True)
            while not stop.exists() and test.poll() is None:
                try:
                    conn, _ = listener.accept()
                except socket.timeout:
                    continue
                pool.submit(relay,conn)
            if test.returncode:
                sys.exit(test.returncode)
        finally:
            listener.close()
            run("docker","stop","-t","5",cid,stdout=subprocess.DEVNULL)
            stopped = True
            test.wait(timeout=10)
except KeyboardInterrupt:
    pass
finally:
    (root/"running").unlink(missing_ok=True)
    if cid and not stopped:
        run("docker","stop","-t","5",cid,stdout=subprocess.DEVNULL)
    if preserve:
        print("Migration failed, retained",root,cid,file=sys.stderr)
    else:
        if cid:
            run("docker","rm",cid,stdout=subprocess.DEVNULL)
            run("docker","run","--rm","--pull=never","--network","none",
                "-v",f"{data}:/var/lib/postgresql/data","--entrypoint","sh",pg,
                "-c",'find "$PGDATA" -mindepth 1 -delete')
        shutil.rmtree(root)
PY
