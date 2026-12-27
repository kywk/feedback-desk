#!/bin/sh
# Fresh, local-only PG fixtures. Keep failed fixtures available for diagnosis.
set -eu
cd "$(dirname "$0")"
unset GOROOT DB_MANIFEST
export GOPROXY=off GOWORK=off
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export FLYWAY_PASSWORD="$(openssl rand -hex 24)"
export PGPASSWORD="$(openssl rand -hex 24)"
start() {
 pg=$(docker run --pull=never --network bridge --tmpfs /var/lib/postgresql/data -d -p 127.0.0.1::5432 -e POSTGRES_PASSWORD "$@" postgres:16.11-alpine)
 echo "T13 $pg"
 for i in $(seq 1 60); do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then return; fi
  sleep 1
 done
 exit 1
}
admin() {
 docker exec -i -e FLYWAY_PASSWORD -e PGPASSWORD "$pg" psql -X -U postgres -v ON_ERROR_STOP=1 "$@"
}
migrate() {
 docker run --pull=never --rm --network "container:$pg" -e FLYWAY_PASSWORD \
  -e JAVA_ARGS="-Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=1" \
  -v "$PWD/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 \
  -url="jdbc:postgresql://127.0.0.1:5432/$1" -user="${1}_migrator" migrate validate
 export T13_FRESH="$pg" T13_PORT="$(docker port "$pg" 5432/tcp | cut -d: -f2)"
}
start
admin < db/init/receiver.sql
admin -d receiver <<'SQL'
\getenv migrator FLYWAY_PASSWORD
\getenv app PGPASSWORD
ALTER ROLE receiver_migrator PASSWORD :'migrator';
ALTER ROLE receiver_app PASSWORD :'app';
REVOKE ALL ON DATABASE postgres,template1 FROM PUBLIC;
SQL
migrate receiver
admin -d receiver <<'SQL'
SET ROLE receiver_migrator;
INSERT INTO routes (id,connection_ref,provider,verify_secret_ref,consumer_ref,enabled)
VALUES ('01940000-0000-7000-8000-000000000001','01940000-0000-7000-8000-000000000002','gitlab','ref','worker',true),
       ('01940000-0000-7000-8000-000000000003','01940000-0000-7000-8000-000000000004','jira','jira-ref','jira-worker',true);
SQL
go test -count=1 -v ./internal/relay ./cmd/receiver
receiver_pg="$pg"
export T13_RECEIVER_PORT="$T13_PORT" T13_RECEIVER_PASSWORD="$PGPASSWORD"
export T13_RECEIVER_ROOT="$PWD"
cd ../collie
export PGPASSWORD="$(openssl rand -hex 24)"
export FLYWAY_PASSWORD="$(openssl rand -hex 24)"
start -e POSTGRES_DB=collie -e R2_VAULT_PASSWORD="$(openssl rand -hex 24)" \
  -e R2_APP_PASSWORD="$PGPASSWORD" -e R2_MIGRATOR_PASSWORD="$FLYWAY_PASSWORD" \
  -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
  -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro"
migrate collie
go test -count=1 -v ./internal/source/receiver
docker stop "$pg" "$receiver_pg"
