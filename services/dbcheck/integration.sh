#!/bin/bash
# Only a new, disposable cluster. Leave the container intact on failure.
set -eu
cd "$(dirname "$0")"
unset GOROOT
export GOWORK=off
migrations=$PWD/testdata
if [[ ${1:-} == vault ]]; then
  migrations=${2:-$PWD/../collie/db/migrations}
  test -f "$migrations/V1__init.sql"
fi
export POSTGRES_PASSWORD=$(openssl rand -hex 24)
id=$(docker run -d --pull=never -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:16.11-alpine)
echo "dbcheck test container $id"
for i in {1..60}; do
  if docker exec "$id" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
sql() { docker exec -i "$id" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d "$1"; }
sql postgres <<SQL
CREATE DATABASE collie;
CREATE DATABASE receiver;
CREATE ROLE collie_migrator LOGIN PASSWORD '$POSTGRES_PASSWORD';
CREATE ROLE collie_app LOGIN PASSWORD '$POSTGRES_PASSWORD';
REVOKE ALL ON DATABASE postgres,template1,receiver,collie FROM PUBLIC;
GRANT CONNECT ON DATABASE collie TO collie_migrator,collie_app;
SQL
sql collie <<'SQL'
ALTER SCHEMA public OWNER TO collie_migrator;
SQL
if [[ ${1:-} == vault ]]; then
  sql collie <<'SQL'
CREATE ROLE collie_vault LOGIN;
GRANT CONNECT ON DATABASE collie TO collie_vault;
GRANT USAGE ON SCHEMA public TO collie_vault;
SQL
fi
FLYWAY_PASSWORD="$POSTGRES_PASSWORD" docker run --rm --pull=never --network "container:$id" \
  -v "$migrations:/flyway/sql:ro" -e FLYWAY_PASSWORD flyway/flyway:13.13.0 \
  -url=jdbc:postgresql://127.0.0.1:5432/collie -user=collie_migrator migrate
port=$(docker port "$id" 5432/tcp)
export DATABASE_URL="postgres://collie_app:$POSTGRES_PASSWORD@$port/collie?sslmode=disable"
tmp=$(mktemp -d)
go build -o "$tmp/check" ./cmd/dbcheck
check() { "$tmp/check" "$1" collie "$tmp/manifest.json"; }
check snapshot
check verify
if check snapshot; then exit 1; fi
DBCHECK_TEST=1 go test -count=1 ./...
reject_snapshot() {
  echo "$1" | sql collie
  # A changed fingerprint alone must not account for rejection.
  if "$tmp/check" snapshot collie "$tmp/unsafe.json" 2>"$tmp/error"; then echo "unexpected snapshot: $1"; exit 1; fi
  grep -Fx 'unsafe database identity, privileges or schema' "$tmp/error"
  echo "$2" | sql collie
  check verify
}
reject_snapshot 'GRANT DELETE ON secrets TO collie_app' 'REVOKE DELETE ON secrets FROM collie_app'
reject_snapshot 'GRANT SELECT(ciphertext) ON secrets TO collie_app' 'REVOKE SELECT(ciphertext) ON secrets FROM collie_app'
reject_snapshot 'ALTER TABLE secrets NO FORCE ROW LEVEL SECURITY' 'ALTER TABLE secrets FORCE ROW LEVEL SECURITY'
if [[ ${1:-} == vault ]]; then
  for tbl in vault_master vault_versions vault_receipts; do
    reject_snapshot "GRANT SELECT ON $tbl TO collie_app" "REVOKE SELECT ON $tbl FROM collie_app"
    reject_snapshot "GRANT DELETE ON $tbl TO collie_vault" "REVOKE DELETE ON $tbl FROM collie_vault"
  done
  reject_snapshot 'GRANT SELECT(input_mac) ON vault_receipts TO collie_app' 'REVOKE SELECT(input_mac) ON vault_receipts FROM collie_app'
  reject_snapshot 'ALTER ROLE collie_vault BYPASSRLS' 'ALTER ROLE collie_vault NOBYPASSRLS'
  reject_snapshot 'GRANT collie_app TO collie_vault' 'REVOKE collie_app FROM collie_vault'
  reject_snapshot 'GRANT CONNECT ON DATABASE receiver TO collie_vault' 'REVOKE CONNECT ON DATABASE receiver FROM collie_vault'
  reject_snapshot 'GRANT UPDATE(row_version) ON vault_master TO collie_vault' 'REVOKE UPDATE(row_version) ON vault_master FROM collie_vault'
  reject_snapshot 'REVOKE INSERT ON vault_versions FROM collie_vault' 'GRANT INSERT ON vault_versions TO collie_vault'
  reject_snapshot 'REVOKE INSERT(outcome) ON system_audit FROM collie_vault' 'GRANT INSERT(outcome) ON system_audit TO collie_vault'
  reject_snapshot 'GRANT SELECT ON users TO collie_vault' 'REVOKE SELECT ON users FROM collie_vault'
  reject_snapshot 'REVOKE EXECUTE ON FUNCTION scope_id(text) FROM collie_vault' 'GRANT EXECUTE ON FUNCTION scope_id(text) TO collie_vault'
  # PUBLIC still supplies USAGE. Verify must detect the direct ACL change.
  sql collie <<< 'REVOKE USAGE ON SCHEMA public FROM collie_vault'
  if check verify; then echo 'missed vault schema grant change'; exit 1; fi
  sql collie <<< 'GRANT USAGE ON SCHEMA public TO collie_vault'
  check verify
  docker rm -fv "$id"
  exit 0
fi
reject() {
  echo "$1" | sql collie
  if check verify; then echo "unexpected pass: $1"; exit 1; fi
  echo "$2" | sql collie
  check verify
}
reject 'GRANT CONNECT ON DATABASE receiver TO PUBLIC' 'REVOKE CONNECT ON DATABASE receiver FROM PUBLIC'
reject "GRANT UPDATE(label) ON sample TO collie_app" "REVOKE UPDATE(label) ON sample FROM collie_app"
reject "REVOKE INSERT ON sample FROM collie_app" "GRANT INSERT ON sample TO collie_app"
reject "ALTER TABLE sample RENAME TO missing" "ALTER TABLE missing RENAME TO sample"
reject "ALTER TABLE flyway_schema_history RENAME TO missing" "ALTER TABLE missing RENAME TO flyway_schema_history"
reject 'GRANT UPDATE(label) ON sample TO PUBLIC' 'REVOKE UPDATE(label) ON sample FROM PUBLIC'
reject 'GRANT INSERT(version) ON flyway_schema_history TO collie_app' 'REVOKE INSERT(version) ON flyway_schema_history FROM collie_app'
reject 'GRANT collie_migrator TO collie_app' 'REVOKE collie_migrator FROM collie_app'
reject 'ALTER ROLE collie_app BYPASSRLS' 'ALTER ROLE collie_app NOBYPASSRLS'
reject 'ALTER TABLE sample DISABLE ROW LEVEL SECURITY' 'ALTER TABLE sample ENABLE ROW LEVEL SECURITY'
reject 'ALTER POLICY scoped ON sample USING (true)' "ALTER POLICY scoped ON sample USING (organization_id=current_setting('app.organization_id',true)::uuid)"
reject 'ALTER TABLE sample ALTER label SET NOT NULL' 'ALTER TABLE sample ALTER label DROP NOT NULL'
reject 'UPDATE flyway_schema_history SET checksum=checksum+1' 'UPDATE flyway_schema_history SET checksum=checksum-1'
reject "UPDATE flyway_schema_history SET version='2'" "UPDATE flyway_schema_history SET version='1'"
reject 'UPDATE flyway_schema_history SET success=false' 'UPDATE flyway_schema_history SET success=true'
docker rm -fv "$id"
