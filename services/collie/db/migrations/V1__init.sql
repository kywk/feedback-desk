CREATE TABLE public.organizations (
    id text PRIMARY KEY CHECK (btrim(id) <> ''),
    name text NOT NULL CHECK (btrim(name) <> '')
);

CREATE TABLE public.projects (
    organization_id text NOT NULL REFERENCES public.organizations (id),
    id text NOT NULL CHECK (btrim(id) <> ''),
    name text NOT NULL CHECK (btrim(name) <> ''),
    PRIMARY KEY (organization_id, id),
    UNIQUE (organization_id, name)
);

CREATE TABLE public.project_members (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    source_instance text NOT NULL CHECK (btrim(source_instance) <> ''),
    account_id text NOT NULL CHECK (btrim(account_id) <> ''),
    can_read boolean NOT NULL DEFAULT false,
    can_review boolean NOT NULL DEFAULT false,
    can_manage boolean NOT NULL DEFAULT false,
    PRIMARY KEY (organization_id, project_id, source_instance, account_id),
    FOREIGN KEY (organization_id, project_id)
        REFERENCES public.projects (organization_id, id)
);

GRANT SELECT ON public.organizations, public.projects, public.project_members TO collie_app;
GRANT SELECT (installed_rank, version, type, script, checksum, success)
    ON public.flyway_schema_history TO collie_app;

-- Provisioned by the operator. A disabled writer cannot be enabled by the app.
CREATE TABLE public.source_connections (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    id text NOT NULL CHECK (btrim(id) <> ''),
    source_instance text NOT NULL CHECK (btrim(source_instance) <> ''),
    writer_enabled boolean NOT NULL DEFAULT false,
    writer_epoch bigint NOT NULL DEFAULT 1 CHECK (writer_epoch > 0),
    PRIMARY KEY (organization_id, project_id, id),
    UNIQUE (organization_id, source_instance),
    FOREIGN KEY (organization_id, project_id) REFERENCES public.projects (organization_id, id)
);

CREATE TABLE public.source_cursors (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    connection_id text NOT NULL,
    cursor_value text NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    PRIMARY KEY (organization_id, project_id, connection_id),
    FOREIGN KEY (organization_id, project_id, connection_id)
        REFERENCES public.source_connections (organization_id, project_id, id)
);

CREATE TABLE public.tickets (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    connection_id text NOT NULL,
    id text NOT NULL CHECK (btrim(id) <> ''),
    external_id text NOT NULL CHECK (btrim(external_id) <> ''),
    display_key text,
    url text,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    current_input_version text NOT NULL,
    PRIMARY KEY (organization_id, project_id, id),
    UNIQUE (organization_id, project_id, connection_id, external_id),
    FOREIGN KEY (organization_id, project_id, connection_id)
        REFERENCES public.source_connections (organization_id, project_id, id)
);

-- Effective input is independent of the local ETag and notification arrival order.
CREATE TABLE public.ticket_versions (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    ticket_id text NOT NULL,
    input_version text NOT NULL CHECK (btrim(input_version) <> ''),
    source_revision text NOT NULL CHECK (btrim(source_revision) <> ''),
    content_digest text NOT NULL CHECK (btrim(content_digest) <> ''),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id, ticket_id, input_version),
    UNIQUE (organization_id, project_id, ticket_id, source_revision, content_digest),
    FOREIGN KEY (organization_id, project_id, ticket_id)
        REFERENCES public.tickets (organization_id, project_id, id)
);

-- Allow the first ticket and its snapshot to be created in one transaction.
ALTER TABLE public.tickets ADD FOREIGN KEY (organization_id, project_id, id, current_input_version)
    REFERENCES public.ticket_versions (organization_id, project_id, ticket_id, input_version)
    DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE public.ticket_events (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    connection_id text NOT NULL,
    event_id text NOT NULL CHECK (length(event_id) BETWEEN 1 AND 256),
    external_id text NOT NULL,
    event_type text NOT NULL CHECK (btrim(event_type) <> ''),
    source_revision text NOT NULL CHECK (btrim(source_revision) <> ''),
    comment_id text,
    occurred_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    payload_digest text NOT NULL CHECK (btrim(payload_digest) <> ''),
    receipt_id text NOT NULL CHECK (btrim(receipt_id) <> ''),
    PRIMARY KEY (organization_id, project_id, connection_id, event_id),
    UNIQUE (organization_id, project_id, receipt_id),
    FOREIGN KEY (organization_id, project_id, connection_id, external_id)
        REFERENCES public.tickets (organization_id, project_id, connection_id, external_id)
);

CREATE TABLE public.event_conflicts (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    connection_id text NOT NULL,
    event_id text NOT NULL,
    incoming_digest text NOT NULL CHECK (btrim(incoming_digest) <> ''),
    detected_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id, connection_id, event_id, incoming_digest),
    FOREIGN KEY (organization_id, project_id, connection_id, event_id)
        REFERENCES public.ticket_events (organization_id, project_id, connection_id, event_id)
);

-- Claim with FOR UPDATE SKIP LOCKED and increment lease_token on every claim.
-- Guard writes with owner, token, lease_until > clock_timestamp() and writer_epoch.
CREATE TABLE public.work_items (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    id text NOT NULL CHECK (btrim(id) <> ''),
    ticket_id text NOT NULL,
    input_version text NOT NULL,
    stage text NOT NULL CHECK (btrim(stage) <> ''),
    writer_epoch bigint NOT NULL CHECK (writer_epoch > 0),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','leased','done','blocked')),
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_owner text CHECK (btrim(lease_owner) <> ''),
    lease_token bigint NOT NULL DEFAULT 0 CHECK (lease_token >= 0),
    lease_until timestamptz,
    CHECK (CASE WHEN state = 'leased'
        THEN lease_owner IS NOT NULL AND lease_until IS NOT NULL AND lease_token > 0
        ELSE lease_owner IS NULL AND lease_until IS NULL END),
    PRIMARY KEY (organization_id, project_id, id),
    UNIQUE (organization_id, project_id, ticket_id, input_version, stage),
    FOREIGN KEY (organization_id, project_id, ticket_id, input_version)
        REFERENCES public.ticket_versions (organization_id, project_id, ticket_id, input_version)
);

CREATE INDEX work_pending ON public.work_items (available_at, id) WHERE state = 'pending';
CREATE INDEX work_expired ON public.work_items (lease_until, id) WHERE state = 'leased';

-- The immutable work reference identifies the target ticket and input snapshot.
CREATE TABLE public.operation_receipts (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    operation_key text NOT NULL CHECK (btrim(operation_key) <> ''),
    work_id text NOT NULL,
    action text NOT NULL CHECK (btrim(action) <> ''),
    expected_revision text NOT NULL CHECK (btrim(expected_revision) <> ''),
    request_digest text NOT NULL CHECK (btrim(request_digest) <> ''),
    state text NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','reconciling','succeeded','failed','manual')),
    external_result_id text CHECK (btrim(external_result_id) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (state <> 'succeeded' OR external_result_id IS NOT NULL),
    PRIMARY KEY (organization_id, project_id, operation_key),
    FOREIGN KEY (organization_id, project_id, work_id)
        REFERENCES public.work_items (organization_id, project_id, id)
);

CREATE TABLE public.cases (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    id text NOT NULL CHECK (btrim(id) <> ''),
    PRIMARY KEY (organization_id, project_id, id),
    FOREIGN KEY (organization_id, project_id) REFERENCES public.projects (organization_id, id)
);

-- A proposal alone grants no membership. Close the interval to unlink.
CREATE TABLE public.case_links (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    id text NOT NULL CHECK (btrim(id) <> ''),
    case_id text NOT NULL,
    ticket_id text NOT NULL,
    proposed_by text NOT NULL CHECK (btrim(proposed_by) <> ''),
    proposed_at timestamptz NOT NULL DEFAULT now(),
    confirmed_by text CHECK (btrim(confirmed_by) <> ''),
    valid_from timestamptz,
    valid_until timestamptz,
    CHECK ((confirmed_by IS NULL) = (valid_from IS NULL)),
    CHECK (valid_from >= proposed_at),
    CHECK (valid_until IS NULL OR (valid_from IS NOT NULL AND valid_until > valid_from)),
    PRIMARY KEY (organization_id, project_id, id),
    FOREIGN KEY (organization_id, project_id, case_id)
        REFERENCES public.cases (organization_id, project_id, id),
    FOREIGN KEY (organization_id, project_id, ticket_id)
        REFERENCES public.tickets (organization_id, project_id, id)
);

CREATE UNIQUE INDEX case_link_open ON public.case_links
    (organization_id, project_id, case_id, ticket_id) WHERE valid_until IS NULL;

GRANT SELECT ON public.source_connections TO collie_app;
GRANT SELECT, INSERT ON public.source_cursors, public.tickets, public.ticket_versions,
    public.ticket_events, public.event_conflicts, public.work_items,
    public.operation_receipts, public.cases, public.case_links TO collie_app;
GRANT UPDATE (cursor_value, version) ON public.source_cursors TO collie_app;
GRANT UPDATE (display_key, url, version, current_input_version) ON public.tickets TO collie_app;
GRANT UPDATE (state, available_at, lease_owner, lease_token, lease_until)
    ON public.work_items TO collie_app;
GRANT UPDATE (state, external_result_id, updated_at) ON public.operation_receipts TO collie_app;
GRANT UPDATE (confirmed_by, valid_from, valid_until) ON public.case_links TO collie_app;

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

-- Only sanitized inputs, no credentials or result bodies. The first request
-- remains immutable even after a resume. Generation fences concurrent workers.
CREATE TABLE public.agent_tasks (
    organization_id text NOT NULL,
    project_id text NOT NULL,
    work_id text NOT NULL,
    ticket_id text NOT NULL,
    agent_role text NOT NULL CHECK (agent_role IN ('pm','rd','reviewer','qa')),
    operation_key text NOT NULL UNIQUE,
    identity_digest text NOT NULL,
    original bytea NOT NULL,
    task_id text,
    progress bytea NOT NULL,
    generation bigint NOT NULL DEFAULT 1,
    reclaimed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (organization_id,project_id,work_id,agent_role),
    UNIQUE (organization_id,project_id,task_id),
    FOREIGN KEY (organization_id,project_id,work_id)
        REFERENCES public.work_items (organization_id,project_id,id),
    FOREIGN KEY (organization_id,project_id,ticket_id)
        REFERENCES public.tickets (organization_id,project_id,id)
);

CREATE UNIQUE INDEX agent_unreclaimed ON public.agent_tasks
    (organization_id,project_id,ticket_id,agent_role) WHERE NOT reclaimed;

GRANT SELECT, INSERT ON public.agent_tasks TO collie_app;
GRANT UPDATE (task_id,progress,generation,reclaimed) ON public.agent_tasks TO collie_app;
