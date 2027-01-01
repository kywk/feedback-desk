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
