# Source once in the PostgreSQL entrypoint, as the cluster administrator.
(
    set -eu
    : "${COLLIE_APP_PASSWORD:?COLLIE_APP_PASSWORD is required}"
    : "${COLLIE_MIGRATOR_PASSWORD:?COLLIE_MIGRATOR_PASSWORD is required}"
    psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname collie <<'SQL'
\getenv app_password COLLIE_APP_PASSWORD
\getenv migrator_password COLLIE_MIGRATOR_PASSWORD
BEGIN;
CREATE ROLE collie_migrator LOGIN PASSWORD :'migrator_password';
CREATE ROLE collie_app LOGIN PASSWORD :'app_password';
ALTER SCHEMA public OWNER TO collie_migrator;
REVOKE ALL ON DATABASE collie FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT CONNECT ON DATABASE collie TO collie_migrator, collie_app;
GRANT USAGE ON SCHEMA public TO collie_app;
ALTER ROLE collie_app IN DATABASE collie SET timezone TO 'UTC';
COMMIT;
SQL
)
