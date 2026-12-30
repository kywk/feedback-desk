#!/bin/sh
set -eu
unset GOROOT
cd "$(dirname "$0")/../.."
umask 077
root="$HOME/workspace/tests/airedale/u9-01-receiver/docker"
for dir in "$HOME/workspace" "$HOME/workspace/tests" "$HOME/workspace/tests/airedale" "$HOME/workspace/tests/airedale/u9-01-receiver" "$root"; do
    [ ! -L "$dir" ] || exit 1
    [ -d "$dir" ] || mkdir "$dir"
done
[ "$(cd "$root" && pwd -P)" = "$root" ] || exit 1
endpoint=${DOCKER_HOST:-}
if [ -n "${DOCKER_CONTEXT:-}" ] || [ -z "$endpoint" ]; then
    endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}')
fi
case "$endpoint" in unix://*) ;; *) echo "local Docker required" >&2; exit 1 ;; esac
tmp=$(mktemp -d "$root/retention.XXXXXXXX")
name="receiver-retention-$(openssl rand -hex 8)"
echo "$name"

# Keep the run directory if Docker cannot confirm removal. Never remove a
# potentially mounted directory, or a container selected only by name.
stop_lab() {
    status=$?
    trap - EXIT
    trap '' HUP INT TERM
    clean=true
    for role in flyway pg; do
        file="$tmp/$role.cid"
        [ -s "$file" ] || continue
        docker rm -fv "$(cat "$file")" >/dev/null || clean=false
    done
    if [ "$clean" != true ]; then
        echo "確認專屬容器及掛載已解除後再清理此目錄。" > "$tmp/KEEP.md"
        echo "retained $tmp" >&2
        exit 1
    fi
    if [ -d "$tmp/mod" ]; then chmod -R u+w "$tmp/mod"; fi
    rm -rf -- "$tmp"
    exit "$status"
}
trap stop_lab EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir "$tmp/pgdata" "$tmp/sql" "$tmp/tmp"
cp ../../deploy/r2/init-roles.sh "$tmp/init-roles.sh"
cp db/migrations/V1__init.sql "$tmp/sql/"
chmod 755 "$tmp/sql" "$tmp/init-roles.sh"
chmod 644 "$tmp/sql/V1__init.sql"
export TMPDIR="$tmp/tmp" GOCACHE="$tmp/cache" GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
source_cache=$(go env GOMODCACHE)
export GOMODCACHE="$tmp/mod" GOPATH="$tmp/path" GOPROXY="file://$source_cache/cache/download"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$tmp/test" ./internal/retention

POSTGRES_PASSWORD="$(openssl rand -hex 24)"
R2_APP_PASSWORD="$(openssl rand -hex 24)"
R2_MIGRATOR_PASSWORD="$(openssl rand -hex 24)"
export POSTGRES_PASSWORD R2_APP_PASSWORD R2_MIGRATOR_PASSWORD
pg=$(docker run --pull=never --cidfile "$tmp/pg.cid" -d -e POSTGRES_PASSWORD -e POSTGRES_DB=receiver \
    -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD \
    -v "$tmp/pgdata:/var/lib/postgresql/data" \
    -v "$tmp/init-roles.sh:/docker-entrypoint-initdb.d/01-roles.sh:ro" \
    --name "$name" --network none postgres:16.16-alpine)
mount=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Type}}:{{.Source}}{{end}}{{end}}' "$pg")
[ "$mount" = "bind:$tmp/pgdata" ] || exit 1
echo "Q61 PostgreSQL $pg"
for i in $(seq 1 40); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres
export FLYWAY_PASSWORD="$R2_MIGRATOR_PASSWORD"
docker run --pull=never --cidfile "$tmp/flyway.cid" --name "$name-flyway" --network "container:$pg" -e FLYWAY_PASSWORD \
    -v "$tmp/sql:/flyway/sql:ro" flyway/flyway:13.15.0 \
    -url=jdbc:postgresql://127.0.0.1:5432/receiver -user=receiver_migrator migrate validate

docker exec -i "$pg" psql -X -U postgres -d receiver -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
INSERT INTO routes(id,connection_ref,provider,verify_secret_ref,consumer_ref,enabled)
SELECT ('01940000-0000-7000-8000-00000000000'||i)::uuid,'q61-'||i,'jira','synthetic','worker',true
FROM generate_series(1,2) i;
-- Historical receipt fixtures cannot be acknowledged using a live lease.
SET LOCAL session_replication_role = replica;
INSERT INTO deliveries(id,route_id,event_id,digest,envelope,received_at,available_at,expires_at,state,acked_at,lease_token)
SELECT ('01940000-0000-7000-8000-00000000001'||i)::uuid,
 ('01940000-0000-7000-8000-00000000000'||case when i=6 then 2 else 1 end)::uuid,
 'event-'||i,'digest','{"synthetic":true}',now()-case when i=2 then interval '3 days' else interval '8 days' end,
 now()-interval '2 days',now()+case when i=3 then interval '1 day' else interval '-1 day' end,
 case when i=4 then 'pending' else 'acked' end,case when i<>4 then now()-interval '2 days' end,
 case when i=4 then 0 else 1 end FROM generate_series(1,6) i;
INSERT INTO delivery_receipts(id,route_id,delivery_id,consumer_ref,operation_key,lease_token,receipt_id,digest,outcome,acknowledged_at)
SELECT id,route_id,id,'worker',event_id,lease_token,id,'hash','acked',acked_at FROM deliveries WHERE state='acked';
INSERT INTO deliveries(id,route_id,event_id,digest,envelope,received_at,available_at,expires_at)
SELECT '01940000-0000-7000-8000-000000000020',route_id,'ctl','digest',
 jsonb_build_object('action','quarantine','revision',1,'target',id),received_at,'infinity',expires_at
FROM deliveries WHERE event_id='event-5';
COMMIT;
SQL
docker cp "$tmp/test" "$pg:/tmp/test"
docker cp db/manifest.json "$pg:/tmp/manifest.json"
export PGPASSWORD="$R2_APP_PASSWORD"
docker exec -e Q61_PORT=5432 -e PGPASSWORD -e DB_MANIFEST=/tmp/manifest.json "$pg" /tmp/test -test.v
