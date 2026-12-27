-- dbcheck verifies the application catalog. Check cluster-level ownership
-- and the separate maintenance identities as well.
BEGIN READ ONLY;
SET LOCAL search_path = pg_catalog;
WITH ops AS (
    SELECT * FROM pg_roles WHERE rolname IN (:'operator', :'group')
)
SELECT
    (SELECT pg_get_userbyid(datdba) = :'migrator'
     FROM pg_database WHERE datname = current_database())
    AND (SELECT count(*) = CASE WHEN :primary_db THEN 5 ELSE 2 END
         FROM pg_roles WHERE rolname <> 'postgres' AND rolname !~ '^pg_')
    AND (SELECT count(*) = CASE WHEN :primary_db THEN 4 ELSE 2 END
         FROM pg_authid
         WHERE (rolname IN (:'app', :'migrator') OR (:primary_db AND rolname IN (:'vault', :'operator')))
           AND rolinherit = (rolname = :'operator')
           AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
           AND rolcanlogin AND rolpassword LIKE 'SCRAM-SHA-256$%')
    AND (SELECT count(*) = CASE WHEN :primary_db THEN 2 ELSE 0 END FROM ops
         WHERE rolcanlogin = (rolname = :'operator') AND rolinherit = rolcanlogin
           AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))
    -- The only membership touching release roles is operator -> account_ops.
    AND (SELECT count(*) = CASE WHEN :primary_db THEN 1 ELSE 0 END
         FROM pg_auth_members m
         JOIN pg_roles parent ON parent.oid = m.roleid
         JOIN pg_roles child ON child.oid = m.member
         WHERE parent.rolname IN (:'app', :'migrator', :'vault', :'operator', :'group')
            OR child.rolname IN (:'app', :'migrator', :'vault', :'operator', :'group'))
    AND (NOT :primary_db OR EXISTS (
        SELECT FROM pg_auth_members
        WHERE member = (SELECT oid FROM ops WHERE rolname = :'operator')
          AND roleid = (SELECT oid FROM ops WHERE rolname = :'group')
          AND inherit_option AND set_option AND NOT admin_option
    ))
    AND NOT EXISTS (
        SELECT FROM pg_database d
        CROSS JOIN LATERAL aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) acl
        WHERE acl.grantee = 0
    )
    AND NOT EXISTS (
        SELECT FROM ops r WHERE NOT has_database_privilege(r.oid, current_database(), 'CONNECT')
           OR has_database_privilege(r.oid, current_database(), 'CREATE,TEMP,CONNECT WITH GRANT OPTION')
           OR has_schema_privilege(r.oid, 'public', 'USAGE,CREATE')
    )
    AND NOT EXISTS (
        SELECT FROM pg_roles r CROSS JOIN pg_database d
        WHERE r.rolname IN (:'operator', :'group', :'migrator', :'app', :'vault')
          AND d.datallowconn AND d.datname <> current_database()
          AND has_database_privilege(r.oid, d.oid, 'CONNECT')
    )
    AND NOT EXISTS (
        SELECT FROM ops r CROSS JOIN pg_class c
        WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r','p','v','m','f')
          AND (has_table_privilege(r.oid, c.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
               OR has_any_column_privilege(r.oid, c.oid, 'SELECT,INSERT,UPDATE,REFERENCES'))
    )
    AND NOT EXISTS (
        SELECT FROM ops r CROSS JOIN pg_class c
        WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'S'
          AND has_sequence_privilege(r.oid, c.oid, 'USAGE,SELECT,UPDATE')
    )
    AND NOT EXISTS (
        SELECT FROM ops r CROSS JOIN pg_proc p
        WHERE p.pronamespace = 'public'::regnamespace
          AND has_function_privilege(r.oid, p.oid, 'EXECUTE')
    );
COMMIT;
