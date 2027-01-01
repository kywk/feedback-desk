#!/bin/sh
# Run from services/airedale: sh internal/api/test.sh [suite ... | bench]
# Every suite gets its own empty V1 database, including the worker suites that
# plain "go test" skips. No host ports, external network,
# or reused data. AIREDALE_TEST_PG and AIREDALE_TEST_FLYWAY select cached images.
set -eu
unset GOROOT
umask 077
service=$(pwd -P)
test -f "$service/db/migrations/V1__init.sql"
root=${AIREDALE_TEST_ROOT:-$HOME/workspace/tests/airedale/api}
case "$root/" in
    */../*|*/./*|*//*) exit 2 ;;
    "$HOME/workspace/tests/airedale/"?*/) ;;
    *) echo "AIREDALE_TEST_ROOT must be under ~/workspace/tests/airedale/" >&2; exit 2 ;;
esac
mkdir -p "$root/docker"
test "$(cd "$root/docker" && pwd -P)" = "$root/docker"
run=$(mktemp -d "$root/docker/run.XXXXXXXX")
mkdir "$run/data" "$run/fixtures"
export TMPDIR="$run/fixtures" GOTMPDIR="$run/fixtures"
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
    rm -f "$run"/*.test && rmdir "$run/data" "$run/fixtures" "$run"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
pg_image=${AIREDALE_TEST_PG:-postgres:16.16-alpine}
flyway_image=${AIREDALE_TEST_FLYWAY:-flyway/flyway:13.15.0}

packages="api automation platform sourcesync triage"
CGO_ENABLED=0 GOOS=linux GOARCH="$(docker version --format '{{.Server.Arch}}')"
export CGO_ENABLED GOOS GOARCH
for package in $packages; do go test -c -o "$run/$package.test" "./internal/$package"; done
docker run --pull=never -d --name "$name" --network none -v "$run/data:/var/lib/postgresql/data" \
    -v "$run/fixtures:/fixtures" -e POSTGRES_HOST_AUTH_METHOD=trust "$pg_image" -c fsync=off >/dev/null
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
for package in $packages; do docker cp -q "$run/$package.test" "$name:/tmp/$package.test"; done

app="host=/var/run/postgresql dbname=airedale user=airedale_app"
# suite <package> <database> <test> [docker exec option ...]
suite() {
    binary=$1 db=$2 test=$3
    shift 3
    sql <<SQL
CREATE DATABASE $db TEMPLATE fresh;
REVOKE ALL ON DATABASE $db FROM PUBLIC;
GRANT CONNECT ON DATABASE $db TO airedale_migrator, airedale_vault, airedale_app, fixture_ops;
SQL
    # A skipped suite must never pass as verified.
    out=$(docker exec -w /tmp -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_OPS_USER=fixture_ops \
        -e AIREDALE_OPS_PASSWORD="$ops_password" "$@" "$name" "/tmp/$binary.test" -test.v -test.run "^$test\$" 2>&1) ||
        { printf '%s\n' "$out" >&2; exit 1; }
    case "$out" in *"--- SKIP: $test"*) echo "$test skipped" >&2; exit 1 ;; *"--- PASS: $test "*) echo "PASS $test" ;;
        *) echo "$test did not run" >&2; exit 1 ;; esac
    if [ "$test" = TestHubScalePostgres ]; then printf '%s\n' "$out" | grep 'overview workspaces='; fi
    # The schema check refuses any other reachable database, so drop it now.
    sql -c "DROP DATABASE $db WITH (FORCE)"
}
api() { suite api airedale "$@"; }
if [ "${1:-}" = bench ]; then
    sql -c 'CREATE DATABASE airedale TEMPLATE fresh'
    docker exec -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_TICKET_BENCH_DB=1 "$name" \
        /tmp/api.test -test.run '^$' -test.bench TicketsPostgres -test.benchtime 20x
    exit 0
fi
socket=/var/run/postgresql
pg_env="-e PGHOST=$socket -e PGDATABASE=airedale -e PGUSER=postgres"
worker_env="-e AIREDALE_SYNTHETIC=1 -e WORKER_TEST_SOCKET=$socket"
for test in ${*:-TestDesktopPostgres TestActionsV2Postgres TestReviewPostgres TestThreadPostgres TestDispatchV2Postgres TestDirectoryPostgres TestMembershipPostgres TestNodeHealthPostgres TestHubPostgres TestHubScalePostgres TestBoardResponsibilityPostgres TestBoardVotesPostgres TestUnifiedPostgres TestSDLCD12Postgres TestSDLCD12MeteringPostgres TestSDLCD11RunPostgres TestSDLCD11Postgres TestSDLCD10Postgres TestSDLCD06Postgres TestSDLCD08Postgres TestSDLCD09Postgres TestRunDeadlinePostgres TestRunControlPostgres TestRunResultPostgres TestRunTakeoverPostgres TestRunPolicyPostgres TestSDLCStopPostgres TestSDLCD04Postgres TestSDLCD05Postgres TestSDLCD01Postgres TestSDLCWorkflowPostgres TestSDLCJoinPostgres TestSDLCD02Postgres TestSDLCManualPostgres TestSDLCHelpPostgres TestConversationPostgres TestReportPostgres TestUploadPostgres \
    TestNotificationPostgres TestPairingPostgres TestProviderPostgres TestRoutingPostgres TestVaultAPI TestTicketListPostgres \
    TestResumeExpiredPM TestRecovery TestPM TestApply TestSourceSyncStorage TestConfiguredReadiness}; do
    case "$test" in
        TestDesktopPostgres | TestActionsV2Postgres | TestReviewPostgres | TestThreadPostgres | TestDispatchV2Postgres | TestDirectoryPostgres | TestMembershipPostgres | TestNodeHealthPostgres | TestHubPostgres | TestHubScalePostgres | TestBoardResponsibilityPostgres | TestBoardVotesPostgres | TestSDLCD12Postgres | TestSDLCD12MeteringPostgres | TestSDLCD11RunPostgres | TestSDLCD11Postgres | TestSDLCD10Postgres | TestSDLCD06Postgres | TestSDLCD08Postgres | TestSDLCD09Postgres | TestRunDeadlinePostgres | TestRunControlPostgres | TestRunResultPostgres | TestRunTakeoverPostgres | TestRunPolicyPostgres | TestSDLCStopPostgres | TestSDLCD04Postgres | TestSDLCD05Postgres | TestSDLCD01Postgres | TestSDLCWorkflowPostgres | TestSDLCJoinPostgres | TestSDLCD02Postgres | TestSDLCManualPostgres | TestSDLCHelpPostgres) api "$test" -e TMPDIR=/fixtures -e AIREDALE_SDLC_EMPTY_DB=1 ;;
        TestUnifiedPostgres) api "$test" -e "AIREDALE_U103_EMPTY_DATABASE_URL=host=127.0.0.1 dbname=airedale user=airedale_app" ;;
        TestConversationPostgres) api "$test" -e "AIREDALE_U301_DIALOG_EMPTY_DATABASE_URL=$app" ;;
        TestReportPostgres) api "$test" -e "AIREDALE_REPORT_EMPTY_DATABASE_URL=$app" ;;
        TestUploadPostgres) api "$test" -e "AIREDALE_UPLOAD_EMPTY_DATABASE_URL=$app" ;;
        TestNotificationPostgres) api "$test" -e "AIREDALE_NOTIFICATION_EMPTY_DATABASE_URL=$app" \
            -e "AIREDALE_NOTIFICATION_FIXTURE_URL=host=$socket dbname=airedale user=postgres" ;;
        TestPairingPostgres) api "$test" $pg_env -e AIREDALE_PAIRING_EMPTY_DB=1 ;;
        TestProviderPostgres) api "$test" $pg_env -e AIREDALE_PROVIDER_EMPTY_DB=1 ;;
        TestRoutingPostgres) api "$test" $pg_env -e AIREDALE_ROUTING_EMPTY_DB=1 ;;
        TestVaultAPI) api "$test" -e AIREDALE_VAULT_TEST=1 ;;
        TestTicketListPostgres) api "$test" -e AIREDALE_TICKET_LIST_EMPTY_DB=1 ;;
        TestResumeExpiredPM) suite api worker_final "$test" $worker_env ;;
        TestRecovery | TestPM) suite automation worker_final "$test" $worker_env ;;
        TestApply) suite triage decision_test "$test" -e AIREDALE_SYNTHETIC=1 -e TRIAGE_TEST_SOCKET=$socket ;;
        TestSourceSyncStorage) suite sourcesync sync_test "$test" -e AIREDALE_SYNC_TEST_SOCKET=$socket ;;
        TestConfiguredReadiness) suite platform support_qa "$test" \
            -e "AIREDALE_TEST_DATABASE_URL=host=$socket dbname=support_qa user=airedale_app" ;;
        *) echo "unknown suite: $test" >&2; exit 2 ;;
    esac
done
