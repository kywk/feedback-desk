-- Reject unsafe installations even when creating the initial reference.
WITH rel AS (
 SELECT * FROM pg_class WHERE relnamespace='public'::regnamespace
), business AS (
 SELECT * FROM rel WHERE relkind IN ('r','p') AND relname <> 'flyway_schema_history'
)
SELECT current_database()=$1::text AND current_user=session_user
 AND current_user=$1||'_app'
 AND current_setting('server_version_num')::int BETWEEN 160000 AND 169999
 AND current_setting('row_security')='on'
 AND (SELECT count(*)=2 FROM pg_roles
      WHERE rolname IN (current_user,$1||'_migrator') AND rolcanlogin
      AND NOT (rolsuper OR rolbypassrls OR rolcreatedb OR rolcreaterole OR rolreplication))
 AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member IN
     (SELECT oid FROM pg_roles WHERE rolname IN (current_user,$1||'_migrator')))
 AND has_database_privilege(current_database(),'CONNECT')
 AND NOT has_database_privilege(current_database(),'CREATE,TEMP,CONNECT WITH GRANT OPTION')
 AND NOT EXISTS (SELECT FROM pg_database WHERE datallowconn AND datname<>current_database()
                 AND has_database_privilege(oid,'CONNECT'))
 AND (SELECT pg_get_userbyid(nspowner)=$1||'_migrator' FROM pg_namespace WHERE nspname='public')
 AND has_schema_privilege('public','USAGE')
 AND NOT EXISTS (SELECT FROM pg_namespace WHERE has_schema_privilege(oid,'CREATE,USAGE WITH GRANT OPTION'))
 AND NOT EXISTS (SELECT FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname NOT IN ('public','information_schema'))
 AND NOT EXISTS (SELECT FROM rel WHERE pg_get_userbyid(relowner)<>$1||'_migrator')
 AND EXISTS (SELECT FROM rel WHERE relname='flyway_schema_history' AND relkind='r'
             AND NOT relrowsecurity AND has_table_privilege(oid,'SELECT')
             AND NOT has_table_privilege(oid,'DELETE')
             AND NOT has_any_column_privilege(oid,'INSERT,UPDATE'))
 AND NOT EXISTS (SELECT FROM rel WHERE relkind IN ('r','p','v','m','f') AND (
     has_table_privilege(oid,'TRUNCATE,TRIGGER,DELETE WITH GRANT OPTION')
     OR has_any_column_privilege(oid,'REFERENCES,SELECT WITH GRANT OPTION,INSERT WITH GRANT OPTION,UPDATE WITH GRANT OPTION')))
 AND EXISTS (SELECT FROM business)
 AND NOT EXISTS (SELECT FROM business b WHERE
     -- Only the credential processor may access secrets, even a single column.
     CASE WHEN $1 IN ('airedale','collie') AND b.relname='secrets' THEN
         has_table_privilege(b.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
         OR has_any_column_privilege(b.oid,'SELECT,INSERT,UPDATE,REFERENCES')
     ELSE
         NOT (has_any_column_privilege(b.oid,'SELECT,INSERT,UPDATE') OR has_table_privilege(b.oid,'DELETE'))
     END
     OR ($1='collie' AND EXISTS (SELECT FROM pg_attribute WHERE attrelid=b.oid AND attname='organization_id' AND NOT attisdropped)
         AND NOT (relrowsecurity AND relforcerowsecurity
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polqual IS NOT NULL)
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polwithcheck IS NOT NULL))))
 -- PUBLIC grants can leave effective app privileges unchanged while exposing data.
 AND NOT EXISTS (SELECT FROM rel r CROSS JOIN LATERAL aclexplode(r.relacl) acl
                 WHERE acl.grantee=0)
 AND NOT EXISTS (SELECT FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid
                 CROSS JOIN LATERAL aclexplode(a.attacl) acl WHERE acl.grantee=0)
