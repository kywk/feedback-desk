#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
case "${1:-all}" in
 t21)
  sh "$0" review
  exec sh "$0" delivery ;;
 all|multi|focused|delivery|review) ;;
 *) exit 2 ;;
esac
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
export GOPROXY=off
export GOCACHE=$(mktemp -d)
case "${1:-all}" in
 delivery|review)
  package=repair
  if [ "$1" = review ]; then package=review; fi
  T21_FRESH="$cid" T21_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable" go test -count=1 -v -run '^TestT21' "./internal/$package"
  exit 0 ;;
 all) pattern='^TestT20$' ;;
 multi) pattern='^TestT20$/^multi$' ;;
 focused) pattern='^TestT20$/^(pass|drift|limit|revoked|unknown|cancel|takeover|scope)$' ;;
 *) exit 2 ;;
esac
T20_FRESH="$cid" T20_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable" go test -count=1 -v -run "$pattern" ./internal/repair
