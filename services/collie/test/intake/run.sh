#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
project="collie-c2-$(openssl rand -hex 8)"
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
compose up -d --wait db
compose run --rm --no-deps flyway
compose exec -T db psql -X -v ON_ERROR_STOP=1 -U collie_migrator -d collie <<'SQL'
DO $$
BEGIN
  IF (SELECT count(*) FROM flyway_schema_history) <> 1 OR NOT EXISTS (
    SELECT FROM flyway_schema_history WHERE installed_rank=1 AND version='1'
      AND type='SQL' AND script='V1__init.sql' AND success
  ) THEN RAISE EXCEPTION 'unexpected Flyway history'; END IF;
END $$;
INSERT INTO organizations VALUES ('qa','QA'),('other','Other');
INSERT INTO projects VALUES ('qa','p','P'),('qa','q','Q'),('other','p','P');
INSERT INTO project_members VALUES ('qa','p','a','reader',true,false,false);
INSERT INTO source_connections VALUES ('qa','p','a','a',true,1),('qa','p','b','b',true,1);
SQL
endpoint=$(compose port db 5432)
export COLLIE_QA_URL="postgres://collie_app@$endpoint/collie?sslmode=disable"
export PGPASSWORD="$COLLIE_APP_PASSWORD"
env -u COLLIE_MIGRATOR_PASSWORD -u COLLIE_APP_PASSWORD go test -run "^TestRecovery$" -timeout 45s -count=1 -v ./test/intake
