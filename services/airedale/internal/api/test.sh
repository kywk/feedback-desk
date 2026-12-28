#!/bin/sh
# Run from services/airedale: sh internal/api/test.sh [suite ... | bench]
# Every suite gets its own empty V1 database. No host ports, external network,
# or reused data. AIREDALE_TEST_PG and AIREDALE_TEST_FLYWAY select cached images.
set -eu
unset GOROOT
umask 077
service=$(pwd -P)
test -f "$service/db/migrations/V1__init.sql"
root=$HOME/workspace/tests/airedale/api
mkdir -p "$root/docker"
test "$(cd "$root" && pwd -P)" = "$root"
run=$(mktemp -d "$root/docker/run.XXXXXXXX")
mkdir "$run/data"
name="airedale-api-${run##*.}"
echo "Isolated PostgreSQL: $name ($run)"

cleanup() {
    status=$?
    trap - EXIT HUP INT TERM
    if [ "$status" -ne 0 ]; then
        echo "Failed. Container $name and $run are kept for inspection." >&2
        docker stop "$name" >/dev/null 2>&1 || true
        exit "$status"
    fi
    # The files belong to the container user. Empty the bind mount from inside.
    docker exec -u root "$name" sh -c 'kill -INT 1' >/dev/null
    docker wait "$name" >/dev/null
    docker rm "$name" >/dev/null
    docker run --rm --pull=never --network none -v "$run/data:/data" --entrypoint sh "$pg_image" \
        -c 'find /data -mindepth 1 -delete'
    rm -f "$run/api.test" && rmdir "$run/data" "$run"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
pg_image=${AIREDALE_TEST_PG:-postgres:16.11-alpine}
flyway_image=${AIREDALE_TEST_FLYWAY:-flyway/flyway:13.13.0}

CGO_ENABLED=0 GOOS=linux GOARCH="$(docker version --format '{{.Server.Arch}}')" \
    go test -c -o "$run/api.test" ./internal/api
docker run --pull=never -d --name "$name" --network none -v "$run/data:/var/lib/postgresql/data" \
    -e POSTGRES_HOST_AUTH_METHOD=trust "$pg_image" -c fsync=off >/dev/null
for i in $(seq 1 60); do
    if docker exec "$name" pg_isready -q -h 127.0.0.1 -U postgres; then break; fi
    sleep 0.5
done
sql() { docker exec -i "$name" psql -qX -v ON_ERROR_STOP=1 -U postgres "$@"; }
ops_password=$(openssl rand -hex 24)
docker exec -u postgres "$name" sh -ec \
    'sed -i "1i host airedale fixture_ops 127.0.0.1/32 scram-sha-256" "$PGDATA/pg_hba.conf"; pg_ctl reload' >/dev/null
sql <<SQL
CREATE ROLE airedale_account_ops NOLOGIN;
CREATE ROLE fixture_ops LOGIN PASSWORD '$ops_password' IN ROLE airedale_account_ops;
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE ROLE airedale_vault LOGIN NOINHERIT;
CREATE DATABASE airedale;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
SQL
docker run --rm --pull=never --network "container:$name" -v "$service/db/migrations:/flyway/sql:ro" \
    "$flyway_image" -q -url=jdbc:postgresql://127.0.0.1:5432/airedale \
    -user=airedale_migrator -connectRetries=0 -cleanDisabled=true migrate
# The schema check refuses an app role that can reach any other database.
sql -c 'ALTER DATABASE airedale RENAME TO fresh' -c 'REVOKE ALL ON DATABASE fresh FROM PUBLIC'
docker cp -q db/manifest.json "$name:/tmp/manifest.json"
docker cp -q "$run/api.test" "$name:/tmp/api.test"

app="host=/var/run/postgresql dbname=airedale user=airedale_app"
suite() {
    sql <<'SQL'
SET client_min_messages=warning;
DROP DATABASE IF EXISTS airedale WITH (FORCE);
CREATE DATABASE airedale TEMPLATE fresh;
REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_vault, airedale_app, fixture_ops;
SQL
    test=$1
    shift
    # A skipped suite must never pass as verified.
    out=$(docker exec -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_OPS_USER=fixture_ops \
        -e AIREDALE_OPS_PASSWORD="$ops_password" "$@" "$name" /tmp/api.test -test.v -test.run "^$test\$" 2>&1) ||
        { printf '%s\n' "$out" >&2; exit 1; }
    case "$out" in *"--- SKIP: $test "*) echo "$test skipped" >&2; exit 1 ;; *"--- PASS: $test "*) echo "PASS $test" ;;
        *) echo "$test did not run" >&2; exit 1 ;; esac
}
if [ "${1:-}" = bench ]; then
    sql -c 'CREATE DATABASE airedale TEMPLATE fresh'
    docker exec -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_TICKET_BENCH_DB=1 "$name" \
        /tmp/api.test -test.run '^$' -test.bench TicketsPostgres -test.benchtime 20x
    exit 0
fi
pg_env="-e PGHOST=/var/run/postgresql -e PGDATABASE=airedale -e PGUSER=postgres"
for test in ${*:-TestUnifiedPostgres TestConversationPostgres TestReportPostgres TestUploadPostgres \
    TestNotificationPostgres TestPairingPostgres TestProviderPostgres TestRoutingPostgres TestVaultAPI}; do
    case "$test" in
        TestUnifiedPostgres) suite "$test" -e "AIREDALE_U103_EMPTY_DATABASE_URL=host=127.0.0.1 dbname=airedale user=airedale_app" ;;
        TestConversationPostgres) suite "$test" -e "AIREDALE_U301_DIALOG_EMPTY_DATABASE_URL=$app" ;;
        TestReportPostgres) suite "$test" -e "AIREDALE_REPORT_EMPTY_DATABASE_URL=$app" ;;
        TestUploadPostgres) suite "$test" -e "AIREDALE_UPLOAD_EMPTY_DATABASE_URL=$app" ;;
        TestNotificationPostgres) suite "$test" -e "AIREDALE_NOTIFICATION_EMPTY_DATABASE_URL=$app" \
            -e "AIREDALE_NOTIFICATION_FIXTURE_URL=host=/var/run/postgresql dbname=airedale user=postgres" ;;
        TestPairingPostgres) suite "$test" $pg_env -e AIREDALE_PAIRING_EMPTY_DB=1 ;;
        TestProviderPostgres) suite "$test" $pg_env -e AIREDALE_PROVIDER_EMPTY_DB=1 ;;
        TestRoutingPostgres) suite "$test" $pg_env -e AIREDALE_ROUTING_EMPTY_DB=1 ;;
        TestVaultAPI) suite "$test" -e AIREDALE_VAULT_TEST=1 ;;
        *) echo "unknown suite: $test" >&2; exit 2 ;;
    esac
done
