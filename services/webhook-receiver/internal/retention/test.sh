#!/bin/sh
set -eu
unset GOROOT
cd "$(dirname "$0")/../.."
export GOPROXY=off
tmp=$(mktemp -d)
name="r10-webhook-receiver-$(openssl rand -hex 8)"
echo "$name"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$tmp/test" ./internal/retention

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$tmp/receiver.test" ./cmd/receiver

# Only stop containers recorded by this invocation, database last.
stop_lab() {
    status=$?
    trap - EXIT
    trap '' HUP INT TERM
    for role in flyway pg; do
        file="$tmp/$role.cid"
        [ -s "$file" ] || continue
        docker stop "$(cat "$file")" >/dev/null || status=1
    done
    exit "$status"
}
trap stop_lab EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

POSTGRES_PASSWORD="$(openssl rand -hex 24)"
R2_APP_PASSWORD="$(openssl rand -hex 24)"
R2_MIGRATOR_PASSWORD="$(openssl rand -hex 24)"
export POSTGRES_PASSWORD R2_APP_PASSWORD R2_MIGRATOR_PASSWORD
pg=$(docker run --pull=never --cidfile "$tmp/pg.cid" -d -e POSTGRES_PASSWORD -e POSTGRES_DB=receiver \
    -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD \
    -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/01-roles.sh:ro" \
    --name "$name" --network none postgres:16.11-alpine)
echo "Q61 PostgreSQL $pg"
for i in $(seq 1 40); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres
export FLYWAY_PASSWORD="$R2_MIGRATOR_PASSWORD"
docker run --pull=never --cidfile "$tmp/flyway.cid" --name "$name-flyway" --network "container:$pg" -e FLYWAY_PASSWORD \
    -v "$PWD/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 \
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
