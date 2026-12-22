-- Fresh Collie database only. Flyway supplies the transaction and history.
SET LOCAL search_path = public, pg_catalog;
SET LOCAL TIME ZONE 'UTC';

CREATE TABLE organizations (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    slug text NOT NULL CHECK (slug ~ '\S'),
    name text NOT NULL CHECK (name ~ '\S'),
    state text NOT NULL CHECK (state IN ('active', 'disabled', 'archived')),
    UNIQUE (slug)
);

CREATE TABLE users (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    kind text NOT NULL CHECK (kind IN ('human', 'service')),
    display_name text NOT NULL CHECK (display_name ~ '\S'),
    login text CHECK (login ~ '\S'),
    password_hash text CHECK (password_hash ~ '\S'),
    disabled_at timestamptz,
    platform_admin boolean NOT NULL
);

CREATE TABLE identities (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    user_id uuid NOT NULL,
    issuer text NOT NULL CHECK (issuer ~ '\S'),
    subject text NOT NULL CHECK (subject ~ '\S'),
    verified_at timestamptz NOT NULL,
    UNIQUE (issuer, subject)
);

CREATE TABLE credentials (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    user_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('session', 'device', 'recovery')),
    digest text NOT NULL CHECK (digest ~ '\S'),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_used_at timestamptz,
    UNIQUE (digest)
);

CREATE TABLE organization_members (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    user_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('admin', 'member')),
    state text NOT NULL CHECK (state IN ('active', 'suspended', 'revoked')),
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, user_id)
);

CREATE TABLE workspaces (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    slug text NOT NULL CHECK (slug ~ '\S'),
    name text NOT NULL CHECK (name ~ '\S'),
    state text NOT NULL CHECK (state IN ('active', 'disabled', 'archived')),
    key_prefix text NOT NULL CHECK (key_prefix ~ '\S'),
    next_number bigint NOT NULL CHECK (next_number > 0),
    public_reporting boolean NOT NULL,
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, slug)
);

CREATE TABLE workspace_members (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    member_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('active', 'suspended', 'revoked')),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, member_id)
);

CREATE TABLE member_roles (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    member_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('admin', 'developer', 'reviewer', 'viewer', 'reporter')),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, member_id, role)
);

CREATE TABLE api_tokens (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    member_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('service', 'cli', 'inspection', 'api')),
    digest text NOT NULL CHECK (digest ~ '\S'),
    scopes text[] NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, digest)
);

CREATE TABLE secrets (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    provider text NOT NULL CHECK (provider ~ '\S'),
    key_version text NOT NULL CHECK (key_version ~ '\S'),
    ciphertext bytea,
    secret_ref text CHECK (secret_ref ~ '\S'),
    rotated_at timestamptz,
    UNIQUE (organization_id, id),
    CHECK (num_nonnulls(ciphertext, secret_ref) = 1),
    CHECK (octet_length(ciphertext) > 0)
);

CREATE TABLE retention_defaults (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    category text NOT NULL CHECK (category ~ '\S'),
    days integer CHECK (days >= 0),
    enabled boolean NOT NULL,
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, category)
);

CREATE TABLE retention_rules (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    category text NOT NULL CHECK (category ~ '\S'),
    days integer CHECK (days >= 0),
    enabled boolean NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, category)
);

CREATE TABLE objects (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    bucket text NOT NULL CHECK (bucket ~ '\S'),
    object_key text NOT NULL CHECK (object_key ~ '\S'),
    version text CHECK (version ~ '\S'),
    digest text NOT NULL CHECK (digest ~ '\S'),
    mime text NOT NULL CHECK (mime ~ '\S'),
    filename text NOT NULL CHECK (filename ~ '\S'),
    bytes bigint NOT NULL CHECK (bytes >= 0),
    state text NOT NULL CHECK (state IN ('pending', 'available', 'quarantined', 'expired', 'deleting', 'deleted')),
    expires_at timestamptz,
    deleted_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, bucket, object_key),
    UNIQUE (object_key)
);

CREATE TABLE operation_receipts (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    actor_ref text NOT NULL CHECK (actor_ref ~ '\S'),
    operation_key text NOT NULL CHECK (operation_key ~ '\S'),
    action text NOT NULL CHECK (action ~ '\S'),
    target_ref text NOT NULL CHECK (target_ref ~ '\S'),
    request_digest text NOT NULL CHECK (request_digest ~ '\S'),
    expected_revision text CHECK (expected_revision ~ '\S'),
    state text NOT NULL CHECK (state IN ('pending', 'accepted', 'recorded', 'reconciling', 'failed')),
    external_ref text CHECK (external_ref ~ '\S'),
    result jsonb,
    checked_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, actor_ref, operation_key)
);

CREATE TABLE outbox_events (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    event_key text NOT NULL CHECK (event_key ~ '\S'),
    topic text NOT NULL CHECK (topic ~ '\S'),
    payload jsonb NOT NULL,
    available_at timestamptz NOT NULL,
    attempts integer NOT NULL CHECK (attempts >= 0),
    lease_until timestamptz,
    lease_token bigint NOT NULL CHECK (lease_token >= 0),
    delivered_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, event_key)
);

CREATE TABLE audit_logs (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid,
    actor_ref text NOT NULL CHECK (actor_ref ~ '\S'),
    action text NOT NULL CHECK (action ~ '\S'),
    target_ref text NOT NULL CHECK (target_ref ~ '\S'),
    trace_id text NOT NULL CHECK (trace_id ~ '\S'),
    before_digest text CHECK (before_digest ~ '\S'),
    after_digest text CHECK (after_digest ~ '\S'),
    outcome text NOT NULL CHECK (outcome ~ '\S'),
    UNIQUE (organization_id, id)
);

CREATE TABLE system_audit (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    actor_ref text NOT NULL CHECK (actor_ref ~ '\S'),
    action text NOT NULL CHECK (action ~ '\S'),
    target_ref text NOT NULL CHECK (target_ref ~ '\S'),
    trace_id text NOT NULL CHECK (trace_id ~ '\S'),
    outcome text NOT NULL CHECK (outcome ~ '\S')
);

CREATE TABLE workspace_templates (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    name text NOT NULL CHECK (name ~ '\S'),
    version integer NOT NULL CHECK (version > 0),
    defaults jsonb NOT NULL,
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, name, version)
);

CREATE TABLE connections (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    kind text NOT NULL CHECK (kind ~ '\S'),
    name text NOT NULL CHECK (name ~ '\S'),
    endpoint text NOT NULL CHECK (endpoint ~ '\S'),
    instance_key text NOT NULL CHECK (instance_key ~ '\S'),
    secret_id uuid,
    auth_scheme text CHECK (auth_scheme IN ('bearer','api_key')),
    CHECK ((kind = 'a2a') = (auth_scheme IS NOT NULL)),
    private_workspace_id uuid,
    enabled boolean NOT NULL,
    health text NOT NULL CHECK (health IN ('unknown', 'healthy', 'degraded', 'unhealthy')),
    checked_at timestamptz,
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, name)
);

CREATE TABLE connection_grants (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    connection_id uuid NOT NULL,
    resource_ref text NOT NULL CHECK (resource_ref ~ '\S'),
    actions text[] NOT NULL,
    revoked_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, connection_id, resource_ref)
);

CREATE TABLE source_bindings (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    grant_id uuid,
    kind text NOT NULL CHECK (kind IN ('builtin', 'airedale', 'jira', 'gitlab')),
    sync_mode text NOT NULL CHECK (sync_mode IN ('builtin', 'webhook', 'poll', 'hybrid')),
    trigger_mode text NOT NULL CHECK (trigger_mode IN ('automatic', 'label', 'command', 'manual')),
    webhook_secret_id uuid,
    interval_seconds integer CHECK (interval_seconds > 0),
    filters jsonb NOT NULL,
    allowed_actions text[] NOT NULL,
    enabled_at timestamptz,
    writer_epoch bigint NOT NULL CHECK (writer_epoch >= 0),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, grant_id),
    CHECK ((kind = 'builtin') = (grant_id IS NULL)),
    CHECK ((kind = 'builtin') = (sync_mode = 'builtin'))
);

CREATE TABLE source_cursors (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    binding_id uuid NOT NULL,
    stream text NOT NULL CHECK (stream ~ '\S'),
    cursor text CHECK (cursor ~ '\S'),
    last_success_at timestamptz,
    error_code text CHECK (error_code ~ '\S'),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, binding_id, stream)
);

CREATE TABLE external_accounts (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    instance_key text NOT NULL CHECK (instance_key ~ '\S'),
    external_user_id text NOT NULL CHECK (external_user_id ~ '\S'),
    member_id uuid,
    verified_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, instance_key, external_user_id)
);

CREATE TABLE repositories (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    name text NOT NULL CHECK (name ~ '\S'),
    mode text NOT NULL CHECK (mode IN ('remote', 'local', 'external')),
    locator text NOT NULL CHECK (locator ~ '\S'),
    base_branch text NOT NULL CHECK (base_branch ~ '\S'),
    purpose text NOT NULL CHECK (purpose ~ '\S'),
    stack text[] NOT NULL,
    grant_id uuid,
    instance_id uuid,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, name),
    CHECK ((mode = 'external') = (instance_id IS NOT NULL)),
    CHECK ((mode = 'remote') = (grant_id IS NOT NULL)),
    CHECK (CASE mode WHEN 'local' THEN locator LIKE '/%' AND locator !~ '(^|/)\.\.(/|$)' WHEN 'remote' THEN locator ~ '^(https|ssh)://[^/@[:space:]]+/.+' ELSE true END)
);

CREATE TABLE repository_rules (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repo_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    action text NOT NULL CHECK (action ~ '\S'),
    path_pattern text NOT NULL CHECK (path_pattern ~ '\S'),
    effect text NOT NULL CHECK (effect IN ('allow', 'deny')),
    risk_floor integer NOT NULL CHECK (risk_floor BETWEEN 0 AND 4),
    match_rules jsonb NOT NULL,
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE repository_links (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repo_id uuid NOT NULL,
    dependency_id uuid NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, repo_id, dependency_id),
    CHECK (repo_id <> dependency_id)
);

CREATE TABLE policies (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    version integer NOT NULL CHECK (version > 0),
    mode text NOT NULL DEFAULT 'collaborative' CHECK (mode IN ('observe', 'collaborative', 'controlled_repair', 'autonomous_repair')),
    max_rounds integer NOT NULL DEFAULT 2 CHECK (max_rounds >= 0),
    questions_per_round integer NOT NULL DEFAULT 3 CHECK (questions_per_round > 0),
    auto_score integer NOT NULL DEFAULT 8 CHECK (auto_score >= 0),
    max_risk integer NOT NULL CHECK (max_risk BETWEEN 0 AND 4),
    max_attempts integer NOT NULL DEFAULT 3 CHECK (max_attempts > 0),
    minutes integer NOT NULL DEFAULT 30 CHECK (minutes > 0),
    max_parallel integer NOT NULL CHECK (max_parallel > 0),
    token_budget bigint CHECK (token_budget >= 0),
    cost_limit numeric(20,8) CHECK (cost_limit >= 0),
    enabled boolean NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, version),
    CHECK (auto_score BETWEEN 0 AND 10)
);

CREATE TABLE instructions (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    version integer NOT NULL CHECK (version > 0),
    body text NOT NULL,
    knowledge_refs text[] NOT NULL,
    allowed_tools text[] NOT NULL,
    allowed_commands text[] NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, role, version)
);

CREATE TABLE environments (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    name text NOT NULL CHECK (name ~ '\S'),
    deployment_source text NOT NULL CHECK (deployment_source ~ '\S'),
    whippet_grant_id uuid,
    project_ref text CHECK (project_ref ~ '\S'),
    test_plan_ref text CHECK (test_plan_ref ~ '\S'),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, name)
);

CREATE TABLE tickets (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    binding_id uuid NOT NULL,
    instance_key text NOT NULL CHECK (instance_key ~ '\S'),
    external_id text NOT NULL CHECK (external_id ~ '\S'),
    external_key text CHECK (external_key ~ '\S'),
    display_key text NOT NULL CHECK (display_key ~ '\S'),
    reporter_ref text NOT NULL CHECK (reporter_ref ~ '\S'),
    status text NOT NULL CHECK (status IN ('new', 'open', 'in_progress', 'waiting', 'resolved', 'closed', 'cancelled')),
    phase text NOT NULL CHECK (phase IN ('intake', 'triage', 'analysis', 'waiting_input', 'planning', 'approval', 'repair', 'review', 'deployment', 'verification', 'acceptance', 'completed', 'handoff')),
    control text NOT NULL CHECK (control IN ('active', 'paused', 'blocked', 'manual_takeover', 'cancelled', 'reconciling')),
    assignee_id uuid,
    current_revision bigint NOT NULL CHECK (current_revision >= 0),
    closed_at timestamptz,
    deleted_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, instance_key, external_id),
    UNIQUE (organization_id, workspace_id, display_key)
);

CREATE TABLE ticket_versions (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision >= 0),
    source_revision text NOT NULL CHECK (source_revision ~ '\S'),
    input_digest text NOT NULL CHECK (input_digest ~ '\S'),
    title text NOT NULL CHECK (title ~ '\S'),
    description text NOT NULL,
    issue_type text CHECK (issue_type ~ '\S'),
    priority text CHECK (priority ~ '\S'),
    labels text[] NOT NULL,
    environment_name text CHECK (environment_name ~ '\S'),
    environment_version text CHECK (environment_version ~ '\S'),
    snapshot jsonb NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, ticket_id, revision),
    UNIQUE (organization_id, workspace_id, ticket_id, id)
);

CREATE TABLE ticket_events (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    binding_id uuid NOT NULL,
    event_id text NOT NULL CHECK (event_id ~ '\S'),
    ticket_id uuid,
    kind text NOT NULL CHECK (kind ~ '\S'),
    digest text NOT NULL CHECK (digest ~ '\S'),
    occurred_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('received', 'processed', 'ignored', 'failed')),
    version_id uuid,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, binding_id, event_id),
    CHECK (version_id IS NULL OR ticket_id IS NOT NULL)
);

CREATE TABLE ticket_comments (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    ticket_id uuid NOT NULL,
    comment_ref text NOT NULL CHECK (comment_ref ~ '\S'),
    author_ref text NOT NULL CHECK (author_ref ~ '\S'),
    visibility text NOT NULL CHECK (visibility IN ('public', 'internal')),
    revision text NOT NULL CHECK (revision ~ '\S'),
    body text NOT NULL,
    deleted_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, ticket_id, comment_ref),
    UNIQUE (organization_id, workspace_id, ticket_id, id)
);

CREATE TABLE ticket_attachments (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    ticket_id uuid NOT NULL,
    comment_id uuid,
    source_ref text NOT NULL CHECK (source_ref ~ '\S'),
    filename text NOT NULL CHECK (filename ~ '\S'),
    mime text NOT NULL CHECK (mime ~ '\S'),
    bytes bigint NOT NULL CHECK (bytes >= 0),
    author_ref text NOT NULL CHECK (author_ref ~ '\S'),
    revision text NOT NULL CHECK (revision ~ '\S'),
    visibility text NOT NULL CHECK (visibility IN ('public', 'internal')),
    object_id uuid,
    withdrawn_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, ticket_id, source_ref)
);

CREATE TABLE ticket_holds (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    ticket_id uuid NOT NULL,
    reason text NOT NULL CHECK (reason ~ '\S'),
    released_at timestamptz,
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE workflow_runs (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    ticket_id uuid NOT NULL,
    version_id uuid NOT NULL,
    policy_id uuid NOT NULL,
    round integer NOT NULL CHECK (round >= 0),
    trigger_ref text NOT NULL CHECK (trigger_ref ~ '\S'),
    state text NOT NULL CHECK (state IN ('pending', 'running', 'waiting_input', 'paused', 'blocked', 'completed', 'cancelled', 'failed', 'reconciling')),
    stopped_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, ticket_id, round)
);

CREATE TABLE workflow_events (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    run_id uuid NOT NULL,
    sequence bigint NOT NULL CHECK (sequence >= 0),
    stage text NOT NULL CHECK (stage ~ '\S'),
    actor_ref text NOT NULL CHECK (actor_ref ~ '\S'),
    reason text NOT NULL CHECK (reason ~ '\S'),
    receipt_id uuid,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, run_id, sequence)
);

CREATE TABLE analyses (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    run_id uuid NOT NULL,
    task_id uuid NOT NULL,
    classification text NOT NULL CHECK (classification IN ('explanation', 'needs_information', 'bug', 'change_request', 'environment', 'data', 'duplicate', 'unclassified')),
    summary text NOT NULL CHECK (summary ~ '\S'),
    public_summary text CHECK (public_summary ~ '\S'),
    findings jsonb NOT NULL,
    risk integer NOT NULL CHECK (risk BETWEEN 0 AND 4),
    route text NOT NULL CHECK (route IN ('reply', 'ask', 'technical_analysis', 'handoff', 'analysis', 'repair')),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, task_id)
);

CREATE TABLE assessments (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    analysis_id uuid NOT NULL,
    factor text NOT NULL CHECK (factor IN ('cause_or_requirement', 'implementation', 'impact', 'scope_and_checks', 'verification')),
    score integer NOT NULL CHECK (score >= 0),
    reason text NOT NULL CHECK (reason ~ '\S'),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, analysis_id, factor),
    CHECK (score BETWEEN 0 AND 2)
);

CREATE TABLE evidence (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind ~ '\S'),
    source_ref text NOT NULL CHECK (source_ref ~ '\S'),
    revision text NOT NULL CHECK (revision ~ '\S'),
    digest text NOT NULL CHECK (digest ~ '\S'),
    object_id uuid,
    visibility text NOT NULL CHECK (visibility IN ('public', 'internal')),
    expires_at timestamptz,
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE assessment_evidence (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    assessment_id uuid NOT NULL,
    evidence_id uuid NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, assessment_id, evidence_id)
);

CREATE TABLE cases (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    title text NOT NULL CHECK (title ~ '\S'),
    root_cause text CHECK (root_cause ~ '\S'),
    state text NOT NULL CHECK (state IN ('open', 'resolved', 'closed')),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE case_links (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    case_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    confirmed_by_id uuid NOT NULL,
    released_at timestamptz,
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE ai_providers (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    grant_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('managed', 'external', 'corgi')),
    endpoint_mode text,
    CHECK (endpoint_mode IS NULL OR
           (kind = 'managed' AND endpoint_mode IN ('responses','chat_completions')) OR
           (kind = 'external' AND endpoint_mode IN ('mcp','bridge','a2a_1.0')) OR
           (kind = 'corgi' AND endpoint_mode = 'a2a_1.0')),
    CHECK (kind = 'corgi' OR (parent_ref IS NULL AND subproject_ref IS NULL)),
    parent_ref text CHECK (parent_ref ~ '\S'),
    subproject_ref text CHECK (subproject_ref ~ '\S'),
    enabled boolean NOT NULL,
    config jsonb NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, grant_id, kind)
);

CREATE TABLE agent_definitions (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    provider_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    name text NOT NULL CHECK (name ~ '\S'),
    version integer NOT NULL CHECK (version > 0),
    target text NOT NULL CHECK (target ~ '\S'),
    capabilities text[] NOT NULL,
    params jsonb NOT NULL,
    instruction_id uuid NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, name, version)
);

CREATE TABLE agent_instances (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    definition_id uuid NOT NULL,
    name text NOT NULL CHECK (name ~ '\S'),
    credential_hash text CHECK (credential_hash ~ '\S'),
    last_seen_at timestamptz,
    max_parallel integer NOT NULL DEFAULT 1 CHECK (max_parallel > 0),
    revoked_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, name)
);

CREATE TABLE pairing_codes (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    instance_id uuid NOT NULL,
    digest text NOT NULL CHECK (digest ~ '\S'),
    expires_at timestamptz NOT NULL DEFAULT now() + interval '10 minutes',
    used_at timestamptz,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, digest),
    CHECK (expires_at > created_at AND expires_at <= created_at + interval '10 minutes'),
    CHECK (used_at >= created_at AND used_at < expires_at)
);

CREATE TABLE role_routes (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    priority integer NOT NULL CHECK (priority >= 0),
    definition_id uuid NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, role, priority)
);

-- The collection exists even when a saved draft has no candidates.
CREATE TABLE agent_rule_sets (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    phase text NOT NULL CHECK (phase ~ '\S'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    draft_version bigint NOT NULL DEFAULT 1 CHECK (draft_version > 0),
    active_version bigint CHECK (active_version BETWEEN 1 AND draft_version),
    PRIMARY KEY (organization_id, workspace_id, role, phase),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

-- Versioned candidate sets. role_routes remains the existing analysis projection.
CREATE TABLE agent_rules (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    priority integer NOT NULL CHECK (priority >= 0),
    definition_id uuid NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    UNIQUE (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions (organization_id, workspace_id, id),
    phase text NOT NULL DEFAULT 'analysis' CHECK (phase ~ '\S'),
    policy_version bigint NOT NULL DEFAULT 1 CHECK (policy_version > 0),
    conditions jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(conditions) = 'object'),
    data_level text NOT NULL DEFAULT 'basic' CHECK (data_level IN ('basic','deep','development')),
    tools text[] NOT NULL DEFAULT '{}',
    budget jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(budget) = 'object'),
    fallback boolean NOT NULL DEFAULT false,
    UNIQUE (organization_id, workspace_id, role, phase, policy_version, priority)
);

CREATE UNIQUE INDEX active_route_priority ON agent_rules
    (organization_id, workspace_id, role, phase, priority) WHERE enabled;

CREATE TABLE work_items (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    run_id uuid,
    stage text NOT NULL CHECK (stage ~ '\S'),
    dedup_key text NOT NULL CHECK (dedup_key ~ '\S'),
    state text NOT NULL CHECK (state IN ('pending', 'leased', 'completed', 'failed', 'cancelled', 'reconciling', 'quarantined')),
    priority integer NOT NULL CHECK (priority >= 0),
    available_at timestamptz NOT NULL,
    attempts integer NOT NULL CHECK (attempts >= 0),
    lease_owner text CHECK (lease_owner ~ '\S'),
    lease_until timestamptz,
    lease_token bigint NOT NULL CHECK (lease_token >= 0),
    writer_epoch bigint NOT NULL CHECK (writer_epoch >= 0),
    last_error text,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, dedup_key),
    CHECK ((state = 'leased') = (lease_until IS NOT NULL AND lease_owner IS NOT NULL)),
    CHECK ((lease_owner IS NULL) = (lease_until IS NULL))
);

CREATE TABLE agent_tasks (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    work_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm', 'rd', 'reviewer', 'qa')),
    input_version_id uuid NOT NULL,
    policy_id uuid NOT NULL,
    operation_key text NOT NULL CHECK (operation_key ~ '\S'),
    authorization_digest text NOT NULL CHECK (authorization_digest ~ '\S'),
    input jsonb NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'dispatched', 'running', 'waiting_input', 'validating', 'completed', 'failed', 'cancelling', 'cancelled', 'reconciling')),
    deadline timestamptz NOT NULL,
    cancelled_at timestamptz,
    reason text CHECK (reason ~ '\S'),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, operation_key)
);

CREATE TABLE agent_attempts (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    task_id uuid NOT NULL,
    number integer NOT NULL CHECK (number > 0),
    definition_id uuid NOT NULL,
    message_id text CHECK (message_id ~ '\S'),
    UNIQUE (organization_id, workspace_id, message_id),
    -- Immutable routing, authorization versions and restricted input references.
    dispatch_snapshot jsonb CHECK (jsonb_typeof(dispatch_snapshot) = 'object'),
    trial boolean NOT NULL DEFAULT false,
    instance_id uuid,
    external_ref text CHECK (external_ref ~ '\S'),
    context_ref text CHECK (context_ref ~ '\S'),
    lease_token bigint NOT NULL CHECK (lease_token >= 0),
    lease_until timestamptz,
    state text NOT NULL CHECK (state IN ('pending', 'dispatched', 'running', 'waiting_input', 'validating', 'completed', 'failed', 'cancelling', 'cancelled', 'reconciling')),
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    tokens bigint CHECK (tokens >= 0),
    cost numeric(20,8) CHECK (cost >= 0),
    currency text CHECK (currency ~ '\S'),
    output jsonb,
    receipt_id uuid,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, task_id, number),
    CHECK (ended_at >= started_at),
    CHECK ((ended_at IS NOT NULL) = (state IN ('completed','failed','cancelled')))
);

CREATE TABLE ai_bindings (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    provider_id uuid NOT NULL,
    gateway_ref text NOT NULL CHECK (gateway_ref ~ '\S'),
    parent_ref text NOT NULL CHECK (parent_ref ~ '\S'),
    external_id text NOT NULL CHECK (external_id ~ '\S'),
    creation_key text NOT NULL CHECK (creation_key ~ '\S'),
    request_digest text NOT NULL CHECK (request_digest ~ '\S'),
    subproject_ref text CHECK (subproject_ref ~ '\S'),
    state text NOT NULL CHECK (state IN ('pending','active','disabled','reconciling')),
    CHECK (state <> 'active' OR subproject_ref IS NOT NULL),
    UNIQUE (organization_id, workspace_id, gateway_ref, parent_ref),
    UNIQUE (organization_id, workspace_id, creation_key),
    FOREIGN KEY (organization_id, workspace_id, provider_id) REFERENCES ai_providers (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE ai_catalogs (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    provider_id uuid NOT NULL,
    provider_version bigint NOT NULL CHECK (provider_version > 0),
    grant_version bigint NOT NULL CHECK (grant_version > 0),
    connection_version bigint NOT NULL CHECK (connection_version > 0),
    scope_ref text NOT NULL CHECK (scope_ref ~ '\S'),
    etag text,
    targets jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(targets) = 'array'),
    last_success_at timestamptz,
    state text NOT NULL CHECK (state IN ('syncing','ready','stale','failed')),
    CHECK (state <> 'ready' OR last_success_at IS NOT NULL),
    UNIQUE (organization_id, workspace_id, provider_id, provider_version, grant_version, connection_version, scope_ref),
    FOREIGN KEY (organization_id, workspace_id, provider_id) REFERENCES ai_providers (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE agent_attempt_events (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    attempt_id uuid NOT NULL,
    event_key text NOT NULL CHECK (event_key ~ '\S'),
    kind text NOT NULL CHECK (kind ~ '\S'),
    evidence_ref text CHECK (evidence_ref ~ '\S'),
    summary jsonb NOT NULL CHECK (jsonb_typeof(summary) = 'object'),
    UNIQUE (organization_id, workspace_id, attempt_id, event_key),
    FOREIGN KEY (organization_id, workspace_id, attempt_id) REFERENCES agent_attempts (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE agent_usage (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    attempt_id uuid NOT NULL,
    meter_key text NOT NULL CHECK (meter_key ~ '\S'),
    source text NOT NULL CHECK (source ~ '\S'),
    quality text NOT NULL CHECK (quality IN ('unknown','estimated','measured')),
    unit text NOT NULL CHECK (unit ~ '\S'),
    currency text CHECK (currency ~ '^[A-Z]{3}$'),
    amount numeric(24,8) CHECK (amount >= 0),
    CHECK ((quality = 'unknown') = (amount IS NULL)),
    CHECK (unit <> 'cost' OR amount IS NULL OR currency IS NOT NULL),
    UNIQUE (organization_id, workspace_id, attempt_id, meter_key),
    FOREIGN KEY (organization_id, workspace_id, attempt_id) REFERENCES agent_attempts (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE repair_plans (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    run_id uuid NOT NULL,
    case_id uuid,
    version integer NOT NULL CHECK (version > 0),
    digest text NOT NULL CHECK (digest ~ '\S'),
    risk integer NOT NULL CHECK (risk BETWEEN 0 AND 4),
    scope text NOT NULL CHECK (scope ~ '\S'),
    strategy text NOT NULL CHECK (strategy ~ '\S'),
    acceptance text NOT NULL CHECK (acceptance ~ '\S'),
    verification text NOT NULL CHECK (verification ~ '\S'),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, run_id, version)
);

CREATE TABLE repair_targets (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    repo_id uuid NOT NULL,
    base_commit text NOT NULL CHECK (base_commit ~ '\S'),
    allowed_paths text[] NOT NULL,
    deploy_order integer NOT NULL CHECK (deploy_order >= 0),
    rule_version integer NOT NULL CHECK (rule_version > 0),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, plan_id, repo_id)
);

CREATE TABLE repair_approvals (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    target_id uuid NOT NULL,
    ticket_version_id uuid NOT NULL,
    reviewer_id uuid NOT NULL,
    decision text NOT NULL CHECK (decision IN ('approve', 'reject')),
    plan_digest text NOT NULL CHECK (plan_digest ~ '\S'),
    policy_id uuid NOT NULL,
    reason text NOT NULL CHECK (reason ~ '\S'),
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE repair_tasks (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    target_id uuid NOT NULL,
    branch text NOT NULL CHECK (branch ~ '\S'),
    state text NOT NULL CHECK (state IN ('pending', 'running', 'reviewing', 'blocked', 'completed', 'cancelled', 'failed', 'reconciling')),
    commit_ref text CHECK (commit_ref ~ '\S'),
    mr_ref text CHECK (mr_ref ~ '\S'),
    receipt_id uuid,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, target_id)
);

CREATE TABLE repair_attempts (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repair_id uuid NOT NULL,
    number integer NOT NULL CHECK (number > 0),
    task_id uuid NOT NULL,
    result text NOT NULL CHECK (result ~ '\S'),
    diff_id uuid,
    test_report_id uuid,
    elapsed_ms bigint NOT NULL CHECK (elapsed_ms >= 0),
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, repair_id, number)
);

CREATE TABLE reviews (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repair_id uuid NOT NULL,
    task_id uuid NOT NULL,
    diff_digest text NOT NULL CHECK (diff_digest ~ '\S'),
    verdict text NOT NULL CHECK (verdict IN ('pass', 'changes_requested', 'blocked')),
    findings jsonb NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, task_id)
);

CREATE TABLE deployments (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repair_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    commit_ref text NOT NULL CHECK (commit_ref ~ '\S'),
    release_ref text NOT NULL CHECK (release_ref ~ '\S'),
    deployed_at timestamptz NOT NULL,
    proof_id uuid NOT NULL,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, repair_id, environment_id, release_ref)
);

CREATE TABLE verifications (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    deployment_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind ~ '\S'),
    external_run_ref text CHECK (external_run_ref ~ '\S'),
    verifier_ref text NOT NULL CHECK (verifier_ref ~ '\S'),
    result text NOT NULL CHECK (result IN ('passed', 'failed', 'inconclusive')),
    coverage jsonb NOT NULL,
    proof_id uuid NOT NULL,
    UNIQUE (organization_id, workspace_id, id)
);

CREATE TABLE acceptances (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    run_id uuid NOT NULL,
    reporter_ref text NOT NULL CHECK (reporter_ref ~ '\S'),
    decision text NOT NULL CHECK (decision IN ('resolved', 'unresolved', 'help')),
    receipt_id uuid NOT NULL,
    note text,
    UNIQUE (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, receipt_id)
);

-- Scoped relationships
ALTER TABLE identities ADD FOREIGN KEY (user_id) REFERENCES users (id);
ALTER TABLE credentials ADD FOREIGN KEY (user_id) REFERENCES users (id);
ALTER TABLE organization_members ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE organization_members ADD FOREIGN KEY (user_id) REFERENCES users (id);
ALTER TABLE workspaces ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE workspace_members ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE workspace_members ADD FOREIGN KEY (organization_id, member_id) REFERENCES organization_members (organization_id, id);
ALTER TABLE member_roles ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE member_roles ADD FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE api_tokens ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE api_tokens ADD FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE secrets ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE retention_defaults ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE retention_rules ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE objects ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE operation_receipts ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE outbox_events ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE audit_logs ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE audit_logs ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE workspace_templates ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE connections ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);
ALTER TABLE connections ADD FOREIGN KEY (organization_id, secret_id) REFERENCES secrets (organization_id, id);
ALTER TABLE connections ADD FOREIGN KEY (organization_id, private_workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE connection_grants ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE connection_grants ADD FOREIGN KEY (organization_id, connection_id) REFERENCES connections (organization_id, id);
ALTER TABLE source_bindings ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE source_bindings ADD FOREIGN KEY (organization_id, workspace_id, grant_id) REFERENCES connection_grants (organization_id, workspace_id, id);
ALTER TABLE source_bindings ADD FOREIGN KEY (organization_id, webhook_secret_id) REFERENCES secrets (organization_id, id);
ALTER TABLE source_cursors ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE source_cursors ADD FOREIGN KEY (organization_id, workspace_id, binding_id) REFERENCES source_bindings (organization_id, workspace_id, id);
ALTER TABLE external_accounts ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE external_accounts ADD FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE repositories ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repositories ADD FOREIGN KEY (organization_id, workspace_id, grant_id) REFERENCES connection_grants (organization_id, workspace_id, id);
ALTER TABLE repositories ADD FOREIGN KEY (organization_id, workspace_id, instance_id) REFERENCES agent_instances (organization_id, workspace_id, id);
ALTER TABLE repository_rules ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repository_rules ADD FOREIGN KEY (organization_id, workspace_id, repo_id) REFERENCES repositories (organization_id, workspace_id, id);
ALTER TABLE repository_links ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repository_links ADD FOREIGN KEY (organization_id, workspace_id, repo_id) REFERENCES repositories (organization_id, workspace_id, id);
ALTER TABLE repository_links ADD FOREIGN KEY (organization_id, workspace_id, dependency_id) REFERENCES repositories (organization_id, workspace_id, id);
ALTER TABLE policies ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE instructions ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE environments ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE environments ADD FOREIGN KEY (organization_id, workspace_id, whippet_grant_id) REFERENCES connection_grants (organization_id, workspace_id, id);
ALTER TABLE tickets ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE tickets ADD FOREIGN KEY (organization_id, workspace_id, binding_id) REFERENCES source_bindings (organization_id, workspace_id, id);
ALTER TABLE tickets ADD FOREIGN KEY (organization_id, workspace_id, assignee_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE ticket_versions ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ticket_versions ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE ticket_events ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ticket_events ADD FOREIGN KEY (organization_id, workspace_id, binding_id) REFERENCES source_bindings (organization_id, workspace_id, id);
ALTER TABLE ticket_events ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE ticket_events ADD FOREIGN KEY (organization_id, workspace_id, version_id) REFERENCES ticket_versions (organization_id, workspace_id, id);
ALTER TABLE ticket_events ADD FOREIGN KEY (organization_id, workspace_id, ticket_id, version_id) REFERENCES ticket_versions (organization_id, workspace_id, ticket_id, id);
ALTER TABLE ticket_comments ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ticket_comments ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE ticket_attachments ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ticket_attachments ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE ticket_attachments ADD FOREIGN KEY (organization_id, workspace_id, comment_id) REFERENCES ticket_comments (organization_id, workspace_id, id);
ALTER TABLE ticket_attachments ADD FOREIGN KEY (organization_id, workspace_id, object_id) REFERENCES objects (organization_id, workspace_id, id);
ALTER TABLE ticket_attachments ADD FOREIGN KEY (organization_id, workspace_id, ticket_id, comment_id) REFERENCES ticket_comments (organization_id, workspace_id, ticket_id, id);
ALTER TABLE ticket_holds ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ticket_holds ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE workflow_runs ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE workflow_runs ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE workflow_runs ADD FOREIGN KEY (organization_id, workspace_id, version_id) REFERENCES ticket_versions (organization_id, workspace_id, id);
ALTER TABLE workflow_runs ADD FOREIGN KEY (organization_id, workspace_id, policy_id) REFERENCES policies (organization_id, workspace_id, id);
ALTER TABLE workflow_runs ADD FOREIGN KEY (organization_id, workspace_id, ticket_id, version_id) REFERENCES ticket_versions (organization_id, workspace_id, ticket_id, id);
ALTER TABLE workflow_events ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE workflow_events ADD FOREIGN KEY (organization_id, workspace_id, run_id) REFERENCES workflow_runs (organization_id, workspace_id, id);
ALTER TABLE workflow_events ADD FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id);
ALTER TABLE analyses ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE analyses ADD FOREIGN KEY (organization_id, workspace_id, run_id) REFERENCES workflow_runs (organization_id, workspace_id, id);
ALTER TABLE analyses ADD FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES agent_tasks (organization_id, workspace_id, id);
ALTER TABLE assessments ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE assessments ADD FOREIGN KEY (organization_id, workspace_id, analysis_id) REFERENCES analyses (organization_id, workspace_id, id);
ALTER TABLE evidence ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE evidence ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE evidence ADD FOREIGN KEY (organization_id, workspace_id, object_id) REFERENCES objects (organization_id, workspace_id, id);
ALTER TABLE assessment_evidence ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE assessment_evidence ADD FOREIGN KEY (organization_id, workspace_id, assessment_id) REFERENCES assessments (organization_id, workspace_id, id);
ALTER TABLE assessment_evidence ADD FOREIGN KEY (organization_id, workspace_id, evidence_id) REFERENCES evidence (organization_id, workspace_id, id);
ALTER TABLE cases ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE case_links ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE case_links ADD FOREIGN KEY (organization_id, workspace_id, case_id) REFERENCES cases (organization_id, workspace_id, id);
ALTER TABLE case_links ADD FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets (organization_id, workspace_id, id);
ALTER TABLE case_links ADD FOREIGN KEY (organization_id, workspace_id, confirmed_by_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE ai_providers ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE ai_providers ADD FOREIGN KEY (organization_id, workspace_id, grant_id) REFERENCES connection_grants (organization_id, workspace_id, id);
ALTER TABLE agent_definitions ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE agent_definitions ADD FOREIGN KEY (organization_id, workspace_id, provider_id) REFERENCES ai_providers (organization_id, workspace_id, id);
ALTER TABLE agent_definitions ADD FOREIGN KEY (organization_id, workspace_id, instruction_id) REFERENCES instructions (organization_id, workspace_id, id);
ALTER TABLE agent_instances ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE agent_instances ADD FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions (organization_id, workspace_id, id);
ALTER TABLE pairing_codes ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE pairing_codes ADD FOREIGN KEY (organization_id, workspace_id, instance_id) REFERENCES agent_instances (organization_id, workspace_id, id);
ALTER TABLE role_routes ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE role_routes ADD FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions (organization_id, workspace_id, id);
ALTER TABLE work_items ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE work_items ADD FOREIGN KEY (organization_id, workspace_id, run_id) REFERENCES workflow_runs (organization_id, workspace_id, id);
ALTER TABLE agent_tasks ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE agent_tasks ADD FOREIGN KEY (organization_id, workspace_id, work_id) REFERENCES work_items (organization_id, workspace_id, id);
ALTER TABLE agent_tasks ADD FOREIGN KEY (organization_id, workspace_id, input_version_id) REFERENCES ticket_versions (organization_id, workspace_id, id);
ALTER TABLE agent_tasks ADD FOREIGN KEY (organization_id, workspace_id, policy_id) REFERENCES policies (organization_id, workspace_id, id);
ALTER TABLE agent_attempts ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE agent_attempts ADD FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES agent_tasks (organization_id, workspace_id, id);
ALTER TABLE agent_attempts ADD FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions (organization_id, workspace_id, id);
ALTER TABLE agent_attempts ADD FOREIGN KEY (organization_id, workspace_id, instance_id) REFERENCES agent_instances (organization_id, workspace_id, id);
ALTER TABLE agent_attempts ADD FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id);
ALTER TABLE repair_plans ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repair_plans ADD FOREIGN KEY (organization_id, workspace_id, run_id) REFERENCES workflow_runs (organization_id, workspace_id, id);
ALTER TABLE repair_plans ADD FOREIGN KEY (organization_id, workspace_id, case_id) REFERENCES cases (organization_id, workspace_id, id);
ALTER TABLE repair_targets ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repair_targets ADD FOREIGN KEY (organization_id, workspace_id, plan_id) REFERENCES repair_plans (organization_id, workspace_id, id);
ALTER TABLE repair_targets ADD FOREIGN KEY (organization_id, workspace_id, repo_id) REFERENCES repositories (organization_id, workspace_id, id);
ALTER TABLE repair_approvals ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repair_approvals ADD FOREIGN KEY (organization_id, workspace_id, target_id) REFERENCES repair_targets (organization_id, workspace_id, id);
ALTER TABLE repair_approvals ADD FOREIGN KEY (organization_id, workspace_id, ticket_version_id) REFERENCES ticket_versions (organization_id, workspace_id, id);
ALTER TABLE repair_approvals ADD FOREIGN KEY (organization_id, workspace_id, reviewer_id) REFERENCES workspace_members (organization_id, workspace_id, id);
ALTER TABLE repair_approvals ADD FOREIGN KEY (organization_id, workspace_id, policy_id) REFERENCES policies (organization_id, workspace_id, id);
ALTER TABLE repair_tasks ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repair_tasks ADD FOREIGN KEY (organization_id, workspace_id, target_id) REFERENCES repair_targets (organization_id, workspace_id, id);
ALTER TABLE repair_tasks ADD FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id);
ALTER TABLE repair_attempts ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE repair_attempts ADD FOREIGN KEY (organization_id, workspace_id, repair_id) REFERENCES repair_tasks (organization_id, workspace_id, id);
ALTER TABLE repair_attempts ADD FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES agent_tasks (organization_id, workspace_id, id);
ALTER TABLE repair_attempts ADD FOREIGN KEY (organization_id, workspace_id, diff_id) REFERENCES objects (organization_id, workspace_id, id);
ALTER TABLE repair_attempts ADD FOREIGN KEY (organization_id, workspace_id, test_report_id) REFERENCES objects (organization_id, workspace_id, id);
ALTER TABLE reviews ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE reviews ADD FOREIGN KEY (organization_id, workspace_id, repair_id) REFERENCES repair_tasks (organization_id, workspace_id, id);
ALTER TABLE reviews ADD FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES agent_tasks (organization_id, workspace_id, id);
ALTER TABLE deployments ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE deployments ADD FOREIGN KEY (organization_id, workspace_id, repair_id) REFERENCES repair_tasks (organization_id, workspace_id, id);
ALTER TABLE deployments ADD FOREIGN KEY (organization_id, workspace_id, environment_id) REFERENCES environments (organization_id, workspace_id, id);
ALTER TABLE deployments ADD FOREIGN KEY (organization_id, workspace_id, proof_id) REFERENCES evidence (organization_id, workspace_id, id);
ALTER TABLE verifications ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE verifications ADD FOREIGN KEY (organization_id, workspace_id, deployment_id) REFERENCES deployments (organization_id, workspace_id, id);
ALTER TABLE verifications ADD FOREIGN KEY (organization_id, workspace_id, proof_id) REFERENCES evidence (organization_id, workspace_id, id);
ALTER TABLE acceptances ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);
ALTER TABLE acceptances ADD FOREIGN KEY (organization_id, workspace_id, run_id) REFERENCES workflow_runs (organization_id, workspace_id, id);
ALTER TABLE acceptances ADD FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id);

-- Access paths
CREATE UNIQUE INDEX ON users (login) WHERE login IS NOT NULL;
CREATE INDEX ON identities (user_id);
CREATE INDEX ON credentials (user_id);
CREATE INDEX ON organization_members (user_id);
CREATE INDEX ON workspace_members (organization_id, member_id);
CREATE INDEX ON api_tokens (organization_id, workspace_id, member_id);
CREATE INDEX ON objects (organization_id, workspace_id, state, expires_at);
CREATE INDEX ON operation_receipts (organization_id, workspace_id, state, checked_at);
CREATE INDEX ON outbox_events (organization_id, workspace_id, available_at, id) WHERE delivered_at IS NULL;
CREATE INDEX ON audit_logs (organization_id, workspace_id, created_at, id);
CREATE INDEX ON system_audit (created_at, id);
CREATE INDEX ON connections (organization_id, kind, instance_key);
CREATE INDEX ON connections (organization_id, secret_id);
CREATE INDEX ON connections (organization_id, private_workspace_id);
CREATE INDEX ON connection_grants (organization_id, connection_id);
CREATE UNIQUE INDEX ON source_bindings (organization_id, workspace_id) WHERE kind = 'builtin';
CREATE INDEX ON source_bindings (organization_id, webhook_secret_id);
CREATE INDEX ON external_accounts (organization_id, workspace_id, member_id);
CREATE INDEX ON repositories (organization_id, workspace_id, grant_id);
CREATE INDEX ON repositories (organization_id, workspace_id, instance_id);
CREATE INDEX ON repository_rules (organization_id, workspace_id, repo_id, version);
CREATE INDEX ON repository_links (organization_id, workspace_id, dependency_id);
CREATE UNIQUE INDEX ON policies (organization_id, workspace_id) WHERE enabled;
CREATE INDEX ON environments (organization_id, workspace_id, whippet_grant_id);
CREATE INDEX ON tickets (organization_id, workspace_id, control, phase, updated_at, id);
CREATE INDEX ON tickets (organization_id, workspace_id, binding_id);
CREATE INDEX ON tickets (organization_id, workspace_id, assignee_id);
CREATE INDEX ON ticket_events (organization_id, workspace_id, ticket_id, occurred_at);
CREATE INDEX ON ticket_events (organization_id, workspace_id, version_id);
CREATE INDEX ON ticket_events (organization_id, workspace_id, ticket_id, version_id);
CREATE INDEX ON ticket_comments (organization_id, workspace_id, ticket_id, created_at, id);
CREATE INDEX ON ticket_attachments (organization_id, workspace_id, comment_id);
CREATE INDEX ON ticket_attachments (organization_id, workspace_id, object_id);
CREATE INDEX ON ticket_attachments (organization_id, workspace_id, ticket_id, comment_id);
CREATE INDEX ON ticket_holds (organization_id, workspace_id, ticket_id) WHERE released_at IS NULL;
CREATE INDEX ON ticket_holds (organization_id, workspace_id, ticket_id);
CREATE INDEX ON workflow_runs (organization_id, workspace_id, version_id);
CREATE INDEX ON workflow_runs (organization_id, workspace_id, policy_id);
CREATE INDEX ON workflow_runs (organization_id, workspace_id, ticket_id, version_id);
CREATE INDEX ON workflow_events (organization_id, workspace_id, receipt_id);
CREATE INDEX ON analyses (organization_id, workspace_id, run_id);
CREATE INDEX ON evidence (organization_id, workspace_id, ticket_id, kind);
CREATE INDEX ON evidence (organization_id, workspace_id, object_id);
CREATE INDEX ON assessment_evidence (organization_id, workspace_id, evidence_id);
CREATE INDEX ON cases (organization_id, workspace_id, state, updated_at);
CREATE UNIQUE INDEX ON case_links (organization_id, workspace_id, case_id, ticket_id) WHERE released_at IS NULL;
CREATE INDEX ON case_links (organization_id, workspace_id, case_id);
CREATE INDEX ON case_links (organization_id, workspace_id, ticket_id);
CREATE INDEX ON case_links (organization_id, workspace_id, confirmed_by_id);
CREATE INDEX ON agent_definitions (organization_id, workspace_id, provider_id);
CREATE INDEX ON agent_definitions (organization_id, workspace_id, instruction_id);
CREATE INDEX ON agent_instances (organization_id, workspace_id, definition_id);
CREATE INDEX ON pairing_codes (organization_id, workspace_id, instance_id);
CREATE INDEX ON role_routes (organization_id, workspace_id, definition_id);
CREATE INDEX ON work_items (organization_id, workspace_id, priority, available_at, id) WHERE state = 'pending';
CREATE INDEX ON work_items (organization_id, workspace_id, lease_until) WHERE state = 'leased';
CREATE INDEX ON work_items (organization_id, workspace_id, run_id);
CREATE INDEX ON agent_tasks (organization_id, workspace_id, state, deadline);
CREATE INDEX ON agent_tasks (organization_id, workspace_id, work_id);
CREATE INDEX ON agent_tasks (organization_id, workspace_id, input_version_id);
CREATE INDEX ON agent_tasks (organization_id, workspace_id, policy_id);
CREATE UNIQUE INDEX ON agent_attempts (organization_id, workspace_id, task_id) WHERE ended_at IS NULL;
CREATE INDEX ON agent_attempts (organization_id, workspace_id, definition_id);
CREATE INDEX ON agent_attempts (organization_id, workspace_id, instance_id);
CREATE INDEX ON agent_attempts (organization_id, workspace_id, receipt_id);
CREATE INDEX ON repair_plans (organization_id, workspace_id, case_id);
CREATE INDEX ON repair_targets (organization_id, workspace_id, repo_id);
CREATE INDEX ON repair_approvals (organization_id, workspace_id, target_id, created_at);
CREATE INDEX ON repair_approvals (organization_id, workspace_id, ticket_version_id);
CREATE INDEX ON repair_approvals (organization_id, workspace_id, reviewer_id);
CREATE INDEX ON repair_approvals (organization_id, workspace_id, policy_id);
CREATE INDEX ON repair_tasks (organization_id, workspace_id, receipt_id);
CREATE INDEX ON repair_attempts (organization_id, workspace_id, task_id);
CREATE INDEX ON repair_attempts (organization_id, workspace_id, diff_id);
CREATE INDEX ON repair_attempts (organization_id, workspace_id, test_report_id);
CREATE INDEX ON reviews (organization_id, workspace_id, repair_id);
CREATE INDEX ON deployments (organization_id, workspace_id, environment_id);
CREATE INDEX ON deployments (organization_id, workspace_id, proof_id);
CREATE INDEX ON verifications (organization_id, workspace_id, deployment_id, created_at);
CREATE INDEX ON verifications (organization_id, workspace_id, proof_id);
CREATE INDEX ON acceptances (organization_id, workspace_id, run_id);

-- UUIDs are assigned by the caller. Empty custom settings survive pooled
-- transaction boundaries as empty strings and must never match a row.
CREATE FUNCTION scope_id(setting text) RETURNS uuid
LANGUAGE sql STABLE AS $$
    SELECT nullif(current_setting(setting, true), '')::uuid
$$;

CREATE FUNCTION advance_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := clock_timestamp();
    NEW.row_version := OLD.row_version + 1;
    RETURN NEW;
END
$$;

-- Only an unreported cost can acquire a currency. Never re-denominate a meter.
CREATE FUNCTION guard_meter_currency() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.currency IS DISTINCT FROM OLD.currency AND
       (OLD.currency IS NOT NULL OR OLD.unit <> 'cost' OR OLD.quality <> 'unknown') THEN
        RAISE EXCEPTION 'invalid meter currency change' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;

-- Expiry requires reconciliation. It never authorizes completion or renewal.
CREATE FUNCTION guard_work_lease() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.lease_token < OLD.lease_token OR NEW.writer_epoch < OLD.writer_epoch THEN
        RAISE EXCEPTION 'stale work version' USING ERRCODE = '23514';
    END IF;
    IF OLD.state = 'leased' AND OLD.lease_until <= clock_timestamp()
       AND NEW.state NOT IN ('reconciling', 'cancelled', 'quarantined') THEN
        RAISE EXCEPTION 'expired work lease' USING ERRCODE = '23514';
    END IF;
    IF NEW.state = 'leased' AND (NEW.lease_until <= clock_timestamp() OR
       ((OLD.state <> 'leased' OR OLD.lease_owner IS DISTINCT FROM NEW.lease_owner)
        AND NEW.lease_token <= OLD.lease_token)) THEN
        RAISE EXCEPTION 'invalid work lease' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER check_lease BEFORE UPDATE ON work_items
    FOR EACH ROW EXECUTE FUNCTION guard_work_lease();

CREATE FUNCTION consume_pairing_code() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.used_at IS NOT NULL OR OLD.expires_at <= clock_timestamp() OR NEW.used_at IS NULL THEN
        RAISE EXCEPTION 'pairing code unavailable' USING ERRCODE = '23514';
    END IF;
    NEW.used_at := clock_timestamp();
    RETURN NEW;
END
$$;
CREATE TRIGGER consume BEFORE UPDATE ON pairing_codes
    FOR EACH ROW EXECUTE FUNCTION consume_pairing_code();

REVOKE ALL ON FUNCTION scope_id(text), advance_version(), guard_meter_currency(), guard_work_lease(), consume_pairing_code() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION scope_id(text) TO collie_app;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM PUBLIC, collie_app;
GRANT SELECT ON flyway_schema_history TO collie_app;
GRANT SELECT, INSERT ON identities TO collie_app;
GRANT SELECT, INSERT ON member_roles TO collie_app;
GRANT SELECT, INSERT ON audit_logs TO collie_app;
GRANT SELECT, INSERT ON system_audit TO collie_app;
GRANT SELECT, INSERT ON workspace_templates TO collie_app;
GRANT SELECT, INSERT ON repository_rules TO collie_app;
GRANT SELECT, INSERT ON repository_links TO collie_app;
GRANT SELECT, INSERT ON instructions TO collie_app;
GRANT SELECT, INSERT ON ticket_versions TO collie_app;
GRANT SELECT, INSERT ON workflow_events TO collie_app;
GRANT SELECT, INSERT ON analyses TO collie_app;
GRANT SELECT, INSERT ON assessments TO collie_app;
GRANT SELECT, INSERT ON evidence TO collie_app;
GRANT SELECT, INSERT ON assessment_evidence TO collie_app;
GRANT SELECT, INSERT ON agent_definitions TO collie_app;
GRANT SELECT, INSERT ON repair_plans TO collie_app;
GRANT SELECT, INSERT ON repair_targets TO collie_app;
GRANT SELECT, INSERT ON repair_approvals TO collie_app;
GRANT SELECT, INSERT ON repair_attempts TO collie_app;
GRANT SELECT, INSERT ON reviews TO collie_app;
GRANT SELECT, INSERT ON deployments TO collie_app;
GRANT SELECT, INSERT ON verifications TO collie_app;
GRANT SELECT, INSERT ON acceptances TO collie_app;
GRANT SELECT, INSERT ON organizations TO collie_app;
GRANT UPDATE (slug, name, state) ON organizations TO collie_app;
GRANT SELECT, INSERT ON users TO collie_app;
GRANT UPDATE (kind, display_name, login, password_hash, disabled_at, platform_admin) ON users TO collie_app;
GRANT SELECT, INSERT ON credentials TO collie_app;
GRANT UPDATE (revoked_at, last_used_at) ON credentials TO collie_app;
GRANT SELECT, INSERT ON organization_members TO collie_app;
GRANT UPDATE (user_id, role, state) ON organization_members TO collie_app;
GRANT SELECT, INSERT ON workspaces TO collie_app;
GRANT UPDATE (slug, name, state, key_prefix, next_number, public_reporting) ON workspaces TO collie_app;
GRANT SELECT, INSERT ON workspace_members TO collie_app;
GRANT UPDATE (member_id, state) ON workspace_members TO collie_app;
GRANT SELECT, INSERT ON api_tokens TO collie_app;
GRANT UPDATE (revoked_at) ON api_tokens TO collie_app;
GRANT SELECT, INSERT ON retention_defaults TO collie_app;
GRANT UPDATE (category, days, enabled) ON retention_defaults TO collie_app;
GRANT SELECT, INSERT ON retention_rules TO collie_app;
GRANT UPDATE (category, days, enabled) ON retention_rules TO collie_app;
GRANT SELECT, INSERT ON objects TO collie_app;
GRANT UPDATE (bucket, object_key, version, digest, mime, filename, bytes, state, expires_at, deleted_at) ON objects TO collie_app;
GRANT SELECT, INSERT ON operation_receipts TO collie_app;
GRANT UPDATE (state, external_ref, result, checked_at) ON operation_receipts TO collie_app;
GRANT SELECT, INSERT ON outbox_events TO collie_app;
GRANT UPDATE (available_at, attempts, lease_until, lease_token, delivered_at) ON outbox_events TO collie_app;
GRANT SELECT, INSERT ON connections TO collie_app;
GRANT UPDATE (kind, name, endpoint, instance_key, secret_id, auth_scheme, enabled, health, checked_at) ON connections TO collie_app;
GRANT SELECT, INSERT ON connection_grants TO collie_app;
GRANT UPDATE (actions, revoked_at) ON connection_grants TO collie_app;
GRANT SELECT, INSERT ON source_bindings TO collie_app;
GRANT UPDATE (grant_id, kind, sync_mode, trigger_mode, webhook_secret_id, interval_seconds, filters, allowed_actions, enabled_at, writer_epoch) ON source_bindings TO collie_app;
GRANT SELECT, INSERT ON source_cursors TO collie_app;
GRANT UPDATE (binding_id, stream, cursor, last_success_at, error_code) ON source_cursors TO collie_app;
GRANT SELECT, INSERT ON external_accounts TO collie_app;
GRANT UPDATE (instance_key, external_user_id, member_id, verified_at) ON external_accounts TO collie_app;
GRANT SELECT, INSERT ON repositories TO collie_app;
GRANT UPDATE (name, mode, locator, base_branch, purpose, stack, grant_id, instance_id) ON repositories TO collie_app;
GRANT SELECT, INSERT ON policies TO collie_app;
GRANT UPDATE (enabled) ON policies TO collie_app;
GRANT SELECT, INSERT ON environments TO collie_app;
GRANT UPDATE (name, deployment_source, whippet_grant_id, project_ref, test_plan_ref) ON environments TO collie_app;
GRANT SELECT, INSERT ON tickets TO collie_app;
GRANT UPDATE (binding_id, instance_key, external_id, external_key, display_key, reporter_ref, status, phase, control, assignee_id, current_revision, closed_at, deleted_at) ON tickets TO collie_app;
GRANT SELECT, INSERT ON ticket_events TO collie_app;
GRANT UPDATE (state, ticket_id, version_id) ON ticket_events TO collie_app;
GRANT SELECT, INSERT ON ticket_comments TO collie_app;
GRANT UPDATE (ticket_id, comment_ref, author_ref, visibility, revision, body, deleted_at) ON ticket_comments TO collie_app;
GRANT SELECT, INSERT ON ticket_attachments TO collie_app;
GRANT UPDATE (ticket_id, comment_id, source_ref, filename, mime, bytes, author_ref, revision, visibility, object_id, withdrawn_at) ON ticket_attachments TO collie_app;
GRANT SELECT, INSERT ON ticket_holds TO collie_app;
GRANT UPDATE (released_at) ON ticket_holds TO collie_app;
GRANT SELECT, INSERT ON workflow_runs TO collie_app;
GRANT UPDATE (ticket_id, version_id, policy_id, round, trigger_ref, state, stopped_at) ON workflow_runs TO collie_app;
GRANT SELECT, INSERT ON cases TO collie_app;
GRANT UPDATE (title, root_cause, state) ON cases TO collie_app;
GRANT SELECT, INSERT ON case_links TO collie_app;
GRANT UPDATE (released_at) ON case_links TO collie_app;
GRANT SELECT, INSERT ON ai_providers TO collie_app;
GRANT UPDATE (grant_id, kind, endpoint_mode, parent_ref, subproject_ref, enabled, config) ON ai_providers TO collie_app;
GRANT SELECT, INSERT ON agent_instances TO collie_app;
GRANT UPDATE (definition_id, name, credential_hash, last_seen_at, max_parallel, revoked_at) ON agent_instances TO collie_app;
GRANT SELECT, INSERT ON pairing_codes TO collie_app;
GRANT UPDATE (used_at) ON pairing_codes TO collie_app;
GRANT SELECT, INSERT ON agent_rule_sets TO collie_app;
GRANT UPDATE (draft_version, active_version) ON agent_rule_sets TO collie_app;
GRANT SELECT, INSERT ON agent_rules TO collie_app;
GRANT UPDATE (enabled) ON agent_rules TO collie_app;
GRANT SELECT, INSERT ON role_routes TO collie_app;
GRANT UPDATE (role, priority, definition_id, enabled) ON role_routes TO collie_app;
GRANT SELECT, INSERT ON work_items TO collie_app;
GRANT UPDATE (state, priority, available_at, attempts, lease_owner, lease_until, lease_token, writer_epoch, last_error) ON work_items TO collie_app;
GRANT SELECT, INSERT ON ai_bindings TO collie_app;
GRANT UPDATE (provider_id, subproject_ref, state) ON ai_bindings TO collie_app;
GRANT SELECT, INSERT ON ai_catalogs TO collie_app;
GRANT UPDATE (etag, targets, last_success_at, state) ON ai_catalogs TO collie_app;
GRANT SELECT, INSERT ON agent_attempt_events TO collie_app;
GRANT SELECT, INSERT ON agent_usage TO collie_app;
GRANT UPDATE (quality, amount, currency) ON agent_usage TO collie_app;
GRANT SELECT, INSERT ON agent_tasks TO collie_app;
GRANT UPDATE (state, cancelled_at, reason) ON agent_tasks TO collie_app;
GRANT SELECT, INSERT ON agent_attempts TO collie_app;
GRANT UPDATE (external_ref, context_ref, lease_until, state, ended_at, tokens, cost, currency, output, receipt_id) ON agent_attempts TO collie_app;
GRANT SELECT, INSERT ON repair_tasks TO collie_app;
GRANT UPDATE (target_id, branch, state, commit_ref, mr_ref, receipt_id) ON repair_tasks TO collie_app;
GRANT DELETE ON member_roles, repository_links TO collie_app;
CREATE TRIGGER bump_version BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON credentials FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON organization_members FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON workspaces FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON workspace_members FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON api_tokens FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON secrets FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON retention_defaults FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON retention_rules FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON objects FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON operation_receipts FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON outbox_events FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON connections FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON connection_grants FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON source_bindings FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON source_cursors FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON external_accounts FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON repositories FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON policies FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON environments FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON tickets FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ticket_events FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ticket_comments FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ticket_attachments FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ticket_holds FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON workflow_runs FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON cases FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON case_links FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ai_providers FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_instances FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON pairing_codes FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_rule_sets FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_rules FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON role_routes FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON work_items FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ai_bindings FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON ai_catalogs FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER check_currency BEFORE UPDATE OF currency ON agent_usage
    FOR EACH ROW EXECUTE FUNCTION guard_meter_currency();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_usage FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_tasks FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON agent_attempts FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TRIGGER bump_version BEFORE UPDATE ON repair_tasks FOR EACH ROW EXECUTE FUNCTION advance_version();

-- The credential processor is provisioned separately. No app access to secrets.
-- Apply both predicates from one expression so reads and writes stay aligned.
DO $policies$
DECLARE
    rel text;
    predicate text;
    org_scope constant text := 'organization_id = scope_id(''app.organization_id'') AND scope_id(''app.user_id'') IS NOT NULL';
    workspace_scope constant text := 'workspace_id = scope_id(''app.workspace_id'')';
    org_tables constant text[] := ARRAY[
        'organization_members',
        'workspaces',
        'retention_defaults',
        'audit_logs',
        'workspace_templates',
        'connections'
    ];
    workspace_tables constant text[] := ARRAY[
        'workspace_members',
        'member_roles',
        'api_tokens',
        'retention_rules',
        'objects',
        'operation_receipts',
        'outbox_events',
        'connection_grants',
        'source_bindings',
        'source_cursors',
        'external_accounts',
        'repositories',
        'repository_rules',
        'repository_links',
        'policies',
        'instructions',
        'environments',
        'tickets',
        'ticket_versions',
        'ticket_events',
        'ticket_comments',
        'ticket_attachments',
        'ticket_holds',
        'workflow_runs',
        'workflow_events',
        'analyses',
        'assessments',
        'evidence',
        'assessment_evidence',
        'cases',
        'case_links',
        'ai_providers',
        'agent_definitions',
        'agent_instances',
        'pairing_codes',
        'agent_rule_sets',
        'agent_rules',
        'role_routes',
        'work_items',
        'ai_bindings',
        'ai_catalogs',
        'agent_attempt_events',
        'agent_usage',
        'agent_tasks',
        'agent_attempts',
        'repair_plans',
        'repair_targets',
        'repair_approvals',
        'repair_tasks',
        'repair_attempts',
        'reviews',
        'deployments',
        'verifications',
        'acceptances'
    ];
BEGIN
    FOREACH rel IN ARRAY (org_tables || workspace_tables) LOOP
        predicate := org_scope;
        IF rel = ANY(workspace_tables) THEN
            predicate := predicate || ' AND ' || workspace_scope;
        END IF;
        IF rel = 'audit_logs' THEN
            predicate := predicate || ' AND (workspace_id IS NULL OR ' || workspace_scope || ')';
        ELSIF rel = 'connections' THEN
            -- private_workspace_id is immutable for the application.
            predicate := predicate || ' AND (private_workspace_id IS NULL OR private_workspace_id = scope_id(''app.workspace_id''))';
        ELSIF rel = 'connection_grants' THEN
            -- The referenced connection must itself be visible under RLS.
            predicate := predicate || ' AND EXISTS (SELECT FROM connections c
                WHERE c.id = connection_grants.connection_id AND c.organization_id = connection_grants.organization_id)';
        END IF;
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', rel);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', rel);
        EXECUTE format('CREATE POLICY tenant_scope ON %I TO collie_app USING (%s) WITH CHECK (%s)',
                       rel, predicate, predicate);
    END LOOP;
END
$policies$;

-- Rotation is organization-wide, including AI connections private to a workspace.
-- FORCE RLS still applies to the trigger owner. Neither service gains a new grant.
CREATE POLICY rotation_read ON connections FOR SELECT TO CURRENT_USER
    USING (pg_trigger_depth() > 0 AND organization_id = scope_id('app.organization_id')
           AND scope_id('app.user_id') IS NOT NULL
           AND kind IN ('llm', 'mcp', 'bridge', 'a2a', 'corgi'));
CREATE POLICY rotation_reset ON connections FOR UPDATE TO CURRENT_USER
    USING (pg_trigger_depth() > 0 AND organization_id = scope_id('app.organization_id')
           AND scope_id('app.user_id') IS NOT NULL
           AND kind IN ('llm', 'mcp', 'bridge', 'a2a', 'corgi'))
    WITH CHECK (health = 'unknown' AND checked_at IS NULL);

CREATE FUNCTION invalidate_ai_connections() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    -- Even an already unknown connection must advance its dispatch fence.
    UPDATE public.connections SET health = 'unknown', checked_at = NULL
     WHERE organization_id = NEW.organization_id AND secret_id = NEW.id
       AND kind IN ('llm', 'mcp', 'bridge', 'a2a', 'corgi');
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION invalidate_ai_connections() FROM PUBLIC;
CREATE TRIGGER invalidate_ai_on_rotation AFTER UPDATE ON secrets
    FOR EACH ROW WHEN (OLD.key_version IS DISTINCT FROM NEW.key_version
                    OR OLD.ciphertext IS DISTINCT FROM NEW.ciphertext
                    OR OLD.secret_ref IS DISTINCT FROM NEW.secret_ref
                    OR OLD.rotated_at IS DISTINCT FROM NEW.rotated_at)
    EXECUTE FUNCTION invalidate_ai_connections();

-- Only the isolated processor can lock the current session and membership
-- through this function. It cannot enumerate credentials or change roles.
CREATE POLICY vault_member_check ON organization_members TO CURRENT_USER
    USING (organization_id = scope_id('app.organization_id') AND user_id = scope_id('app.user_id'))
    WITH CHECK (false);
CREATE FUNCTION vault_authorize(uid uuid, cid uuid, proof text, org uuid)
RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
DECLARE
    platform boolean;
    member_role text;
    expiry timestamptz;
BEGIN
    PERFORM set_config('app.user_id', uid::text, true),
            set_config('app.organization_id', coalesce(org::text, ''), true);
    SELECT u.platform_admin, c.expires_at INTO platform, expiry
      FROM credentials c JOIN users u ON c.user_id=u.id
      WHERE u.id=uid AND u.kind='human' AND u.disabled_at IS NULL
        AND c.id=cid AND c.digest=proof AND c.kind='session' AND c.revoked_at IS NULL
      FOR SHARE;
    IF NOT FOUND OR expiry <= clock_timestamp() THEN RETURN 401; END IF;
    IF org IS NULL THEN
        IF NOT platform THEN RETURN 403; END IF;
    ELSE
        SELECT m.role INTO member_role FROM organization_members m
          JOIN organizations o ON o.id=m.organization_id
          WHERE m.user_id=uid AND o.id=org AND o.state='active' AND m.state='active'
          FOR SHARE;
        IF NOT FOUND THEN RETURN 404; END IF;
        IF member_role <> 'admin' THEN RETURN 403; END IF;
    END IF;
    IF expiry <= clock_timestamp() THEN RETURN 401; END IF;
    RETURN 200;
END
$$;
REVOKE ALL ON FUNCTION vault_authorize(uuid,uuid,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION vault_authorize(uuid,uuid,text,uuid), scope_id(text) TO collie_vault;

CREATE TABLE vault_versions (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    secret_id uuid NOT NULL,
    key_version text NOT NULL,
    ciphertext bytea,
    secret_ref text,
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, secret_id, key_version),
    FOREIGN KEY (organization_id, secret_id) REFERENCES secrets (organization_id, id),
    CHECK (num_nonnulls(ciphertext, secret_ref) = 1)
);
CREATE TABLE vault_master (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    singleton boolean NOT NULL UNIQUE DEFAULT true CHECK (singleton),
    key_version text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0)
);
CREATE TRIGGER bump_version BEFORE UPDATE ON vault_master FOR EACH ROW EXECUTE FUNCTION advance_version();
CREATE TABLE vault_receipts (
    id uuid PRIMARY KEY CHECK (substring(id::text, 15, 1) = '7' AND substring(id::text, 20, 1) IN ('8','9','a','b')),
    created_at timestamptz NOT NULL DEFAULT now(),
    operation_hash bytea NOT NULL UNIQUE,
    organization_id uuid REFERENCES organizations(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    input_mac bytea NOT NULL,
    response jsonb NOT NULL,
    UNIQUE (organization_id, id)
);
CREATE INDEX ON vault_receipts (actor_id);
ALTER TABLE vault_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE vault_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE vault_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE vault_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY vault_scope ON secrets TO collie_vault
    USING (organization_id = scope_id('app.organization_id') AND scope_id('app.user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('app.organization_id') AND scope_id('app.user_id') IS NOT NULL);
CREATE POLICY vault_scope ON vault_versions TO collie_vault
    USING (organization_id = scope_id('app.organization_id') AND scope_id('app.user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('app.organization_id') AND scope_id('app.user_id') IS NOT NULL);
CREATE POLICY vault_scope ON vault_receipts TO collie_vault
    USING (organization_id IS NOT DISTINCT FROM scope_id('app.organization_id') AND actor_id = scope_id('app.user_id'))
    WITH CHECK (organization_id IS NOT DISTINCT FROM scope_id('app.organization_id') AND actor_id = scope_id('app.user_id'));
CREATE POLICY vault_audit ON audit_logs FOR INSERT TO collie_vault
    WITH CHECK (workspace_id IS NULL AND organization_id = scope_id('app.organization_id')
                AND actor_ref = scope_id('app.user_id')::text);
GRANT SELECT, INSERT (id, organization_id, provider, key_version, ciphertext, secret_ref),
    UPDATE (key_version, ciphertext, secret_ref, rotated_at) ON secrets TO collie_vault;
GRANT SELECT, INSERT ON vault_versions, vault_receipts TO collie_vault;
GRANT SELECT, INSERT (id, key_version), UPDATE (key_version) ON vault_master TO collie_vault;
GRANT INSERT (id, organization_id, actor_ref, action, target_ref, trace_id, outcome) ON audit_logs TO collie_vault;
GRANT INSERT (id, actor_ref, action, target_ref, trace_id, outcome) ON system_audit TO collie_vault;
ALTER TABLE secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE secrets FORCE ROW LEVEL SECURITY;
