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
unset DB_MANIFEST
addr=$(docker port "$cid" 5432/tcp)
export COLLIE_DATABASE_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable"
export T09_FRESH="$cid" T09_URL="$COLLIE_DATABASE_URL"
export GOPROXY=off
if [ "${1:-}" = lifecycle ]; then
 jobdir=$(mktemp -d /private/tmp/t22-job.XXXXXX)
 export T22_JOB_FILE="$jobdir/job"
 go test -count=1 -run "^TestFreshV09$" ./internal/ticket
 go test -count=1 -run "^TestComparison" ./internal/analysisworker
 unlink "$T22_JOB_FILE"
 rmdir "$jobdir"
 exit 0
fi
if [ "${1:-}" = review ]; then
 T19_FRESH="$cid" T19_URL="$COLLIE_DATABASE_URL" go test -count=1 -v -run '^TestT19$' ./internal/workflow
 exit 0
fi
if [ "${1:-}" = control ]; then
 go test -count=1 -v ./internal/ticket ./internal/workbench
 exit 0
fi
go test -count=1 -v ./internal/ticket ./internal/integration/airedale
T04_TEST_DATABASE_URL="$T09_URL" go test -count=1 -v ./cmd/collie-management
