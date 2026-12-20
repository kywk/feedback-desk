#!/usr/bin/env bash
# Run only against new resources. Keep the private archive, logs and PG volume.
set +x
set -euo pipefail
umask 077
unset GOROOT
export GOPROXY=off GOSUMDB=off GONOPROXY=none
export GOTOOLCHAIN=local

# Use the pinned installed or cached toolchain without a download or sumdb call.
go_bin=$(command -v go)
if [[ $(GOWORK=off "$go_bin" version) != 'go version go1.27.4 '* ]]; then
    modcache=$(GOWORK=off "$go_bin" env GOMODCACHE)
    hostos=$(GOWORK=off "$go_bin" env GOHOSTOS)
    hostarch=$(GOWORK=off "$go_bin" env GOHOSTARCH)
    go_bin="$modcache/golang.org/toolchain@v0.0.1-go1.27.4.$hostos-$hostarch/bin/go"
fi
[[ -x "$go_bin" && $(GOWORK=off "$go_bin" version) == 'go version go1.27.4 '* ]] ||
    { echo 'Cached Go 1.27.4 required' >&2; exit 1; }

here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(git -C "$here" rev-parse --show-toplevel)
r3=396e7f8086940f58375c1d3bd38d8699f6af6702
mode=${1:-baseline}
[[ $# -le 1 ]] || { echo 'Usage: reproduce.sh [baseline|fixed]' >&2; exit 1; }
case "$mode" in
    baseline)
        r4=6615ac8b7b15626c22aeb0198fcc95208785e434
        test_name=TestR3R4Cross
        ;;
    fixed)
        r4=69c3f04164914e5adcc173460c5c8a902ae3d68a
        test_name=TestR3R4FixedCross
        ;;
    *) echo 'Usage: reproduce.sh [baseline|fixed]' >&2; exit 1 ;;
esac
run=$(mktemp -d "${TMPDIR:-/tmp}/air-r4-cross-qa.XXXXXXXX")
run=$(cd "$run" && pwd -P)
pg=
finish() {
    local status=$?
    trap - EXIT
    if [[ -n "$pg" ]]; then
        docker stop "$pg" >/dev/null || status=1
    fi
    printf 'QA exit=%s; private evidence=%s; isolated PG=%s\n' "$status" "$run" "${pg:-not-created}"
    exit "$status"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Refuse remote daemons and uncached images. No port publishing or image pulls.
if [[ -n ${DOCKER_HOST:-} && -z ${DOCKER_CONTEXT:-} ]]; then
    daemon=$DOCKER_HOST
else
    daemon=$(docker context inspect "$(docker context show)" --format '{{.Endpoints.docker.Host}}')
fi
[[ "$daemon" == unix:///* ]] || { echo 'Local Docker daemon required' >&2; exit 1; }
pg_image=$(docker image inspect postgres:16.11-alpine --format '{{.Id}}')
flyway_image=$(docker image inspect flyway/flyway:13.13.0 --format '{{.Id}}')
arch=$(docker image inspect "$pg_image" --format '{{.Architecture}}')
case "$arch" in arm64|amd64) ;; *) exit 1 ;; esac
printf 'R3=%s\nR4=%s\nPG=%s\nFlyway=%s\n' "$r3" "$r4" "$pg_image" "$flyway_image" | tee "$run/versions.log"

mkdir "$run/r3" "$run/r4" "$run/cache"
git -C "$repo" archive "$r3" | tar -x -C "$run/r3"
git -C "$repo" archive "$r4" | tar -x -C "$run/r4"
# dbcheck is shared at the two pinned revisions. No changed code is overlaid.
git -C "$repo" diff --quiet "$r3" "$r4" -- services/dbcheck
cat > "$run/go.work" <<'WORK'
go 1.25.0
toolchain go1.27.4
use (
    ./r3/services/airedale
    ./r4/services/collie
)
replace dbcheck => ./r4/services/dbcheck
WORK
python3 - "$run" "$here" "$mode" <<'PY'
import json
import pathlib
import sys

run, harness = map(pathlib.Path, sys.argv[1:3])
mode = sys.argv[3]
fixture = run / "r3/services/airedale/crossqa/fixture.go"
probe = run / "r4/services/collie/internal/integration/airedale/cross_qa_test.go"
fixture.parent.mkdir()
overlay = {"Replace": {
    str(fixture): str(harness / "fixture.go"),
    str(probe): str(harness / "probe_test.go"),
}}
if mode == "fixed":
    overlay["Replace"][str(probe.with_name("cross_qa_fixed_test.go"))] = str(harness / "probe_fixed_test.go")
(run / "overlay.json").write_text(json.dumps(overlay))
PY
(
    cd "$run/r4/services/collie"
    export GOWORK="$run/go.work" GOCACHE="$run/cache"
    "$go_bin" version
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" "$go_bin" test -overlay "$run/overlay.json" \
        -c -o "$run/probe.test" ./internal/integration/airedale
) 2>&1 | tee "$run/build.log"

name="air-r4-cross-qa-${run##*.}"
pg=$(docker run --pull=never -d --name "$name" --network none \
    -e POSTGRES_HOST_AUTH_METHOD=trust "$pg_image")
[[ $(docker inspect --format '{{.HostConfig.NetworkMode}}' "$pg") == none ]]
for ((i=0; i<60; i++)); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U postgres <<'SQL'
CREATE ROLE airedale_migrator LOGIN NOINHERIT;
CREATE ROLE airedale_app LOGIN NOINHERIT;
CREATE ROLE collie_migrator LOGIN NOINHERIT;
CREATE ROLE collie_app LOGIN NOINHERIT;
CREATE ROLE collie_vault LOGIN NOINHERIT;
CREATE DATABASE airedale OWNER airedale_migrator;
CREATE DATABASE collie OWNER collie_migrator;
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', datname)
FROM pg_database
\gexec
GRANT CONNECT ON DATABASE airedale TO airedale_app;
GRANT CONNECT ON DATABASE collie TO collie_app, collie_vault;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO airedale_app;
\connect collie
ALTER SCHEMA public OWNER TO collie_migrator;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO collie_app, collie_vault;
SQL

migrate() {
    local revision=$1 service=$2
    docker run --pull=never --name "$name-flyway-$service" --network "container:$pg" \
        --mount "type=bind,src=$run/$revision/services/$service/db/migrations,dst=/flyway/sql,readonly" \
        "$flyway_image" "-url=jdbc:postgresql://127.0.0.1:5432/$service" \
        "-user=${service}_migrator" -connectRetries=0 -cleanDisabled=true migrate
}
migrate r3 airedale > "$run/air-flyway.log" 2>&1
migrate r4 collie > "$run/collie-flyway.log" 2>&1
docker exec "$pg" mkdir -m 700 /tmp/r4-cross-qa
docker cp "$run/probe.test" "$pg:/tmp/r4-cross-qa/probe.test"
docker cp "$run/r3/services/airedale/db/manifest.json" "$pg:/tmp/r4-cross-qa/air-manifest.json"
docker cp "$run/r4/services/collie/db/manifest.json" "$pg:/tmp/r4-cross-qa/collie-manifest.json"

# All application traffic and database sessions are inside the no-network
# container's loopback. The two databases have separate application roles.
docker exec -e R4_CROSS_QA_FRESH=1 -w /tmp/r4-cross-qa "$pg" ./probe.test \
    -test.v -test.count=1 -test.run "^$test_name$" -test.timeout=120s 2>&1 | tee "$run/probe.log"
