#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
vault=$(openssl rand -hex 24)
pw=$(openssl rand -hex 24)
migrator=$(openssl rand -hex 24)
root=$(openssl rand -hex 24)
cid=$(docker run --pull=never -d -p 127.0.0.1::5432 \
 -e POSTGRES_DB=collie -e POSTGRES_PASSWORD="$root" \
 -e R2_VAULT_PASSWORD="$vault" -e R2_APP_PASSWORD="$pw" -e R2_MIGRATOR_PASSWORD="$migrator" -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
 -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
network="retention-$cid"
trap 'status=$?
 if [ "$status" -eq 0 ]; then
  docker rm -fv "$cid" >/dev/null
  docker network rm "$network" >/dev/null
 else
  echo "保留測試資料庫容器 $cid" >&2
 fi' EXIT
for i in $(seq 1 60); do
 if docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d collie >/dev/null; then break; fi
 sleep 1
done
docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d collie
docker network create --internal --subnet "10.253.$((0x$(openssl rand -hex 1))).0/28" "$network" >/dev/null
docker network connect --alias retention-db "$network" "$cid"
docker run --pull=never --rm --network "$network" \
 -e FLYWAY_URL=jdbc:postgresql://retention-db:5432/collie \
 -e FLYWAY_USER=collie_migrator -e FLYWAY_PASSWORD="$migrator" \
 -e FLYWAY_DEFAULT_SCHEMA=public -e FLYWAY_SCHEMAS=public \
 -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true \
 -e FLYWAY_TARGET=1 -e FLYWAY_LOCATIONS=filesystem:/flyway/sql \
 -v "$PWD/db/migrations/V1__init.sql:/flyway/sql/V1__init.sql:ro" \
 flyway/flyway:13.13.0 migrate validate
addr=$(docker port "$cid" 5432/tcp)
R10_RETENTION_TEST_URL="postgres://postgres:$root@$addr/collie?sslmode=disable" go test -v -count=1 ./internal/retention
