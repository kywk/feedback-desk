#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
vault=$(openssl rand -hex 24)
pw=$(openssl rand -hex 24)
migrator=$(openssl rand -hex 24)
cid=$(docker run --pull=never -d --network none \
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
tmp=$(mktemp -d)
export GOPROXY=off CGO_ENABLED=0 GOOS=linux
GOARCH=$(docker image inspect --format '{{.Architecture}}' postgres:16.11-alpine)
export GOARCH
go test -c -o "$tmp/check" ./internal/observability
go build -o "$tmp/health" ./cmd/collie-health
docker cp "$tmp/health" "$cid:/tmp/health"
docker cp db/manifest.json "$cid:/tmp/manifest.json"
docker cp "$tmp/check" "$cid:/tmp/check"
docker exec -u postgres -e COLLIE_HEALTH_FRESH="$pw" "$cid" /tmp/check -test.v
rm "$tmp/check" "$tmp/health"
rmdir "$tmp"
