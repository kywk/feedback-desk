-- psql -X -U postgres -d collie on an isolated fresh V1. All fixtures roll back.
\set ON_ERROR_STOP on
BEGIN;
INSERT INTO organizations(id,slug,name,state) VALUES
 ('01900000-0000-7000-8000-000000000001','rotation-a','A','active'),
 ('01900000-0000-7000-8000-000000000002','rotation-b','B','active');
INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)
VALUES ('01900000-0000-7000-8000-000000000010','01900000-0000-7000-8000-000000000001','private','Private','active','PRV',1,false);
INSERT INTO secrets(id,organization_id,provider,key_version,secret_ref) VALUES
 ('01900000-0000-7000-8000-000000000011','01900000-0000-7000-8000-000000000001','external','v1','synthetic'),
 ('01900000-0000-7000-8000-000000000012','01900000-0000-7000-8000-000000000001','external','v1','other'),
 ('01900000-0000-7000-8000-000000000013','01900000-0000-7000-8000-000000000002','external','v1','synthetic');
INSERT INTO connections(id,organization_id,kind,name,endpoint,instance_key,secret_id,
                        auth_scheme,private_workspace_id,enabled,health,checked_at)
SELECT ('01900000-0000-7000-8000-00000000010' || n)::uuid, s.organization_id, k, 'fixture-' || n,
       'https://rotation.invalid', 'fixture-' || n, s.id,
       CASE WHEN k='a2a' THEN 'bearer' END,
       CASE WHEN n=5 THEN '01900000-0000-7000-8000-000000000010'::uuid END,
       true, 'healthy', now()
  FROM (VALUES (1,'llm','11'),(2,'mcp','11'),(3,'bridge','11'),(4,'a2a','11'),
               (5,'corgi','11'),(6,'jira','11'),(7,'llm','12'),(8,'llm','13')) f(n,k,ref)
  JOIN secrets s ON right(s.id::text,2)=f.ref;

SET LOCAL app.organization_id='01900000-0000-7000-8000-000000000001';
SET LOCAL app.user_id='01900000-0000-7000-8000-000000000003';
SET LOCAL app.workspace_id='';
SET LOCAL ROLE collie_app;
DO $$
BEGIN
    IF has_any_column_privilege('secrets','SELECT') OR
       has_function_privilege('public.invalidate_ai_connections()', 'EXECUTE') OR
       (SELECT count(*) FROM connections) <> 6 THEN
        RAISE EXCEPTION 'application role or private workspace isolation failed';
    END IF;
END
$$;

SET LOCAL ROLE collie_vault;
DO $$
BEGIN
    IF has_any_column_privilege('connections','SELECT,UPDATE') OR
       has_function_privilege('public.invalidate_ai_connections()', 'EXECUTE') THEN
        RAISE EXCEPTION 'vault has direct connection access';
    END IF;
    UPDATE secrets SET key_version='v2' WHERE id='01900000-0000-7000-8000-000000000013';
    IF FOUND THEN RAISE EXCEPTION 'foreign organization rotation accepted'; END IF;
END
$$;
UPDATE secrets SET key_version=key_version WHERE id='01900000-0000-7000-8000-000000000011';
SAVEPOINT rotation;
UPDATE secrets SET key_version='v2', secret_ref='synthetic-v2', rotated_at=clock_timestamp()
 WHERE id='01900000-0000-7000-8000-000000000011';
SET LOCAL ROLE collie_app;
DO $$
BEGIN
    IF (SELECT count(*) FROM connections WHERE row_version=2 AND health='unknown' AND checked_at IS NULL) <> 4 THEN
        RAISE EXCEPTION 'unexpected visible reset count';
    END IF;
    UPDATE connections SET health='healthy' WHERE name='fixture-1' AND row_version=1;
    IF FOUND THEN RAISE EXCEPTION 'stale version still writable'; END IF;
END
$$;
SET LOCAL app.workspace_id='01900000-0000-7000-8000-000000000010';
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM connections WHERE name='fixture-5' AND row_version=2
                   AND health='unknown' AND checked_at IS NULL) THEN
        RAISE EXCEPTION 'private AI connection not invalidated';
    END IF;
END
$$;
SET LOCAL ROLE collie_vault;
UPDATE secrets SET key_version='v3' WHERE id='01900000-0000-7000-8000-000000000011';
RESET ROLE;
DO $$
BEGIN
    IF (SELECT count(*) FROM connections WHERE row_version=3 AND health='unknown' AND checked_at IS NULL) <> 5
       OR (SELECT count(*) FROM connections WHERE name IN ('fixture-6','fixture-7','fixture-8')
           AND row_version=1 AND health='healthy' AND checked_at IS NOT NULL) <> 3 THEN
        RAISE EXCEPTION 'repeat rotation or unrelated row isolation failed';
    END IF;
END
$$;
ROLLBACK TO rotation;
RESET ROLE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM connections WHERE row_version<>1 OR health<>'healthy' OR checked_at IS NULL)
       OR EXISTS (SELECT FROM secrets WHERE key_version<>'v1') THEN
        RAISE EXCEPTION 'non-atomic rotation or no-op invalidation';
    END IF;
END
$$;
ROLLBACK;
\echo AI rotation checks passed
