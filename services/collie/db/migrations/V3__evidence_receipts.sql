-- Host callbacks only. Release remains a live Gateway decision.
CREATE TABLE public.evidence_receipts (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    gateway_project_id text NOT NULL,
    user_id text NOT NULL,
    key_lineage text NOT NULL,
    task_id text NOT NULL,
    attempt_id text NOT NULL,
    lease_version bigint NOT NULL CHECK (lease_version > 0),
    expires_at timestamptz NOT NULL,
    ticket_ref text NOT NULL,
    input_revision text NOT NULL,
    agent_role text NOT NULL CHECK (agent_role IN ('pm','rd','reviewer','qa')),
    visibility text NOT NULL DEFAULT 'internal' CHECK (visibility = 'internal'),
    result_ref text UNIQUE NOT NULL CHECK (result_ref ~ '^collie/[a-z2-7]{32}$'),
    output_sha256 text NOT NULL CHECK (output_sha256 ~ '^[0-9a-f]{64}$'),
    byte_count bigint NOT NULL CHECK (byte_count >= 0),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, project_id, workspace_id, gateway_project_id,
                 user_id, key_lineage, task_id, attempt_id),
    FOREIGN KEY (organization_id, project_id) REFERENCES public.projects (organization_id, id),
    CHECK (received_at < expires_at)
);

GRANT SELECT, INSERT ON public.evidence_receipts TO collie_app;
