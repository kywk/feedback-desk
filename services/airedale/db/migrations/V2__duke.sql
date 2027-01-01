-- A1 fragment for the main database V2. The first credential is the stable
-- device identifier. A rotation only replaces the live leaf of that chain.
ALTER TABLE credentials
    ADD COLUMN device_session_id uuid,
    -- Desktop consent is not reauthentication. Keep the browser login time.
    ADD COLUMN desktop_authenticated_at timestamptz,
    ADD COLUMN client_type text NOT NULL DEFAULT 'web' CHECK (client_type IN ('web','desktop','cli')),
    ADD UNIQUE (user_id,id,client_type),
    ADD FOREIGN KEY (user_id,device_session_id,client_type) REFERENCES credentials(user_id,id,client_type),
    ADD CHECK (kind = 'session' OR (device_session_id IS NULL AND client_type = 'web'));
CREATE UNIQUE INDEX credentials_one_live_device
    ON credentials (user_id, (coalesce(device_session_id,id)))
    WHERE kind = 'session' AND revoked_at IS NULL;

-- Activity must not bump credentials.row_version and invalidate session ETags.
CREATE TABLE device_activity (
    user_id uuid NOT NULL,
    device_id uuid PRIMARY KEY,
    client_type text NOT NULL,
    last_used_at timestamptz NOT NULL,
    FOREIGN KEY (user_id,device_id,client_type) REFERENCES credentials(user_id,id,client_type)
);
ALTER TABLE device_activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE device_activity FORCE ROW LEVEL SECURITY;
CREATE POLICY principal ON device_activity TO airedale_app
    USING (user_id = scope_id('user_id')) WITH CHECK (user_id = scope_id('user_id'));
GRANT SELECT, INSERT, UPDATE (last_used_at) ON device_activity TO airedale_app;

CREATE TABLE desktop_grants (
    id uuid PRIMARY KEY,
    issuer text NOT NULL,
    browser_digest text NOT NULL UNIQUE,
    redirect_uri text NOT NULL,
    state text NOT NULL,
    challenge text NOT NULL,
    expires_at timestamptz NOT NULL,
    user_id uuid,
    browser_session_id uuid,
    browser_type text NOT NULL DEFAULT 'web' CHECK (browser_type = 'web'),
    decision text CHECK (decision IN ('approve','deny')),
    decision_key text,
    code_digest text UNIQUE,
    code_expires_at timestamptz,
    exchanged_at timestamptz,
    exchange_key text,
    FOREIGN KEY (user_id,browser_session_id,browser_type) REFERENCES credentials(user_id,id,client_type),
    CHECK ((decision IS NULL) = (user_id IS NULL) AND (decision IS NULL) = (browser_session_id IS NULL)
        AND (decision IS NULL) = (decision_key IS NULL)),
    CHECK ((decision IS NOT DISTINCT FROM 'approve') = (code_digest IS NOT NULL)
        AND (code_digest IS NULL) = (code_expires_at IS NULL)),
    CHECK ((exchanged_at IS NULL) = (exchange_key IS NULL) AND (exchanged_at IS NULL OR code_digest IS NOT NULL))
);
CREATE INDEX desktop_grants_expiry ON desktop_grants(expires_at);
ALTER TABLE desktop_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE desktop_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY transaction_proof ON desktop_grants TO airedale_app
    USING (browser_digest = nullif(current_setting('app.desktop_browser',true),'')
        OR code_digest = nullif(current_setting('app.desktop_code',true),''))
    WITH CHECK ((browser_digest = nullif(current_setting('app.desktop_browser',true),'')
        OR code_digest = nullif(current_setting('app.desktop_code',true),''))
        AND (user_id IS NULL OR user_id = scope_id('user_id')));
GRANT SELECT, INSERT, UPDATE (user_id,browser_session_id,decision,decision_key,
    code_digest,code_expires_at,exchanged_at,exchange_key) ON desktop_grants TO airedale_app;

-- Account events have no workspace. Stream consumers reauthenticate before
-- delivery and can use this durable record to drop the revoked device.
CREATE TABLE device_revocations (
    event_id uuid PRIMARY KEY,
    operation_id uuid NOT NULL UNIQUE,
    receipt_id uuid NOT NULL UNIQUE REFERENCES identity_receipts(id),
    user_id uuid NOT NULL,
    device_id uuid NOT NULL,
    client_type text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (user_id,device_id,client_type) REFERENCES credentials(user_id,id,client_type)
);
ALTER TABLE device_revocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE device_revocations FORCE ROW LEVEL SECURITY;
CREATE POLICY principal ON device_revocations TO airedale_app
    USING (user_id = scope_id('user_id')) WITH CHECK (user_id = scope_id('user_id'));
GRANT SELECT, INSERT ON device_revocations TO airedale_app;
-- A4. Append-only versions. Scope every reference to the same tenant.
CREATE TABLE review_artifacts (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL, visit_id uuid NOT NULL,
    id uuid NOT NULL, revision bigint NOT NULL CHECK (revision > 0),
    metadata jsonb NOT NULL, anchor_space jsonb NOT NULL, content bytea NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,id,revision),
    FOREIGN KEY (organization_id,workspace_id,work_item_id,visit_id)
        REFERENCES stage_visits (organization_id,workspace_id,work_item_id,id),
    CHECK (metadata @> jsonb_build_object('artifactId',id,'visitId',visit_id,'revision',revision,
        'size',octet_length(content),'digest',encode(sha256(content),'hex'))),
    CHECK (jsonb_typeof(anchor_space->'kinds')='array')
);
CREATE INDEX ON review_artifacts (organization_id,workspace_id,work_item_id,visit_id,id,revision);

CREATE TABLE review_annotations (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    artifact_id uuid NOT NULL, artifact_revision bigint NOT NULL,
    id uuid NOT NULL, revision bigint NOT NULL CHECK (revision > 0),
    author_id uuid NOT NULL, entry jsonb NOT NULL, import_key text,
    PRIMARY KEY (organization_id,workspace_id,id,revision),
    FOREIGN KEY (organization_id,workspace_id,artifact_id,artifact_revision) REFERENCES review_artifacts,
    CHECK (entry @> jsonb_build_object('annotationId',id,'revision',revision,
        'artifactId',artifact_id,'artifactRevision',artifact_revision)),
    UNIQUE (organization_id,workspace_id,artifact_id,artifact_revision,import_key)
);
CREATE INDEX ON review_annotations (organization_id,workspace_id,artifact_id,artifact_revision,id,revision DESC);

CREATE TABLE review_feedback_sets (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    id uuid NOT NULL, operation_id uuid NOT NULL,
    work_item_id uuid NOT NULL, visit_id uuid NOT NULL, input_revision text NOT NULL,
    feedback_refs jsonb NOT NULL CHECK (jsonb_array_length(feedback_refs)>0),
    PRIMARY KEY (organization_id,workspace_id,id),
    UNIQUE (organization_id,workspace_id,operation_id),
    FOREIGN KEY (organization_id,workspace_id,operation_id) REFERENCES operation_receipts (organization_id,workspace_id,operation_id),
    FOREIGN KEY (organization_id,workspace_id,work_item_id,visit_id)
        REFERENCES stage_visits (organization_id,workspace_id,work_item_id,id)
);

CREATE INDEX ON review_feedback_sets (organization_id,workspace_id,work_item_id);

CREATE TABLE review_progress (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    artifact_id uuid NOT NULL, artifact_revision bigint NOT NULL,
    user_id uuid NOT NULL, revision bigint NOT NULL CHECK (revision>0), progress jsonb NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,artifact_id,artifact_revision,user_id,revision),
    FOREIGN KEY (organization_id,workspace_id,artifact_id,artifact_revision) REFERENCES review_artifacts
);

DO $$
DECLARE tbl text; restriction text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['review_artifacts','review_annotations','review_feedback_sets','review_progress'] LOOP
        restriction := 'organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL';
        IF tbl='review_progress' THEN
            restriction := restriction || ' AND user_id=scope_id(''user_id'')';
        END IF;
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',tbl);
        EXECUTE format('CREATE POLICY tenant ON %I TO airedale_app USING (%s) WITH CHECK (%s)',tbl,restriction,restriction);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO airedale_app',tbl);
    END LOOP;
END $$;

-- A result summary is itself a versioned document. Never copy evidence or
-- private run context into the content. Rich artifacts use separate IDs.
CREATE FUNCTION capture_review_summary() RETURNS trigger LANGUAGE plpgsql
SET search_path=pg_catalog,public AS $$
DECLARE r jsonb; body bytea; aid uuid; rev bigint; visit uuid;
BEGIN
    FOR r IN SELECT value FROM jsonb_array_elements(NEW.manual_detail->'results') LOOP
        IF r#>>'{result,summary}' IS NULL OR
           (TG_OP='UPDATE' AND (OLD.manual_detail->'results') @> jsonb_build_array(jsonb_build_object('version',r->'version'))) THEN
            CONTINUE;
        END IF;
        aid := (r#>>'{version,resultId}')::uuid;
        rev := (r#>>'{version,revision}')::bigint;
        visit := (r#>>'{current,visit,visitId}')::uuid;
        body := convert_to(r#>>'{result,summary}','UTF8');
        INSERT INTO review_artifacts(organization_id,workspace_id,work_item_id,visit_id,id,revision,metadata,anchor_space,content)
        VALUES (NEW.organization_id,NEW.workspace_id,NEW.id,visit,aid,rev,
            jsonb_build_object('artifactId',aid,'revision',rev,'visitId',visit,'kind','document',
              'resultVersion',r->'version','mediaType','text/plain','size',octet_length(body),
              'digest',encode(sha256(body),'hex'),'previewState','ready','source','result'),
            jsonb_build_object('kinds',jsonb_build_array('global','text'),
              'scalarLength',length(replace(replace(r#>>'{result,summary}',E'\r\n',E'\n'),E'\r',E'\n'))),body);
    END LOOP;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION capture_review_summary() FROM PUBLIC;
CREATE TRIGGER capture_review_summary AFTER INSERT OR UPDATE OF manual_detail ON work_items
    FOR EACH ROW EXECUTE FUNCTION capture_review_summary();
-- Append one binding per accepted action, including actions without feedback.
-- The latter must supersede earlier selections on the same card version.
CREATE TABLE action_dispatch_inputs (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    visit_id uuid NOT NULL,
    input_revision text NOT NULL CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    control_version bigint NOT NULL CHECK (control_version > 0),
    sequence bigint GENERATED ALWAYS AS IDENTITY,
    operation_id uuid NOT NULL,
    feedback_set_id uuid,
    PRIMARY KEY (organization_id, workspace_id, operation_id),
    FOREIGN KEY (organization_id, workspace_id, operation_id)
        REFERENCES operation_receipts (organization_id, workspace_id, operation_id),
    FOREIGN KEY (organization_id, workspace_id, work_item_id, visit_id)
        REFERENCES stage_visits (organization_id, workspace_id, work_item_id, id),
    FOREIGN KEY (organization_id, workspace_id, feedback_set_id)
        REFERENCES review_feedback_sets (organization_id, workspace_id, id)
);
CREATE INDEX ON action_dispatch_inputs
    (organization_id, workspace_id, work_item_id, visit_id, input_revision, control_version, sequence DESC);
ALTER TABLE action_dispatch_inputs ENABLE ROW LEVEL SECURITY;
ALTER TABLE action_dispatch_inputs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON action_dispatch_inputs TO airedale_app
    USING (organization_id = scope_id('organization_id') AND workspace_id = scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND workspace_id = scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL);
GRANT SELECT, INSERT ON action_dispatch_inputs TO airedale_app;
-- One append-only team thread per work item. The item lock serializes seq.
CREATE TABLE thread_entries (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    visit_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    seq bigint NOT NULL CHECK (seq > 0),
    author_id uuid NOT NULL REFERENCES users(id),
    receipt_id uuid NOT NULL,
    input_revision text NOT NULL CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    body text NOT NULL CHECK (body ~ '\S' AND length(body) <= 4000),
    reply_to uuid,
    annotation_refs jsonb CHECK (jsonb_typeof(annotation_refs)='array' AND jsonb_array_length(annotation_refs)>0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, work_item_id, id),
    UNIQUE (organization_id, workspace_id, work_item_id, seq),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, work_item_id, visit_id) REFERENCES stage_visits(organization_id, workspace_id, work_item_id, id),
    FOREIGN KEY (organization_id, workspace_id, work_item_id, reply_to) REFERENCES thread_entries,
    FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts(organization_id, workspace_id, id)
);
ALTER TABLE thread_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE thread_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON thread_entries TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND is_team_member()
) WITH CHECK (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND author_id=scope_id('user_id') AND is_team_member()
);
GRANT SELECT, INSERT ON thread_entries TO airedale_app;

-- The outbox contains private payloads. Keep only routing keys in the SSE journal.
CREATE TABLE thread_hints (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    position bigint GENERATED ALWAYS AS IDENTITY,
    work_item_id uuid NOT NULL,
    resource text NOT NULL CHECK (resource IN ('thread','decision','artifact','overview','follow_up')),
    PRIMARY KEY (organization_id, workspace_id, position),
    FOREIGN KEY (organization_id, workspace_id, work_item_id) REFERENCES work_items
);
ALTER TABLE thread_hints ENABLE ROW LEVEL SECURITY;
ALTER TABLE thread_hints FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON thread_hints TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND is_team_member()
) WITH CHECK (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL
);
GRANT SELECT, INSERT ON thread_hints TO airedale_app;

CREATE FUNCTION capture_thread_hint() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    -- Allocate positions only after earlier publishers in this organization commit.
    PERFORM pg_advisory_xact_lock(hashtextextended(NEW.organization_id::text,3));
    INSERT INTO thread_hints(organization_id,workspace_id,work_item_id,resource)
    SELECT NEW.organization_id,NEW.workspace_id,i.id,
        CASE split_part(NEW.topic,'.',1)
            WHEN 'thread' THEN 'thread'
            WHEN 'decision' THEN 'decision'
            WHEN 'artifact' THEN 'artifact'
            WHEN 'annotation' THEN 'artifact'
            WHEN 'run' THEN 'follow_up'
            ELSE 'overview' END
    FROM work_items i WHERE i.organization_id=NEW.organization_id AND i.workspace_id=NEW.workspace_id
        AND i.id::text=coalesce(NEW.payload#>>'{current,workItemId}',NEW.payload->>'workItemId');
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION capture_thread_hint() FROM PUBLIC;
CREATE TRIGGER capture_thread_hint AFTER INSERT ON outbox_events FOR EACH ROW
    WHEN (NEW.payload#>>'{current,workItemId}' IS NOT NULL OR NEW.payload ? 'workItemId')
    EXECUTE FUNCTION capture_thread_hint();
-- A5. Existing v1 reservations have no Dispatch binding.
ALTER TABLE dispatch_runs ADD COLUMN dispatch_updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD CONSTRAINT dispatch_input_v2 CHECK (NOT (monitor ? 'Dispatch') OR (
        monitor#>>'{Dispatch,Input,attemptId}' = reservation->>'attemptId'
        AND monitor#>>'{Dispatch,Input,inputRevision}' = context#>>'{ticket,inputRevision}'
        AND monitor#>>'{Dispatch,Input,operationId}' = coalesce(nullif(monitor#>>'{Dispatch,Operation}',''),monitor#>>'{Dispatch,ClaimID}')
        AND monitor#>>'{Dispatch,Input,feedbackSetId}' <> ''
        AND (monitor#>>'{Dispatch,Feedback}' = '' OR monitor#>>'{Dispatch,Feedback}' = monitor#>>'{Dispatch,Input,feedbackSetId}')
        AND monitor->>'Lease' <> ''
        AND (acceptance IS NULL OR acceptance->>'state'='sent_unknown' OR (
            monitor->>'Adapter'=monitor#>>'{Dispatch,Session}'
            AND acceptance->'acceptedInput'=monitor#>'{Dispatch,Input}'
            AND acceptance ?& ARRAY['acceptanceReceiptId','evidenceId']))
        AND (monitor->'Result' IS NULL OR monitor->'Result'='null'::jsonb OR (
            monitor#>>'{Result,acceptanceReceiptId}'=acceptance->>'acceptanceReceiptId'
            AND (monitor#>>'{Result,result}' <> 'COMPLETED' OR monitor#>>'{Result,resultVersion,resultId}' <> '')))
    ) IS TRUE);

CREATE FUNCTION guard_dispatch_v2() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF NEW.monitor->'Dispatch' IS DISTINCT FROM OLD.monitor->'Dispatch'
       OR (OLD.monitor ? 'Dispatch' AND NEW.monitor->'Lease' IS DISTINCT FROM OLD.monitor->'Lease') THEN
        RAISE EXCEPTION 'immutable dispatch binding' USING ERRCODE='23514';
    END IF;
    IF OLD.monitor ? 'Dispatch' THEN
        IF NEW.acceptance IS DISTINCT FROM OLD.acceptance AND NEW.acceptance->>'state'='accepted'
           AND NOT EXISTS (SELECT FROM dispatch_evidence e
               WHERE e.organization_id=OLD.organization_id AND e.workspace_id=OLD.workspace_id
               AND e.run_id=OLD.id AND e.reservation=OLD.reservation AND e.acceptance=NEW.acceptance
               AND e.id::text=NEW.acceptance->>'evidenceId'
               AND e.signal=jsonb_build_object('kind','acceptance','leaseId',OLD.monitor->>'Lease')) THEN
            RAISE EXCEPTION 'missing dispatch acceptance evidence' USING ERRCODE='23514';
        END IF;
        IF NEW.monitor->'Result' IS DISTINCT FROM OLD.monitor->'Result'
           AND (OLD.monitor->'Result' <> 'null'::jsonb OR NOT EXISTS (
               SELECT FROM dispatch_evidence e
               WHERE e.organization_id=OLD.organization_id AND e.workspace_id=OLD.workspace_id
               AND e.run_id=OLD.id AND e.reservation=OLD.reservation AND e.acceptance=OLD.acceptance
               AND e.id::text=NEW.monitor#>>'{Result,evidenceId}' AND e.signal=NEW.monitor->'Result')) THEN
            RAISE EXCEPTION 'conflicting dispatch result' USING ERRCODE='23514';
        END IF;
    END IF;
    NEW.dispatch_updated_at := clock_timestamp();
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION guard_dispatch_v2() FROM PUBLIC;
CREATE TRIGGER dispatch_binding BEFORE UPDATE ON dispatch_runs FOR EACH ROW EXECUTE FUNCTION guard_dispatch_v2();

CREATE UNIQUE INDEX dispatch_acceptance_receipt_v2 ON dispatch_runs
    (organization_id,workspace_id,(acceptance->>'acceptanceReceiptId')) WHERE monitor ? 'Dispatch';
CREATE UNIQUE INDEX dispatch_result_receipt_v2 ON dispatch_runs
    (organization_id,workspace_id,(monitor#>>'{Result,receiptId}')) WHERE monitor ? 'Dispatch';
CREATE UNIQUE INDEX dispatch_result_version_v2 ON dispatch_runs
    (organization_id,workspace_id,(monitor#>>'{Result,resultVersion,resultId}'),(monitor#>>'{Result,resultVersion,revision}'))
    WHERE monitor ? 'Dispatch';
