#!/bin/sh
set -eu
unset GOROOT
cd "$(dirname "$0")/../.."
export GOPROXY=off
export GOWORK=off
tmp=$(mktemp -d)
name="r10-collie-$(openssl rand -hex 8)"
echo "$name"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$tmp/test" ./internal/retention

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

R2_VAULT_PASSWORD=$(openssl rand -hex 24)
R2_APP_PASSWORD=$(openssl rand -hex 24)
R2_MIGRATOR_PASSWORD=$(openssl rand -hex 24)
POSTGRES_PASSWORD=$(openssl rand -hex 24)
export POSTGRES_PASSWORD R2_APP_PASSWORD R2_VAULT_PASSWORD R2_MIGRATOR_PASSWORD
export FLYWAY_PASSWORD="$R2_MIGRATOR_PASSWORD"
pg=$(docker run --pull=never --cidfile "$tmp/pg.cid" -d --name "$name" --network none \
 -e POSTGRES_DB=collie -e POSTGRES_PASSWORD \
 -e R2_VAULT_PASSWORD -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
 -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
for i in $(seq 1 60); do
 if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d collie >/dev/null; then break; fi
 sleep 1
done
docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d collie
docker run --pull=never --cidfile "$tmp/flyway.cid" --name "$name-flyway" --network "container:$pg" \
 -e FLYWAY_URL=jdbc:postgresql://127.0.0.1:5432/collie \
 -e FLYWAY_USER=collie_migrator -e FLYWAY_PASSWORD \
 -e FLYWAY_DEFAULT_SCHEMA=public -e FLYWAY_SCHEMAS=public \
 -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true \
 -e FLYWAY_TARGET=1 -e FLYWAY_LOCATIONS=filesystem:/flyway/sql \
 -v "$PWD/db/migrations/V1__init.sql:/flyway/sql/V1__init.sql:ro" \
 flyway/flyway:13.13.0 migrate validate
docker cp "$tmp/test" "$pg:/tmp/test"
export R10_RETENTION_TEST_URL="postgres://postgres:$POSTGRES_PASSWORD@127.0.0.1:5432/collie?sslmode=disable"
docker exec -e R10_RETENTION_TEST_URL "$pg" /tmp/test -test.v
