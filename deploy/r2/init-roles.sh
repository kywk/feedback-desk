#!/bin/sh
set -eu

export R2_MIGRATOR_ROLE="${POSTGRES_DB}_migrator"
export R2_APP_ROLE="${POSTGRES_DB}_app"
: "${R2_MIGRATOR_PASSWORD:?required}" "${R2_APP_PASSWORD:?required}"

# The Postgres entrypoint runs this only when it initializes a new cluster.
psql -X --no-password -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
\getenv db POSTGRES_DB
\getenv migrator R2_MIGRATOR_ROLE
\getenv app R2_APP_ROLE
\getenv migrator_password R2_MIGRATOR_PASSWORD
\getenv app_password R2_APP_PASSWORD

BEGIN;
CREATE ROLE :"migrator" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE
    NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD :'migrator_password';
CREATE ROLE :"app" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE
    NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD :'app_password';

SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', datname)
FROM pg_catalog.pg_database
\gexec

ALTER DATABASE :"db" OWNER TO :"migrator";
ALTER SCHEMA public OWNER TO :"migrator";
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT CONNECT ON DATABASE :"db" TO :"app";
GRANT USAGE ON SCHEMA public TO :"app";
COMMIT;
SQL
