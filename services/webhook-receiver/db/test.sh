#!/bin/sh
# Start a new disposable cluster only. Keep failures running for inspection.
set -eu
cd "$(dirname "$0")/.."
export GOWORK=off
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export FLYWAY_PASSWORD="$(openssl rand -hex 24)"
export PGPASSWORD="$(openssl rand -hex 24)"
pg=$(docker run -d -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:16.11-alpine)
echo "T03 PostgreSQL $pg"
admin() {
    docker exec -i -e FLYWAY_PASSWORD -e PGPASSWORD "$pg" psql -X -U postgres -v ON_ERROR_STOP=1 "$@"
}
for i in $(seq 1 30); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
admin < db/init/receiver.sql
admin <<'SQL'
\getenv migrator FLYWAY_PASSWORD
\getenv app PGPASSWORD
ALTER ROLE receiver_migrator PASSWORD :'migrator';
ALTER ROLE receiver_app PASSWORD :'app';
SQL
migrate() {
    docker run --network "container:$pg" -e FLYWAY_PASSWORD \
        -v "$PWD/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 \
        -url=jdbc:postgresql://127.0.0.1:5432/receiver -user=receiver_migrator migrate
}
migrate
admin -d receiver <<'SQL'
SET ROLE receiver_migrator;
INSERT INTO routes (id,connection_ref,provider,verify_secret_ref,consumer_ref,enabled)
VALUES ('01940000-0000-7000-8000-000000000001','a','jira','ref-a','worker',true),
       ('01940000-0000-7000-8000-000000000002','b','gitlab','ref-b','worker',true);
SQL
migrate
export T03_PORT="$(docker port "$pg" 5432/tcp | cut -d: -f2)"
go test -count=1 -v ./internal/platform
docker stop "$pg"
