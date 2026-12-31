-- Classify the catalog before any role or migration changes.
BEGIN READ ONLY;
SET LOCAL search_path = pg_catalog;
SELECT system_identifier::text || '|' || CASE
    WHEN current_setting('server_version_num') <> '160016' THEN 'wrong-postgres'
    WHEN current_database() <> :'db' OR current_user <> 'postgres' THEN 'wrong-database'
    WHEN current_setting('data_directory') <> :'pg_mount'
         AND NOT starts_with(current_setting('data_directory'), :'pg_mount' || '/')
         THEN 'wrong-data-directory'
    WHEN EXISTS (
        SELECT FROM pg_tablespace WHERE spcname NOT IN ('pg_default', 'pg_global')
    ) THEN 'unmanaged'
    WHEN to_regnamespace('public') IS NULL THEN 'unmanaged'
    WHEN EXISTS (
        SELECT FROM pg_database WHERE datname NOT IN ('postgres', 'template0', 'template1', :'db')
    ) THEN 'unmanaged'
    WHEN to_regclass('public.flyway_schema_history') IS NOT NULL THEN 'history'
    WHEN EXISTS (
        SELECT FROM pg_namespace
        WHERE nspname NOT IN ('pg_catalog', 'pg_toast', 'information_schema', 'public')
    ) OR EXISTS (
        SELECT FROM pg_depend
        WHERE refclassid = 'pg_namespace'::regclass
          AND refobjid = to_regnamespace('public')
    ) OR EXISTS (
        SELECT FROM pg_extension WHERE extname <> 'plpgsql'
    ) OR EXISTS (
        SELECT FROM pg_largeobject_metadata
    ) OR EXISTS (
        SELECT FROM pg_foreign_data_wrapper
    ) OR EXISTS (
        SELECT FROM pg_event_trigger
    ) OR EXISTS (
        SELECT FROM pg_publication
    ) OR EXISTS (
        SELECT FROM pg_subscription
    ) OR EXISTS (
        SELECT FROM pg_roles WHERE rolname <> 'postgres' AND rolname !~ '^pg_'
    ) OR EXISTS (
        SELECT FROM pg_database
        WHERE datname = :'db' AND pg_get_userbyid(datdba) <> 'postgres'
    ) THEN 'unmanaged'
    ELSE 'empty'
END FROM pg_control_system();
COMMIT;
