#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
project="collie-schema-$(openssl rand -hex 8)"
export COLLIE_APP_PASSWORD COLLIE_MIGRATOR_PASSWORD
COLLIE_APP_PASSWORD=$(openssl rand -hex 24)
COLLIE_MIGRATOR_PASSWORD=$(openssl rand -hex 24)
override=$(mktemp)
compose() { docker compose -p "$project" -f deploy/compose.yaml -f "$override" "$@"; }
cleanup() {
  compose down -v || { echo "清理失敗 $project" >&2; exit 1; }
  rm -f "$override"
}
trap cleanup EXIT
cat >"$override" <<'YAML'
services:
  db:
    ports: ["127.0.0.1::5432"]
YAML
echo "Isolated project $project"
compose up -d --wait db
sql() { compose exec -T db psql -XAtq -v ON_ERROR_STOP=1 -U collie_migrator -d "$PGDATABASE" "$@"; }
migrate() { compose run --rm --no-deps -e "FLYWAY_URL=jdbc:postgresql://db:5432/$PGDATABASE" flyway; }
check_gate() {
  env -u COLLIE_MIGRATOR_PASSWORD -u COLLIE_APP_PASSWORD COLLIE_TEST_SCHEMA="$1" COLLIE_TEST_GATE="$1" \
    go test -count=1 -run '^Test(CheckSchema|SchemaGate)$' ./internal/platform ./internal/app
}
snapshot() {
  sql -c "SELECT (SELECT count(*) FROM tickets), (SELECT count(*) FROM work_items),
    (SELECT count(*) FROM operation_receipts), state, lease_token,
    (SELECT external_result_id FROM operation_receipts) FROM work_items"
}

export PGDATABASE=collie PGUSER=collie_app PGHOST=127.0.0.1 PGSSLMODE=disable PGPASSWORD="$COLLIE_APP_PASSWORD"
export PGPORT
PGPORT=$(compose port db 5432 | cut -d: -f2)
migrate
check_gate pass
sql <<'SQL'
INSERT INTO organizations VALUES ('qa','QA');
INSERT INTO projects VALUES ('qa','p','P');
INSERT INTO source_connections VALUES ('qa','p','a','a',true,1);
BEGIN;
INSERT INTO tickets VALUES ('qa','p','a','t','42',NULL,NULL,1,'v');
INSERT INTO ticket_versions VALUES ('qa','p','t','v','r1','digest');
COMMIT;
INSERT INTO work_items VALUES ('qa','p','w','t','v','analyze',1);
INSERT INTO operation_receipts (organization_id,project_id,operation_key,work_id,action,
  expected_revision,request_digest,state,external_result_id)
  VALUES ('qa','p','op','w','reply','r1','digest','succeeded','result');
SQL
expected='1|1|1|pending|0|result'
[[ $(snapshot) == "$expected" ]]
compose restart db
compose up -d --wait db
PGPORT=$(compose port db 5432 | cut -d: -f2)
migrate
check_gate pass
[[ $(snapshot) == "$expected" ]]
if sql -c 'SET ROLE collie_app; CREATE TABLE public.forbidden(id int)'; then exit 1; fi

# Each fault gets a private copy. Never repair a failed migration or restore privileges.
fault() {
  local name=$1
  sql -c "CREATE DATABASE $name TEMPLATE collie"
  local PGDATABASE=$name
  export PGDATABASE
  sql -c "REVOKE ALL ON DATABASE $name FROM PUBLIC; GRANT CONNECT ON DATABASE $name TO collie_app"
  check_gate pass
  sql -c "$2"
  local before
  before=$(snapshot)
  if [[ ${3:-} == reject ]] && migrate; then
    echo "unexpected deployment success: $name" >&2
    exit 1
  fi
  check_gate fail
  echo "$name before=$before after=$(snapshot)"
  [[ $before == "$expected" && $(snapshot) == "$before" ]]
}
fault bad_crc "UPDATE flyway_schema_history SET checksum=0" reject
fault wrong_version "UPDATE flyway_schema_history SET version='2'"
fault extra "INSERT INTO flyway_schema_history SELECT 2,'2',description,type,script,checksum,installed_by,installed_on,execution_time,success FROM flyway_schema_history"
fault failed "UPDATE flyway_schema_history SET success=false"
fault unmanaged "DROP TABLE flyway_schema_history" reject
fault missing_table "DROP TABLE agent_tasks"
fault missing_index "DROP INDEX work_expired"
fault missing_fk "ALTER TABLE agent_tasks DROP CONSTRAINT agent_tasks_organization_id_project_id_work_id_fkey"
fault missing_column "ALTER TABLE agent_tasks DROP COLUMN original"
fault insufficient "REVOKE UPDATE (generation) ON agent_tasks FROM collie_app"
fault excessive "GRANT UPDATE (original) ON agent_tasks TO collie_app"
