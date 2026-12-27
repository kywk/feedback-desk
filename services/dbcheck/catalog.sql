-- No physical OIDs, statistics, data or installation timestamps. Deparse
-- under a fixed search_path and sort complete JSON records bytewise.
WITH rel AS (
 SELECT * FROM pg_class WHERE relnamespace='public'::regnamespace
), records(item) AS (
 SELECT json_build_array('relation',relname,relkind,relpersistence,pg_get_userbyid(relowner),
   relrowsecurity,relforcerowsecurity,relreplident,reloptions,
   pg_get_expr(relpartbound,oid),pg_get_partkeydef(oid),
   CASE WHEN relkind IN ('v','m') THEN pg_get_viewdef(oid) END)
 FROM rel
 UNION ALL
 SELECT json_build_array('column',relname,attnum,attname,format_type(atttypid,atttypmod),
   attnotnull,attidentity,attgenerated,attndims,attcollation::regcollation::text,
   pg_get_expr(adbin,adrelid))
 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid
 LEFT JOIN pg_attrdef ON adrelid=r.oid AND adnum=attnum
 WHERE attnum>0 AND NOT attisdropped
 UNION ALL
 SELECT json_build_array('constraint',relname,conname,contype,convalidated,
   condeferrable,condeferred,pg_get_constraintdef(c.oid))
 FROM rel r JOIN pg_constraint c ON conrelid=r.oid
 UNION ALL
 SELECT json_build_array('index',relname,pg_get_indexdef(r.oid),indisvalid,indisready,
   indislive,indisclustered,indisreplident,indnullsnotdistinct)
 FROM rel r JOIN pg_index ON indexrelid=r.oid
 UNION ALL
 SELECT json_build_array('policy',relname,polname,polcmd,polpermissive,
   ARRAY(SELECT CASE WHEN roleid=0 THEN 'PUBLIC' ELSE pg_get_userbyid(roleid)::text END
         FROM unnest(polroles) roleid ORDER BY 1),
   pg_get_expr(polqual,polrelid),pg_get_expr(polwithcheck,polrelid))
 FROM rel r JOIN pg_policy ON polrelid=r.oid
 UNION ALL
 SELECT json_build_array('trigger',relname,tgname,tgenabled,pg_get_triggerdef(t.oid))
 FROM rel r JOIN pg_trigger t ON tgrelid=r.oid WHERE NOT tgisinternal
 UNION ALL
 -- FK trigger names contain installation-specific OIDs.
 SELECT json_build_array('internal trigger',relname,conname,tgfoid::regproc::text,tgtype,tgenabled)
 FROM rel r JOIN pg_trigger t ON tgrelid=r.oid
 LEFT JOIN pg_constraint c ON c.oid=tgconstraint WHERE tgisinternal
 UNION ALL
 SELECT json_build_array('function',oid::regprocedure::text,pg_get_userbyid(proowner),
   pg_get_functiondef(oid),has_function_privilege(oid,'EXECUTE'),
   has_function_privilege(oid,'EXECUTE WITH GRANT OPTION'))
 FROM pg_proc WHERE pronamespace='public'::regnamespace AND prokind IN ('f','p','w')
 UNION ALL
 -- Table and column grants below already include every grantee.
 SELECT json_build_array('vault grant',kind,obj,pg_get_userbyid(grantor),privilege_type,is_grantable)
 FROM (
   SELECT 'function' AS kind,oid::regprocedure::text AS obj,proacl AS permissions
   FROM pg_proc WHERE pronamespace='public'::regnamespace
   UNION ALL
   SELECT 'database',datname,datacl FROM pg_database WHERE datname=current_database()
   UNION ALL
   SELECT 'schema',nspname,nspacl FROM pg_namespace WHERE nspname='public'
 ) grants CROSS JOIN LATERAL aclexplode(permissions)
 WHERE $1::text IN ('collie','airedale') AND grantee=(SELECT oid FROM pg_roles WHERE rolname=$1||'_vault')
   -- Airedale can use a renamed database and either provisioner or migrator as owner.
   -- CONNECT and its grant option are checked by guard.sql.
   AND ($1<>'airedale' OR kind<>'database')
 UNION ALL
 SELECT json_build_array('grant',relname,attname,pg_get_userbyid(grantor),
   pg_get_userbyid(grantee),privilege_type,is_grantable)
 FROM (
   SELECT relname,NULL::name AS attname,relacl AS permissions FROM rel
   UNION ALL
   SELECT relname,attname,attacl FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid
 ) grants CROSS JOIN LATERAL aclexplode(permissions)
 UNION ALL
 SELECT json_build_array('table privilege',relname,p,has_table_privilege(oid,p))
 FROM rel CROSS JOIN unnest('{SELECT,INSERT,UPDATE,DELETE}'::text[]) p
 WHERE relkind IN ('r','p','v','m','f')
 UNION ALL
 SELECT json_build_array('column privilege',relname,attname,p,has_column_privilege(r.oid,attnum,p))
 FROM rel r JOIN pg_attribute a ON attrelid=r.oid
 CROSS JOIN unnest('{SELECT,INSERT,UPDATE}'::text[]) p
 WHERE relkind IN ('r','p','v','m','f') AND attnum>0 AND NOT attisdropped
 UNION ALL
 SELECT json_build_array('sequence',relname,seqtypid::regtype::text,seqstart,seqincrement,
   seqmax,seqmin,seqcache,seqcycle,p,has_sequence_privilege(oid,p),has_sequence_privilege(oid,p||' WITH GRANT OPTION'))
 FROM rel JOIN pg_sequence ON seqrelid=oid CROSS JOIN unnest('{SELECT,UPDATE,USAGE}'::text[]) p
)
SELECT item::text FROM records ORDER BY item::text COLLATE "C"
