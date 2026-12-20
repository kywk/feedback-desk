#!/bin/sh
# Run from services/collie. Never accept a caller-supplied database.
set -eu
unset GOROOT
export GOWORK=off
vault=$(openssl rand -hex 24)
pw=$(openssl rand -hex 24)
migrator=$(openssl rand -hex 24)
cid=$(docker run -d -p 127.0.0.1::5432 \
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
docker run --rm --network "container:$cid" \
 -e FLYWAY_URL=jdbc:postgresql://127.0.0.1:5432/collie \
 -e FLYWAY_USER=collie_migrator -e FLYWAY_PASSWORD="$migrator" \
 -e FLYWAY_DEFAULT_SCHEMA=public -e FLYWAY_SCHEMAS=public \
 -e FLYWAY_CREATE_SCHEMAS=false -e FLYWAY_CLEAN_DISABLED=true \
 -e FLYWAY_TARGET=1 -e FLYWAY_LOCATIONS=filesystem:/flyway/sql \
 -v "$PWD/db/migrations/V1__init.sql:/flyway/sql/V1__init.sql:ro" \
 flyway/flyway:13.13.0 migrate validate
COLLIE_OPS_PASSWORD=$(openssl rand -hex 24)
export COLLIE_OPS_PASSWORD COLLIE_OPS_USER=fixture_ops
docker exec -i -e COLLIE_OPS_PASSWORD "$cid" psql -X -v ON_ERROR_STOP=1 -U postgres -d collie <<'SQL'
\getenv ops_password COLLIE_OPS_PASSWORD
CREATE ROLE collie_account_ops NOLOGIN;
CREATE ROLE fixture_ops LOGIN PASSWORD :'ops_password' IN ROLE collie_account_ops;
GRANT CONNECT ON DATABASE collie TO fixture_ops;
SQL
unset DB_MANIFEST
addr=$(docker port "$cid" 5432/tcp)
export COLLIE_DATABASE_URL="postgres://collie_app:$pw@$addr/collie?sslmode=disable"
export COLLIE_IDENTITY_FRESH="$cid"
if [ "${1:-}" = management ]; then
 # Scope isolation requires an empty organizations table.
 COLLIE_V1_FIXTURE=1 PGPORT="${addr##*:}" PGPASSWORD="$pw" \
 go test -count=1 -v -run '^TestScope' ./internal/platform
 # TestConnectionManagement needs a real secret in each tenant.
 docker exec -i "$cid" psql -X -v ON_ERROR_STOP=1 -U collie_app -d collie <<'SQL'
INSERT INTO organizations(id,slug,name,state) VALUES
 ('00000000-0000-7000-8000-000000000005','local-org','Local','active'),
 ('00000000-0000-7000-8000-000000000007','foreign-org','Foreign','active');
SQL
 docker exec -i "$cid" psql -X -v ON_ERROR_STOP=1 -U collie_vault -d collie <<'SQL'
BEGIN;
SET LOCAL app.user_id = '00000000-0000-7000-8000-000000000009';
SET LOCAL app.organization_id = '00000000-0000-7000-8000-000000000005';
INSERT INTO secrets(id,organization_id,provider,key_version,secret_ref)
 VALUES ('00000000-0000-7000-8000-000000000006',scope_id('app.organization_id'),'external','v1','fixture/a');
SET LOCAL app.organization_id = '00000000-0000-7000-8000-000000000007';
INSERT INTO secrets(id,organization_id,provider,key_version,secret_ref)
 VALUES ('00000000-0000-7000-8000-000000000008',scope_id('app.organization_id'),'external','v1','fixture/b');
COMMIT;
SQL
 T04_TEST_DATABASE_URL="$COLLIE_DATABASE_URL" T05_TEST_DATABASE_URL="$COLLIE_DATABASE_URL" \
 go test -count=1 -v ./cmd/collie-management ./internal/workspace ./internal/template
 exit 0
fi
if [ "${1:-}" = vault ]; then
 DB_MANIFEST="$PWD/db/manifest.json" COLLIE_VAULT_URL="postgres://collie_vault:$vault@$addr/collie?sslmode=disable" go test -count=1 -v ./internal/secrets/...
 exit 0
fi
go test -count=1 -v ./internal/identity ./cmd/collie-admin
