#!/usr/bin/env bash
# R5 independent QA: local images only, a new internal network and new PG volumes.
# Keep every created volume/container as evidence, even on a failed assertion.
set +x
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../../.." && pwd)
collie="$root/services/collie"
receiver="$root/services/webhook-receiver"
mode=${1:-all}
case "$mode" in all|existing|recheck|integration) ;; *) echo 'usage: run.sh [all|existing|recheck|integration]' >&2; exit 2;; esac
unset GOROOT DB_MANIFEST PGHOST PGPORT PGUSER PGDATABASE PGPASSWORD PGSSLMODE PGSERVICE PGSERVICEFILE PGPASSFILE
unset T09_FRESH T09_URL T13_FRESH T13_PORT T13_RECEIVER_PORT T13_RECEIVER_PASSWORD T13_RECEIVER_ROOT R5_FRESH R5_URL R5_VAULT_URL
export GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
# Use the pinned toolchain already installed/cached, without a toolchain download.
if [[ "$(go version)" != *'go1.27.4 '* ]]; then
    toolchain="$(go env GOMODCACHE)/golang.org/toolchain@v0.0.1-go1.27.4.$(go env GOOS)-$(go env GOARCH)/bin"
    [[ -x "$toolchain/go" ]] || { echo 'cached Go 1.27.4 required' >&2; exit 1; }
    export PATH="$toolchain:$PATH"
fi
export NO_PROXY=127.0.0.1,localhost,gitlab.com no_proxy=127.0.0.1,localhost,gitlab.com
export HTTP_PROXY= HTTPS_PROXY= ALL_PROXY= http_proxy= https_proxy= all_proxy=
run="air-r5qa-$(openssl rand -hex 8)"
evidence="$root/.feedback-desk/r5-qa/$run"
export GOCACHE="${R5QA_GO_CACHE:-$root/.feedback-desk/r5-qa/go-build}"
mkdir -p "$evidence" "$GOCACHE"
network="$run-net"
containers=()
tunnels=()
failed=0
cleanup() {
    status=$?
    if ((${#tunnels[@]})); then
        kill "${tunnels[@]}" 2>/dev/null || true
    fi
    if ((${#containers[@]})); then
        docker stop "${containers[@]}" >/dev/null || status=1
    fi
    echo "Preserved QA containers, volumes and network: $run"
    echo "Private evidence: $evidence"
    exit "$status"
}
trap cleanup EXIT
if [[ -f "$root/.r5qa-base" ]]; then
    printf 'Archive SHA %s\n' "$(cat "$root/.r5qa-base")"
else
    printf 'HEAD %s\n' "$(git -C "$root" rev-parse HEAD)"
fi
go version
for image in postgres:16.11-alpine flyway/flyway:13.13.0; do
    docker image inspect "$image" --format '{{index .RepoTags 0}} {{.Id}}'
done
# An explicit /28 avoids the exhausted automatic pool. Docker rejects overlaps.
for attempt in $(seq 1 8); do
    octets=$(openssl rand -hex 2)
    subnet="10.254.$((16#${octets:0:2})).$((16#${octets:2:2} / 16 * 16))/28"
    if docker network create --internal --subnet "$subnet" --label "airedale.r5qa=$run" "$network" >/dev/null; then
        break
    fi
    if [[ "$attempt" == 8 ]]; then exit 1; fi
done
printf 'Network %s %s internal=true\n' "$network" "$subnet"

# Sets db_cid, db_port, app_pwd, migrator_pwd and vault_pwd for the new cluster.
new_db() {
    local db=$1 tag=$2 service="$root/services/$3"
    local name="$run-$tag"
    app_pwd=$(openssl rand -hex 24)
    migrator_pwd=$(openssl rand -hex 24)
    vault_pwd=$(openssl rand -hex 24)
    export R2_APP_PASSWORD="$app_pwd" R2_MIGRATOR_PASSWORD="$migrator_pwd" R2_VAULT_PASSWORD="$vault_pwd"
    export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
    docker volume create --label "airedale.r5qa=$run" "$name-pgdata" >/dev/null
    db_cid=$(docker run --pull=never --name "$name" --label "airedale.r5qa=$run" \
        --network "$network" -d -e "POSTGRES_DB=$db" -e POSTGRES_PASSWORD \
        -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD -e R2_VAULT_PASSWORD \
        -e 'POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C' -e POSTGRES_HOST_AUTH_METHOD=scram-sha-256 -e TZ=UTC \
        -v "$name-pgdata:/var/lib/postgresql/data" \
        -v "$root/deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/01-roles.sh:ro" postgres:16.11-alpine)
    containers+=("$name")
    printf 'New %s PG %s volume=%s-pgdata\n' "$tag" "$name" "$name"
    for attempt in $(seq 1 60); do
        if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d "$db" >/dev/null; then break; fi
        sleep 1
    done
    docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d "$db" >/dev/null
    export FLYWAY_PASSWORD="$migrator_pwd"
    docker run --pull=never --name "$name-flyway" --label "airedale.r5qa=$run" --network "container:$name" \
        -e FLYWAY_PASSWORD -e 'FLYWAY_DEFAULT_SCHEMA=public' -e 'FLYWAY_SCHEMAS=public' \
        -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true -e FLYWAY_TARGET=1 \
        -e 'FLYWAY_REPORT_ENABLED=false' -e 'JAVA_ARGS=-Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=1' \
        -v "$service/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 \
        -url="jdbc:postgresql://127.0.0.1:5432/$db" -user="${db}_migrator" migrate validate
    # Internal Docker networks deliberately expose no host port. The tunnel
    # only reaches this named container's loopback over docker exec.
    docker exec "$name" sh -c 'command -v nc >/dev/null'
    local port_file="$evidence/$tag.port"
    python3 "$here/pg-tunnel.py" "$name" "$port_file" &
    tunnels+=("$!")
    for attempt in $(seq 1 50); do
        if [[ -s "$port_file" ]]; then break; fi
        sleep 0.1
    done
    db_port=$(cat "$port_file")
    [[ "$db_port" =~ ^[0-9]+$ ]]
    unset POSTGRES_PASSWORD FLYWAY_PASSWORD R2_APP_PASSWORD R2_MIGRATOR_PASSWORD R2_VAULT_PASSWORD
}

run_test() {
    local tag=$1
    shift
    echo "--- $tag ---"
    if "$@" 2>&1 | tee "$evidence/$tag.log"; then
        printf '%s PASS\n' "$tag" | tee -a "$evidence/results.txt"
    else
        printf '%s FAIL\n' "$tag" | tee -a "$evidence/results.txt"
        failed=1
    fi
}

if [[ "$mode" == all || "$mode" == existing ]]; then
    cd "$collie"
    run_test adapters go test -count=1 -v ./internal/integration/jira ./internal/integration/gitlab
    new_db collie native-sync collie
    export R5_FRESH="$db_cid" R5_URL="host=127.0.0.1 port=$db_port user=collie_app dbname=collie sslmode=disable password=$app_pwd"
    run_test native-sync go test -count=1 -v ./internal/intake -run '^(TestNativeProof|TestFreshNativeSync|TestNotification)$'
    unset R5_FRESH R5_URL
    new_db collie native-crud collie
    export T09_FRESH="$db_cid" T09_URL="host=127.0.0.1 port=$db_port user=collie_app dbname=collie sslmode=disable password=$app_pwd"
    export R5_VAULT_URL="host=127.0.0.1 port=$db_port user=collie_vault dbname=collie sslmode=disable password=$vault_pwd"
    run_test native-crud go test -count=1 -v ./internal/ticket -run '^TestNative'
    unset T09_FRESH T09_URL R5_VAULT_URL
fi

if [[ "$mode" != integration ]]; then
    new_db receiver relay-existing webhook-receiver
    receiver_cid=$db_cid receiver_port=$db_port receiver_pwd=$app_pwd
    docker exec -i "$receiver_cid" psql -X -U postgres -d receiver -v ON_ERROR_STOP=1 <<'SQL'
SET ROLE receiver_migrator;
INSERT INTO routes(id,connection_ref,provider,verify_secret_ref,consumer_ref,enabled)
VALUES ('01940000-0000-7000-8000-000000000001','01940000-0000-7000-8000-000000000002','gitlab','ref','worker',true);
SQL
    cd "$receiver"
    if [[ "$mode" != recheck ]]; then
        T13_FRESH="$receiver_cid" T13_PORT="$receiver_port" PGPASSWORD="$receiver_pwd" run_test receiver-relay go test -count=1 -v ./internal/relay ./cmd/receiver
    fi
    cd "$collie"
    new_db collie receiver-existing collie
    T13_FRESH="$db_cid" T13_PORT="$db_port" PGPASSWORD="$app_pwd" T13_RECEIVER_PORT="$receiver_port" T13_RECEIVER_PASSWORD="$receiver_pwd" T13_RECEIVER_ROOT="$receiver" \
        run_test receiver-consumer go test -count=1 -v ./internal/source/receiver
fi

if [[ "$mode" == recheck ]]; then
    new_db collie native-worker collie
    docker exec -i "$db_cid" psql -X -U postgres -d collie -v ON_ERROR_STOP=1 <<'SQL'
insert into organizations(id,slug,name,state) values('01940000-0000-7000-8000-000000000001','demo','demo','active');
insert into secrets(id,organization_id,provider,key_version,secret_ref)
select v::uuid,id,'fixture','1',v from organizations cross join (values ('01940000-0000-7000-8000-000000000002'),('01940000-0000-7000-8000-000000000003')) x(v);
SQL
    cd "$collie"
    R5_FRESH="$db_cid" R5_PORT="$db_port" PGPASSWORD="$app_pwd" run_test native-worker go test -count=1 -v ./internal/source/worker
fi

if [[ "$mode" == all || "$mode" == integration ]]; then
    new_db receiver relay-integrated webhook-receiver
    export R5QA_RELAY_DSN="host=127.0.0.1 port=$db_port dbname=receiver user=receiver_app sslmode=disable password=$app_pwd"
    export R5QA_RELAY_ADMIN="host=127.0.0.1 port=$db_port dbname=receiver user=receiver_migrator sslmode=disable password=$migrator_pwd"
    export R5QA_RECEIVER_ROOT="$receiver" R5QA_RECEIVER_BIN="$evidence/receiver"
    cd "$receiver"
    go build -o "$R5QA_RECEIVER_BIN" ./cmd/receiver
    new_db collie collie-integrated collie
    export R5QA_FRESH="$db_cid" R5QA_DSN="host=127.0.0.1 port=$db_port dbname=collie user=collie_app sslmode=disable password=$app_pwd"
    export R5QA_VAULT_DSN="host=127.0.0.1 port=$db_port dbname=collie user=collie_vault sslmode=disable password=$vault_pwd"
    export R5QA_NATIVE_BIN="$evidence/collie-native"
    cd "$collie"
    go build -o "$R5QA_NATIVE_BIN" ./cmd/collie-native
    python3 - "$here" "$collie" "$evidence/overlay.json" <<'PYTHON'
import json, pathlib, sys
fixture, service, output = map(pathlib.Path, sys.argv[1:])
files = {str(service / 'internal/source/worker' / ('r5qa_' + p.name)): str(p)
         for p in (fixture / 'testdata').glob('*_test.go')}
pathlib.Path(output).write_text(json.dumps({'Replace': files}))
PYTHON
    run_test integrated go test -overlay="$evidence/overlay.json" -timeout 5m -count=1 -v ./internal/source/worker -run "${R5QA_CASES:-^TestR5QA$}"
fi
exit "$failed"
