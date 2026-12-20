#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
vault=$(openssl rand -hex 24)
pw=$(openssl rand -hex 24)
migrator=$(openssl rand -hex 24)
cid=$(docker run --pull=never -d -p 127.0.0.1::5432 \
 -e POSTGRES_DB=collie -e POSTGRES_PASSWORD="$(openssl rand -hex 24)" \
 -e R2_VAULT_PASSWORD="$vault" -e R2_APP_PASSWORD="$pw" -e R2_MIGRATOR_PASSWORD="$migrator" -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
 -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
trap 'status=$?
 if [ "$status" -eq 0 ]; then
  docker rm -fv "$cid" >/dev/null
 else
  echo "保留測試資料庫容器 $cid" >&2
 fi' EXIT
for i in $(seq 1 60); do
 if docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d collie >/dev/null; then break; fi
 sleep 1
done
docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d collie
docker run --pull=never --rm --network "container:$cid" \
 -e FLYWAY_URL=jdbc:postgresql://127.0.0.1:5432/collie \
 -e FLYWAY_USER=collie_migrator -e FLYWAY_PASSWORD="$migrator" \
 -e FLYWAY_DEFAULT_SCHEMA=public -e FLYWAY_SCHEMAS=public \
 -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true \
 -e JAVA_ARGS="-Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=1" -e FLYWAY_TARGET=1 -e FLYWAY_LOCATIONS=filesystem:/flyway/sql \
 -v "$PWD/db/migrations/V1__init.sql:/flyway/sql/V1__init.sql:ro" \
 flyway/flyway:13.13.0 migrate validate
addr=$(docker port "$cid" 5432/tcp)
export GOPROXY=off GOCACHE=${GOCACHE:-$(mktemp -d)}
export T21_FRESH="$cid" T21_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable"
go test -count=1 -run '^TestT21$/^disconnect$' ./internal/repair
export T23_SCOPE=$(docker exec "$cid" psql -U postgres -d collie -Atc "select organization_id,workspace_id,actor_ref from operation_receipts where action='repair.mr' limit 1")
if [ "${1:-}" = composition ]; then
 # Complete the synthetic T21 fixture before exercising immutable plans as collie_app.
 docker exec -i "$cid" psql -v ON_ERROR_STOP=1 -U postgres -d collie <<'SQL'
begin;
insert into cases(id,organization_id,workspace_id,title,state)
 select id,organization_id,workspace_id,'shared','open' from repair_plans;
update repair_plans set case_id=id;
insert into case_links(id,organization_id,workspace_id,case_id,ticket_id,confirmed_by_id)
 select p.id,p.organization_id,p.workspace_id,p.case_id,w.ticket_id,m.id
 from repair_plans p join workflow_runs w on w.id=p.run_id
 join workspace_members m on m.workspace_id=p.workspace_id;
commit;
SQL
 R9_COMPOSE=1 go test -count=1 -v -run '^TestComposition$' ./internal/resolution
 exit 0
fi
go test -count=1 -v -run '^TestV19$' ./internal/verification
