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
