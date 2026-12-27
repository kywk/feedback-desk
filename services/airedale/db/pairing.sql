-- Synthetic TestWorkflow tenant. Bindings cannot change the approved grant identity.
BEGIN;
SELECT w.organization_id AS org, w.id AS ws FROM workspaces w
JOIN organizations o ON o.id = w.organization_id
WHERE o.slug = 'workflow' AND w.slug = 'first' \gset
INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled)
VALUES (:'org', :'ws', '00000000-0000-7000-8000-000000000001',
        '00000000-0000-7000-8000-000000000002','external','mcp',true);
SET LOCAL ROLE airedale_app;
SET LOCAL app.organization_id = :'org';
SET LOCAL app.workspace_id = :'ws';
SET LOCAL app.user_id = '00000000-0000-7000-8000-000000000003';
DO $$
DECLARE
    p providers%ROWTYPE;
    def uuid := '00000000-0000-7000-8000-000000000004';
    instance uuid := '00000000-0000-7000-8000-000000000005';
    code text := repeat('a',64);
    credential text := repeat('b',64);
BEGIN
    SELECT * INTO STRICT p FROM providers FOR SHARE;
    BEGIN
        UPDATE providers SET grant_id = id;
        RAISE EXCEPTION 'app changed provider grant';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,instruction_revision,capabilities)
        VALUES (p.organization_id,p.workspace_id,def,p.id,'pm',1,ARRAY['text']);
    INSERT INTO agent_instances(organization_id,workspace_id,id,definition_id,instance_name,concurrency,code_digest,expires_at)
        VALUES (p.organization_id,p.workspace_id,instance,def,'test',1,code,clock_timestamp()+interval '10 min');
    PERFORM set_config('app.workspace_id','',true);
    IF NOT EXISTS (SELECT FROM auth_agent_instance(code)
                   WHERE organization_id=p.organization_id AND workspace_id=p.workspace_id AND id=instance)
       OR EXISTS (SELECT FROM auth_agent_instance(credential))
       OR EXISTS (SELECT FROM auth_agent_index) OR EXISTS (SELECT FROM agent_instances) THEN
        RAISE EXCEPTION 'invalid pre-scope discovery';
    END IF;
    PERFORM set_config('app.workspace_id',p.workspace_id::text,true);
    UPDATE agent_instances SET state='paired',code_digest=NULL,credential_digest=credential WHERE id=instance;
    IF EXISTS (SELECT FROM auth_agent_instance(code))
       OR NOT EXISTS (SELECT FROM auth_agent_instance(credential) WHERE id=instance) THEN
        RAISE EXCEPTION 'pairing code was not exchanged';
    END IF;
    BEGIN
        UPDATE agent_instances SET credential_digest=code WHERE id=instance;
        RAISE EXCEPTION 'replaced credential';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    UPDATE agent_instances SET state='revoked' WHERE id=instance;
    BEGIN
        UPDATE agent_instances SET state='paired' WHERE id=instance;
        RAISE EXCEPTION 'revoked instance paired again';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    IF NOT EXISTS (SELECT FROM agent_instances WHERE id=instance AND row_version=3 AND state='revoked')
       OR NOT EXISTS (SELECT FROM auth_agent_instance(credential) WHERE id=instance) THEN
        RAISE EXCEPTION 'lost revoked cleanup identity';
    END IF;
    PERFORM set_config('app.workspace_id',def::text,true);
    IF EXISTS (SELECT FROM providers) OR EXISTS (SELECT FROM agent_definitions)
       OR EXISTS (SELECT FROM agent_instances) OR EXISTS (SELECT FROM auth_agent_index) THEN
        RAISE EXCEPTION 'agent data leaked across workspaces';
    END IF;
END
$$;
ROLLBACK;
