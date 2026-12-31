-- Run as airedale_app on a disposable, newly migrated main DB with ON_ERROR_STOP.
BEGIN;
DO $$
DECLARE
    org uuid := '00000000-0000-7000-8000-000000000001';
    ws uuid := '00000000-0000-7000-8000-000000000002';
    other_ws uuid := '00000000-0000-7000-8000-000000000003';
    flow uuid := '00000000-0000-7000-8000-000000000004';
    pub uuid := '00000000-0000-7000-8000-000000000005';
    ticket uuid := '00000000-0000-7000-8000-000000000006';
    first_item uuid := '00000000-0000-7000-8000-000000000007';
    second_item uuid := '00000000-0000-7000-8000-000000000008';
    reentry uuid := '00000000-0000-7000-8000-000000000009';
    item uuid;
    graph jsonb := '{"entryNodeId":"Start","nodes":[{"nodeId":"Start","kind":"end"}],"edges":[]}';
BEGIN
    PERFORM set_config('app.user_id',org::text,true);
    PERFORM set_config('app.organization_id',org::text,true);
    PERFORM set_config('app.workspace_id',ws::text,true);
    INSERT INTO organizations (id,slug,name,state) VALUES (org,'test','Test','active');
    INSERT INTO workspaces (id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)
        VALUES (ws,org,'one','One','active','T',1,false);
    -- S3 can lock trusted versions, but cannot supply its own eligibility.
    PERFORM FROM workflow_resource_versions WHERE kind='skill' AND state='active' FOR SHARE;
    BEGIN
        INSERT INTO workflow_resource_versions (organization_id,workspace_id,id,kind,state)
            VALUES (org,ws,flow,'skill','active');
        RAISE EXCEPTION 'app created a trusted resource version';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    BEGIN
        UPDATE workflow_resource_versions SET state='active';
        RAISE EXCEPTION 'app can update resource eligibility';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    INSERT INTO operation_receipts (id,organization_id,workspace_id,actor_ref,operation_id,operation_key,
        action,target_ref,request_digest,state)
        SELECT key,org,ws,'tester',key,key::text,'create',key::text,'digest','recorded'
        FROM unnest(ARRAY[pub,ticket]) key;
    INSERT INTO workflows (organization_id,workspace_id,id,definition) VALUES (org,ws,flow,graph);
    INSERT INTO workflow_versions (organization_id,workspace_id,id,workflow_id,version,draft_revision,
        validation_id,definition,receipt_id) VALUES (org,ws,pub,flow,1,1,pub,graph,pub);
    BEGIN
        UPDATE workflow_versions SET definition='{}';
        RAISE EXCEPTION 'mutable publication';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    INSERT INTO reports (id,organization_id,workspace_id,display_key,reporter_ref,title,description,
        labels,status,shared,takeover,revision,latest_activity_at)
        VALUES (ticket,org,ws,'T-1','tester','test','test','{}','open',false,false,1,now());
    INSERT INTO source_bindings (organization_id,workspace_id,id,kind) VALUES (org,ws,ticket,'native');
    INSERT INTO source_refs (organization_id,workspace_id,id,binding_id,kind,external_id,report_id)
        VALUES (org,ws,ticket,ticket,'native','1',ticket);
    BEGIN
        INSERT INTO tickets (organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,
            display_key,source_revision,input_revision) VALUES (org,ws,ticket,pub,ticket,ticket,'T-1','s1','i1');
        RAISE EXCEPTION 'inactive workflow';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    UPDATE workflows SET active_version_id=pub;
    INSERT INTO tickets (organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,
        display_key,source_revision,input_revision) VALUES (org,ws,ticket,pub,ticket,ticket,'T-1','s1','i1');
    FOREACH item IN ARRAY ARRAY[first_item,second_item] LOOP
        INSERT INTO work_items (organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,
            display_key,title,priority,processor,state,waiting_reason)
            VALUES (org,ws,item,ticket,pub,item,item::text,'test','high','ai','waiting_agent','queued');
        INSERT INTO stage_visits (organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
            VALUES (org,ws,item,item,pub,'Start',1);
        INSERT INTO tasks (organization_id,workspace_id,id,ticket_id,work_item_id,visit_id,subtask_key,
            item_input_revision,item_control_version,round,input_revision,source_revision,control_version,
            binding_version,stage,target)
            VALUES (org,ws,item,ticket,item,item,'review','i1',1,1,'i1','s1',1,1,'qa','worker');
        INSERT INTO task_attempts (organization_id,workspace_id,id,task_id,attempt,source_revision,
            control_version,binding_version,holder_ref,lease_until)
            VALUES (org,ws,item,item,1,'s1',1,1,'worker',now()+interval '1 minute');
    END LOOP;
    IF EXISTS (SELECT FROM tickets WHERE manual_delivery IS NOT NULL)
       OR EXISTS (SELECT FROM work_items WHERE manual_detail IS DISTINCT FROM '{"results":[],"runs":[],"decisions":[]}'::jsonb)
    THEN RAISE EXCEPTION 'invalid manual defaults'; END IF;
    UPDATE tickets SET manual_delivery='{}' WHERE id=ticket;
    UPDATE work_items SET manual_detail=jsonb_set(manual_detail,'{runs}','[]') WHERE id=first_item;
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    BEGIN
        INSERT INTO tasks (organization_id,workspace_id,id,ticket_id,work_item_id,visit_id,subtask_key,
            item_input_revision,item_control_version,round,input_revision,source_revision,control_version,
            binding_version,stage,target)
            VALUES (org,ws,reentry,ticket,item,item,'review','i1',1,1,'i1','s1',1,1,'qa','other');
        RAISE EXCEPTION 'duplicate retargeted dispatch';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    INSERT INTO item_dependencies VALUES (org,ws,ticket,first_item,second_item);
    BEGIN
        INSERT INTO item_dependencies VALUES (org,ws,ticket,second_item,first_item);
        RAISE EXCEPTION 'dependency cycle';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        UPDATE work_items SET input_revision='i2' WHERE id=first_item;
        UPDATE task_attempts SET lease_until=now()+interval '2 minutes' WHERE id=first_item;
        RAISE EXCEPTION 'stale item input';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO task_attempts (organization_id,workspace_id,id,task_id,attempt,source_revision,
            control_version,binding_version,holder_ref,lease_until)
            VALUES (org,ws,reentry,first_item,2,'s1',1,1,'other',now()+interval '1 minute');
        RAISE EXCEPTION 'second live claim';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    UPDATE work_items SET control_version=2 WHERE id=first_item;
    BEGIN
        UPDATE task_attempts SET lease_until=now()+interval '2 minutes' WHERE id=first_item;
        RAISE EXCEPTION 'stale item lease';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    UPDATE task_attempts SET lease_until=now()+interval '2 minutes' WHERE id=second_item;
    IF NOT FOUND THEN RAISE EXCEPTION 'unrelated card blocked'; END IF;
    UPDATE work_items SET current_visit_id=reentry WHERE id=first_item;
    BEGIN
        INSERT INTO stage_visits (organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
            VALUES (org,ws,reentry,first_item,pub,'Start',1);
        RAISE EXCEPTION 'duplicate visit sequence';
    EXCEPTION WHEN check_violation OR unique_violation THEN NULL;
    END;
    INSERT INTO stage_visits (organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
        VALUES (org,ws,reentry,first_item,pub,'Start',2);
    BEGIN
        UPDATE work_items SET current_visit_id=first_item WHERE id=first_item;
        RAISE EXCEPTION 'reused historical visit';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    INSERT INTO tasks (organization_id,workspace_id,id,ticket_id,work_item_id,visit_id,subtask_key,
        item_input_revision,item_control_version,round,input_revision,source_revision,control_version,
        binding_version,stage,target)
        VALUES (org,ws,reentry,ticket,first_item,reentry,'review','i1',2,1,'i1','s1',1,1,'qa','worker');
    UPDATE tickets SET control_version=2;
    BEGIN
        UPDATE task_attempts SET lease_until=now()+interval '3 minutes' WHERE id=second_item;
        RAISE EXCEPTION 'stale ticket lease';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    SET CONSTRAINTS ALL IMMEDIATE;
    INSERT INTO repositories (organization_id,workspace_id,id,mode,config) VALUES (org,ws,first_item,'local','{}');
    INSERT INTO item_repositories VALUES (org,ws,first_item,first_item);
    PERFORM set_config('app.user_id','',true);
    IF EXISTS (SELECT FROM work_items) THEN RAISE EXCEPTION 'missing identity'; END IF;
    PERFORM set_config('app.user_id',org::text,true);
    PERFORM set_config('app.workspace_id',other_ws::text,true);
    IF EXISTS (SELECT FROM workflows) OR EXISTS (SELECT FROM stage_visits) OR EXISTS (SELECT FROM tasks)
        OR EXISTS (SELECT FROM item_repositories) OR EXISTS (SELECT FROM item_dependencies)
        OR EXISTS (SELECT FROM work_items) OR EXISTS (SELECT FROM workflow_versions)
        THEN RAISE EXCEPTION 'workspace leak'; END IF;
    BEGIN
        INSERT INTO workflows (organization_id,workspace_id,id) VALUES (org,ws,reentry);
        RAISE EXCEPTION 'wrong workspace write';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    INSERT INTO workspaces (id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)
        VALUES (other_ws,org,'two','Two','active','T',1,false);
    INSERT INTO workflows (organization_id,workspace_id,id) VALUES (org,other_ws,flow);
    BEGIN
        UPDATE workflows SET active_version_id=pub;
        RAISE EXCEPTION 'borrowed workflow version';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
END
$$;
ROLLBACK;
