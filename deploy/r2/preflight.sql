-- Read-only classification before Flyway. Existing volumes require a history
-- even if all of their user objects have been removed.
BEGIN READ ONLY;
SELECT CASE
    WHEN current_setting('server_version_num') <> '160011' THEN 'wrong-postgres'
    WHEN to_regnamespace('public') IS NULL THEN 'unmanaged'
    WHEN to_regclass('public.flyway_schema_history') IS NOT NULL THEN 'history'
    WHEN EXISTS (
        SELECT FROM pg_catalog.pg_namespace
        WHERE nspname NOT IN ('pg_catalog', 'pg_toast', 'information_schema', 'public')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_depend
        WHERE refclassid = 'pg_catalog.pg_namespace'::regclass
          AND refobjid = to_regnamespace('public')
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_extension WHERE extname <> 'plpgsql'
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_largeobject_metadata
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_foreign_data_wrapper
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_event_trigger
    ) OR EXISTS (
        SELECT FROM pg_catalog.pg_publication
    ) THEN 'unmanaged'
    ELSE 'empty'
END;
COMMIT;
