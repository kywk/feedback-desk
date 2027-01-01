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
