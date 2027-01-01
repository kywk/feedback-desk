#!/bin/sh
# Run from services/airedale against a local Docker daemon only.
# After adding V2__duke.sql, run "sh db/test.sh snapshot" and review stdout.
# Replace only db/manifest.json with that JSON, then run "sh db/test.sh verify".
# Never redirect directly to the trusted manifest or replace manifest-v1.json.
set -eu
unset GOROOT
case ${1-verify} in snapshot|verify) ;; *) exit 2 ;; esac
# Resolve symlinks before any writes or mounts. Never bind a checkout
# reached through a workspace symlink that actually points into Dropbox.
workspace=$HOME/workspace
test "$(cd "$workspace" && pwd -P)" = "$workspace"
repo=$(git rev-parse --show-toplevel)
repo=$(cd "$repo" && pwd -P)
case "$repo/" in "$workspace"/*) ;; *) echo 'checkout must be under ~/workspace' >&2; exit 1 ;; esac
service=$repo/services/airedale
test "$(pwd -P)" = "$service"
test "$(cd db/migrations && pwd -P)" = "$service/db/migrations"
target=1
if [ -f db/migrations/V2__duke.sql ]; then
    test ! -L db/migrations/V2__duke.sql
    target=2
fi
test "$(find db/migrations -mindepth 1 -print | wc -l)" -eq "$target"
test ! -L db/manifest-v1.json
test "$(shasum -a 256 db/manifest-v1.json | cut -d ' ' -f1)" = 787c7923b8c4e0d8fd01b0346e9336d720f9ca62e40316f218107075bce4d481
test "$(shasum -a 256 db/migrations/V1__init.sql | cut -d ' ' -f1)" = e10e75149beb564c75da0abb0e4315f90e257c5c5617675496c94925286dfb7d
test ! -L db/migrations/V1__init.sql
test -f db/migrations/V1__init.sql
test ! -L db/manifest.json
test "$(cd ../dbcheck && pwd -P)" = "$repo/services/dbcheck"
# DOCKER_CONTEXT takes precedence over DOCKER_HOST. Resolve it once, then
# pin every command (including failure cleanup) to that same local socket.
if [ -n "${DOCKER_CONTEXT:-}" ]; then
    endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}' "$DOCKER_CONTEXT")
elif [ -n "${DOCKER_HOST:-}" ]; then
    endpoint=$DOCKER_HOST
else
    endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}')
fi
case "$endpoint" in
    unix:///*) ;; *) echo 'local Docker daemon required' >&2; exit 1 ;;
esac
unset DOCKER_CONTEXT DOCKER_HOST
local_docker() { docker --host "$endpoint" "$@"; }
root=$HOME/workspace/tests/airedale/duke-v2/db
for dir in "$workspace/tests" "$workspace/tests/airedale" "$workspace/tests/airedale/duke-v2" "$root" "$root/docker"; do
    test ! -L "$dir"
    mkdir -p "$dir"
    test "$(cd "$dir" && pwd -P)" = "$dir"
done
run=$(mktemp -d "$root/docker/postgres.XXXXXXXX")
echo "Isolated test directory: $run" >&2
echo 'Airedale migration synthetic run. Retain until verification and container cleanup.' > "$run/KEEP.md"
mkdir "$run/bin" "$run/tmp"
exec 3>&1 1>&2
export GOWORK=off GOTELEMETRY=off TMPDIR="$run/tmp" GOCACHE="$run/build" GOPATH="$run/go" GOMODCACHE="$run/mod"
export CGO_ENABLED=0 GOOS=linux GOARCH="$(local_docker version --format '{{.Server.Arch}}')"
(cd ../dbcheck && go build -o "$run/bin/check" ./cmd/dbcheck)
go test -c -o "$run/bin/platform.test" ./internal/platform
mkdir -p "$run/bin/internal/platform" "$run/bin/db"
cp -R db/migrations "$run/bin/db/"
cp db/manifest-v1.json "$run/bin/"
cp db/manifest.json "$run/bin/manifest.json"
# A cidfile identifies only this invocation even if docker run is interrupted.
cleanup() {
    status=$?
    trap - EXIT HUP INT TERM
    if [ "$status" -ne 0 ]; then
        echo "Verification failed. Retaining $run and any initialized database." >&2
        for cid in "$run/flyway.cid" "$run/postgres.cid"; do
            if [ -s "$cid" ]; then
                id=$(cat "$cid")
                if local_docker inspect "$id" >/dev/null 2>&1; then
                    local_docker stop "$id" || echo "Check container $id" >&2
                fi
            fi
        done
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
ready() {
    for i in $(seq 1 60); do
        if local_docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then return; fi
        sleep 1
    done
    exit 1
}
sql() { local_docker exec -i "$pg" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d airedale; }
migrate() {
    local_docker run --cidfile "$run/flyway.cid" --rm --pull=never --network "container:$pg" \
        --mount "type=bind,src=$run/bin/db/migrations,dst=/flyway/sql,readonly" \
        flyway/flyway:13.15.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale \
        -user=airedale_migrator -connectRetries=0 -cleanDisabled=true -target="${1:-$target}" migrate
    if [ -f "$run/flyway.cid" ]; then mv "$run/flyway.cid" "$run/last-flyway.cid"; fi
}
check() {
    local_docker exec -e "DATABASE_URL=postgres://airedale_app@127.0.0.1/airedale?sslmode=disable" \
        "$pg" /checks/check "$1" airedale "$2"
}
verify() { check verify /checks/manifest.json; }
# Compare application records independently of the catalog fingerprint.
ledger() {
    for table in tickets operation_receipts audit_logs outbox_events; do
        echo "SELECT 1 / (count(*) > 0)::int, count(*), sha256(convert_to(jsonb_agg(t ORDER BY id)::text, 'UTF8')) FROM $table t" | sql
    done
}
exercise() {
mkdir "$run/$mode"
pg=$(local_docker run --cidfile "$run/postgres.cid" -d --pull=never --network none -e POSTGRES_HOST_AUTH_METHOD=trust \
    --mount "type=bind,src=$run/$mode,dst=/var/lib/postgresql/data" \
    --mount "type=bind,src=$run/bin,dst=/checks,readonly" \
    --mount "type=bind,src=$run/tmp,dst=/work" postgres:16.16-alpine)
echo "Isolated PostgreSQL: $pg"
local_docker inspect --format '{{json .Mounts}}' "$pg"
test "$(local_docker inspect --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Type}}:{{.Source}}{{end}}{{end}}' "$pg")" = "bind:$run/$mode"
ready
local_docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U postgres <<'SQL'
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE ROLE airedale_vault LOGIN NOINHERIT;
CREATE DATABASE airedale;
REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_vault, airedale_app;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
SQL
if verify; then echo 'accepted empty database'; exit 1; fi
fixtures() {
    local_docker exec -w /checks/internal/platform -e TMPDIR=/work -e AIREDALE_SYNTHETIC=1 -e DB_MANIFEST="$1" \
        "$pg" /checks/platform.test -test.v -test.skip="$2"
    sql < db/notifications.sql
    sql < db/pairing.sql
}
if [ "$mode" = fresh ]; then
    migrate
    check snapshot /work/candidate.json
    if [ "$action" = verify ]; then verify; fi
    check verify /work/candidate.json
    fixtures /work/candidate.json '^$'
else
    if [ "$mode" = upgrade ]; then
        migrate 1
        check verify /checks/manifest-v1.json
        fixtures /checks/manifest-v1.json '^TestInitMigration$'
        echo "INSERT INTO audit_logs(id,organization_id,actor_ref,action,target_ref,trace_id,outcome)
              SELECT '00000000-0000-7000-8000-000000000001',id,'fixture','upgrade',id::text,'fixture','ok'
              FROM organizations LIMIT 1" | sql
        ledger > "$run/before"
        local_docker exec "$pg" pg_dump -U postgres -Fc airedale > "$run/v1.dump"
    else
        local_docker exec -i "$pg" pg_restore -U postgres -d airedale --single-transaction --exit-on-error < "$run/v1.dump"
    fi
    if check verify /work/candidate.json; then echo 'accepted missing V2'; exit 1; fi
    check verify /checks/manifest-v1.json
    ledger > "$run/restored"
    cmp "$run/before" "$run/restored"
    migrate
    ledger > "$run/after"
    cmp "$run/before" "$run/after"
    check verify /work/candidate.json
    if check verify /checks/manifest-v1.json; then echo 'accepted future V2'; exit 1; fi
fi
local_docker restart "$pg"
ready
migrate
check verify /work/candidate.json
# Inspect only the synthetic fixtures as the cluster provisioner. Replaying
# an ACK must use the original result, even if inputs changed in the meantime.
sql <<'SQL'
DO $$
BEGIN
    IF (SELECT count(DISTINCT a.phase) FROM task_attempts a
        JOIN tasks t ON (t.organization_id,t.workspace_id,t.id) = (a.organization_id,a.workspace_id,a.task_id)
        LEFT JOIN operation_receipts r ON (r.organization_id,r.workspace_id,r.id) = (a.organization_id,a.workspace_id,a.receipt_id)
        WHERE t.stage='recovery' AND t.target=a.phase AND a.attempt=1
          AND (a.phase <> 'committed_unacked' OR (r.state='recorded' AND r.target_ref=a.id::text))) <> 4 THEN
        RAISE EXCEPTION 'lost recovery phase or original receipt';
    END IF;
END
$$;
SQL
reject() {
    echo "$1" | sql
    if check verify /work/candidate.json; then echo "unexpected pass: $1"; exit 1; fi
    echo "SELECT 1 / (count(*) > 0)::int FROM tickets" | sql
    echo "$2" | sql
    check verify /work/candidate.json
}
reject 'GRANT SELECT(ciphertext) ON vault_versions TO airedale_app' 'REVOKE SELECT(ciphertext) ON vault_versions FROM airedale_app'
reject 'GRANT SELECT ON connections TO airedale_vault' 'REVOKE SELECT ON connections FROM airedale_vault'
reject 'ALTER ROLE airedale_vault BYPASSRLS' 'ALTER ROLE airedale_vault NOBYPASSRLS'
reject 'ALTER TABLE connection_grants NO FORCE ROW LEVEL SECURITY' 'ALTER TABLE connection_grants FORCE ROW LEVEL SECURITY'
reject 'ALTER TABLE tasks NO FORCE ROW LEVEL SECURITY' 'ALTER TABLE tasks FORCE ROW LEVEL SECURITY'
reject 'GRANT INSERT ON delivery_evidence TO airedale_app' 'REVOKE INSERT ON delivery_evidence FROM airedale_app'
reject 'GRANT UPDATE(settings) ON delivery_bindings TO airedale_app' 'REVOKE UPDATE(settings) ON delivery_bindings FROM airedale_app'
reject 'ALTER TABLE delivery_plans NO FORCE ROW LEVEL SECURITY' 'ALTER TABLE delivery_plans FORCE ROW LEVEL SECURITY'
reject 'GRANT DELETE ON source_refs TO airedale_app' 'REVOKE DELETE ON source_refs FROM airedale_app'
reject 'ALTER TABLE tickets ADD COLUMN drift text' 'ALTER TABLE tickets DROP COLUMN drift'
reject "UPDATE flyway_schema_history SET version='3' WHERE installed_rank=1" "UPDATE flyway_schema_history SET version='1' WHERE installed_rank=1"
reject "UPDATE flyway_schema_history SET checksum = ~checksum WHERE installed_rank=$target" "UPDATE flyway_schema_history SET checksum = ~checksum WHERE installed_rank=$target"
echo "SELECT 1 / (count(*) > 0)::int FROM tickets" | sql
local_docker rm -f "$pg"
mv "$run/postgres.cid" "$run/$mode.cid"
}
action=${1-verify}
mode=fresh
exercise
if [ "$target" = 2 ]; then
    for mode in upgrade restore; do exercise; done
fi
trap - EXIT HUP INT TERM
candidate=$(cat "$run/tmp/candidate.json")
# All containers from this invocation have been removed.
test "$(cd "$run" && pwd -P)" = "$run"
chmod -R u+w "$run/mod"
rm -rf -- "$run"
if [ "$action" = snapshot ]; then printf '%s\n' "$candidate" >&3; fi
