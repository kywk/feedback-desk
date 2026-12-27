-- Reject unsafe installations even when creating the initial reference.
WITH rel AS (
 SELECT * FROM pg_class WHERE relnamespace='public'::regnamespace
), business AS (
 SELECT * FROM rel WHERE relkind IN ('r','p') AND relname <> 'flyway_schema_history'
), vault AS (
 SELECT * FROM pg_roles WHERE rolname='collie_vault'
), expected(tbl,priv,col) AS (
 VALUES ('secrets','SELECT',NULL::text),
        ('vault_versions','SELECT',NULL), ('vault_versions','INSERT',NULL),
        ('vault_receipts','SELECT',NULL), ('vault_receipts','INSERT',NULL),
        ('vault_master','SELECT',NULL)
 UNION ALL
 SELECT tbl,priv,unnest(string_to_array(cols,','))
 FROM (VALUES
   ('secrets','INSERT','id,organization_id,provider,key_version,ciphertext,secret_ref'),
   ('secrets','UPDATE','key_version,ciphertext,secret_ref,rotated_at'),
   ('vault_master','INSERT','id,key_version'),
   ('vault_master','UPDATE','key_version'),
   ('audit_logs','INSERT','id,organization_id,actor_ref,action,target_ref,trace_id,outcome'),
   ('system_audit','INSERT','id,actor_ref,action,target_ref,trace_id,outcome')
 ) AS columns(tbl,priv,cols)
), actual AS (
 SELECT tbl::text,privilege_type,col::text,is_grantable
 FROM (
   SELECT relname AS tbl,NULL::name AS col,relacl AS permissions FROM rel
   UNION ALL
   SELECT relname,attname,attacl FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid
 ) grants CROSS JOIN LATERAL aclexplode(permissions) acl
 JOIN vault v ON v.oid=acl.grantee
)
-- $1 identifies the release and its roles. $2 is the expected PostgreSQL database.
SELECT current_database()=$2::text AND current_user=session_user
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
     CASE WHEN $1 IN ('airedale','collie') AND b.relname='secrets'
       OR $1='collie' AND b.relname IN ('vault_versions','vault_receipts','vault_master') THEN
         has_table_privilege(b.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
         OR has_any_column_privilege(b.oid,'SELECT,INSERT,UPDATE,REFERENCES')
     ELSE
         NOT (has_any_column_privilege(b.oid,'SELECT,INSERT,UPDATE') OR has_table_privilege(b.oid,'DELETE'))
     END
     OR ($1 IN ('airedale','collie') AND
         (($1='airedale' AND b.relname='organizations') OR EXISTS
          (SELECT FROM pg_attribute WHERE attrelid=b.oid AND attname='organization_id' AND NOT attisdropped))
         AND NOT (relrowsecurity AND relforcerowsecurity
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polqual IS NOT NULL)
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polwithcheck IS NOT NULL))))
 -- An old reporting-only V1 cannot be trusted even with its matching old manifest.
 AND ($1<>'airedale' OR (
     (SELECT count(*)=9 FROM business WHERE relname IN
        ('organizations','reports','source_bindings','source_refs','tickets','tasks',
         'task_attempts','operation_receipts','outbox_events'))
     AND NOT EXISTS (SELECT FROM pg_proc p WHERE pronamespace='public'::regnamespace
       AND (prosecdef OR pg_get_userbyid(proowner)<>'airedale_migrator'
            OR EXISTS (SELECT FROM aclexplode(coalesce(proacl,acldefault('f',proowner))) WHERE grantee=0)))
 ))
 -- PUBLIC grants can leave effective app privileges unchanged while exposing data.
 AND NOT EXISTS (SELECT FROM rel r CROSS JOIN LATERAL aclexplode(r.relacl) acl
                 WHERE acl.grantee=0)
 AND NOT EXISTS (SELECT FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid
                 CROSS JOIN LATERAL aclexplode(a.attacl) acl WHERE acl.grantee=0)
 -- Reject partial installations too. Without memberships or PUBLIC grants,
 -- direct table and column ACLs are the complete privilege set.
 AND ($1<>'collie' OR NOT EXISTS (
   SELECT FROM rel WHERE relname IN ('vault_versions','vault_receipts','vault_master')
 ) OR EXISTS (
   SELECT FROM vault v WHERE v.rolcanlogin
   AND NOT (v.rolsuper OR v.rolbypassrls OR v.rolcreatedb OR v.rolcreaterole OR v.rolreplication)
   AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member=v.oid OR roleid=v.oid)
   AND has_database_privilege(v.oid,current_database(),'CONNECT')
   AND NOT has_database_privilege(v.oid,current_database(),'CREATE,TEMP,CONNECT WITH GRANT OPTION')
   AND NOT EXISTS (SELECT FROM pg_database d WHERE d.datallowconn AND d.datname<>current_database()
                   AND has_database_privilege(v.oid,d.oid,'CONNECT'))
   AND has_schema_privilege(v.oid,'public','USAGE')
   AND NOT EXISTS (SELECT FROM pg_namespace n WHERE has_schema_privilege(v.oid,n.oid,'CREATE,USAGE WITH GRANT OPTION'))
   AND (SELECT count(*)=6 FROM business WHERE relname IN
        ('secrets','vault_versions','vault_receipts','vault_master','audit_logs','system_audit'))
   AND NOT EXISTS ((SELECT * FROM actual EXCEPT SELECT *,false FROM expected)
                   UNION ALL
                   (SELECT *,false FROM expected EXCEPT SELECT * FROM actual))
   AND (SELECT count(*)=3 FROM business b WHERE relname IN ('secrets','vault_versions','vault_receipts')
        AND relrowsecurity AND relforcerowsecurity
        AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polroles=ARRAY[v.oid]
                    AND polcmd='*' AND polqual IS NOT NULL AND polwithcheck IS NOT NULL))
   AND (SELECT count(*)=2 FROM pg_proc p WHERE p.pronamespace='public'::regnamespace
        AND p.oid::regprocedure::text IN ('public.scope_id(text)','public.vault_authorize(uuid,uuid,text,uuid)')
        AND has_function_privilege(v.oid,p.oid,'EXECUTE'))
   AND NOT EXISTS (SELECT FROM pg_proc p WHERE p.pronamespace='public'::regnamespace AND (
        has_function_privilege(v.oid,p.oid,'EXECUTE WITH GRANT OPTION')
        OR (has_function_privilege(v.oid,p.oid,'EXECUTE') AND p.oid::regprocedure::text NOT IN
            ('public.scope_id(text)','public.vault_authorize(uuid,uuid,text,uuid)'))
        OR (p.proname='vault_authorize' AND has_function_privilege(p.oid,'EXECUTE'))
        OR EXISTS (SELECT FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) WHERE grantee=0)))
 ))
