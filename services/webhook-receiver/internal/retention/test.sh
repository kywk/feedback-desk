#!/bin/sh
# Always allocate a fresh cluster. Preserve its volume and leave failures running.
set -eu
unset GOROOT
cd "$(dirname "$0")/../.."
export GOWORK=off
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export R2_APP_PASSWORD="$(openssl rand -hex 24)"
export R2_MIGRATOR_PASSWORD="$(openssl rand -hex 24)"
pg=$(docker run --pull never -d -e POSTGRES_PASSWORD -e POSTGRES_DB=receiver \
    -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD \
    -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/01-roles.sh:ro" \
    -p 127.0.0.1::5432 postgres:16.11-alpine)
echo "Q61 PostgreSQL $pg"
for i in $(seq 1 40); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
export FLYWAY_PASSWORD="$R2_MIGRATOR_PASSWORD"
docker run --pull never --network "container:$pg" -e FLYWAY_PASSWORD \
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
export Q61_PORT="$(docker port "$pg" 5432/tcp | cut -d: -f2)"
export PGPASSWORD="$R2_APP_PASSWORD"
DB_MANIFEST="$PWD/db/manifest.json" go test -count=1 -v ./internal/retention ./cmd/receiver
docker stop "$pg"
