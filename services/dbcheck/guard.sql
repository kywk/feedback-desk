-- Reject unsafe installations even when creating the initial reference.
WITH rel AS (
 SELECT * FROM pg_class WHERE relnamespace='public'::regnamespace
), business AS (
 SELECT * FROM rel WHERE relkind IN ('r','p') AND relname <> 'flyway_schema_history'
), vault AS (
 SELECT * FROM pg_roles WHERE rolname=$1||'_vault'
), collie_expected(tbl,priv,col) AS (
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
), expected AS (
 SELECT * FROM collie_expected WHERE $1='collie'
 UNION ALL
 SELECT 'vault_versions','SELECT',NULL WHERE $1='airedale'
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
     WHEN $1='airedale' AND b.relname='vault_versions' THEN
         has_table_privilege(b.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
         OR has_any_column_privilege(b.oid,'SELECT,UPDATE,REFERENCES')
         OR ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
                  AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'INSERT')
                  ORDER BY attname::text COLLATE "C")
            <> ARRAY['ciphertext','key_version','master_version','organization_id','secret_id']
     ELSE
         NOT (has_any_column_privilege(b.oid,'SELECT,INSERT,UPDATE') OR has_table_privilege(b.oid,'DELETE'))
     END
     OR ($1 IN ('airedale','collie') AND
         (($1='airedale' AND b.relname='organizations') OR EXISTS
          (SELECT FROM pg_attribute WHERE attrelid=b.oid AND attname='organization_id' AND NOT attisdropped))
         AND NOT (relrowsecurity AND relforcerowsecurity
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polqual IS NOT NULL)
             AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polwithcheck IS NOT NULL))))
 -- A pre-SDLC V1 cannot be trusted even with its matching old manifest.
 AND ($1<>'airedale' OR (
     (SELECT count(*)=25 FROM business WHERE relname IN
        ('decisions','decision_votes','decision_resources','organizations','reports','source_bindings','source_refs','tickets','tasks',
         'task_attempts','operation_receipts','outbox_events','vault_secrets','vault_versions',
         'vault_master','connections','connection_grants','repositories',
         'workflows','workflow_versions','workflow_resource_versions','work_items','stage_visits','item_dependencies','item_repositories'))
     AND (SELECT count(*)=1 FROM business b WHERE relname='decision_resources'
         AND has_table_privilege(b.oid,'SELECT')
         AND NOT has_table_privilege(b.oid,'UPDATE,DELETE')
         AND NOT has_any_column_privilege(b.oid,'INSERT')
         AND ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
                   AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'UPDATE')) = ARRAY['id']
         AND (SELECT count(*)=1 AND bool_and(polcmd='*' AND polqual IS NOT NULL
                   AND pg_get_expr(polwithcheck,polrelid)='false')
              FROM pg_policy WHERE polrelid=b.oid))
     AND (SELECT count(*)=3 FROM business b WHERE relname IN ('delivery_plans','delivery_evidence','delivery_bindings')
         AND has_table_privilege(oid,'SELECT') AND NOT has_table_privilege(oid,'DELETE,UPDATE')
         AND has_any_column_privilege(oid,'INSERT')=(relname='delivery_plans')
         AND (relname='delivery_plans' OR (SELECT count(*)=1 FROM pg_policy WHERE polrelid=b.oid AND pg_get_expr(polwithcheck,polrelid)='false'))
         AND ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
                   AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'UPDATE') ORDER BY attname)
             = CASE relname WHEN 'delivery_plans' THEN ARRAY['body','revision']
               WHEN 'delivery_bindings' THEN ARRAY['ticket_id'] ELSE ARRAY['id'] END)
     AND (SELECT count(*)=4 FROM business WHERE relname IN
         ('notification_preferences','notification_escalations','notification_events','item_state_events')
         AND has_table_privilege(oid,'SELECT') AND has_table_privilege(oid,'INSERT')
         AND NOT has_any_column_privilege(oid,'UPDATE') AND NOT has_table_privilege(oid,'DELETE'))
     AND EXISTS (SELECT FROM pg_policy WHERE polrelid=to_regclass('public.notification_preferences')
         AND polname='edit_defaults' AND NOT polpermissive AND polcmd='a' AND polwithcheck IS NOT NULL)
     AND (SELECT count(*)=2 FROM pg_trigger WHERE tgenabled='O' AND NOT tgisinternal
         AND (tgrelid,tgname) IN ((to_regclass('public.work_items'),'capture_state'),(to_regclass('public.outbox_events'),'sdlc_once')))
     AND EXISTS (SELECT FROM business WHERE relname='context_records'
         AND has_table_privilege(oid,'SELECT') AND has_table_privilege(oid,'INSERT')
         AND NOT has_any_column_privilege(oid,'UPDATE') AND NOT has_table_privilege(oid,'DELETE'))
     AND EXISTS (SELECT FROM business WHERE relname='repository_instructions'
         AND has_table_privilege(oid,'SELECT') AND NOT has_any_column_privilege(oid,'INSERT')
         AND NOT has_table_privilege(oid,'DELETE') AND (SELECT count(*)=1 FROM pg_policy
             WHERE polrelid=business.oid AND pg_get_expr(polwithcheck,polrelid)='false'))
     AND (SELECT count(*)=2 FROM pg_policy WHERE polrelid=to_regclass('public.workflow_resource_versions')
         AND polname IN ('activate_rule','revoke_rule') AND polwithcheck IS NOT NULL)
     AND (SELECT count(*)=2 FROM pg_attribute
          WHERE attrelid=to_regclass('public.dispatch_sources') AND NOT attisdropped
          AND attname IN ('health_observed_at','health_expires_at') AND atttypid='timestamptz'::regtype
          AND NOT attnotnull AND NOT atthasdef)
     AND (SELECT count(*)=9 FROM business b WHERE relname IN
         ('dispatch_evidence','dispatch_sources','dispatch_settings','dispatch_previews','dispatch_reviews','dispatch_skills',
          'dispatch_runs','dispatch_budget','workflow_resource_versions')
         AND has_table_privilege(b.oid,'SELECT') AND NOT has_table_privilege(b.oid,'DELETE,UPDATE')
         AND has_any_column_privilege(b.oid,'INSERT')=(relname NOT IN ('dispatch_sources','dispatch_reviews','dispatch_evidence'))
         AND ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
                   AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'UPDATE') ORDER BY attname)
             = CASE relname WHEN 'dispatch_settings' THEN ARRAY['revision','settings']
               WHEN 'dispatch_previews' THEN ARRAY[]::text[] WHEN 'dispatch_budget' THEN ARRAY['reserved','spent']
               WHEN 'dispatch_runs' THEN ARRAY['acceptance','monitor','released_at'] WHEN 'workflow_resource_versions' THEN ARRAY['state']
               WHEN 'dispatch_skills' THEN ARRAY['enabled','evidence_id','review'] ELSE ARRAY['id'] END)
     AND (SELECT count(*)=1 AND bool_and(polcmd='*' AND polqual IS NOT NULL
                   AND pg_get_expr(polwithcheck,polrelid)='false')
          FROM pg_policy WHERE polrelid=to_regclass('public.dispatch_evidence'))
     AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('public.dispatch_runs')
          AND tgname='guard' AND tgenabled='O' AND NOT tgisinternal)
     AND (SELECT count(*)=2 FROM pg_attribute WHERE attrelid=to_regclass('public.task_attempts')
          AND attname IN ('deadline_at','lease_seconds') AND attnotnull AND NOT attisdropped
          AND NOT has_column_privilege(attrelid,attnum,'UPDATE'))
     AND (SELECT count(*)=2 FROM business b JOIN pg_attribute a ON a.attrelid=b.oid
          WHERE b.relname IN ('audit_logs','system_audit') AND a.attname='membership_change'
          AND NOT a.attisdropped AND a.atttypid='jsonb'::regtype
          AND has_column_privilege(b.oid,a.attnum,'INSERT')
          AND NOT has_any_column_privilege(b.oid,'UPDATE') AND NOT has_table_privilege(b.oid,'DELETE'))
     AND EXISTS (SELECT FROM pg_policy WHERE polrelid=to_regclass('public.auth_assignment_index')
          AND polname='revoke_member' AND polcmd='r' AND polqual IS NOT NULL)
     AND (SELECT count(*)=2 FROM business b WHERE relname IN ('organization_groups','organization_group_members')
          AND has_table_privilege(oid,'SELECT') AND has_table_privilege(oid,'DELETE')
          AND has_any_column_privilege(oid,'INSERT')
          AND ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
              AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'UPDATE'))
              = CASE WHEN relname='organization_groups' THEN ARRAY['name'] ELSE ARRAY[]::text[] END
          AND (SELECT count(*)=1 AND bool_and(polname='directory_admin' AND polcmd='*')
               FROM pg_policy WHERE polrelid=b.oid))
     AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('public.organization_groups')
          AND tgname='version' AND tgenabled='O')
     AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid=to_regclass('public.organization_group_members')
          AND contype='f' AND array_length(conkey,1)=2 AND convalidated)
     AND (SELECT count(*)=2 FROM business b WHERE relname IN ('favorite_sets','workspace_favorites')
          AND has_table_privilege(oid,'SELECT') AND has_any_column_privilege(oid,'INSERT')
          AND has_table_privilege(oid,'DELETE')=(relname='workspace_favorites')
          AND has_any_column_privilege(oid,'UPDATE')=(relname='favorite_sets')
          AND (SELECT count(*)=2 FROM pg_policy WHERE polrelid=b.oid AND polname IN ('owner','revoke')))
     AND (SELECT count(*)=3 FROM pg_trigger t JOIN business b ON b.oid=t.tgrelid
          WHERE tgname='revoke_favorites' AND tgenabled='O'
          AND b.relname IN ('organization_members','workspace_members','workspaces'))
     AND (SELECT count(*)=2 FROM pg_trigger WHERE tgname='responsibility' AND tgenabled='O'
          AND NOT tgisinternal AND tgrelid IN (to_regclass('public.work_items'),to_regclass('public.decisions')))
     AND (SELECT count(*)=2 FROM business b JOIN pg_attribute a ON a.attrelid=b.oid
          WHERE b.relname IN ('work_items','decisions') AND a.attname='responsibility_since'
          AND NOT a.attisdropped AND NOT has_column_privilege(b.oid,a.attnum,'UPDATE'))
     AND EXISTS (SELECT FROM business b WHERE relname='decisions'
         AND ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid=b.oid AND attnum>0
                   AND NOT attisdropped AND has_column_privilege(b.oid,attnum,'UPDATE') ORDER BY attname)
             = ARRAY['assignee','confirmed_current','history','revision','state'])
     AND (SELECT count(*)=2 FROM business b JOIN pg_attribute a ON a.attrelid=b.oid
          WHERE (b.relname,a.attname) IN (('work_items','manual_detail'),('tickets','manual_delivery'))
            AND NOT a.attisdropped AND a.atttypid='jsonb'::regtype
            AND a.attnotnull=(b.relname='work_items')
            AND has_column_privilege(b.oid,a.attnum,'UPDATE'))
     AND NOT EXISTS (SELECT FROM business WHERE relname IN
         ('decisions','decision_votes','workflows','workflow_versions','work_items','stage_visits','item_dependencies','item_repositories')
         AND (NOT has_table_privilege(oid,'SELECT') OR NOT has_table_privilege(oid,'INSERT')
           OR has_table_privilege(oid,'UPDATE,DELETE')
           OR (relname NOT IN ('decisions','workflows','work_items') AND has_any_column_privilege(oid,'UPDATE'))))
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
 AND ($1 NOT IN ('airedale','collie') OR NOT EXISTS (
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
   AND ($1='airedale' OR (SELECT count(*)=6 FROM business WHERE relname IN
        ('secrets','vault_versions','vault_receipts','vault_master','audit_logs','system_audit')))
   AND NOT EXISTS ((SELECT * FROM actual EXCEPT SELECT *,false FROM expected)
                   UNION ALL
                   (SELECT *,false FROM expected EXCEPT SELECT * FROM actual))
   AND (($1='airedale' AND EXISTS (
        SELECT FROM pg_policy WHERE polrelid=to_regclass('public.vault_versions')
        AND polroles=ARRAY[v.oid] AND polcmd='r' AND polqual IS NOT NULL
   )) OR ($1='collie' AND (SELECT count(*)=3 FROM business b WHERE relname IN ('secrets','vault_versions','vault_receipts')
        AND relrowsecurity AND relforcerowsecurity
        AND EXISTS (SELECT FROM pg_policy WHERE polrelid=b.oid AND polroles=ARRAY[v.oid]
                    AND polcmd='*' AND polqual IS NOT NULL AND polwithcheck IS NOT NULL))))
   AND (SELECT count(*)=CASE WHEN $1='airedale' THEN 1 ELSE 2 END FROM pg_proc p WHERE p.pronamespace='public'::regnamespace
        AND (p.oid::regprocedure::text='public.scope_id(text)' OR
             ($1='collie' AND p.oid::regprocedure::text='public.vault_authorize(uuid,uuid,text,uuid)'))
        AND has_function_privilege(v.oid,p.oid,'EXECUTE'))
   AND NOT EXISTS (SELECT FROM pg_proc p WHERE p.pronamespace='public'::regnamespace AND (
        has_function_privilege(v.oid,p.oid,'EXECUTE WITH GRANT OPTION')
        OR (has_function_privilege(v.oid,p.oid,'EXECUTE') AND p.oid::regprocedure::text<>'public.scope_id(text)'
            AND ($1<>'collie' OR p.oid::regprocedure::text<>'public.vault_authorize(uuid,uuid,text,uuid)'))
        OR (p.proname='vault_authorize' AND has_function_privilege(p.oid,'EXECUTE'))
        OR EXISTS (SELECT FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) WHERE grantee=0)))
 ))
