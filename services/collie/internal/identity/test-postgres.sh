#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
vault=$(openssl rand -hex 24)
pw=$(openssl rand -hex 24)
migrator=$(openssl rand -hex 24)
cid=$(docker run --rm -d --tmpfs /var/lib/postgresql/data -p 127.0.0.1::5432 \
 -e POSTGRES_DB=collie -e POSTGRES_PASSWORD="$(openssl rand -hex 24)" \
 -e R2_APP_PASSWORD="$pw" -e R2_MIGRATOR_PASSWORD="$migrator" -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
 -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
trap 'docker stop "$cid" >/dev/null' EXIT
for i in $(seq 1 60); do
 if docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d collie >/dev/null; then break; fi
 sleep 1
done
docker exec -i -e VAULT_PW="$vault" "$cid" psql -X -v ON_ERROR_STOP=1 -U postgres -d collie <<'SQL'
\getenv pw VAULT_PW
CREATE ROLE collie_vault LOGIN NOINHERIT NOBYPASSRLS PASSWORD :'pw';
GRANT CONNECT ON DATABASE collie TO collie_vault;
GRANT USAGE ON SCHEMA public TO collie_vault;
SQL
docker run --rm --network "container:$cid" \
 -e FLYWAY_URL=jdbc:postgresql://127.0.0.1:5432/collie \
 -e FLYWAY_USER=collie_migrator -e FLYWAY_PASSWORD="$migrator" \
 -e FLYWAY_DEFAULT_SCHEMA=public -e FLYWAY_SCHEMAS=public \
 -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true \
 -e FLYWAY_TARGET=1 -e FLYWAY_LOCATIONS=filesystem:/flyway/sql \
 -v "$PWD/db/migrations/V1__init.sql:/flyway/sql/V1__init.sql:ro" \
 flyway/flyway:13.13.0 migrate validate
unset DB_MANIFEST
addr=$(docker port "$cid" 5432/tcp)
export COLLIE_DATABASE_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable"
export COLLIE_IDENTITY_FRESH="$cid"
if [ "${1:-}" = vault ]; then
 COLLIE_VAULT_URL="postgres://collie_vault:$vault@$addr/collie?sslmode=disable" go test -count=1 -v ./internal/secrets/...
 exit 0
fi
go test -count=1 -v ./internal/identity ./cmd/collie-admin
