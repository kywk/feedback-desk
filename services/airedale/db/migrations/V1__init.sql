-- Run as airedale_migrator, owner of public. Database ACLs belong to provisioning.
-- Never apply this baseline over an existing installation.
DO $$
BEGIN
    IF EXISTS (SELECT FROM public.flyway_schema_history)
       OR EXISTS (SELECT FROM pg_class WHERE relnamespace = 'public'::regnamespace
                  AND relkind IN ('r','p','v','m','f','S') AND relname <> 'flyway_schema_history')
       OR EXISTS (SELECT FROM pg_proc WHERE pronamespace = 'public'::regnamespace) THEN
        RAISE EXCEPTION 'expected empty Airedale database';
    END IF;
END
$$;

REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO airedale_app;
GRANT SELECT ON flyway_schema_history TO airedale_app;

CREATE TABLE organizations (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    slug text NOT NULL,
    name text NOT NULL,
    state text NOT NULL
);

CREATE TABLE users (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    kind text NOT NULL,
    display_name text NOT NULL,
    login text,
    password_hash text,
    disabled_at timestamptz,
    platform_admin boolean NOT NULL
);

CREATE TABLE identities (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    user_id uuid NOT NULL,
    issuer text NOT NULL,
    subject text NOT NULL,
    verified_at timestamptz NOT NULL
);

CREATE TABLE credentials (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    user_id uuid NOT NULL,
    kind text NOT NULL,
    digest text NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_used_at timestamptz,
    organization_id uuid,
    workspace_id uuid
);

CREATE TABLE identity_receipts (
    id uuid PRIMARY KEY CHECK (id::text ~ '^.{14}7...-[89ab]'),
    actor_ref text NOT NULL,
    operation_key text NOT NULL CHECK (operation_key ~ '[^[:space:]]'),
    action text NOT NULL CHECK (action ~ '[^[:space:]]'),
    target_ref text NOT NULL CHECK (target_ref ~ '[^[:space:]]'),
    request_digest text NOT NULL CHECK (request_digest ~ '[^[:space:]]'),
    result jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (actor_ref, action, target_ref, operation_key)
);

CREATE TABLE organization_members (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text NOT NULL,
    state text NOT NULL
);

CREATE TABLE templates (
    id uuid PRIMARY KEY CHECK (id::text ~ '^.{14}7...-[89ab]'),
    organization_id uuid NOT NULL REFERENCES organizations (id),
    name text NOT NULL CHECK (name ~ '\S'),
    version integer NOT NULL CHECK (version > 0),
    defaults jsonb NOT NULL CHECK (jsonb_typeof(defaults) = 'object'),
    UNIQUE (organization_id, id),
    UNIQUE (organization_id, name, version)
);

CREATE TABLE workspaces (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    state text NOT NULL,
    key_prefix text NOT NULL,
    next_number bigint NOT NULL,
    public_reporting boolean NOT NULL,
    time_zone text NOT NULL DEFAULT 'UTC'
        CHECK (time_zone ~ '^[A-Za-z][A-Za-z0-9_+/-]*$' AND timezone(time_zone, created_at) IS NOT NULL),
    template_id uuid,
    FOREIGN KEY (organization_id, template_id) REFERENCES templates (organization_id, id),
    auto_triage boolean NOT NULL DEFAULT true,
    default_product_id uuid CHECK (default_product_id::text ~ '^.{14}7...-[89ab]'),
    confirmation_policy jsonb NOT NULL DEFAULT '{"reminderDays":[3,7],"expireAfterDays":14}'
        CHECK (jsonb_typeof(confirmation_policy) = 'object')
);

CREATE TABLE workspace_members (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    member_id uuid NOT NULL,
    state text NOT NULL
);

CREATE TABLE member_roles (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    member_id uuid NOT NULL,
    role text NOT NULL
);

CREATE TABLE api_tokens (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    member_id uuid NOT NULL,
    kind text NOT NULL,
    digest text NOT NULL,
    scopes text[] NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);

CREATE TABLE secrets (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    provider text NOT NULL,
    key_version text NOT NULL,
    ciphertext bytea,
    secret_ref text,
    rotated_at timestamptz
);

CREATE TABLE retention_defaults (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    category text NOT NULL,
    days integer,
    enabled boolean NOT NULL
);

CREATE TABLE retention_rules (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    category text NOT NULL,
    days integer,
    enabled boolean NOT NULL
);

CREATE TABLE objects (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    bucket text NOT NULL,
    object_key text NOT NULL,
    version text,
    digest text NOT NULL,
    mime text NOT NULL,
    filename text NOT NULL,
    bytes bigint NOT NULL,
    state text NOT NULL,
    expires_at timestamptz,
    deleted_at timestamptz
);

CREATE TABLE operation_receipts (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    actor_ref text NOT NULL,
    operation_id uuid NOT NULL CHECK (operation_id::text ~ '^.{14}7...-[89ab]'),
    operation_key text NOT NULL,
    action text NOT NULL,
    target_ref text NOT NULL,
    request_digest text NOT NULL,
    expected_revision text,
    state text NOT NULL,
    external_ref text,
    result jsonb,
    checked_at timestamptz
);

CREATE TABLE outbox_events (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    receipt_id uuid,
    event_key text NOT NULL,
    topic text NOT NULL,
    payload jsonb NOT NULL,
    available_at timestamptz NOT NULL,
    attempts integer NOT NULL,
    lease_until timestamptz,
    lease_token bigint NOT NULL,
    delivered_at timestamptz
);

CREATE TABLE audit_logs (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid,
    actor_ref text NOT NULL,
    action text NOT NULL,
    target_ref text NOT NULL,
    trace_id text NOT NULL,
    membership_change jsonb,
    before_digest text,
    after_digest text,
    outcome text NOT NULL
);

CREATE TABLE system_audit (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    actor_ref text NOT NULL,
    action text NOT NULL,
    target_ref text NOT NULL,
    trace_id text NOT NULL,
    membership_change jsonb,
    outcome text NOT NULL
);

CREATE TABLE reports (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    display_key text NOT NULL,
    product_id uuid CHECK (product_id::text ~ '^.{14}7...-[89ab]'),
    reporter_id uuid,
    reporter_ref text NOT NULL,
    reporter_name text,
    reporter_token_hash text,
    title text NOT NULL,
    description text NOT NULL,
    issue_type text,
    priority text,
    labels text[] NOT NULL,
    environment_name text,
    environment_version text,
    page_url text,
    category text,
    status text NOT NULL,
    shared boolean NOT NULL,
    assignee_id uuid,
    takeover boolean NOT NULL,
    confirmation_started_at timestamptz,
    reminded_days integer[] NOT NULL DEFAULT '{}',
    auto_close_blocked boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL,
    latest_activity_at timestamptz NOT NULL,
    completed_at timestamptz,
    deleted_at timestamptz
);

CREATE TABLE messages (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    author_id uuid,
    author_ref text NOT NULL,
    revision bigint NOT NULL,
    origin text NOT NULL DEFAULT 'human' CHECK (origin IN ('human','ai_generated','ai_confirmed','ai_assisted')),
    author_kind text NOT NULL,
    agent text,
    visibility text NOT NULL,
    body text NOT NULL,
    deleted_at timestamptz
);

CREATE TABLE message_drafts (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    origin text NOT NULL DEFAULT 'human' CHECK (origin IN ('human','ai_generated','ai_confirmed','ai_assisted')),
    author_id uuid CHECK (author_id IS NOT NULL OR origin = 'ai_generated'),
    body text NOT NULL,
    state text NOT NULL,
    published_id uuid
);

CREATE TABLE uploads (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    owner_ref text NOT NULL,
    object_id uuid NOT NULL,
    nonce_hash text NOT NULL,
    expires_at timestamptz NOT NULL,
    claimed_at timestamptz
);

CREATE TABLE attachments (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    object_id uuid NOT NULL,
    message_id uuid,
    draft_id uuid,
    caption text NOT NULL,
    author_ref text NOT NULL,
    revision bigint NOT NULL,
    visibility text NOT NULL
);

CREATE TABLE read_positions (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    viewer_ref text NOT NULL,
    last_read_at timestamptz NOT NULL
);

CREATE TABLE handoff_notes (
    context jsonb NOT NULL DEFAULT '{}',
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    author_id uuid NOT NULL,
    assignee_id uuid,
    body text NOT NULL
);

CREATE TABLE report_events (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    revision bigint NOT NULL,
    kind text NOT NULL,
    actor_ref text NOT NULL,
    sequence bigint NOT NULL,
    occurred_at timestamptz NOT NULL,
    snapshot jsonb CHECK (jsonb_typeof(snapshot) = 'object'),
    message_id uuid,
    payload jsonb NOT NULL
);

CREATE TABLE report_acceptances (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    revision bigint NOT NULL,
    reporter_ref text NOT NULL,
    outcome text NOT NULL,
    comment text,
    receipt_id uuid NOT NULL
);

CREATE TABLE report_holds (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    report_id uuid NOT NULL,
    reason text NOT NULL,
    released_at timestamptz
);

CREATE TABLE rate_limits (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    subject_hash text NOT NULL,
    action text NOT NULL,
    window_start timestamptz NOT NULL,
    count integer NOT NULL
);

-- Scope keys precede all dependent foreign keys.
CREATE UNIQUE INDEX ON organizations (slug);
ALTER TABLE organizations
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (slug ~ '[^[:space:]]'),
    ADD CHECK (name ~ '[^[:space:]]'),
    ADD CHECK (state IN ('active', 'disabled', 'suspended'));

CREATE UNIQUE INDEX ON users (login) WHERE login IS NOT NULL;
ALTER TABLE users
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (kind IN ('human', 'service')),
    ADD CHECK (display_name ~ '[^[:space:]]'),
    ADD CHECK (login ~ '[^[:space:]]'),
    ADD CHECK (password_hash ~ '[^[:space:]]'),
    ADD CHECK ((login IS NULL) = (password_hash IS NULL)),
    ADD CHECK (kind <> 'service' OR login IS NULL);

CREATE UNIQUE INDEX ON identities (issuer, subject);
CREATE INDEX ON identities (user_id);
ALTER TABLE identities
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (issuer ~ '[^[:space:]]'),
    ADD CHECK (subject ~ '[^[:space:]]'),
    ADD FOREIGN KEY (user_id) REFERENCES users (id);

CREATE UNIQUE INDEX ON credentials (digest);
CREATE INDEX ON credentials (user_id);
ALTER TABLE credentials
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (kind IN ('session', 'device', 'recovery')),
    ADD CHECK (digest ~ '[^[:space:]]'),
    ADD FOREIGN KEY (user_id) REFERENCES users (id);

CREATE UNIQUE INDEX ON organization_members (organization_id, id);
CREATE UNIQUE INDEX ON organization_members (organization_id, user_id);
CREATE INDEX ON organization_members (user_id);
ALTER TABLE organization_members
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (role IN ('organization_admin', 'member')),
    ADD CHECK (state IN ('active', 'disabled', 'suspended')),
    ADD FOREIGN KEY (organization_id) REFERENCES organizations (id),
    ADD FOREIGN KEY (user_id) REFERENCES users (id);

CREATE UNIQUE INDEX ON workspaces (organization_id, id);
CREATE UNIQUE INDEX ON workspaces (organization_id, slug);
ALTER TABLE workspaces
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (slug ~ '[^[:space:]]'),
    ADD CHECK (name ~ '[^[:space:]]'),
    ADD CHECK (state IN ('active', 'disabled', 'suspended')),
    ADD CHECK (key_prefix ~ '[^[:space:]]'),
    ADD CHECK (next_number > 0),
    ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);

ALTER TABLE credentials ADD FOREIGN KEY (organization_id, workspace_id)
    REFERENCES workspaces (organization_id, id) MATCH FULL;

CREATE UNIQUE INDEX ON workspace_members (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON workspace_members (organization_id, workspace_id, member_id);
CREATE INDEX ON workspace_members (organization_id, member_id);
ALTER TABLE workspace_members
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (state IN ('active', 'disabled', 'suspended')),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, member_id) REFERENCES organization_members (organization_id, id);

CREATE UNIQUE INDEX ON member_roles (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON member_roles (organization_id, workspace_id, member_id, role);
ALTER TABLE member_roles
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (role IN ('workspace_admin', 'developer', 'reviewer', 'viewer', 'reporter')),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON api_tokens (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON api_tokens (organization_id, workspace_id, digest);
CREATE INDEX ON api_tokens (organization_id, workspace_id, member_id);
ALTER TABLE api_tokens
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (kind IN ('service', 'cli', 'inspection', 'api')),
    ADD CHECK (digest ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON secrets (organization_id, id);
ALTER TABLE secrets
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (provider ~ '[^[:space:]]'),
    ADD CHECK (key_version ~ '[^[:space:]]'),
    ADD CHECK (secret_ref ~ '[^[:space:]]'),
    ADD CHECK (num_nonnulls(ciphertext, secret_ref) = 1),
    ADD CHECK (octet_length(ciphertext) > 0),
    ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);

CREATE UNIQUE INDEX ON retention_defaults (organization_id, id);
CREATE UNIQUE INDEX ON retention_defaults (organization_id, category);
ALTER TABLE retention_defaults
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (category ~ '[^[:space:]]'),
    ADD CHECK (days > 0),
    ADD FOREIGN KEY (organization_id) REFERENCES organizations (id);

CREATE UNIQUE INDEX ON retention_rules (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON retention_rules (organization_id, workspace_id, category);
ALTER TABLE retention_rules
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (category ~ '[^[:space:]]'),
    ADD CHECK (days > 0),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE UNIQUE INDEX ON objects (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON objects (organization_id, workspace_id, bucket, object_key);
CREATE INDEX ON objects (organization_id, workspace_id, state, expires_at);
CREATE UNIQUE INDEX ON objects (bucket, object_key);
ALTER TABLE objects
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (bucket ~ '[^[:space:]]'),
    ADD CHECK (object_key ~ '[^[:space:]]'),
    ADD CHECK (version ~ '[^[:space:]]'),
    ADD CHECK (digest ~ '[^[:space:]]'),
    ADD CHECK (mime ~ '[^[:space:]]'),
    ADD CHECK (filename ~ '[^[:space:]]'),
    ADD CHECK (bytes >= 0),
    ADD CHECK (state IN ('pending', 'available', 'quarantined', 'deleting', 'deleted', 'failed')),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE UNIQUE INDEX ON operation_receipts (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON operation_receipts (organization_id, workspace_id, actor_ref, action, target_ref, operation_key);
CREATE UNIQUE INDEX ON operation_receipts (organization_id, workspace_id, operation_id);
CREATE INDEX ON operation_receipts (organization_id, workspace_id, state, checked_at);
ALTER TABLE operation_receipts
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (actor_ref ~ '[^[:space:]]'),
    ADD CHECK (operation_key ~ '[^[:space:]]'),
    ADD CHECK (action ~ '[^[:space:]]'),
    ADD CHECK (target_ref ~ '[^[:space:]]'),
    ADD CHECK (request_digest ~ '[^[:space:]]'),
    ADD CHECK (expected_revision ~ '[^[:space:]]'),
    ADD CHECK (state IN ('accepted', 'pending', 'recorded', 'reconciling', 'failed')),
    ADD CHECK (external_ref ~ '[^[:space:]]'),
    ADD CHECK (jsonb_typeof(result) = 'object'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE UNIQUE INDEX ON outbox_events (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON outbox_events (organization_id, workspace_id, event_key);
CREATE INDEX ON outbox_events (organization_id, workspace_id, available_at, id) WHERE delivered_at IS NULL;
ALTER TABLE outbox_events
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (event_key ~ '[^[:space:]]'),
    ADD CHECK (topic ~ '[^[:space:]]'),
    ADD CHECK (jsonb_typeof(payload) = 'object'),
    ADD CHECK (attempts >= 0),
    ADD CHECK (lease_token >= 0),
    ADD FOREIGN KEY (organization_id, workspace_id, receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE UNIQUE INDEX ON audit_logs (organization_id, id);
CREATE INDEX ON audit_logs (organization_id, workspace_id, created_at, id);
ALTER TABLE audit_logs
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (actor_ref ~ '[^[:space:]]'),
    ADD CHECK (action ~ '[^[:space:]]'),
    ADD CHECK (target_ref ~ '[^[:space:]]'),
    ADD CHECK (trace_id ~ '[^[:space:]]'),
    ADD CHECK (before_digest ~ '[^[:space:]]'),
    ADD CHECK (after_digest ~ '[^[:space:]]'),
    ADD CHECK (outcome ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id) REFERENCES organizations (id),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE INDEX ON system_audit (created_at, id);
ALTER TABLE system_audit
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (actor_ref ~ '[^[:space:]]'),
    ADD CHECK (action ~ '[^[:space:]]'),
    ADD CHECK (target_ref ~ '[^[:space:]]'),
    ADD CHECK (trace_id ~ '[^[:space:]]'),
    ADD CHECK (outcome ~ '[^[:space:]]');

CREATE UNIQUE INDEX ON reports (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON reports (organization_id, workspace_id, display_key);
CREATE INDEX ON reports (organization_id, workspace_id, status, latest_activity_at, id) WHERE deleted_at IS NULL;
CREATE INDEX ON reports (organization_id, workspace_id, reporter_id);
CREATE INDEX ON reports (organization_id, workspace_id, assignee_id);
CREATE INDEX ON reports (organization_id, workspace_id, id)
    WHERE status = 'waiting' AND deleted_at IS NULL AND confirmation_started_at IS NOT NULL;
ALTER TABLE reports
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (display_key ~ '[^[:space:]]'),
    ADD CHECK (reporter_ref ~ '[^[:space:]]'),
    ADD CHECK (reporter_name ~ '[^[:space:]]'),
    ADD CHECK (reporter_token_hash ~ '[^[:space:]]'),
    ADD CHECK (title ~ '[^[:space:]]'),
    ADD CHECK (issue_type ~ '[^[:space:]]'),
    ADD CHECK (priority ~ '[^[:space:]]'),
    ADD CHECK (environment_name ~ '[^[:space:]]'),
    ADD CHECK (environment_version ~ '[^[:space:]]'),
    ADD CHECK (page_url ~ '[^[:space:]]'),
    ADD CHECK (category ~ '[^[:space:]]'),
    ADD CHECK (status IN ('open', 'in_progress', 'waiting', 'resolved', 'closed', 'expired', 'reopened', 'deleted')),
    ADD CHECK (confirmation_started_at IS NULL OR status = 'waiting'),
    ADD CHECK (status <> 'expired' OR completed_at IS NOT NULL),
    ADD CHECK (array_ndims(reminded_days) = 1 AND 0 < ALL(reminded_days)),
    ADD CHECK (revision > 0),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, reporter_id) REFERENCES workspace_members (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, assignee_id) REFERENCES workspace_members (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON messages (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON messages (organization_id, workspace_id, report_id, id);
CREATE INDEX ON messages (organization_id, workspace_id, report_id, created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX ON messages (organization_id, workspace_id, author_id);
ALTER TABLE messages
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (author_ref ~ '[^[:space:]]'),
    ADD CHECK (revision > 0),
    ADD CHECK (author_kind IN ('reporter', 'team', 'agent', 'service', 'system')),
    ADD CHECK (agent ~ '[^[:space:]]'),
    ADD CHECK (visibility IN ('public', 'internal')),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, author_id) REFERENCES workspace_members (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON message_drafts (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON message_drafts (organization_id, workspace_id, report_id, id);
CREATE INDEX ON message_drafts (organization_id, workspace_id, report_id, state);
CREATE INDEX ON message_drafts (organization_id, workspace_id, author_id);
CREATE INDEX ON message_drafts (organization_id, workspace_id, report_id, published_id);
ALTER TABLE message_drafts
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (state IN ('draft', 'published', 'discarded')),
    ADD CHECK ((state = 'published') = (published_id IS NOT NULL)),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, author_id) REFERENCES workspace_members (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id, published_id) REFERENCES messages (organization_id, workspace_id, report_id, id);

CREATE UNIQUE INDEX ON uploads (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON uploads (organization_id, workspace_id, nonce_hash);
CREATE UNIQUE INDEX ON uploads (organization_id, workspace_id, object_id);
ALTER TABLE uploads
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (owner_ref ~ '[^[:space:]]'),
    ADD CHECK (nonce_hash ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, object_id) REFERENCES objects (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON attachments (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON attachments (organization_id, workspace_id, object_id);
CREATE INDEX ON attachments (organization_id, workspace_id, report_id);
CREATE INDEX ON attachments (organization_id, workspace_id, report_id, message_id);
CREATE INDEX ON attachments (organization_id, workspace_id, report_id, draft_id);
ALTER TABLE attachments
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (author_ref ~ '[^[:space:]]'),
    ADD CHECK (revision > 0),
    ADD CHECK (visibility IN ('public', 'internal')),
    ADD CHECK (num_nonnulls(message_id, draft_id) <= 1),
    ADD CHECK (draft_id IS NULL OR visibility = 'internal'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, object_id) REFERENCES objects (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id, message_id) REFERENCES messages (organization_id, workspace_id, report_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id, draft_id) REFERENCES message_drafts (organization_id, workspace_id, report_id, id);

CREATE UNIQUE INDEX ON read_positions (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON read_positions (organization_id, workspace_id, report_id, viewer_ref);
ALTER TABLE read_positions
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (viewer_ref ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON handoff_notes (organization_id, workspace_id, id);
CREATE INDEX ON handoff_notes (organization_id, workspace_id, report_id, created_at);
CREATE INDEX ON handoff_notes (organization_id, workspace_id, author_id);
ALTER TABLE handoff_notes
    ADD FOREIGN KEY (organization_id, workspace_id, assignee_id) REFERENCES workspace_members (organization_id, workspace_id, id),
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, author_id) REFERENCES workspace_members (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON report_events (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON report_events (organization_id, workspace_id, sequence);
CREATE UNIQUE INDEX ON report_events (organization_id, workspace_id, report_id, revision, kind);
CREATE INDEX ON report_events (organization_id, workspace_id, report_id, message_id);
ALTER TABLE report_events
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (revision > 0),
    ADD CHECK (kind IN ('ticket.created', 'ticket.updated', 'ticket.reopened', 'ticket.reminded', 'ticket.closed', 'ticket.deleted', 'comment.created', 'comment.updated', 'comment.deleted', 'analysis.requested')),
    ADD CHECK (actor_ref ~ '[^[:space:]]'),
    ADD CHECK (sequence > 0),
    ADD CHECK (jsonb_typeof(payload) = 'object'),
    ADD CHECK ((kind LIKE 'comment.%') = (message_id IS NOT NULL)),
    ADD CHECK (kind <> 'comment.deleted' OR payload = '{}'::jsonb),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id, message_id) REFERENCES messages (organization_id, workspace_id, report_id, id);

CREATE UNIQUE INDEX ON report_acceptances (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON report_acceptances (organization_id, workspace_id, receipt_id);
CREATE INDEX ON report_acceptances (organization_id, workspace_id, report_id);
ALTER TABLE report_acceptances
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (revision > 0),
    ADD CHECK (reporter_ref ~ '[^[:space:]]'),
    ADD CHECK (outcome IN ('resolved', 'unresolved', 'help')),
    ADD CHECK (comment ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON report_holds (organization_id, workspace_id, id);
CREATE INDEX ON report_holds (organization_id, workspace_id, report_id) WHERE released_at IS NULL;
CREATE INDEX ON report_holds (organization_id, workspace_id, report_id);
ALTER TABLE report_holds
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (reason ~ '[^[:space:]]'),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    ADD FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id);

CREATE UNIQUE INDEX ON rate_limits (organization_id, workspace_id, id);
CREATE UNIQUE INDEX ON rate_limits (organization_id, workspace_id, subject_hash, action, window_start);
ALTER TABLE rate_limits
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (subject_hash ~ '[^[:space:]]'),
    ADD CHECK (action ~ '[^[:space:]]'),
    ADD CHECK (count >= 0),
    ADD FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id);

CREATE FUNCTION scope_id(field text) RETURNS uuid
LANGUAGE sql STABLE AS $$
    SELECT nullif(current_setting('app.' || field, true), '')::uuid
$$;

CREATE FUNCTION is_team_member() RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $$
    SELECT EXISTS (
        SELECT FROM workspace_members w
        JOIN organization_members o ON (o.organization_id, o.id) = (w.organization_id, w.member_id)
        JOIN users u ON u.id = o.user_id
        JOIN member_roles r ON (r.organization_id, r.workspace_id, r.member_id)
                             = (w.organization_id, w.workspace_id, w.id)
        WHERE u.id = scope_id('user_id') AND u.disabled_at IS NULL
          AND o.state = 'active' AND w.state = 'active'
          AND r.role IN ('workspace_admin', 'developer', 'reviewer', 'viewer')
    )
$$;

-- Authentication must lock the matching session before the user is known.
-- The digest alone never authorizes a write, even with SELECT FOR UPDATE.
ALTER TABLE credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE credentials FORCE ROW LEVEL SECURITY;
CREATE POLICY principal ON credentials TO airedale_app
    USING (user_id = scope_id('user_id') OR
        (scope_id('user_id') IS NULL AND kind = 'session' AND revoked_at IS NULL
         AND digest = nullif(current_setting('app.credential_digest', true), '')))
    WITH CHECK (user_id = scope_id('user_id'));

ALTER TABLE identity_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE identity_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY actor ON identity_receipts TO airedale_app
    USING (actor_ref = scope_id('user_id')::text)
    WITH CHECK (actor_ref = scope_id('user_id')::text);

-- Discovery precedes tenant selection. Keep business RLS unchanged and index
-- only the keys and flags needed for discovery. Each source INSERT creates
-- exactly one entry. Composite FKs propagate revocation and role changes.
ALTER TABLE organizations ADD UNIQUE (id, state);
ALTER TABLE organization_members ADD UNIQUE (id, organization_id, user_id, role, state);
ALTER TABLE workspaces ADD UNIQUE (id, organization_id, state);
ALTER TABLE workspace_members ADD UNIQUE (id, organization_id, workspace_id, member_id, state);

CREATE TABLE auth_org_index (
    organization_id uuid PRIMARY KEY,
    state text NOT NULL,
    FOREIGN KEY (organization_id, state) REFERENCES organizations (id, state) ON UPDATE CASCADE
);
CREATE TABLE auth_member_index (
    member_id uuid PRIMARY KEY,
    organization_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text NOT NULL,
    state text NOT NULL,
    FOREIGN KEY (member_id, organization_id, user_id, role, state)
        REFERENCES organization_members (id, organization_id, user_id, role, state) ON UPDATE CASCADE
);
CREATE INDEX ON auth_member_index (user_id, organization_id);
CREATE TABLE auth_workspace_index (
    workspace_id uuid PRIMARY KEY,
    organization_id uuid NOT NULL,
    state text NOT NULL,
    FOREIGN KEY (workspace_id, organization_id, state)
        REFERENCES workspaces (id, organization_id, state) ON UPDATE CASCADE
);
CREATE INDEX ON auth_workspace_index (organization_id);
CREATE TABLE auth_assignment_index (
    assignment_id uuid PRIMARY KEY,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    member_id uuid NOT NULL,
    state text NOT NULL,
    FOREIGN KEY (assignment_id, organization_id, workspace_id, member_id, state)
        REFERENCES workspace_members (id, organization_id, workspace_id, member_id, state) ON UPDATE CASCADE
);
CREATE INDEX ON auth_assignment_index (member_id, workspace_id);

-- Public discovery returns only the tenant key for one active entry.
-- Cascade both activation flags without granting anonymous access to auth indexes.
ALTER TABLE workspaces ADD UNIQUE (id, organization_id, state, public_reporting);
CREATE TABLE public_entry_index (
    workspace_id uuid PRIMARY KEY,
    organization_id uuid NOT NULL,
    org_state text NOT NULL,
    state text NOT NULL,
    public_reporting boolean NOT NULL,
    FOREIGN KEY (organization_id, org_state) REFERENCES organizations (id, state) ON UPDATE CASCADE,
    FOREIGN KEY (workspace_id, organization_id, state, public_reporting)
        REFERENCES workspaces (id, organization_id, state, public_reporting) ON UPDATE CASCADE
);
CREATE INDEX ON public_entry_index (organization_id);
ALTER TABLE public_entry_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE public_entry_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON public_entry_index TO airedale_app
    USING (workspace_id = scope_id('entry_id') AND public_reporting AND state = 'active' AND org_state = 'active')
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id')
        AND workspace_id = scope_id('workspace_id'));

-- Restore the lookup key before returning. Errors roll back the local setting.
CREATE FUNCTION public_entry(entry uuid) RETURNS TABLE (organization_id uuid)
LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE previous text := current_setting('app.entry_id', true);
BEGIN
    PERFORM set_config('app.entry_id', entry::text, true);
    RETURN QUERY SELECT e.organization_id FROM public_entry_index e WHERE e.workspace_id = entry;
    PERFORM set_config('app.entry_id', coalesce(previous, ''), true);
END
$$;

CREATE TABLE public_sessions (
    id uuid PRIMARY KEY CHECK (id::text ~ '^.{14}7...-[89ab]'),
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    digest text NOT NULL UNIQUE CHECK (digest ~ '[^[:space:]]'),
    expires_at timestamptz NOT NULL,
    report_id uuid,
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    FOREIGN KEY (organization_id, workspace_id, report_id) REFERENCES reports (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, report_id)
);
ALTER TABLE public_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY principal ON public_sessions TO airedale_app
    USING (id = scope_id('user_id') AND organization_id = scope_id('organization_id')
        AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (id = scope_id('user_id') AND organization_id = scope_id('organization_id')
        AND workspace_id = scope_id('workspace_id'));

-- Bound sessions must remain lockable for retries, but cannot be retargeted.
CREATE FUNCTION bind_public_report() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.report_id IS NOT NULL OR NEW.report_id IS NULL OR OLD.expires_at <= clock_timestamp()
       OR NOT EXISTS (SELECT FROM reports WHERE id = NEW.report_id AND reporter_ref = OLD.id::text
                      AND reporter_id IS NULL AND deleted_at IS NULL) THEN
        RAISE EXCEPTION 'invalid public session binding' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER bind_report BEFORE UPDATE ON public_sessions FOR EACH ROW EXECUTE FUNCTION bind_public_report();

CREATE FUNCTION index_auth_scope() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    CASE TG_TABLE_NAME
        WHEN 'organizations' THEN
            INSERT INTO auth_org_index VALUES (NEW.id, NEW.state);
        WHEN 'organization_members' THEN
            INSERT INTO auth_member_index VALUES (NEW.id, NEW.organization_id, NEW.user_id, NEW.role, NEW.state);
        WHEN 'workspaces' THEN
            INSERT INTO public_entry_index VALUES (NEW.id, NEW.organization_id,
                (SELECT state FROM organizations WHERE id = NEW.organization_id), NEW.state, NEW.public_reporting);
            INSERT INTO auth_workspace_index VALUES (NEW.id, NEW.organization_id, NEW.state);
        WHEN 'workspace_members' THEN
            INSERT INTO auth_assignment_index VALUES (NEW.id, NEW.organization_id, NEW.workspace_id, NEW.member_id, NEW.state);
    END CASE;
    RETURN NULL;
END
$$;
CREATE TRIGGER discover AFTER INSERT ON organizations FOR EACH ROW EXECUTE FUNCTION index_auth_scope();
CREATE TRIGGER discover AFTER INSERT ON organization_members FOR EACH ROW EXECUTE FUNCTION index_auth_scope();
CREATE TRIGGER discover AFTER INSERT ON workspaces FOR EACH ROW EXECUTE FUNCTION index_auth_scope();
CREATE TRIGGER discover AFTER INSERT ON workspace_members FOR EACH ROW EXECUTE FUNCTION index_auth_scope();

ALTER TABLE auth_member_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_member_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON auth_member_index TO airedale_app
    USING (state = 'active' AND user_id = scope_id('user_id')
        AND EXISTS (SELECT FROM users u WHERE u.id = scope_id('user_id') AND u.disabled_at IS NULL))
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id'));

ALTER TABLE auth_org_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_org_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON auth_org_index TO airedale_app
    USING (EXISTS (SELECT FROM users u WHERE u.id = scope_id('user_id') AND u.disabled_at IS NULL AND u.platform_admin)
        OR (state = 'active' AND EXISTS (SELECT FROM auth_member_index m
            WHERE m.organization_id = auth_org_index.organization_id)))
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id'));

ALTER TABLE auth_assignment_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_assignment_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON auth_assignment_index TO airedale_app
    USING (state = 'active' AND EXISTS (SELECT FROM auth_member_index m
        WHERE m.member_id = auth_assignment_index.member_id AND m.organization_id = auth_assignment_index.organization_id))
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id')
        AND workspace_id = scope_id('workspace_id'));

-- Enumerate only the assignments of the member being disabled. The actual
-- mutations still require each workspace's tenant scope.
CREATE POLICY revoke_member ON auth_assignment_index FOR SELECT TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('workspace_id') IS NULL
        AND member_id = scope_id('revoking_member_id') AND state <> 'disabled'
        AND EXISTS (SELECT FROM auth_member_index m JOIN users u ON u.id=m.user_id
            JOIN auth_org_index g ON g.organization_id=m.organization_id
            WHERE m.organization_id=auth_assignment_index.organization_id AND g.state='active'
              AND m.role='organization_admin' AND u.kind='human'));

ALTER TABLE auth_workspace_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_workspace_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON auth_workspace_index TO airedale_app
    USING (EXISTS (SELECT FROM auth_org_index o JOIN auth_member_index m USING (organization_id)
        WHERE o.organization_id = auth_workspace_index.organization_id AND o.state = 'active'
        AND (m.role = 'organization_admin' OR (auth_workspace_index.state = 'active'
            AND EXISTS (SELECT FROM auth_assignment_index a WHERE a.member_id = m.member_id
                AND a.workspace_id = auth_workspace_index.workspace_id)))))
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id')
        AND workspace_id = scope_id('workspace_id'));

CREATE FUNCTION auth_organizations() RETURNS TABLE (organization_id uuid)
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT o.organization_id FROM auth_org_index o
$$;
CREATE FUNCTION auth_workspaces() RETURNS TABLE (organization_id uuid, workspace_id uuid)
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT w.organization_id, w.workspace_id FROM auth_workspace_index w
$$;

ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON organizations TO airedale_app
    USING (id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);

ALTER TABLE organization_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_members FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON organization_members TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);

ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON workspaces TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND id = scope_id('workspace_id'));

ALTER TABLE templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE templates FORCE ROW LEVEL SECURITY;
-- Publishers need the previous version number in the same organization.
CREATE FUNCTION is_template_publisher() RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT EXISTS (
        SELECT FROM auth_workspace_index w
        JOIN auth_assignment_index a USING (organization_id, workspace_id)
        JOIN member_roles r ON (r.organization_id, r.workspace_id, r.member_id)
                             = (a.organization_id, a.workspace_id, a.assignment_id)
        WHERE w.organization_id = scope_id('organization_id') AND w.workspace_id = scope_id('workspace_id')
          AND w.state = 'active' AND r.role = 'workspace_admin'
    )
$$;
GRANT EXECUTE ON FUNCTION is_template_publisher() TO airedale_app;
CREATE POLICY publisher ON templates FOR INSERT TO airedale_app
    WITH CHECK (organization_id = scope_id('organization_id') AND is_template_publisher());
CREATE POLICY versions ON templates FOR SELECT TO airedale_app
    USING (organization_id = scope_id('organization_id') AND is_template_publisher());
CREATE POLICY reader ON templates FOR SELECT TO airedale_app
    USING (organization_id = scope_id('organization_id') AND EXISTS (
        SELECT FROM auth_org_index o JOIN auth_member_index m USING (organization_id)
        WHERE o.organization_id = templates.organization_id AND o.state = 'active'
          AND (m.role = 'organization_admin' OR EXISTS (
              SELECT FROM workspaces w JOIN auth_assignment_index a
                ON (a.organization_id, a.workspace_id) = (w.organization_id, w.id)
              WHERE w.organization_id = o.organization_id AND a.member_id = m.member_id
                AND w.state = 'active' AND w.template_id = templates.id
          ))
    ));

ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON workspace_members TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE member_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_roles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON member_roles TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE api_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON api_tokens TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON secrets TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);

ALTER TABLE retention_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE retention_defaults FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON retention_defaults TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);

ALTER TABLE retention_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE retention_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON retention_rules TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE objects ENABLE ROW LEVEL SECURITY;
ALTER TABLE objects FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON objects TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE operation_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE operation_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON operation_receipts TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE outbox_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON outbox_events TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON audit_logs TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND (workspace_id IS NULL OR workspace_id = scope_id('workspace_id')))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND (workspace_id IS NULL OR workspace_id = scope_id('workspace_id')));

ALTER TABLE reports ENABLE ROW LEVEL SECURITY;
ALTER TABLE reports FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON reports TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE messages FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON messages TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE message_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE message_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON message_drafts TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id') AND is_team_member())
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id') AND is_team_member());

ALTER TABLE uploads ENABLE ROW LEVEL SECURITY;
ALTER TABLE uploads FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON uploads TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON attachments TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE read_positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE read_positions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON read_positions TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE handoff_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE handoff_notes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON handoff_notes TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id') AND is_team_member())
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id') AND is_team_member());

ALTER TABLE report_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE report_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON report_events TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE report_acceptances ENABLE ROW LEVEL SECURITY;
ALTER TABLE report_acceptances FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON report_acceptances TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE report_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE report_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON report_holds TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

ALTER TABLE rate_limits ENABLE ROW LEVEL SECURITY;
ALTER TABLE rate_limits FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON rate_limits TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL AND workspace_id = scope_id('workspace_id'));

-- Source authorization (including reporter tokens) precedes every operation.
CREATE POLICY message_visibility ON messages AS RESTRICTIVE TO airedale_app
    USING (visibility = 'public' OR is_team_member())
    WITH CHECK (visibility = 'public' OR is_team_member());

CREATE POLICY attachment_visibility ON attachments AS RESTRICTIVE TO airedale_app
    USING ((visibility = 'public' OR is_team_member()) AND
           (message_id IS NULL OR EXISTS (
               SELECT FROM messages m WHERE m.id = attachments.message_id AND m.deleted_at IS NULL
           )))
    WITH CHECK ((visibility = 'public' OR is_team_member()) AND
                (message_id IS NULL OR EXISTS (
                    SELECT FROM messages m WHERE m.id = attachments.message_id AND m.deleted_at IS NULL
                )));

-- Keep the comment ID for synchronization, never expose withdrawn text.
ALTER TABLE messages ADD CHECK (deleted_at IS NULL OR body = '');

CREATE FUNCTION bump_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.created_at <> OLD.created_at OR
       (NEW.row_version NOT IN (OLD.row_version, OLD.row_version + 1)) THEN
        RAISE EXCEPTION 'invalid row identity or version' USING ERRCODE = '23514';
    END IF;
    NEW.row_version := OLD.row_version + 1;
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END
$$;

ALTER TABLE organizations ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE users ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE identities ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON identities FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE credentials ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON credentials FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE organization_members ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON organization_members FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE workspaces ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON workspaces FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE workspace_members ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON workspace_members FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE member_roles ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON member_roles FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE api_tokens ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON api_tokens FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE secrets ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON secrets FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE retention_defaults ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON retention_defaults FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE retention_rules ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON retention_rules FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE objects ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON objects FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE operation_receipts ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON operation_receipts FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE outbox_events ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON outbox_events FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE reports ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON reports FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE messages ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON messages FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE message_drafts ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON message_drafts FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE uploads ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON uploads FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE attachments ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON attachments FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE read_positions ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON read_positions FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE report_holds ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON report_holds FOR EACH ROW EXECUTE FUNCTION bump_version();
ALTER TABLE rate_limits ADD CHECK (row_version > 0);
CREATE TRIGGER version BEFORE UPDATE ON rate_limits FOR EACH ROW EXECUTE FUNCTION bump_version();

-- Serialize cursor allocation through commit. Use READ COMMITTED for fresh snapshots.
CREATE FUNCTION order_event() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
DECLARE
    previous bigint;
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'event allocation requires read committed';
    END IF;
    PERFORM FROM workspaces WHERE organization_id = NEW.organization_id AND id = NEW.workspace_id
        FOR NO KEY UPDATE;
    SELECT coalesce(max(sequence), 0) INTO previous FROM report_events
        WHERE organization_id = NEW.organization_id AND workspace_id = NEW.workspace_id;
    IF NEW.sequence IS NULL THEN
        NEW.sequence := previous + 1;
    ELSIF NEW.sequence <= previous THEN
        RAISE EXCEPTION 'stale event sequence' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER assign_sequence BEFORE INSERT ON report_events FOR EACH ROW EXECUTE FUNCTION order_event();

CREATE FUNCTION guard_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.revision <= OLD.revision THEN
        RAISE EXCEPTION 'revision must advance' USING ERRCODE = '23514';
    END IF;
    IF TG_TABLE_NAME = 'attachments' THEN
        IF NEW.author_ref <> OLD.author_ref OR NEW.object_id <> OLD.object_id OR NEW.report_id <> OLD.report_id THEN
            RAISE EXCEPTION 'attachment ownership is fixed' USING ERRCODE = '23514';
        END IF;
    ELSIF OLD.deleted_at IS NOT NULL OR NEW.report_id <> OLD.report_id OR NEW.author_ref <> OLD.author_ref THEN
        RAISE EXCEPTION 'invalid message change' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER revision BEFORE UPDATE ON messages FOR EACH ROW EXECUTE FUNCTION guard_revision();
CREATE TRIGGER revision BEFORE UPDATE ON attachments FOR EACH ROW EXECUTE FUNCTION guard_revision();

-- A delivery or retry must present the current lease in its UPDATE predicate.
-- No expired holder may finish, and no completed row can be recycled.
CREATE FUNCTION guard_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.delivered_at IS NOT NULL OR NEW.attempts < OLD.attempts THEN
        RAISE EXCEPTION 'invalid delivery transition' USING ERRCODE = '23514';
    END IF;
    IF NEW.lease_token = OLD.lease_token + 1 THEN
        IF OLD.lease_until > clock_timestamp() OR NEW.lease_until IS NULL OR
           NEW.lease_until <= clock_timestamp() OR NEW.delivered_at IS NOT NULL THEN
            RAISE EXCEPTION 'invalid lease acquisition' USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.lease_token <> OLD.lease_token OR OLD.lease_until IS NULL OR
          OLD.lease_until <= clock_timestamp() THEN
        RAISE EXCEPTION 'invalid or expired lease' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER delivery BEFORE UPDATE ON outbox_events FOR EACH ROW EXECUTE FUNCTION guard_delivery();

CREATE FUNCTION guard_claim() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.claimed_at IS NOT NULL OR NEW.claimed_at IS NULL OR OLD.expires_at <= clock_timestamp() THEN
        RAISE EXCEPTION 'invalid upload claim' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER single_claim BEFORE UPDATE ON uploads FOR EACH ROW EXECUTE FUNCTION guard_claim();

CREATE FUNCTION claim_upload() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    UPDATE uploads SET claimed_at = clock_timestamp()
    WHERE organization_id = NEW.organization_id AND workspace_id = NEW.workspace_id
      AND object_id = NEW.object_id AND owner_ref = NEW.author_ref
      AND claimed_at IS NULL AND expires_at > clock_timestamp();
    IF NOT FOUND THEN
        RAISE EXCEPTION 'upload unavailable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER claim BEFORE INSERT ON attachments FOR EACH ROW EXECUTE FUNCTION claim_upload();

-- Intake owns source identity. Only native bindings can reference a local
-- report. The processing core never edits its original title or description.
CREATE TABLE source_bindings (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    kind text NOT NULL CHECK (kind IN ('native','jira','gitlab')),
    grant_id uuid,
    connection_id uuid,
    project_ref text CHECK (project_ref ~ '\S'),
    config jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(config)='object'),
    deleted_at timestamptz CHECK (isfinite(deleted_at)),
    CHECK ((kind='native' AND grant_id IS NULL AND connection_id IS NULL AND project_ref IS NULL)
        OR (kind<>'native' AND grant_id IS NOT NULL AND connection_id IS NOT NULL AND project_ref IS NOT NULL)),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, id, kind),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

CREATE UNIQUE INDEX active_source ON source_bindings
    (organization_id,workspace_id,connection_id,project_ref) WHERE deleted_at IS NULL;

CREATE TABLE source_refs (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    binding_id uuid NOT NULL,
    kind text NOT NULL,
    external_id text NOT NULL CHECK (external_id ~ '[^[:space:]]'),
    external_updated_at timestamptz,
    external_closed boolean NOT NULL DEFAULT false,
    external_deleted boolean NOT NULL DEFAULT false,
    external_snapshot jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(external_snapshot)='object'),
    report_id uuid,
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, binding_id, external_id),
    UNIQUE (organization_id, workspace_id, report_id),
    CHECK ((kind = 'native') = (report_id IS NOT NULL)),
    FOREIGN KEY (organization_id, workspace_id, binding_id, kind)
        REFERENCES source_bindings (organization_id, workspace_id, id, kind),
    FOREIGN KEY (organization_id, workspace_id, report_id)
        REFERENCES reports (organization_id, workspace_id, id)
);

-- A subscription cannot borrow another member's endpoint or API token.
CREATE UNIQUE INDEX ON api_tokens (organization_id, workspace_id, member_id, id);
CREATE TABLE notification_endpoints (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    member_id uuid NOT NULL,
    url text NOT NULL CHECK (url ~ '[^[:space:]]'),
    secret_ref text NOT NULL CHECK (secret_ref ~ '[^[:space:]]'),
    approved boolean NOT NULL DEFAULT false,
    verified boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, member_id, id),
    FOREIGN KEY (organization_id, workspace_id, member_id) REFERENCES workspace_members (organization_id, workspace_id, id)
);

CREATE TABLE subscriptions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    member_id uuid NOT NULL,
    token_id uuid,
    endpoint_id uuid NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, member_id, endpoint_id)
        REFERENCES notification_endpoints (organization_id, workspace_id, member_id, id),
    FOREIGN KEY (organization_id, workspace_id, member_id, token_id)
        REFERENCES api_tokens (organization_id, workspace_id, member_id, id)
);
CREATE UNIQUE INDEX ON subscriptions (organization_id, workspace_id, member_id, endpoint_id) WHERE enabled;

CREATE TABLE notifications (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    subscription_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','delivered','quarantined')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, subscription_id, ticket_id, revision),
    FOREIGN KEY (organization_id, workspace_id, subscription_id) REFERENCES subscriptions,
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES reports (organization_id, workspace_id, id)
);
CREATE INDEX ON notifications (organization_id, workspace_id, next_attempt_at, id) WHERE state = 'pending';

CREATE TABLE workflow_resource_versions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    kind text NOT NULL CHECK (kind IN ('skill', 'rule')),
    state text NOT NULL CHECK (state IN ('active', 'revoked')),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

-- FOR SHARE needs UPDATE privilege and row visibility. Deny every new row image.
ALTER TABLE workflow_resource_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_resource_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON workflow_resource_versions TO airedale_app
    USING (organization_id = scope_id('organization_id') AND workspace_id = scope_id('workspace_id')
        AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (false);
GRANT SELECT, UPDATE (id) ON workflow_resource_versions TO airedale_app;

-- One editable draft and one publication pointer per workspace.
CREATE TABLE workflows (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    active_version_id uuid,
    draft_revision bigint NOT NULL DEFAULT 1 CHECK (draft_revision > 0),
    definition jsonb NOT NULL DEFAULT '{"nodes":[],"edges":[]}'
        CHECK ((jsonb_typeof(definition->'nodes') = 'array' AND jsonb_typeof(definition->'edges') = 'array') IS TRUE),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

CREATE TABLE workflow_versions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    workflow_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    draft_revision bigint NOT NULL CHECK (draft_revision > 0),
    validation_id uuid NOT NULL CHECK (validation_id::text ~ '^.{14}7...-[89ab]'),
    definition jsonb NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    receipt_id uuid NOT NULL,
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, workflow_id, id),
    UNIQUE (organization_id, workspace_id, workflow_id, version),
    UNIQUE (organization_id, workspace_id, validation_id),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, workflow_id) REFERENCES workflows,
    FOREIGN KEY (organization_id, workspace_id, receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    CHECK ((jsonb_typeof(definition->'entryNodeId') = 'string'
        AND definition->>'entryNodeId' ~ '^[A-Za-z][A-Za-z0-9_-]{0,63}$'
        AND definition->'nodes' @> jsonb_build_array(jsonb_build_object('nodeId',definition->'entryNodeId'))) IS TRUE)
);
ALTER TABLE workflows ADD FOREIGN KEY (organization_id, workspace_id, id, active_version_id)
    REFERENCES workflow_versions (organization_id, workspace_id, workflow_id, id);

CREATE FUNCTION guard_workflow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_TABLE_NAME = 'workflow_versions' THEN
        PERFORM FROM workflows
          WHERE (organization_id, workspace_id, id, draft_revision, definition)
              = (NEW.organization_id, NEW.workspace_id, NEW.workflow_id, NEW.draft_revision, NEW.definition)
          FOR UPDATE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'stale workflow draft' USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.draft_revision NOT BETWEEN OLD.draft_revision AND OLD.draft_revision + 1
       OR (NEW.definition <> OLD.definition AND NEW.draft_revision = OLD.draft_revision)
       OR (OLD.active_version_id IS NOT NULL AND NEW.active_version_id IS NULL) THEN
        RAISE EXCEPTION 'invalid workflow revision or pointer' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE UPDATE ON workflows FOR EACH ROW EXECUTE FUNCTION guard_workflow();
CREATE TRIGGER publish BEFORE INSERT ON workflow_versions FOR EACH ROW EXECUTE FUNCTION guard_workflow();

CREATE TABLE tickets (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    workflow_version_id uuid NOT NULL,
    source_ref_id uuid NOT NULL,
    receipt_id uuid NOT NULL,
    display_key text NOT NULL CHECK (display_key ~ '[^[:space:]]'),
    source_revision text NOT NULL CHECK (source_revision ~ '[^[:space:]]'),
    input_revision text NOT NULL CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    round integer NOT NULL DEFAULT 1 CHECK (round > 0),
    control text NOT NULL DEFAULT 'active' CHECK (control IN ('active','paused','awaiting_human','manual_takeover')),
    control_version bigint NOT NULL DEFAULT 1 CHECK (control_version > 0),
    write_blocked boolean NOT NULL DEFAULT false,
    manual_delivery jsonb,
    progress text NOT NULL DEFAULT 'pending',
    summary text,
    classification text,
    severity text CHECK (severity IN ('S1','S2','S3','S4')),
    due_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, display_key),
    FOREIGN KEY (organization_id, workspace_id, workflow_version_id) REFERENCES workflow_versions,
    UNIQUE (organization_id, workspace_id, id, workflow_version_id),
    UNIQUE (organization_id, workspace_id, source_ref_id),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, source_ref_id) REFERENCES source_refs,
    FOREIGN KEY (organization_id, workspace_id, receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id)
);

-- Each proposal version has a fresh ID. Decisions never mutate the proposal
-- or transfer to its successor. The API revalidates live inputs under lock.
CREATE TABLE repair_plans (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ticket_id uuid NOT NULL,
    round integer NOT NULL CHECK (round > 0),
    source_revision text NOT NULL CHECK (source_revision ~ '[^[:space:]]'),
    input_revision text NOT NULL CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    control_version bigint NOT NULL CHECK (control_version > 0),
    binding_version bigint NOT NULL CHECK (binding_version > 0),
    policy_version bigint NOT NULL CHECK (policy_version >= 0),
    plan_revision text NOT NULL CHECK (plan_revision ~ '[^[:space:]]'),
    scope text NOT NULL CHECK (scope ~ '[^[:space:]]'),
    bases jsonb NOT NULL CHECK (jsonb_typeof(bases) = 'array' AND bases <> '[]'),
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence) = 'object'),
    risk text NOT NULL CHECK (risk IN ('R0','R1','R2','R3','R4')),
    independent_review boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','rejected','changes_requested')),
    reviewer_id uuid,
    receipt_id uuid,
    reason text CHECK (reason ~ '[^[:space:]]'),
    decided_at timestamptz,
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id, workspace_id, reviewer_id) REFERENCES workspace_members (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id),
    CHECK (num_nonnulls(reviewer_id, receipt_id, reason, decided_at) = CASE WHEN state = 'pending' THEN 0 ELSE 4 END),
    CHECK (state <> 'approved' OR risk IN ('R1','R2') OR
        (risk = 'R3' AND independent_review AND jsonb_typeof(evidence->'independentRef') = 'string'
         AND coalesce(evidence->>'independentRef','') ~ '[^[:space:]]'))
);
CREATE INDEX ON repair_plans (organization_id, workspace_id, ticket_id, created_at DESC, id DESC);

CREATE FUNCTION guard_plan_decision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (TG_OP = 'INSERT' AND NEW.state <> 'pending') OR
       (TG_OP = 'UPDATE' AND (OLD.state <> 'pending' OR NEW.state = 'pending')) THEN
        RAISE EXCEPTION 'invalid plan decision transition' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER decision BEFORE INSERT OR UPDATE ON repair_plans FOR EACH ROW EXECUTE FUNCTION guard_plan_decision();

-- Connection credentials and grant approvals stay outside the application database.
CREATE TABLE providers (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    grant_id uuid NOT NULL CHECK (grant_id::text ~ '^.{14}7...-[89ab]'),
    kind text NOT NULL,
    protocol text NOT NULL,
    binding_state text NOT NULL DEFAULT 'pending' CHECK (binding_state IN ('pending','active','disabled','reconciling')),
    parent_ref text,
    subproject_ref text,
    sync_state text NOT NULL DEFAULT 'never' CHECK (sync_state IN ('never','syncing','ready','stale','failed')),
    last_success_at timestamptz,
    catalog jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(catalog) = 'array'),
    dispatch_allowed boolean NOT NULL DEFAULT false,
    connection_version bigint NOT NULL DEFAULT 0 CHECK (connection_version >= 0),
    UNIQUE (organization_id, workspace_id, grant_id),
    enabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id),
    CHECK ((kind = 'external' AND protocol IN ('bridge','mcp','a2a_1.0'))
        OR (kind = 'managed' AND protocol IN ('responses','chat_completions'))
        OR (kind = 'corgi' AND protocol = 'a2a_1.0'))
);

CREATE TABLE agent_definitions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    provider_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm','rd','reviewer','qa')),
    target text CHECK (target ~ '[^[:space:]]'),
    instruction_revision integer NOT NULL CHECK (instruction_revision > 0),
    capabilities text[] NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, provider_id) REFERENCES providers,
    CHECK (capabilities @> ARRAY['text'] AND (role = 'pm' OR capabilities @> ARRAY['read'])
       AND capabilities <@ ARRAY['text','image','structured','read','search','command','test','modify','commit','mr']
       AND (role = 'rd' OR NOT capabilities && ARRAY['modify','commit','mr']))
);

CREATE TABLE agent_instances (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    definition_id uuid NOT NULL,
    instance_name text NOT NULL CHECK (instance_name ~ '^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$'),
    concurrency integer NOT NULL CHECK (concurrency > 0),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','expired','paired','revoked')),
    code_digest text CHECK (code_digest ~ '^[0-9a-f]{64}$'),
    expires_at timestamptz NOT NULL CHECK (isfinite(expires_at)),
    credential_digest text CHECK (credential_digest ~ '^[0-9a-f]{64}$'),
    last_seen_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions,
    CHECK ((state = 'pending') = (code_digest IS NOT NULL)),
    CHECK (state = 'revoked' OR (state = 'paired') = (credential_digest IS NOT NULL))
);

CREATE FUNCTION guard_pairing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.state = 'pending' AND NEW.expires_at > clock_timestamp() AND NEW.row_version = 1 THEN
            RETURN NEW;
        END IF;
    ELSIF OLD.state <> 'revoked' AND NEW.state = 'revoked'
          AND NEW.credential_digest IS NOT DISTINCT FROM OLD.credential_digest THEN
        RETURN NEW;
    ELSIF OLD.state = 'pending' AND
          ((NEW.state = 'paired' AND OLD.expires_at > clock_timestamp())
           OR (NEW.state = 'expired' AND OLD.expires_at <= clock_timestamp())) THEN
        RETURN NEW;
    ELSIF OLD.state = 'paired' AND NEW.state = 'paired' AND NEW.credential_digest = OLD.credential_digest THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'invalid pairing transition' USING ERRCODE = '23514';
END
$$;
CREATE TRIGGER pairing BEFORE INSERT OR UPDATE ON agent_instances FOR EACH ROW EXECUTE FUNCTION guard_pairing();

-- Discovery exposes only routing IDs. Recheck the digest, state and authority
-- under a scoped lock. Revoked credentials still identify cleanup reporters.
CREATE TABLE auth_agent_index (
    digest text PRIMARY KEY,
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    FOREIGN KEY (organization_id, workspace_id, id) REFERENCES agent_instances
);
ALTER TABLE auth_agent_index ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_agent_index FORCE ROW LEVEL SECURITY;
CREATE POLICY discover ON auth_agent_index TO airedale_app
    USING (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id')
           AND workspace_id = scope_id('workspace_id'))
    WITH CHECK (pg_trigger_depth() > 0 AND organization_id = scope_id('organization_id')
                AND workspace_id = scope_id('workspace_id'));

CREATE POLICY lookup ON auth_agent_index FOR SELECT TO airedale_app
    USING (digest = current_setting('app.agent_digest', true));

CREATE FUNCTION index_agent() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.code_digest IS NOT NULL THEN
        DELETE FROM auth_agent_index WHERE digest = OLD.code_digest;
    END IF;
    IF TG_OP = 'INSERT' OR (OLD.state = 'pending' AND NEW.state = 'paired') THEN
        INSERT INTO auth_agent_index VALUES (coalesce(NEW.code_digest, NEW.credential_digest),
                                             NEW.organization_id, NEW.workspace_id, NEW.id);
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER discovery AFTER INSERT OR UPDATE OF state ON agent_instances FOR EACH ROW EXECUTE FUNCTION index_agent();

CREATE FUNCTION auth_agent_instance(proof text) RETURNS TABLE (organization_id uuid, workspace_id uuid, id uuid)
LANGUAGE plpgsql STRICT SET search_path = pg_catalog, public AS $$
DECLARE
    previous_digest text := current_setting('app.agent_digest', true);
BEGIN
    PERFORM set_config('app.agent_digest', proof, true);
    RETURN QUERY SELECT a.organization_id, a.workspace_id, a.id FROM auth_agent_index a WHERE a.digest = proof;
    PERFORM set_config('app.agent_digest', previous_digest, true);
END
$$;

CREATE TABLE work_items (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ticket_id uuid NOT NULL,
    workflow_version_id uuid NOT NULL,
    current_visit_id uuid NOT NULL,
    input_revision text NOT NULL DEFAULT 'i1' CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    control_version bigint NOT NULL DEFAULT 1 CHECK (control_version > 0),
    write_blocked boolean NOT NULL DEFAULT false,
    display_key text NOT NULL CHECK (display_key ~ '\S'),
    title text NOT NULL CHECK (title ~ '\S' AND length(title) <= 300),
    priority text NOT NULL CHECK (priority ~ '\S'),
    processor text NOT NULL CHECK (processor IN ('human','ai')),
    assignee_id uuid,
    state text NOT NULL CHECK (state IN ('waiting_agent','agent_running','waiting_human','human_running',
        'waiting_approval','waiting_dependency','paused','failed','completed','stopping','reconciliation_required','needs_help')),
    waiting_reason text CHECK (waiting_reason ~ '\S'),
    manual_detail jsonb NOT NULL DEFAULT '{"results":[],"runs":[],"decisions":[]}',
    responsibility_since timestamptz,
    dependency_mode text NOT NULL DEFAULT 'all' CHECK (dependency_mode IN ('all','any')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, ticket_id, id),
    UNIQUE (organization_id, workspace_id, display_key),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, workflow_version_id)
        REFERENCES tickets (organization_id, workspace_id, id, workflow_version_id) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY (organization_id, workspace_id, assignee_id) REFERENCES workspace_members (organization_id, workspace_id, id),
    CHECK (state NOT IN ('waiting_agent','agent_running') OR processor = 'ai'),
    CHECK (state NOT IN ('waiting_human','human_running','waiting_approval') OR processor = 'human'),
    CHECK (state NOT IN ('waiting_agent','waiting_human','waiting_approval','waiting_dependency','stopping',
        'reconciliation_required','needs_help') OR waiting_reason IS NOT NULL)
);
CREATE INDEX ON work_items (organization_id, workspace_id, state, updated_at, id);

CREATE TABLE item_dependencies (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    depends_on_id uuid NOT NULL,
    PRIMARY KEY (organization_id, workspace_id, work_item_id, depends_on_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, work_item_id)
        REFERENCES work_items (organization_id, workspace_id, ticket_id, id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, depends_on_id)
        REFERENCES work_items (organization_id, workspace_id, ticket_id, id),
    CHECK (work_item_id <> depends_on_id)
);

CREATE FUNCTION guard_dependency() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    PERFORM FROM tickets WHERE (organization_id, workspace_id, id)
        = (NEW.organization_id, NEW.workspace_id, NEW.ticket_id) FOR UPDATE;
    IF EXISTS (
        WITH RECURSIVE upstream(id) AS (
            SELECT NEW.depends_on_id
            UNION
            SELECT d.depends_on_id FROM item_dependencies d JOIN upstream u ON d.work_item_id = u.id
            WHERE (d.organization_id, d.workspace_id, d.ticket_id) = (NEW.organization_id, NEW.workspace_id, NEW.ticket_id)
        ) SELECT FROM upstream WHERE id = NEW.work_item_id
    ) THEN
        RAISE EXCEPTION 'cyclic work item dependency' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE INSERT ON item_dependencies FOR EACH ROW EXECUTE FUNCTION guard_dependency();

-- Dependencies are appended after the card in the same transaction.
CREATE FUNCTION require_dependency() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM item_dependencies WHERE (organization_id, workspace_id, work_item_id)
        = (NEW.organization_id, NEW.workspace_id, NEW.id)) THEN
        RAISE EXCEPTION 'any requires a dependency' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE CONSTRAINT TRIGGER require_dependency AFTER INSERT ON work_items DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.dependency_mode = 'any') EXECUTE FUNCTION require_dependency();

-- Set the new pointer first, then append its visit in the same transaction.
-- Historical visits keep their published version across workflow transfers.
CREATE TABLE stage_visits (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    work_item_id uuid NOT NULL,
    workflow_version_id uuid NOT NULL,
    node_id text NOT NULL CHECK (node_id ~ '^[A-Za-z][A-Za-z0-9_-]{0,63}$'),
    sequence bigint NOT NULL CHECK (sequence > 0),
    entered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, work_item_id, id),
    UNIQUE (organization_id, workspace_id, work_item_id, workflow_version_id, id),
    UNIQUE (organization_id, workspace_id, work_item_id, node_id, sequence),
    FOREIGN KEY (organization_id, workspace_id, work_item_id) REFERENCES work_items,
    FOREIGN KEY (organization_id, workspace_id, workflow_version_id) REFERENCES workflow_versions
);
ALTER TABLE work_items ADD FOREIGN KEY (organization_id, workspace_id, id, workflow_version_id, current_visit_id)
    REFERENCES stage_visits (organization_id, workspace_id, work_item_id, workflow_version_id, id)
    DEFERRABLE INITIALLY DEFERRED;

CREATE FUNCTION guard_visit() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    PERFORM FROM work_items i JOIN workflow_versions v
        ON (v.organization_id,v.workspace_id,v.id) = (i.organization_id,i.workspace_id,i.workflow_version_id)
        WHERE (i.organization_id,i.workspace_id,i.id,i.current_visit_id,i.workflow_version_id)
            = (NEW.organization_id,NEW.workspace_id,NEW.work_item_id,NEW.id,NEW.workflow_version_id)
          AND v.definition->'nodes' @> jsonb_build_array(jsonb_build_object('nodeId',NEW.node_id))
        FOR UPDATE OF i;
    IF NOT FOUND OR NEW.sequence <> (SELECT coalesce(max(sequence),0)+1 FROM stage_visits
        WHERE (organization_id,workspace_id,work_item_id,node_id)
            = (NEW.organization_id,NEW.workspace_id,NEW.work_item_id,NEW.node_id)) THEN
        RAISE EXCEPTION 'invalid node or visit sequence' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER enter BEFORE INSERT ON stage_visits FOR EACH ROW EXECUTE FUNCTION guard_visit();

CREATE FUNCTION guard_item() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF substring(NEW.input_revision FROM 2)::numeric < substring(OLD.input_revision FROM 2)::numeric
       OR NEW.control_version NOT BETWEEN OLD.control_version AND OLD.control_version + 1
       OR ((NEW.write_blocked, NEW.assignee_id, NEW.processor, NEW.workflow_version_id)
            IS DISTINCT FROM (OLD.write_blocked, OLD.assignee_id, OLD.processor, OLD.workflow_version_id)
           AND NEW.control_version = OLD.control_version)
       OR (NEW.current_visit_id <> OLD.current_visit_id AND EXISTS (
           SELECT FROM stage_visits WHERE (organization_id,workspace_id,id)
               = (NEW.organization_id,NEW.workspace_id,NEW.current_visit_id))) THEN
        RAISE EXCEPTION 'stale work item version or reused visit' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE UPDATE ON work_items FOR EACH ROW EXECUTE FUNCTION guard_item();

-- One logical dispatch per work key. Attempts retain the version and lease
-- used for that execution even when the ticket moves on.
CREATE TABLE tasks (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ticket_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    visit_id uuid NOT NULL,
    subtask_key text NOT NULL CHECK (subtask_key ~ '\S'),
    item_input_revision text NOT NULL CHECK (item_input_revision ~ '^i[1-9][0-9]*$'),
    item_control_version bigint NOT NULL CHECK (item_control_version > 0),
    round integer NOT NULL,
    input_revision text NOT NULL,
    source_revision text NOT NULL,
    control_version bigint NOT NULL,
    binding_version bigint NOT NULL,
    stage text NOT NULL CHECK (stage ~ '[^[:space:]]'),
    target text NOT NULL CHECK (target ~ '[^[:space:]]'),
    write_blocked boolean NOT NULL DEFAULT false,
    dispatched_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, visit_id, subtask_key),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, work_item_id)
        REFERENCES work_items (organization_id, workspace_id, ticket_id, id),
    FOREIGN KEY (organization_id, workspace_id, work_item_id, visit_id)
        REFERENCES stage_visits (organization_id, workspace_id, work_item_id, id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets
);

CREATE TABLE task_attempts (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    task_id uuid NOT NULL,
    attempt integer NOT NULL CHECK (attempt > 0),
    deadline_at timestamptz NOT NULL DEFAULT (clock_timestamp()+interval '1 hour'),
    lease_seconds integer NOT NULL DEFAULT 120 CHECK (lease_seconds>0),
    CHECK (isfinite(deadline_at) AND lease_until<=deadline_at),
    lease_token bigint GENERATED ALWAYS AS (attempt::bigint) STORED,
    source_revision text NOT NULL,
    control_version bigint NOT NULL,
    binding_version bigint NOT NULL,
    holder_ref text NOT NULL CHECK (holder_ref ~ '[^[:space:]]'),
    lease_until timestamptz NOT NULL,
    execution_ref text CHECK (execution_ref ~ '[^[:space:]]'),
    started_at timestamptz,
    phase text NOT NULL DEFAULT 'claimed' CHECK (phase IN
        ('claimed','sent_unknown','running','stopping','committed_unacked','completed','not_sent','released')),
    receipt_id uuid,
    reconciliation_id uuid,
    stop_receipt_id uuid,
    release_receipt_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, task_id, attempt),
    FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES tasks,
    FOREIGN KEY (organization_id, workspace_id, receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, reconciliation_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, stop_receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id, release_receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id),
    CHECK ((execution_ref IS NULL) = (started_at IS NULL)),
    CHECK (phase <> 'running' OR execution_ref IS NOT NULL),
    CHECK ((phase IN ('committed_unacked','completed')) = (receipt_id IS NOT NULL)),
    CHECK ((phase IN ('not_sent','released')) = (reconciliation_id IS NOT NULL)),
    CHECK ((phase = 'released') = (stop_receipt_id IS NOT NULL)),
    CHECK ((phase = 'released') = (release_receipt_id IS NOT NULL))
);
CREATE UNIQUE INDEX one_unreleased_attempt ON task_attempts (organization_id, workspace_id, task_id)
    WHERE phase NOT IN ('not_sent','released');
CREATE INDEX ON task_attempts (organization_id, workspace_id, lease_until)
    WHERE phase IN ('claimed','sent_unknown','running','stopping');

CREATE TABLE engineering_steps (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    pm_task_id uuid NOT NULL,
    task_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    stage text NOT NULL CHECK (stage IN ('analysis','plan','repair','diff','qa')),
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    output jsonb CHECK (jsonb_typeof(output) = 'object'),
    plan_id uuid,
    proofs jsonb CHECK (jsonb_typeof(proofs) = 'array'),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','sandbox','passed','failed')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, attempt_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id, workspace_id, pm_task_id) REFERENCES tasks,
    FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES tasks,
    FOREIGN KEY (organization_id, workspace_id, attempt_id) REFERENCES task_attempts,
    FOREIGN KEY (organization_id, workspace_id, plan_id) REFERENCES repair_plans,
    CHECK ((plan_id IS NOT NULL) = (stage IN ('repair','diff','qa') OR (stage = 'plan' AND state = 'passed'))),
    CHECK (state <> 'sandbox' OR stage = 'repair')
);
CREATE INDEX ON engineering_steps (organization_id, workspace_id, ticket_id);

CREATE FUNCTION guard_engineering_step() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'pending' OR NEW.output IS NOT NULL OR NEW.proofs IS NOT NULL THEN
            RAISE EXCEPTION 'invalid initial engineering step' USING ERRCODE = '23514';
        END IF;
        -- Tenant FKs alone would allow mixing unrelated tasks within one workspace.
        IF NOT EXISTS (
            SELECT FROM tasks p
            JOIN tasks k USING (organization_id, workspace_id, ticket_id, work_item_id)
            JOIN task_attempts a ON (a.organization_id,a.workspace_id,a.task_id) = (k.organization_id,k.workspace_id,k.id)
            WHERE (p.organization_id,p.workspace_id,p.ticket_id,p.id,k.id,a.id)
                = (NEW.organization_id,NEW.workspace_id,NEW.ticket_id,NEW.pm_task_id,NEW.task_id,NEW.attempt_id)
              AND p.stage = 'pm'
              AND k.stage = CASE WHEN NEW.stage IN ('analysis','repair') THEN 'rd'
                                 WHEN NEW.stage IN ('plan','diff') THEN 'reviewer' ELSE 'qa' END
        ) THEN
            RAISE EXCEPTION 'invalid engineering task binding' USING ERRCODE = '23514';
        END IF;
    ELSIF OLD.state IN ('passed','failed') OR NEW.state = OLD.state OR NEW.state = 'pending'
       OR (OLD.state = 'sandbox' AND NEW.output IS DISTINCT FROM OLD.output)
       OR (OLD.plan_id IS NOT NULL AND NEW.plan_id IS DISTINCT FROM OLD.plan_id) THEN
        RAISE EXCEPTION 'invalid engineering transition' USING ERRCODE = '23514';
    END IF;
    IF NEW.plan_id IS NOT NULL AND NOT EXISTS (
        SELECT FROM repair_plans WHERE (organization_id,workspace_id,ticket_id,id)
            = (NEW.organization_id,NEW.workspace_id,NEW.ticket_id,NEW.plan_id)
    ) THEN
        RAISE EXCEPTION 'invalid engineering plan binding' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER transition BEFORE INSERT OR UPDATE ON engineering_steps FOR EACH ROW
    EXECUTE FUNCTION guard_engineering_step();

-- Policies and candidate lists are versioned independently of the ticket.
CREATE TABLE analysis_policies (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    policy jsonb NOT NULL CHECK (jsonb_typeof(policy) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

CREATE FUNCTION next_policy_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.revision <> OLD.revision + 1 THEN
        RAISE EXCEPTION 'stale policy revision' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER revision BEFORE UPDATE ON analysis_policies FOR EACH ROW EXECUTE FUNCTION next_policy_revision();

CREATE TABLE agent_rules (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm','rd','reviewer','qa')),
    phase text NOT NULL CHECK (phase ~ '[^[:space:]]'),
    revision bigint NOT NULL CHECK (revision > 0),
    draft jsonb NOT NULL CHECK (jsonb_typeof(draft) = 'array'),
    active_version bigint NOT NULL DEFAULT 0 CHECK (active_version >= 0),
    active jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(active) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, role, phase),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

CREATE TABLE agent_choices (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    role text NOT NULL CHECK (role IN ('pm','rd','reviewer','qa')),
    phase text NOT NULL CHECK (phase ~ '[^[:space:]]'),
    definition_id uuid NOT NULL,
    policy_version bigint NOT NULL CHECK (policy_version >= 0),
    input_revision text NOT NULL CHECK (input_revision ~ '^i[1-9][0-9]*$'),
    control_version bigint NOT NULL CHECK (control_version > 0),
    source_revision text NOT NULL CHECK (source_revision ~ '[^[:space:]]'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, ticket_id, role, phase),
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions
);

CREATE TABLE agent_budgets (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    max_tokens bigint NOT NULL CHECK (max_tokens >= 0),
    max_cost bigint NOT NULL CHECK (max_cost >= 0),
    revision bigint NOT NULL CHECK (revision > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id, id)
);

-- Preserve the original reservation for reconciliation. Missing measurements
-- remain NULL so callers can account for the full reserved amount.
CREATE TABLE agent_charges (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    definition_id uuid NOT NULL,
    alias text NOT NULL,
    parent_ref text NOT NULL,
    subproject_ref text NOT NULL,
    policy_version bigint NOT NULL CHECK (policy_version >= 0),
    provider_version bigint NOT NULL CHECK (provider_version >= 0),
    provider_revision bigint NOT NULL CHECK (provider_revision > 0),
    budget_version bigint NOT NULL CHECK (budget_version >= 0),
    analysis_version bigint NOT NULL CHECK (analysis_version >= 0),
    token_limit bigint NOT NULL CHECK (token_limit >= 0),
    cost_limit bigint NOT NULL CHECK (cost_limit >= 0),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    state text NOT NULL DEFAULT 'reserved' CHECK (state IN ('reserved','settled','released')),
    tokens bigint CHECK (tokens BETWEEN 0 AND token_limit),
    cost bigint CHECK (cost BETWEEN 0 AND cost_limit),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, attempt_id),
    FOREIGN KEY (organization_id, workspace_id, attempt_id) REFERENCES task_attempts,
    FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions,
    CHECK (state = 'settled' OR (tokens IS NULL AND cost IS NULL))
);

CREATE FUNCTION guard_charge() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (TG_OP = 'INSERT' AND NEW.state <> 'reserved')
       OR (TG_OP = 'UPDATE' AND (OLD.state <> 'reserved' OR NEW.state = 'reserved')) THEN
        RAISE EXCEPTION 'invalid charge transition' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER transition BEFORE INSERT OR UPDATE ON agent_charges FOR EACH ROW EXECUTE FUNCTION guard_charge();

-- A trial operates on a synthetic sample, without a production task.
CREATE TABLE agent_trials (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    attempt_id uuid NOT NULL CHECK (attempt_id::text ~ '^.{14}7...-[89ab]'),
    definition_id uuid NOT NULL,
    sample_id text NOT NULL CHECK (sample_id ~ '[^[:space:]]'),
    status text NOT NULL CHECK (status IN ('unsent','unknown','running','completed','failed','cancelled','draft')),
    tokens bigint CHECK (tokens >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, attempt_id),
    FOREIGN KEY (organization_id, workspace_id, definition_id) REFERENCES agent_definitions
);

CREATE TABLE pm_results (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    task_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    accepted_xid xid8 NOT NULL,
    decision text NOT NULL CHECK (decision IN ('ask','reply','draft','technical_analysis','handoff')),
    result jsonb NOT NULL CHECK (jsonb_typeof(result) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, task_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES tasks,
    FOREIGN KEY (organization_id, workspace_id, attempt_id) REFERENCES task_attempts
);
CREATE INDEX ON pm_results (organization_id, workspace_id, ticket_id, created_at);

-- Workers can deposit one private draft per accepted PM task. Only team
-- members can read or edit it. No worker SELECT policy or RETURNING.
CREATE POLICY pm_draft ON message_drafts FOR INSERT TO airedale_app
    WITH CHECK (organization_id = scope_id('organization_id') AND workspace_id = scope_id('workspace_id')
        AND scope_id('user_id') IS NOT NULL AND origin = 'ai_generated' AND author_id IS NULL
        AND state = 'draft' AND EXISTS (
            SELECT FROM pm_results p
            JOIN task_attempts a ON (a.organization_id,a.workspace_id,a.id) = (p.organization_id,p.workspace_id,p.attempt_id)
            JOIN tickets t ON (t.organization_id,t.workspace_id,t.id) = (p.organization_id,p.workspace_id,p.ticket_id)
            JOIN source_refs r ON (r.organization_id,r.workspace_id,r.id) = (t.organization_id,t.workspace_id,t.source_ref_id)
            WHERE p.task_id = message_drafts.id AND r.report_id = message_drafts.report_id
              AND p.decision = 'draft' AND p.accepted_xid = pg_current_xact_id()
              AND a.phase = 'committed_unacked' AND a.lease_until > clock_timestamp()
        ));

CREATE TABLE pm_publications (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    task_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('ask','reply')),
    receipt_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, workspace_id, task_id),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, task_id) REFERENCES pm_results,
    FOREIGN KEY (organization_id, workspace_id, receipt_id) REFERENCES operation_receipts (organization_id, workspace_id, id)
);
CREATE INDEX ON pm_publications (organization_id, workspace_id, ticket_id, kind);

-- Record the decision before changing the ticket. Publication must refer to
-- that decision and the result receipt validated by guard_attempt.
CREATE FUNCTION guard_pm_result() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM tasks k
        JOIN task_attempts a ON (a.organization_id,a.workspace_id,a.task_id) = (k.organization_id,k.workspace_id,k.id)
        JOIN tickets t ON (t.organization_id,t.workspace_id,t.id) = (k.organization_id,k.workspace_id,k.ticket_id)
        JOIN work_items i ON (i.organization_id,i.workspace_id,i.id) = (k.organization_id,k.workspace_id,k.work_item_id)
        JOIN source_refs r ON (r.organization_id,r.workspace_id,r.id) = (t.organization_id,t.workspace_id,t.source_ref_id)
        JOIN source_bindings b ON (b.organization_id,b.workspace_id,b.id) = (r.organization_id,r.workspace_id,r.binding_id)
        WHERE (k.organization_id,k.workspace_id,k.id,k.ticket_id,a.id)
            = (NEW.organization_id,NEW.workspace_id,NEW.task_id,NEW.ticket_id,NEW.attempt_id)
          AND k.stage = 'pm' AND a.phase = 'committed_unacked' AND a.lease_until > clock_timestamp()
          AND NOT k.write_blocked AND NOT t.write_blocked AND t.control = 'active' AND b.enabled
          AND (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
            = (k.round,k.input_revision,a.source_revision,a.control_version,a.binding_version)
          AND NOT i.write_blocked AND i.state IN ('waiting_agent','agent_running')
          AND (i.current_visit_id,i.input_revision,i.control_version) = (k.visit_id,k.item_input_revision,k.item_control_version)
        FOR SHARE OF k,a,t,i,b
    ) THEN
        RAISE EXCEPTION 'invalid PM result' USING ERRCODE = '23514';
    END IF;
    -- A deferred ACK must never reopen the window for creating a draft or
    -- publishing. Both writes belong to this same result transaction.
    NEW.accepted_xid := pg_current_xact_id();
    RETURN NEW;
END
$$;
CREATE TRIGGER result BEFORE INSERT ON pm_results FOR EACH ROW EXECUTE FUNCTION guard_pm_result();

CREATE FUNCTION guard_pm_publication() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pm_results p JOIN task_attempts a
          ON (a.organization_id,a.workspace_id,a.id) = (p.organization_id,p.workspace_id,p.attempt_id)
        WHERE (p.organization_id,p.workspace_id,p.task_id,p.ticket_id,p.decision,a.receipt_id)
            = (NEW.organization_id,NEW.workspace_id,NEW.task_id,NEW.ticket_id,NEW.kind,NEW.receipt_id)
          AND p.accepted_xid = pg_current_xact_id()
          AND a.phase = 'committed_unacked' AND a.lease_until > clock_timestamp()
        FOR SHARE OF a
    ) THEN
        RAISE EXCEPTION 'invalid publication receipt' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER publication BEFORE INSERT ON pm_publications FOR EACH ROW EXECUTE FUNCTION guard_pm_publication();

-- Secret metadata and opaque, append-only envelopes have separate privileges.
CREATE TABLE vault_master (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    key_version text NOT NULL DEFAULT 'v1' CHECK (key_version ~ '^[A-Za-z0-9._-]{1,64}$'),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO vault_master DEFAULT VALUES;
ALTER TABLE vault_master ENABLE ROW LEVEL SECURITY;
ALTER TABLE vault_master FORCE ROW LEVEL SECURITY;
CREATE POLICY authenticated ON vault_master TO airedale_app
    USING (scope_id('user_id') IS NOT NULL) WITH CHECK (scope_id('user_id') IS NOT NULL);

CREATE FUNCTION bump_master() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.row_version := OLD.row_version + 1;
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END
$$;
CREATE TRIGGER version BEFORE UPDATE ON vault_master FOR EACH ROW EXECUTE FUNCTION bump_master();

CREATE TABLE vault_secrets (
    organization_id uuid NOT NULL REFERENCES organizations,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    provider text NOT NULL CHECK (provider IN ('builtin','external')),
    key_version text NOT NULL CHECK (key_version ~ '\S'),
    rotated_at timestamptz CHECK (isfinite(rotated_at)),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,id)
);

CREATE TABLE vault_versions (
    organization_id uuid NOT NULL,
    secret_id uuid NOT NULL,
    key_version text NOT NULL CHECK (key_version ~ '\S'),
    master_version text NOT NULL CHECK (master_version ~ '^[A-Za-z0-9._-]{1,64}$'),
    ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,secret_id,key_version),
    FOREIGN KEY (organization_id,secret_id) REFERENCES vault_secrets
);
ALTER TABLE vault_secrets ADD FOREIGN KEY (organization_id,id,key_version)
    REFERENCES vault_versions DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE vault_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE vault_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY append_version ON vault_versions FOR INSERT TO airedale_app
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);
CREATE POLICY read_version ON vault_versions FOR SELECT TO airedale_vault
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);

CREATE TABLE connections (
    organization_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    name text NOT NULL CHECK (name ~ '\S'),
    kind text NOT NULL CHECK (kind IN ('jira','gitlab','git','llm','mcp','bridge','corgi','a2a','whippet')),
    endpoint text NOT NULL CHECK (endpoint ~ '^https://[^/?#@[:space:]]+(/[^?#[:space:]]*)?$'),
    auth_scheme text CHECK (auth_scheme IN ('bearer','api_key')),
    secret_id uuid NOT NULL,
    secret_version text NOT NULL,
    private_workspace_id uuid,
    enabled boolean NOT NULL DEFAULT true,
    instance_key text NOT NULL CHECK (instance_key ~ '\S'),
    health text NOT NULL DEFAULT 'unknown' CHECK (health IN ('unknown','healthy','failed')),
    checks jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(checks)='object'),
    checked_at timestamptz,
    last_success_at timestamptz,
    failure_reason text CHECK (failure_reason IN ('timeout','unauthorized','unavailable','denied')),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,id),
    CHECK ((kind='a2a') = (auth_scheme IS NOT NULL)),
    FOREIGN KEY (organization_id,secret_id,secret_version) REFERENCES vault_versions,
    FOREIGN KEY (organization_id,private_workspace_id) REFERENCES workspaces(organization_id,id)
);

CREATE TABLE connection_grants (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    connection_id uuid NOT NULL,
    instance_key text NOT NULL,
    resource_ref text NOT NULL CHECK (resource_ref ~ '\S'),
    actions text[] NOT NULL CHECK (cardinality(actions)>0 AND actions <@
        ARRAY['read','webhook','sync','comment','update','push','merge_request','invoke','discover','cancel','create_subproject']),
    mode text NOT NULL DEFAULT 'hybrid' CHECK (mode IN ('webhook','api','hybrid')),
    revoked_at timestamptz CHECK (isfinite(revoked_at)),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces(organization_id,id),
    FOREIGN KEY (organization_id,connection_id) REFERENCES connections
);
CREATE UNIQUE INDEX active_grant ON connection_grants
    (organization_id,workspace_id,connection_id,instance_key,resource_ref) WHERE revoked_at IS NULL;

CREATE FUNCTION guard_connection_grant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='UPDATE' THEN
        IF OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL THEN RETURN NEW; END IF;
    ELSIF cardinality(NEW.actions) = (SELECT count(DISTINCT a) FROM unnest(NEW.actions) a)
        AND EXISTS (
            SELECT FROM connections c JOIN vault_secrets s
              ON (s.organization_id,s.id,s.key_version)=(c.organization_id,c.secret_id,c.secret_version)
            WHERE (c.organization_id,c.id,c.instance_key)=(NEW.organization_id,NEW.connection_id,NEW.instance_key)
              AND c.enabled AND (c.private_workspace_id IS NULL OR c.private_workspace_id=NEW.workspace_id)
            FOR SHARE OF c,s
        ) THEN RETURN NEW;
    END IF;
    RAISE EXCEPTION 'invalid connection grant' USING ERRCODE='23514';
END
$$;
CREATE TRIGGER guard BEFORE INSERT OR UPDATE ON connection_grants
    FOR EACH ROW EXECUTE FUNCTION guard_connection_grant();

CREATE TABLE repositories (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    grant_id uuid,
    instance_id uuid,
    mode text NOT NULL CHECK (mode IN ('remote','local','external')),
    config jsonb NOT NULL CHECK (jsonb_typeof(config)='object'),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces(organization_id,id),
    FOREIGN KEY (organization_id,workspace_id,grant_id) REFERENCES connection_grants,
    FOREIGN KEY (organization_id,workspace_id,instance_id) REFERENCES agent_instances,
    CHECK ((mode='remote') = (grant_id IS NOT NULL)),
    CHECK ((mode='external') = (instance_id IS NOT NULL))
);

CREATE TABLE item_repositories (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    PRIMARY KEY (organization_id, workspace_id, work_item_id, repository_id),
    FOREIGN KEY (organization_id, workspace_id, work_item_id) REFERENCES work_items,
    FOREIGN KEY (organization_id, workspace_id, repository_id) REFERENCES repositories
);

-- Provisioned locally. The application may lock, but never supply, directory
-- membership, working hours, or observed repository revisions.
CREATE TABLE decision_resources (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('group','calendar','repository_maintainer','agent_owner','base')),
    id uuid NOT NULL,
    data jsonb NOT NULL CHECK (jsonb_typeof(data)='object'),
    PRIMARY KEY (organization_id,workspace_id,kind,id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces(organization_id,id)
);
ALTER TABLE decision_resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE decision_resources FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON decision_resources TO airedale_app USING
    (organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id')
     AND scope_id('user_id') IS NOT NULL) WITH CHECK (false);
GRANT SELECT, UPDATE (id) ON decision_resources TO airedale_app;

CREATE TABLE decisions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    work_item_id uuid NOT NULL,
    visit_id uuid NOT NULL,
    opened_at timestamptz NOT NULL,
    due_at timestamptz NOT NULL CHECK (due_at>opened_at),
    schedule jsonb NOT NULL,
    snapshot jsonb NOT NULL,
    confirmed_current jsonb,
    responsibility_since timestamptz,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
    state text NOT NULL CHECK (state IN ('pending','checking','approved','returned','rejected','invalidated','resolved')),
    assignee jsonb NOT NULL,
    history jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,work_item_id,visit_id) REFERENCES stage_visits(organization_id,workspace_id,work_item_id,id)
);
CREATE INDEX active_decision ON decisions(organization_id,workspace_id,work_item_id,id)
    WHERE state IN ('pending','checking');
-- A stop or takeover owns the execution fence, even with multiple questions.
CREATE UNIQUE INDEX decision_fence ON decisions(organization_id,workspace_id,work_item_id)
    WHERE state='checking' OR (state='pending' AND snapshot->>'taken'='true');

-- Record the event boundary in the writing transaction. Ordinary edits,
-- reminders and parallel ballots must not restart another person's wait.
CREATE FUNCTION item_responsibility() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF TG_OP='INSERT' OR (NEW.assignee_id,NEW.current_visit_id,NEW.state,NEW.write_blocked,NEW.input_revision)
        IS DISTINCT FROM (OLD.assignee_id,OLD.current_visit_id,OLD.state,OLD.write_blocked,OLD.input_revision) THEN
        NEW.responsibility_since := clock_timestamp();
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER responsibility BEFORE INSERT OR UPDATE ON work_items
    FOR EACH ROW EXECUTE FUNCTION item_responsibility();

CREATE FUNCTION decision_responsibility() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF NEW.state <> 'pending' THEN
        NEW.responsibility_since := NULL;
    ELSIF TG_OP='INSERT' OR OLD.state <> 'pending'
        OR (NEW.snapshot#>'{policy,approval}' IS NULL AND NEW.assignee IS DISTINCT FROM OLD.assignee)
        OR (NEW.snapshot#>>'{policy,approval,mode}'='sequential' AND NEW.history IS DISTINCT FROM OLD.history
            AND NEW.history#>>'{-1,action}'='approve') THEN
        NEW.responsibility_since := clock_timestamp();
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER responsibility BEFORE INSERT OR UPDATE ON decisions
    FOR EACH ROW EXECUTE FUNCTION decision_responsibility();
CREATE TABLE decision_votes (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    decision_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision>0),
    voter_id uuid NOT NULL,
    vote text NOT NULL CHECK (vote IN ('approve','reject','return','request_evidence')),
    reason text NOT NULL CHECK (length(reason) BETWEEN 1 AND 4000),
    receipt_id uuid NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,decision_id,revision),
    FOREIGN KEY (organization_id,workspace_id,decision_id) REFERENCES decisions,
    FOREIGN KEY (organization_id,workspace_id,voter_id) REFERENCES workspace_members(organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,receipt_id) REFERENCES operation_receipts(organization_id,workspace_id,id)
);
CREATE UNIQUE INDEX one_ballot ON decision_votes(organization_id,workspace_id,decision_id,voter_id)
    WHERE vote<>'request_evidence';
GRANT SELECT, INSERT, UPDATE (state,revision,assignee,history,confirmed_current) ON decisions TO airedale_app;
GRANT SELECT, INSERT ON decision_votes TO airedale_app;

-- A plan and its receipts must identify the same ticket even within one workspace.
ALTER TABLE repair_plans ADD UNIQUE (organization_id, workspace_id, ticket_id, id);

-- A stop may precede the first repository intent. Keep it even if no intent exists.
CREATE TABLE repair_stops (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, ticket_id, plan_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, plan_id)
        REFERENCES repair_plans (organization_id, workspace_id, ticket_id, id)
);

CREATE TABLE repair_deliveries (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    deploy_order integer NOT NULL CHECK (deploy_order > 0),
    branch text NOT NULL CHECK (branch ~ '[^[:space:]]'),
    base_commit text NOT NULL CHECK (base_commit ~ '^([0-9a-f]{40}|[0-9a-f]{64})$'),
    head_commit text NOT NULL CHECK (head_commit ~ '^([0-9a-f]{40}|[0-9a-f]{64})$'),
    request_digest text NOT NULL CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    mr_ref text CHECK (mr_ref ~ '^mr-[1-9][0-9]*$'),
    state text NOT NULL DEFAULT 'pushing' CHECK (state IN ('pushing','pushed','creating','open','stopped')),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, plan_id, repository_id),
    UNIQUE (organization_id, workspace_id, plan_id, deploy_order),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, plan_id)
        REFERENCES repair_plans (organization_id, workspace_id, ticket_id, id),
    FOREIGN KEY (organization_id, workspace_id, repository_id) REFERENCES repositories,
    CHECK (state = 'stopped' OR (state = 'open') = (mr_ref IS NOT NULL))
);

CREATE FUNCTION guard_repair_delivery() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'pushing' OR NEW.row_version <> 1 THEN
            RAISE EXCEPTION 'invalid delivery intent' USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.state = 'stopped' THEN
        IF OLD.state = 'stopped' OR NEW.mr_ref IS DISTINCT FROM OLD.mr_ref THEN
            RAISE EXCEPTION 'invalid delivery stop' USING ERRCODE = '23514';
        END IF;
    ELSIF (OLD.state, NEW.state) NOT IN (('pushing','pushed'),('pushed','creating'),('creating','open')) THEN
        RAISE EXCEPTION 'invalid repair delivery transition' USING ERRCODE = '23514';
    END IF;
    IF NEW.state <> 'stopped' AND EXISTS (
        SELECT FROM repair_stops WHERE (organization_id, workspace_id, ticket_id, plan_id)
            = (NEW.organization_id, NEW.workspace_id, NEW.ticket_id, NEW.plan_id)
    ) THEN
        RAISE EXCEPTION 'repair stopped' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER transition BEFORE INSERT OR UPDATE ON repair_deliveries FOR EACH ROW
    EXECUTE FUNCTION guard_repair_delivery();

CREATE TABLE repair_invitations (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    receipt_id uuid NOT NULL,
    evidence_digest text NOT NULL CHECK (evidence_digest ~ '^sha256:[0-9a-f]{64}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, ticket_id, plan_id, environment_id, evidence_digest),
    UNIQUE (organization_id, workspace_id, receipt_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, plan_id)
        REFERENCES repair_plans (organization_id, workspace_id, ticket_id, id),
    FOREIGN KEY (organization_id, workspace_id, receipt_id)
        REFERENCES operation_receipts (organization_id, workspace_id, id)
);

CREATE TABLE repair_verifications (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    actor_id uuid NOT NULL,
    mode text NOT NULL CHECK (mode IN ('inspect','whippet','manual')),
    state text NOT NULL CHECK (state IN ('deployed','passed','failed','inconclusive')),
    deployment_digest text NOT NULL CHECK (deployment_digest ~ '^sha256:[0-9a-f]{64}$'),
    evidence_digest text CHECK (evidence_digest ~ '^sha256:[0-9a-f]{64}$'),
    proof_id uuid,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id, workspace_id, id),
    UNIQUE (organization_id, workspace_id, proof_id),
    FOREIGN KEY (organization_id, workspace_id, ticket_id, plan_id)
        REFERENCES repair_plans (organization_id, workspace_id, ticket_id, id),
    FOREIGN KEY (organization_id, workspace_id, actor_id)
        REFERENCES workspace_members (organization_id, workspace_id, id),
    CHECK (mode <> 'whippet' OR coalesce(snapshot #>> '{proof,runId}', '') ~
        '^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$'),
    CHECK ((mode = 'inspect') = (state = 'deployed')),
    CHECK (num_nonnulls(proof_id, evidence_digest) = CASE WHEN mode = 'inspect' THEN 0 ELSE 2 END)
);
CREATE UNIQUE INDEX ON repair_verifications (organization_id, workspace_id, (snapshot #>> '{proof,runId}'))
    WHERE mode = 'whippet';
CREATE INDEX ON repair_verifications (organization_id, workspace_id, plan_id, environment_id, created_at DESC, id DESC);

ALTER TABLE vault_secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE vault_secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON vault_secrets TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);
CREATE TRIGGER version BEFORE UPDATE ON vault_secrets FOR EACH ROW EXECUTE FUNCTION bump_version();

ALTER TABLE connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE connections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON connections TO airedale_app
    USING (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id = scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);
CREATE TRIGGER version BEFORE UPDATE ON connections FOR EACH ROW EXECUTE FUNCTION bump_version();

GRANT USAGE ON SCHEMA public TO airedale_vault;
GRANT EXECUTE ON FUNCTION scope_id(text) TO airedale_vault;
GRANT SELECT ON vault_versions TO airedale_vault;
GRANT INSERT (organization_id,secret_id,key_version,master_version,ciphertext) ON vault_versions TO airedale_app;
GRANT SELECT, UPDATE (key_version) ON vault_master TO airedale_app;
GRANT SELECT, INSERT (organization_id,id,provider,key_version,rotated_at),
    UPDATE (provider,key_version,rotated_at) ON vault_secrets TO airedale_app;
GRANT SELECT, INSERT (organization_id,id,name,kind,endpoint,auth_scheme,secret_id,secret_version,
    private_workspace_id,enabled,instance_key,checks),
    UPDATE (name,endpoint,auth_scheme,secret_id,secret_version,enabled,instance_key,health,checks,
    checked_at,last_success_at,failure_reason) ON connections TO airedale_app;
GRANT SELECT, INSERT (organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions,mode),
    UPDATE (revoked_at) ON connection_grants TO airedale_app;
GRANT SELECT, INSERT (organization_id,workspace_id,id,grant_id,instance_id,mode,config),
    UPDATE (grant_id,instance_id,mode,config) ON repositories TO airedale_app;

-- External bindings pin an immutable workspace grant and connection. Polling
-- advances independent state so a heartbeat never invalidates a running task.
ALTER TABLE connection_grants ADD UNIQUE (organization_id,workspace_id,id,connection_id);
ALTER TABLE source_bindings ADD FOREIGN KEY (organization_id,workspace_id,grant_id,connection_id)
    REFERENCES connection_grants (organization_id,workspace_id,id,connection_id);

CREATE FUNCTION guard_source_binding() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP='UPDATE' THEN
        IF OLD.deleted_at IS NULL THEN RETURN NEW; END IF;
    ELSIF NEW.kind='native' OR EXISTS (
        SELECT FROM connection_grants g JOIN connections c
          ON (c.organization_id,c.id,c.instance_key)=(g.organization_id,g.connection_id,g.instance_key)
        WHERE (g.organization_id,g.workspace_id,g.id,g.connection_id)=
              (NEW.organization_id,NEW.workspace_id,NEW.grant_id,NEW.connection_id)
          AND c.kind=NEW.kind AND c.enabled AND g.revoked_at IS NULL
        FOR SHARE OF g,c
    ) THEN RETURN NEW;
    END IF;
    RAISE EXCEPTION 'invalid source binding' USING ERRCODE='23514';
END
$$;
CREATE TRIGGER guard BEFORE INSERT OR UPDATE ON source_bindings FOR EACH ROW EXECUTE FUNCTION guard_source_binding();

CREATE TABLE source_sync (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    binding_id uuid NOT NULL,
    watermark timestamptz,
    last_poll timestamptz,
    health text NOT NULL DEFAULT 'unknown' CHECK (health IN ('unknown','ready','degraded','unavailable','disabled')),
    binding_version bigint NOT NULL CHECK (binding_version > 0),
    connection_version bigint NOT NULL CHECK (connection_version > 0),
    grant_version bigint NOT NULL CHECK (grant_version > 0),
    PRIMARY KEY (organization_id,workspace_id,binding_id),
    FOREIGN KEY (organization_id,workspace_id,binding_id) REFERENCES source_bindings
);

CREATE TABLE source_imports (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    binding_id uuid NOT NULL,
    binding_version bigint NOT NULL CHECK (binding_version > 0),
    from_at timestamptz NOT NULL,
    until_at timestamptz NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','completed','failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (isfinite(from_at) AND isfinite(until_at) AND from_at < until_at),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,binding_id) REFERENCES source_bindings
);

CREATE TABLE source_deliveries (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    event_id text NOT NULL CHECK (event_id ~ '\S'),
    receipt_id uuid NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,connection_id,event_id),
    FOREIGN KEY (organization_id,connection_id) REFERENCES connections,
    FOREIGN KEY (organization_id,workspace_id,receipt_id) REFERENCES operation_receipts (organization_id,workspace_id,id)
);

CREATE TABLE source_changes (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    seq bigint GENERATED ALWAYS AS IDENTITY,
    binding_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    event_key text NOT NULL CHECK (event_key ~ '\S'),
    source_revision text NOT NULL CHECK (source_revision ~ '\S'),
    kind text NOT NULL CHECK (kind ~ '\S'),
    comment_id text,
    is_history boolean NOT NULL DEFAULT false,
    occurred_at timestamptz NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,id),
    UNIQUE (organization_id,workspace_id,binding_id,event_key),
    FOREIGN KEY (organization_id,workspace_id,binding_id) REFERENCES source_bindings,
    FOREIGN KEY (organization_id,workspace_id,ticket_id) REFERENCES tickets
);
CREATE INDEX ON source_changes (organization_id,workspace_id,ticket_id,seq);

CREATE FUNCTION guard_source_change() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM tickets t JOIN source_refs r
          ON (r.organization_id,r.workspace_id,r.id)=(t.organization_id,t.workspace_id,t.source_ref_id)
        WHERE (t.organization_id,t.workspace_id,t.id,r.binding_id)=
              (NEW.organization_id,NEW.workspace_id,NEW.ticket_id,NEW.binding_id)
    ) THEN
        RAISE EXCEPTION 'source change does not match ticket' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE INSERT ON source_changes FOR EACH ROW EXECUTE FUNCTION guard_source_change();

CREATE TABLE external_accounts (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    member_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    instance_key text NOT NULL CHECK (instance_key ~ '\S'),
    external_user_id text NOT NULL CHECK (external_user_id ~ '\S'),
    verified_at timestamptz NOT NULL,
    revoked_at timestamptz CHECK (isfinite(revoked_at)),
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,member_id) REFERENCES workspace_members (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,connection_id) REFERENCES connections
);
CREATE UNIQUE INDEX active_external_account ON external_accounts
    (organization_id,workspace_id,instance_key,external_user_id) WHERE revoked_at IS NULL;

CREATE FUNCTION guard_external_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL THEN
        RAISE EXCEPTION 'invalid account revocation' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE UPDATE ON external_accounts FOR EACH ROW EXECUTE FUNCTION guard_external_account();

CREATE TABLE cases (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL CHECK (id::text ~ '^.{14}7...-[89ab]'),
    actor_id uuid NOT NULL,
    reason text NOT NULL CHECK (reason ~ '\S'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,actor_id) REFERENCES workspace_members (organization_id,workspace_id,id)
);

CREATE TABLE case_links (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    case_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    active boolean NOT NULL,
    row_version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,workspace_id,case_id,ticket_id),
    FOREIGN KEY (organization_id,workspace_id,case_id) REFERENCES cases,
    FOREIGN KEY (organization_id,workspace_id,ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id,workspace_id,actor_id) REFERENCES workspace_members (organization_id,workspace_id,id)
);
CREATE INDEX ON case_links (organization_id,workspace_id,ticket_id);

CREATE FUNCTION bump_case_link() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.row_version := OLD.row_version + 1;
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END
$$;
CREATE TRIGGER version BEFORE UPDATE ON case_links FOR EACH ROW EXECUTE FUNCTION bump_case_link();

-- A review appends the next revision. The primary key serializes competing
-- decisions, and the predecessor FK prevents gaps even on a multi-row insert.
CREATE TABLE knowledge_versions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    knowledge_id uuid NOT NULL CHECK (knowledge_id::text ~ '^.{14}7...-[89ab]'),
    revision bigint NOT NULL CHECK (revision > 0),
    previous_revision bigint GENERATED ALWAYS AS (nullif(revision - 1,0)) STORED,
    title text NOT NULL CHECK (title ~ '\S'),
    body text NOT NULL CHECK (body ~ '\S'),
    source_refs text[] NOT NULL CHECK (cardinality(source_refs)>0 AND array_position(source_refs,NULL) IS NULL),
    state text NOT NULL CHECK (state IN ('candidate','confirmed','rejected')),
    actor_id uuid NOT NULL,
    reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (revision > 1 OR state='candidate'),
    PRIMARY KEY (organization_id,workspace_id,knowledge_id,revision),
    FOREIGN KEY (organization_id,workspace_id,knowledge_id,previous_revision) REFERENCES knowledge_versions,
    FOREIGN KEY (organization_id,workspace_id,actor_id) REFERENCES workspace_members (organization_id,workspace_id,id)
);

GRANT SELECT, INSERT ON source_deliveries, source_changes, cases, knowledge_versions TO airedale_app;
GRANT SELECT, INSERT, UPDATE (watermark,last_poll,health,binding_version,connection_version,grant_version)
    ON source_sync TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state) ON source_imports TO airedale_app;
GRANT SELECT, INSERT (organization_id,workspace_id,id,member_id,connection_id,instance_key,external_user_id,verified_at),
    UPDATE (revoked_at) ON external_accounts TO airedale_app;
GRANT SELECT, INSERT (organization_id,workspace_id,case_id,ticket_id,actor_id,active),
    UPDATE (actor_id,active) ON case_links TO airedale_app;
GRANT UPDATE (external_updated_at,external_closed,external_deleted,external_snapshot) ON source_refs TO airedale_app;

DO $$
DECLARE
    tbl text;
    predicate text := 'organization_id = scope_id(''organization_id'') AND workspace_id = scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL';
BEGIN
    FOREACH tbl IN ARRAY ARRAY['decisions','decision_votes','source_sync','source_imports','source_deliveries','source_changes',
                               'external_accounts','cases','case_links','knowledge_versions',
                               'workflows','workflow_versions','work_items','stage_visits','item_dependencies','item_repositories',
                               'source_bindings','source_refs','tickets','repair_plans','tasks','task_attempts',
                               'providers','agent_definitions','agent_instances',
                               'analysis_policies','agent_rules','agent_choices','agent_budgets',
                               'agent_charges','agent_trials','pm_results','pm_publications','engineering_steps',
                               'repair_deliveries','repair_stops','repair_verifications','repair_invitations',
                               'connection_grants','repositories','notification_endpoints','subscriptions','notifications'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY tenant ON %I TO airedale_app USING (%s) WITH CHECK (%s)', tbl, predicate, predicate);
        IF tbl IN ('workflows','work_items','external_accounts','source_bindings','tickets','repair_deliveries','task_attempts','providers','agent_definitions','agent_instances',
                   'connection_grants','repositories','notification_endpoints','subscriptions','notifications') THEN
            EXECUTE format('CREATE TRIGGER version BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION bump_version()', tbl);
        END IF;
    END LOOP;
END
$$;

-- Internal activity may bump row_version alone. Public workflow transitions
-- must advance the report revision exactly once under the caller's row lock.
CREATE FUNCTION guard_report() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    previous reports%ROWTYPE;
BEGIN
    IF cardinality(NEW.reminded_days) <> (SELECT count(DISTINCT d) FROM unnest(NEW.reminded_days) d) THEN
        RAISE EXCEPTION 'invalid reminder days' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'UPDATE' THEN
        -- Assignment changes tracking responsibility without invalidating in-flight work.
        previous := OLD;
        previous.assignee_id := NEW.assignee_id;
        IF NEW.revision NOT BETWEEN OLD.revision AND OLD.revision + 1
           OR (NEW.revision = OLD.revision AND NEW IS DISTINCT FROM previous) THEN
            RAISE EXCEPTION 'stale report revision' USING ERRCODE = '23514';
        END IF;
        IF NEW.confirmation_started_at IS NOT NULL AND
           ((NEW.confirmation_started_at IS DISTINCT FROM OLD.confirmation_started_at AND cardinality(NEW.reminded_days) <> 0)
            OR (NEW.confirmation_started_at = OLD.confirmation_started_at AND NOT NEW.reminded_days @> OLD.reminded_days)) THEN
            RAISE EXCEPTION 'invalid reminder history' USING ERRCODE = '23514';
        END IF;
        IF NEW.status = 'expired' AND OLD.status <> 'expired' AND
           (OLD.confirmation_started_at IS NULL OR OLD.takeover OR OLD.auto_close_blocked
            OR OLD.deleted_at IS NOT NULL OR OLD.completed_at IS NOT NULL) THEN
            RAISE EXCEPTION 'report cannot expire' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE INSERT OR UPDATE ON reports FOR EACH ROW EXECUTE FUNCTION guard_report();

CREATE FUNCTION guard_ticket() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM FROM workflows WHERE (organization_id, workspace_id, active_version_id)
            = (NEW.organization_id, NEW.workspace_id, NEW.workflow_version_id) FOR SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'inactive ticket workflow' USING ERRCODE = '23514';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.round < OLD.round OR substring(NEW.input_revision FROM 2)::numeric < substring(OLD.input_revision FROM 2)::numeric
       OR NEW.control_version NOT BETWEEN OLD.control_version AND OLD.control_version + 1
       OR ((NEW.control, NEW.write_blocked, NEW.workflow_version_id)
           IS DISTINCT FROM (OLD.control, OLD.write_blocked, OLD.workflow_version_id)
           AND NEW.control_version = OLD.control_version) THEN
        RAISE EXCEPTION 'stale ticket version' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE INSERT OR UPDATE ON tickets FOR EACH ROW EXECUTE FUNCTION guard_ticket();

CREATE FUNCTION guard_task_block() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'task already fenced' USING ERRCODE = '23514';
END
$$;
CREATE TRIGGER fence BEFORE UPDATE ON tasks FOR EACH ROW
    WHEN (OLD.write_blocked AND NOT NEW.write_blocked) EXECUTE FUNCTION guard_task_block();

-- Lock the authoritative rows through commit. The caller must also recheck
-- live source permissions and match the authenticated holder and row_version.
CREATE FUNCTION guard_dispatch() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
DECLARE
    work tasks%ROWTYPE;
    ticket tickets%ROWTYPE;
    item work_items%ROWTYPE;
    binding source_bindings%ROWTYPE;
BEGIN
    IF TG_TABLE_NAME = 'tasks' THEN
        work := NEW;
    ELSE
        SELECT * INTO STRICT work FROM tasks
          WHERE (organization_id, workspace_id, id) = (NEW.organization_id, NEW.workspace_id, NEW.task_id);
    END IF;
    SELECT * INTO STRICT ticket FROM tickets
      WHERE (organization_id, workspace_id, id) = (work.organization_id, work.workspace_id, work.ticket_id)
      FOR SHARE;
    SELECT * INTO STRICT item FROM work_items
      WHERE (organization_id, workspace_id, ticket_id, id)
          = (work.organization_id, work.workspace_id, work.ticket_id, work.work_item_id)
      FOR SHARE;
    SELECT b.* INTO STRICT binding FROM source_bindings b JOIN source_refs r
      ON (b.organization_id, b.workspace_id, b.id) = (r.organization_id, r.workspace_id, r.binding_id)
      WHERE (r.organization_id, r.workspace_id, r.id) = (ticket.organization_id, ticket.workspace_id, ticket.source_ref_id)
      FOR SHARE OF b;
    -- Lock after the ticket, matching the control and cancellation paths.
    IF TG_TABLE_NAME = 'task_attempts' THEN
        SELECT write_blocked INTO STRICT work.write_blocked FROM tasks
          WHERE (organization_id, workspace_id, id) = (NEW.organization_id, NEW.workspace_id, NEW.task_id)
          FOR SHARE;
    END IF;
    IF EXISTS (SELECT FROM dispatch_runs r WHERE r.work_item_id=item.id AND r.released_at IS NULL)
       OR item.write_blocked OR item.state NOT IN ('waiting_agent','agent_running')
       OR EXISTS (SELECT FROM decisions d WHERE (d.organization_id,d.workspace_id,d.work_item_id)=(item.organization_id,item.workspace_id,item.id) AND d.state IN ('checking','pending'))
       OR (item.workflow_version_id, item.current_visit_id, item.input_revision, item.control_version)
          IS DISTINCT FROM (ticket.workflow_version_id, work.visit_id, work.item_input_revision, work.item_control_version)
       OR (work.source_revision, work.control_version, work.binding_version)
          IS DISTINCT FROM (NEW.source_revision, NEW.control_version, NEW.binding_version)
       OR work.write_blocked OR NOT binding.enabled OR ticket.control <> 'active' OR ticket.write_blocked
       OR (ticket.round, ticket.input_revision, ticket.source_revision, ticket.control_version, binding.row_version)
          IS DISTINCT FROM (work.round, work.input_revision, NEW.source_revision, NEW.control_version, NEW.binding_version) THEN
        RAISE EXCEPTION 'blocked or stale dispatch' USING ERRCODE = '23514';
    END IF;
    IF TG_TABLE_NAME = 'task_attempts' THEN
        IF TG_OP='INSERT' THEN
            NEW.deadline_at := least(clock_timestamp()+interval '1 hour',
                (SELECT work.dispatched_at+make_interval(mins=>(policy->>'minutes')::int)
                 FROM analysis_policies WHERE workspace_id=NEW.workspace_id AND work.stage<>'synthetic_pm'));
            NEW.lease_seconds := 120;
            NEW.lease_until := least(NEW.lease_until, NEW.deadline_at,clock_timestamp()+make_interval(secs=>NEW.lease_seconds));
        END IF;
        IF NEW.lease_until <= clock_timestamp() OR NOT isfinite(NEW.lease_until)
           OR (TG_OP = 'UPDATE' AND OLD.lease_until <= clock_timestamp()) THEN
            RAISE EXCEPTION 'expired task lease' USING ERRCODE = '23514';
        END IF;
        IF TG_OP = 'INSERT' AND (NEW.phase <> 'claimed' OR NEW.execution_ref IS NOT NULL OR
           NEW.attempt <> (SELECT coalesce(max(attempt),0)+1 FROM task_attempts
              WHERE (organization_id, workspace_id, task_id) = (NEW.organization_id, NEW.workspace_id, NEW.task_id))) THEN
            RAISE EXCEPTION 'invalid claim' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
EXCEPTION WHEN no_data_found THEN
    RAISE EXCEPTION 'missing scoped dispatch parent' USING ERRCODE = '23503';
END
$$;
CREATE TRIGGER dispatch BEFORE INSERT ON tasks FOR EACH ROW EXECUTE FUNCTION guard_dispatch();
CREATE TRIGGER claim BEFORE INSERT ON task_attempts FOR EACH ROW EXECUTE FUNCTION guard_dispatch();
CREATE TRIGGER dispatch BEFORE UPDATE ON task_attempts FOR EACH ROW
    WHEN (NEW.phase IN ('claimed','sent_unknown','running','committed_unacked'))
    EXECUTE FUNCTION guard_dispatch();

-- An expired lease is not evidence of release. Only recorded receipts for
-- this attempt can unlock retry. A lost ACK may only replay the same result.
CREATE FUNCTION guard_attempt() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $$
DECLARE
    evidence record;
BEGIN
    IF NOT (CASE OLD.phase
        WHEN 'claimed' THEN NEW.phase IN ('claimed','sent_unknown','running','stopping','not_sent')
        WHEN 'sent_unknown' THEN NEW.phase IN ('running','stopping','not_sent')
        WHEN 'running' THEN NEW.phase IN ('running','stopping','committed_unacked')
        WHEN 'stopping' THEN NEW.phase = 'released'
        WHEN 'committed_unacked' THEN NEW.phase = 'completed' AND NEW.receipt_id = OLD.receipt_id
        ELSE false END)
       OR (NEW.phase <> 'running' OR OLD.execution_ref IS NOT NULL) AND
          (NEW.execution_ref, NEW.started_at) IS DISTINCT FROM (OLD.execution_ref, OLD.started_at)
       OR (NEW.lease_until <> OLD.lease_until AND NEW.phase NOT IN ('claimed','running')) THEN
        RAISE EXCEPTION 'invalid attempt transition' USING ERRCODE = '23514';
    END IF;
    IF NEW.phase = 'released' AND NOT EXISTS (
        SELECT FROM operation_receipts c
        JOIN operation_receipts s ON s.id=NEW.stop_receipt_id AND s.external_ref=c.result->>'stopRef'
        JOIN operation_receipts r ON r.id=NEW.release_receipt_id AND r.external_ref=c.result->>'releaseRef'
        WHERE (c.organization_id,c.workspace_id)=(NEW.organization_id,NEW.workspace_id)
          AND (s.organization_id,s.workspace_id)=(NEW.organization_id,NEW.workspace_id)
          AND (r.organization_id,r.workspace_id)=(NEW.organization_id,NEW.workspace_id)
          AND c.id=NEW.reconciliation_id AND c.result->>'status' IN ('failed','cancelled')
          AND c.result->>'proofRef' ~ '[^[:space:]]' AND s.external_ref<>r.external_ref
          AND s.external_ref ~ '[^[:space:]]' AND r.external_ref ~ '[^[:space:]]'
          AND c.actor_ref='worker' AND s.actor_ref='worker' AND r.actor_ref='worker'
          AND c.checked_at IS NOT NULL AND s.checked_at IS NOT NULL AND r.checked_at IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'unverified release' USING ERRCODE = '23514';
    END IF;
    FOR evidence IN SELECT * FROM (VALUES
        (NEW.receipt_id, 'result'), (NEW.reconciliation_id, 'reconcile'),
        (NEW.stop_receipt_id, 'stop'), (NEW.release_receipt_id, 'release')
    ) AS required(id, action) WHERE id IS NOT NULL LOOP
        IF NOT EXISTS (SELECT FROM operation_receipts r
            WHERE (r.organization_id, r.workspace_id, r.id) = (NEW.organization_id, NEW.workspace_id, evidence.id)
              AND r.state = 'recorded' AND r.action = evidence.action AND r.target_ref = NEW.id::text) THEN
            RAISE EXCEPTION 'missing attempt evidence' USING ERRCODE = '23514';
        END IF;
    END LOOP;
    RETURN NEW;
END
$$;
CREATE TRIGGER evidence BEFORE UPDATE ON task_attempts FOR EACH ROW EXECUTE FUNCTION guard_attempt();

CREATE FUNCTION guard_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state IN ('recorded','failed') OR (OLD.result IS NOT NULL AND NEW.result IS DISTINCT FROM OLD.result)
       OR (OLD.state = 'reconciling' AND NEW.state NOT IN ('reconciling','recorded','failed')) THEN
        RAISE EXCEPTION 'invalid receipt change' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER guard BEFORE UPDATE ON operation_receipts FOR EACH ROW EXECUTE FUNCTION guard_receipt();

GRANT SELECT, INSERT ON source_bindings, source_refs, tickets, tasks, task_attempts TO airedale_app;
-- FOR SHARE requires UPDATE on a column. bump_version rejects any change
-- to created_at. Only the provisioner controls endpoint data and approval.
GRANT SELECT, UPDATE (created_at) ON notification_endpoints TO airedale_app;
GRANT SELECT, INSERT, UPDATE (enabled) ON subscriptions TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state, attempts, next_attempt_at) ON notifications TO airedale_app;
GRANT SELECT, INSERT, UPDATE (output, plan_id, proofs, state) ON engineering_steps TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state, mr_ref) ON repair_deliveries TO airedale_app;
GRANT SELECT, INSERT ON repair_stops, repair_verifications, repair_invitations TO airedale_app;
GRANT UPDATE (write_blocked) ON tasks TO airedale_app;
GRANT SELECT, INSERT, UPDATE (enabled, binding_state, parent_ref, subproject_ref, sync_state,
    last_success_at, catalog, dispatch_allowed, connection_version) ON providers TO airedale_app;
GRANT SELECT, INSERT, UPDATE (revision, policy) ON analysis_policies TO airedale_app;
GRANT SELECT, INSERT, UPDATE (revision, draft, active_version, active) ON agent_rules TO airedale_app;
GRANT SELECT, INSERT, UPDATE (definition_id, policy_version, input_revision, control_version, source_revision)
    ON agent_choices TO airedale_app;
GRANT SELECT, INSERT, UPDATE (currency, max_tokens, max_cost, revision) ON agent_budgets TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state, tokens, cost) ON agent_charges TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state, reviewer_id, receipt_id, reason, decided_at) ON repair_plans TO airedale_app;
GRANT SELECT, INSERT ON agent_trials, pm_results, pm_publications TO airedale_app;
GRANT SELECT, INSERT, UPDATE (created_at) ON agent_definitions TO airedale_app;
GRANT SELECT, INSERT, UPDATE (state, code_digest, credential_digest, last_seen_at) ON agent_instances TO airedale_app;
GRANT SELECT, INSERT, DELETE ON auth_agent_index TO airedale_app;
GRANT EXECUTE ON FUNCTION auth_agent_instance(text) TO airedale_app;
GRANT UPDATE (enabled,config,deleted_at) ON source_bindings TO airedale_app;
GRANT SELECT, INSERT, UPDATE (active_version_id, draft_revision, definition) ON workflows TO airedale_app;
GRANT SELECT, INSERT ON workflow_versions, stage_visits, item_dependencies, item_repositories TO airedale_app;
GRANT SELECT, INSERT, UPDATE (workflow_version_id, current_visit_id, input_revision, control_version,
    write_blocked, title, priority, processor, assignee_id, state, waiting_reason, manual_detail) ON work_items TO airedale_app;
GRANT UPDATE (workflow_version_id, source_revision, input_revision, round, control, control_version, write_blocked,
              progress, summary, classification, severity, due_at, manual_delivery) ON tickets TO airedale_app;
GRANT UPDATE (lease_until, execution_ref, started_at, phase, receipt_id, reconciliation_id,
              stop_receipt_id, release_receipt_id) ON task_attempts TO airedale_app;
GRANT UPDATE (state, external_ref, result, checked_at) ON operation_receipts TO airedale_app;

REVOKE EXECUTE ON ALL FUNCTIONS IN SCHEMA public FROM PUBLIC;
GRANT EXECUTE ON FUNCTION scope_id(text), is_team_member(), auth_organizations(), auth_workspaces(), public_entry(uuid) TO airedale_app;
GRANT SELECT, INSERT (id, organization_id, workspace_id, digest, expires_at), UPDATE (report_id)
    ON public_sessions TO airedale_app;
GRANT SELECT, INSERT ON
    organizations,
    users,
    identities,
    credentials,
    identity_receipts,
    public_entry_index,
    auth_org_index,
    auth_member_index,
    auth_workspace_index,
    auth_assignment_index,
    organization_members,
    templates,
    workspaces,
    workspace_members,
    member_roles,
    api_tokens,
    retention_defaults,
    retention_rules,
    objects,
    operation_receipts,
    outbox_events,
    audit_logs,
    system_audit,
    reports,
    messages,
    message_drafts,
    uploads,
    attachments,
    read_positions,
    handoff_notes,
    report_events,
    report_acceptances,
    report_holds,
    rate_limits
TO airedale_app;
GRANT UPDATE (revoked_at, last_used_at) ON credentials TO airedale_app;
GRANT UPDATE ON
    organizations,
    users,
    identities,
    organization_members,
    workspace_members,
    api_tokens,
    retention_defaults,
    retention_rules,
    messages,
    message_drafts,
    attachments,
    read_positions,
    report_holds,
    rate_limits
TO airedale_app;
GRANT UPDATE (name, state, next_number, public_reporting, auto_triage, default_product_id,
              confirmation_policy, time_zone) ON workspaces TO airedale_app;
GRANT UPDATE (reporter_name, reporter_token_hash, issue_type, priority, labels, environment_name,
              environment_version, page_url, category, status, shared, assignee_id, takeover,
              confirmation_started_at, reminded_days, auto_close_blocked,
              revision, latest_activity_at, completed_at, deleted_at) ON reports TO airedale_app;
GRANT UPDATE (claimed_at) ON uploads TO airedale_app;
GRANT DELETE ON member_roles, rate_limits TO airedale_app;
GRANT UPDATE (state, expires_at, deleted_at) ON objects TO airedale_app;
GRANT UPDATE (available_at, attempts, lease_until, lease_token, delivered_at) ON outbox_events TO airedale_app;

-- S5. Only the isolated fixture operator provisions synthetic endpoints,
-- session grants and review evidence. No endpoint URL or executable is stored.
CREATE TABLE dispatch_sources (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    binding_version bigint NOT NULL CHECK (binding_version > 0),
    enabled boolean NOT NULL DEFAULT false,
    adapter jsonb NOT NULL,
    definition jsonb NOT NULL,
    instance jsonb NOT NULL,
    permissions jsonb NOT NULL DEFAULT '{}',
    -- Supplied by the trusted instance observer. Reading a board never refreshes a sample.
    health_observed_at timestamptz,
    health_expires_at timestamptz,
    CHECK (health_expires_at IS NULL OR (health_observed_at IS NOT NULL AND health_expires_at > health_observed_at)),
    CHECK ((adapter->>'channel' IN ('corgi','a2a_1.0') AND adapter->>'handshake'='push'
        OR adapter->>'channel' IN ('mcp','bridge') AND adapter->>'handshake'='pull') IS TRUE),
    CHECK ((instance->>'capacity')::bigint>0 AND instance?'capacity'),
    CHECK (instance?'instanceId' AND definition?'definitionId'),
    PRIMARY KEY (organization_id, workspace_id, id),
    FOREIGN KEY (organization_id, workspace_id) REFERENCES workspaces (organization_id,id)
);
CREATE UNIQUE INDEX dispatch_source_instance ON dispatch_sources (organization_id,workspace_id,(instance->>'instanceId'));
CREATE TABLE dispatch_settings (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    settings jsonb NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (organization_id,workspace_id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces (organization_id,id)
);
ALTER TABLE workflow_versions ADD COLUMN dispatch jsonb NOT NULL DEFAULT '{}';
CREATE TABLE dispatch_previews (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    actor uuid NOT NULL,
    etag text NOT NULL,
    change jsonb NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces (organization_id,id)
);
CREATE TABLE dispatch_skills (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    draft jsonb NOT NULL,
    review text NOT NULL DEFAULT 'pending' CHECK (review IN ('pending','approved','rejected','revoked')),
    enabled boolean NOT NULL DEFAULT false CHECK (NOT enabled OR review='approved'),
    evidence_id uuid,
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces (organization_id,id),
    CHECK (review NOT IN ('approved','rejected') OR evidence_id IS NOT NULL)
);
CREATE UNIQUE INDEX dispatch_skill_version ON dispatch_skills
    (organization_id,workspace_id,(draft->>'skillKey'),(draft->>'version'));
CREATE TABLE dispatch_reviews (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    skill_id uuid NOT NULL,
    source_verified boolean NOT NULL,
    security_passed boolean NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,skill_id) REFERENCES dispatch_skills
);
CREATE TABLE dispatch_runs (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    instance_id uuid NOT NULL,
    context jsonb NOT NULL,
    reservation jsonb NOT NULL,
    acceptance jsonb,
    seconds bigint NOT NULL CHECK (seconds>0),
    tokens bigint NOT NULL CHECK (tokens>0),
    cost bigint NOT NULL CHECK (cost>=0),
    released_at timestamptz,
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,work_item_id) REFERENCES work_items,
    monitor jsonb NOT NULL,
    CHECK ((monitor->>'State' IN ('reserved','sent_unknown','running','warning','probing','verifying','stopping','pending','released')
        AND (monitor->>'State'='released')=(released_at IS NOT NULL AND acceptance IS NOT NULL)
        AND (acceptance IS NULL OR (acceptance->>'state'='sent_unknown' AND monitor->>'State'='sent_unknown')
             OR (acceptance->>'state'='accepted' AND monitor->>'Lease'<>''
                 AND monitor#>>'{Clock,deadlineAt}' IS NOT NULL AND acceptance ?& ARRAY['externalWorkId','acceptanceVersion']
                 AND acceptance->'key'=reservation->'key' AND acceptance->'instanceId'=reservation->'instanceId'))) IS TRUE),
    CHECK (released_at IS NULL OR acceptance IS NULL OR
        (acceptance->>'state'='accepted' AND monitor->>'State'='released' AND monitor#>>'{Stop,state}'='stopped') IS TRUE),
    CHECK ((reservation->>'runId'=id::text AND reservation->>'instanceId'=instance_id::text
        AND reservation?'attemptId' AND reservation?'reservationId'
        AND context#>>'{current,workItemId}'=work_item_id::text) IS TRUE),
    CHECK (acceptance IS NULL OR (acceptance->>'state' IN ('sent_unknown','accepted')
        AND acceptance->>'attemptId'=reservation->>'attemptId'
        AND acceptance->>'reservationId'=reservation->>'reservationId'))
);
-- Synthetic operator evidence is independent of adapter HTTP submissions.
CREATE TABLE dispatch_evidence (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    run_id uuid NOT NULL,
    reservation jsonb NOT NULL,
    acceptance jsonb NOT NULL,
    signal jsonb NOT NULL,
    facts jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,run_id) REFERENCES dispatch_runs,
    CHECK (signal->>'kind'<>'cleanup' OR (
        signal ?& ARRAY['stopReceiptId','releaseReceiptId','reconciliationId','queryId']
        AND signal->>'stopReceiptId'<>signal->>'releaseReceiptId'
        AND signal->>'reconciliationId' NOT IN (signal->>'stopReceiptId',signal->>'releaseReceiptId')))
);
CREATE UNIQUE INDEX dispatch_proof_stop ON dispatch_evidence (organization_id,workspace_id,(signal->>'stopReceiptId'));
CREATE UNIQUE INDEX dispatch_proof_release ON dispatch_evidence (organization_id,workspace_id,(signal->>'releaseReceiptId'));
CREATE UNIQUE INDEX dispatch_proof_reconcile ON dispatch_evidence (organization_id,workspace_id,(signal->>'reconciliationId'));
GRANT SELECT, UPDATE(id) ON dispatch_evidence TO airedale_app;
CREATE UNIQUE INDEX dispatch_attempt ON dispatch_runs (organization_id,workspace_id,(reservation->>'attemptId'));
CREATE UNIQUE INDEX dispatch_reservation ON dispatch_runs (organization_id,workspace_id,(reservation->>'reservationId'));
CREATE UNIQUE INDEX dispatch_active ON dispatch_runs (organization_id,workspace_id,work_item_id) WHERE released_at IS NULL;
CREATE UNIQUE INDEX dispatch_external ON dispatch_runs (organization_id,workspace_id,instance_id,(acceptance->>'externalWorkId'));
ALTER TABLE work_items ADD COLUMN dispatch_parent uuid,
    ADD COLUMN dispatch_approved boolean NOT NULL DEFAULT false,
    ADD CHECK (dispatch_parent IS DISTINCT FROM id),
    ADD FOREIGN KEY (organization_id,workspace_id,ticket_id,dispatch_parent)
        REFERENCES work_items (organization_id,workspace_id,ticket_id,id);

DO $$
DECLARE tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['dispatch_sources','dispatch_settings','dispatch_previews',
        'dispatch_skills','dispatch_reviews','dispatch_runs','dispatch_evidence'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',tbl);
        EXECUTE format('CREATE POLICY tenant ON %I TO airedale_app USING
            (organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'')
            AND scope_id(''user_id'') IS NOT NULL) WITH CHECK (%s)',tbl,
            CASE WHEN tbl IN ('dispatch_sources','dispatch_reviews','dispatch_evidence') THEN 'false'
            ELSE 'organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL' END);
    END LOOP;
END $$;
-- Holds are discharged only by independent proof. Never erase acceptance.
CREATE FUNCTION guard_dispatch_run() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF OLD.released_at IS NOT NULL THEN
        IF NEW.released_at IS DISTINCT FROM OLD.released_at OR NEW.acceptance IS DISTINCT FROM OLD.acceptance
           OR OLD.monitor->>'Intent' IS DISTINCT FROM 'stop'
           OR NEW.monitor->'Events'->-1->>'action' IS DISTINCT FROM 'reassign'
           OR (NEW.monitor->'Events') - (-1) IS DISTINCT FROM OLD.monitor->'Events'
           OR (NEW.monitor-'Revision'-'Events'-'Wait'-'Usage') IS DISTINCT FROM (OLD.monitor-'Revision'-'Events'-'Wait'-'Usage') THEN
            RAISE EXCEPTION 'released attempt is final' USING ERRCODE='23514';
        END IF;
        RETURN NEW;
    END IF;
    IF (NEW.monitor->>'Revision')::bigint < (OLD.monitor->>'Revision')::bigint
       OR (NEW.monitor->>'Sequence')::bigint < (OLD.monitor->>'Sequence')::bigint
       OR (OLD.acceptance IS DISTINCT FROM NEW.acceptance AND OLD.acceptance IS NOT NULL
           AND (OLD.acceptance->>'state'='accepted' OR NEW.acceptance->>'state' IS DISTINCT FROM 'accepted'))
       OR (OLD.acceptance->>'state'='accepted' AND
          (NEW.monitor->'Policy' IS DISTINCT FROM OLD.monitor->'Policy'
           OR NEW.monitor->'Lease' IS DISTINCT FROM OLD.monitor->'Lease'
           OR NEW.monitor->'Adapter' IS DISTINCT FROM OLD.monitor->'Adapter'
           OR NEW.monitor#>'{Clock,startedAt}' IS DISTINCT FROM OLD.monitor#>'{Clock,startedAt}'
           OR NEW.monitor#>'{Clock,deadlineAt}' IS DISTINCT FROM OLD.monitor#>'{Clock,deadlineAt}'))
       OR (NEW.released_at IS NOT NULL AND NEW.acceptance IS NOT NULL AND
           (NEW.monitor#>>'{Stop,runId}' IS DISTINCT FROM OLD.id::text
            OR NEW.monitor#>>'{Stop,attemptId}' IS DISTINCT FROM OLD.reservation->>'attemptId'))
       OR (NEW.released_at IS NOT NULL AND NEW.acceptance IS NOT NULL AND NOT EXISTS (
           SELECT FROM dispatch_evidence e WHERE e.run_id=OLD.id AND e.reservation=OLD.reservation
           AND e.acceptance=OLD.acceptance AND e.signal->>'kind'='cleanup'
           AND e.signal->>'queryId'=OLD.monitor->>'Query'
           AND OLD.monitor->>'Purpose'='cleanup'
           AND e.signal->>'stopReceiptId'=NEW.monitor#>>'{Stop,stopReceiptId}'
           AND e.signal->>'releaseReceiptId'=NEW.monitor#>>'{Stop,releaseReceiptId}'
           AND e.signal->>'reconciliationId'=NEW.monitor#>>'{Stop,reconciliationId}'))
       OR (NEW.released_at IS NOT NULL AND NEW.acceptance IS NULL AND NOT EXISTS (
           SELECT FROM dispatch_sources s WHERE s.id::text=OLD.reservation#>>'{key,connectionId}'
           AND s.binding_version::text=OLD.reservation#>>'{key,bindingVersion}'
           AND s.instance->>'instanceId'=OLD.instance_id::text
           AND s.permissions->'notSentReservationIds' ? (OLD.reservation->>'reservationId'))) THEN
        RAISE EXCEPTION 'invalid synthetic attempt transition' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION guard_dispatch_run() FROM PUBLIC;
CREATE TRIGGER guard BEFORE UPDATE ON dispatch_runs FOR EACH ROW EXECUTE FUNCTION guard_dispatch_run();

GRANT SELECT, UPDATE(id) ON dispatch_sources, dispatch_reviews TO airedale_app;
GRANT SELECT, INSERT ON dispatch_settings, dispatch_previews, dispatch_skills, dispatch_runs TO airedale_app;
GRANT UPDATE(settings,revision) ON dispatch_settings TO airedale_app;
GRANT UPDATE(review,enabled,evidence_id) ON dispatch_skills TO airedale_app;
GRANT UPDATE(acceptance,monitor,released_at) ON dispatch_runs TO airedale_app;

-- The organization lock taken during workspace entry serializes reservations.
-- Only counters cross workspace boundaries.
CREATE TABLE dispatch_budget (
    organization_id uuid PRIMARY KEY REFERENCES organizations(id),
    concurrency bigint NOT NULL DEFAULT 8 CHECK (concurrency>0),
    budget bigint NOT NULL DEFAULT 10000000 CHECK (budget>=0),
    reserved bigint NOT NULL DEFAULT 0 CHECK (reserved>=0),
    spent bigint NOT NULL DEFAULT 0 CHECK (spent>=0)
);
ALTER TABLE dispatch_budget ENABLE ROW LEVEL SECURITY;
ALTER TABLE dispatch_budget FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON dispatch_budget TO airedale_app USING
    (organization_id=scope_id('organization_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id=scope_id('organization_id') AND scope_id('user_id') IS NOT NULL);
GRANT SELECT, INSERT(organization_id), UPDATE(reserved,spent) ON dispatch_budget TO airedale_app;

-- S3 rules remain read-only. A skill may only be activated after review,
-- or permanently revoked. Never change its kind or revive a tombstone.
CREATE POLICY activate ON workflow_resource_versions FOR INSERT TO airedale_app WITH CHECK (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND kind='skill'
    AND EXISTS (SELECT FROM dispatch_skills s WHERE s.id=workflow_resource_versions.id
        AND ((s.enabled AND s.review='approved' AND state='active') OR (s.review='revoked' AND state='revoked'))));
CREATE POLICY revoke ON workflow_resource_versions FOR UPDATE TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND kind='skill' AND state='active')
    WITH CHECK (organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id')
        AND kind='skill' AND state='revoked');
REVOKE UPDATE(id) ON workflow_resource_versions FROM airedale_app;
GRANT INSERT, UPDATE(state) ON workflow_resource_versions TO airedale_app;

-- S7. Immutable local snapshots. Only the synthetic repository operator
-- supplies AGENTS.md at a pinned repository/directory revision.
CREATE TABLE repository_instructions (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    id uuid NOT NULL,
    version text NOT NULL CHECK (length(version) BETWEEN 1 AND 2048),
    directory text NOT NULL DEFAULT '',
    markdown text NOT NULL CHECK (markdown ~ '\S' AND length(markdown)<=65536),
    enabled boolean NOT NULL DEFAULT true,
    PRIMARY KEY (organization_id,workspace_id,id,version),
    FOREIGN KEY (organization_id,workspace_id,repository_id) REFERENCES repositories,
    CHECK ((directory='')=(id=repository_id))
);
CREATE UNIQUE INDEX current_instruction ON repository_instructions
    (organization_id,workspace_id,repository_id,directory) WHERE enabled;
CREATE TABLE context_records (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('preview','rule','budget','proposal','memory','context','handoff')),
    revision bigint NOT NULL CHECK (revision>0),
    run_id uuid,
    body jsonb NOT NULL CHECK (jsonb_typeof(body)='object'),
    PRIMARY KEY (organization_id,workspace_id,id,revision),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces (organization_id,id),
    FOREIGN KEY (organization_id,workspace_id,run_id) REFERENCES dispatch_runs,
    CHECK ((kind IN ('context','handoff','proposal','memory'))=(run_id IS NOT NULL)),
    CHECK (kind<>'rule' OR (body->>'versionId'=id::text AND body->>'state' IN ('pending','active','rejected','revoked')
        AND (body->>'state'='pending' OR body ?& ARRAY['reviewerId','reason'])) IS TRUE)
);
CREATE INDEX context_history ON context_records (organization_id,workspace_id,kind,run_id);
CREATE INDEX context_lineage ON context_records USING gin (body jsonb_path_ops);
ALTER TABLE context_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE context_records FORCE ROW LEVEL SECURITY;
ALTER TABLE repository_instructions ENABLE ROW LEVEL SECURITY;
ALTER TABLE repository_instructions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON context_records TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL);
CREATE POLICY tenant ON repository_instructions TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND scope_id('user_id') IS NOT NULL)
    WITH CHECK (false);
GRANT SELECT, INSERT ON context_records TO airedale_app;
GRANT SELECT, UPDATE(id) ON repository_instructions TO airedale_app;
CREATE POLICY activate_rule ON workflow_resource_versions FOR INSERT TO airedale_app WITH CHECK (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id')
    AND kind='rule' AND state='active' AND EXISTS (
        SELECT FROM context_records r WHERE r.kind='rule' AND r.id=workflow_resource_versions.id
        AND r.body->>'state'='active' AND r.body->>'reviewerId'=scope_id('user_id')::text
        AND NOT EXISTS (SELECT FROM context_records n WHERE n.id=r.id AND n.revision>r.revision)));
CREATE POLICY revoke_rule ON workflow_resource_versions FOR UPDATE TO airedale_app USING (
    organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id') AND kind='rule' AND state='active')
    WITH CHECK (organization_id=scope_id('organization_id') AND workspace_id=scope_id('workspace_id')
        AND kind='rule' AND state='revoked' AND EXISTS (
            SELECT FROM context_records r WHERE r.kind='rule' AND r.id=workflow_resource_versions.id
            AND r.body->>'state'='revoked' AND r.body->>'reviewerId'=scope_id('user_id')::text));

-- S8. Operator-only local capability bindings and immutable platform receipts.
-- No application credential can mint a capability or attest an operation.
CREATE TABLE delivery_bindings (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    requirement_id uuid NOT NULL,
    input_revision text NOT NULL,
    rule_version bigint NOT NULL CHECK (rule_version>0),
    adapter_session uuid NOT NULL,
    settings jsonb NOT NULL CHECK (jsonb_typeof(settings)='object'),
    PRIMARY KEY (organization_id,workspace_id,ticket_id,repository_id),
    FOREIGN KEY (organization_id,workspace_id,ticket_id) REFERENCES tickets,
    FOREIGN KEY (organization_id,workspace_id,repository_id) REFERENCES repositories
);
CREATE TABLE delivery_evidence (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    id uuid NOT NULL,
    report jsonb NOT NULL CHECK ((report->>'adapterReceiptId'=id::text AND report->>'synthetic'='true') IS TRUE),
    PRIMARY KEY (organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,ticket_id) REFERENCES tickets
);
CREATE TABLE delivery_plans (
    organization_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    ticket_id uuid NOT NULL,
    id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision>1),
    body jsonb NOT NULL CHECK ((body->>'planId'=id::text AND body#>>'{ticket,ticketId}'=ticket_id::text
        AND jsonb_array_length(body->'rows')>0) IS TRUE),
    PRIMARY KEY (organization_id,workspace_id,id),
    UNIQUE (organization_id,workspace_id,ticket_id,revision),
    FOREIGN KEY (organization_id,workspace_id,ticket_id) REFERENCES tickets
);
DO $$
DECLARE tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['delivery_bindings','delivery_evidence','delivery_plans'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',tbl);
        EXECUTE format('CREATE POLICY tenant ON %I TO airedale_app USING (
          organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL)
          WITH CHECK (%s)',tbl,CASE WHEN tbl='delivery_plans' THEN
          'organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL'
          ELSE 'false' END);
    END LOOP;
END $$;
GRANT SELECT, UPDATE(id) ON delivery_evidence TO airedale_app;
GRANT SELECT, UPDATE(ticket_id) ON delivery_bindings TO airedale_app;
GRANT SELECT, INSERT, UPDATE(revision,body) ON delivery_plans TO airedale_app;

-- S9. Append-only policy history also pins the merge window at first delivery.
CREATE TABLE notification_preferences (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    id uuid NOT NULL, member_id uuid, policy jsonb,
    revision bigint NOT NULL CHECK (revision>1),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id,workspace_id,id),
    UNIQUE NULLS NOT DISTINCT (organization_id,workspace_id,member_id,revision),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces(organization_id,id),
    FOREIGN KEY (organization_id,workspace_id,member_id) REFERENCES workspace_members(organization_id,workspace_id,id),
    CHECK (policy IS NOT NULL OR member_id IS NOT NULL),
    CHECK (policy IS NULL OR (jsonb_typeof(policy)='object' AND policy->'channels' ? 'in_app') IS TRUE)
);
CREATE TABLE notification_escalations (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    member_id uuid NOT NULL, decision_id uuid NOT NULL,
    level integer NOT NULL CHECK (level>0), escalated_at timestamptz NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,member_id,decision_id,level),
    FOREIGN KEY (organization_id,workspace_id,member_id) REFERENCES workspace_members(organization_id,workspace_id,id),
    FOREIGN KEY (organization_id,workspace_id,decision_id) REFERENCES decisions
);

-- A transport retry may use a new envelope key. Keep only a digest of
-- conflicting input, never the untrusted payload.
CREATE TABLE notification_events (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    source text NOT NULL, event_id uuid NOT NULL, fingerprint bytea NOT NULL,
    quarantined boolean NOT NULL,
    PRIMARY KEY (organization_id,workspace_id,source,event_id,fingerprint),
    FOREIGN KEY (organization_id,workspace_id) REFERENCES workspaces(organization_id,id)
);
CREATE UNIQUE INDEX notification_first ON notification_events
    (organization_id,workspace_id,source,event_id) WHERE NOT quarantined;

-- Work item state is mutable. Capture each boundary in the writing transaction.
CREATE TABLE item_state_events (
    organization_id uuid NOT NULL, workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL, visit_id uuid NOT NULL, state text NOT NULL,
    sequence bigint GENERATED ALWAYS AS IDENTITY, occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (organization_id,workspace_id,work_item_id,sequence),
    FOREIGN KEY (organization_id,workspace_id,work_item_id,visit_id) REFERENCES stage_visits
        (organization_id,workspace_id,work_item_id,id) DEFERRABLE INITIALLY DEFERRED
);
DO $$
DECLARE tbl text; restriction text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['notification_preferences','notification_escalations','notification_events','item_state_events'] LOOP
        restriction := 'organization_id=scope_id(''organization_id'') AND workspace_id=scope_id(''workspace_id'') AND scope_id(''user_id'') IS NOT NULL';
        IF tbl IN ('notification_preferences','notification_escalations') THEN
            restriction := restriction || ' AND
              (member_id IS NULL OR member_id IN (SELECT w.id FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
                WHERE o.user_id=scope_id(''user_id'') AND w.state=''active'' AND o.state=''active''))';
        END IF;
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',tbl);
        EXECUTE format('CREATE POLICY tenant ON %I TO airedale_app USING (%s) WITH CHECK (%s)',tbl,restriction,restriction);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO airedale_app',tbl);
    END LOOP;
END $$;

CREATE POLICY edit_defaults ON notification_preferences AS RESTRICTIVE FOR INSERT TO airedale_app
    WITH CHECK (member_id IS NOT NULL OR EXISTS (
        SELECT FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
        JOIN member_roles m ON m.member_id=w.id
        WHERE o.user_id=scope_id('user_id') AND w.state='active' AND o.state='active'
        AND m.role='workspace_admin'));
CREATE INDEX notification_preferences_history ON notification_preferences(organization_id,workspace_id,created_at);
CREATE INDEX outbox_receipt ON outbox_events(organization_id,workspace_id,receipt_id);

CREATE FUNCTION capture_item_state() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF TG_OP='INSERT' OR (OLD.state,OLD.current_visit_id) IS DISTINCT FROM (NEW.state,NEW.current_visit_id) THEN
        INSERT INTO item_state_events(organization_id,workspace_id,work_item_id,visit_id,state)
            VALUES(NEW.organization_id,NEW.workspace_id,NEW.id,NEW.current_visit_id,NEW.state);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER capture_state AFTER INSERT OR UPDATE ON work_items FOR EACH ROW EXECUTE FUNCTION capture_item_state();

CREATE FUNCTION deduplicate_sdlc() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE eid uuid; fp bytea;
BEGIN
    eid := (NEW.payload->>'eventId')::uuid;
    fp := sha256(convert_to(jsonb_build_array(NEW.topic,NEW.payload)::text,'UTF8'));
    INSERT INTO notification_events VALUES(NEW.organization_id,NEW.workspace_id,'sdlc',eid,fp,false)
        ON CONFLICT DO NOTHING;
    IF FOUND THEN RETURN NEW; END IF;
    INSERT INTO notification_events VALUES(NEW.organization_id,NEW.workspace_id,'sdlc',eid,fp,true)
        ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER sdlc_once BEFORE INSERT ON outbox_events FOR EACH ROW
    WHEN (NEW.payload ? 'eventId' AND NEW.payload ? 'schemaVersion') EXECUTE FUNCTION deduplicate_sdlc();
REVOKE ALL ON FUNCTION capture_item_state(),deduplicate_sdlc() FROM PUBLIC;

-- Keep the revision even when the ordered set is empty.
CREATE TABLE favorite_sets (
    organization_id uuid NOT NULL,
    organization_member_id uuid NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    PRIMARY KEY (organization_id, organization_member_id),
    FOREIGN KEY (organization_id, organization_member_id) REFERENCES organization_members (organization_id, id)
);
CREATE TABLE workspace_favorites (
    organization_id uuid NOT NULL,
    organization_member_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 1000),
    PRIMARY KEY (organization_id, organization_member_id, workspace_id),
    UNIQUE (organization_id, organization_member_id, position),
    FOREIGN KEY (organization_id, organization_member_id) REFERENCES favorite_sets,
    FOREIGN KEY (organization_id, workspace_id, organization_member_id)
        REFERENCES workspace_members (organization_id, workspace_id, member_id)
);
ALTER TABLE favorite_sets ENABLE ROW LEVEL SECURITY;
ALTER TABLE favorite_sets FORCE ROW LEVEL SECURITY;
ALTER TABLE workspace_favorites ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_favorites FORCE ROW LEVEL SECURITY;
CREATE FUNCTION own_favorites(org uuid, member uuid) RETURNS boolean
LANGUAGE sql STABLE SET search_path=pg_catalog,public AS $$
    SELECT org=scope_id('organization_id') AND EXISTS (
        SELECT FROM auth_member_index m JOIN auth_org_index g USING (organization_id)
        JOIN users u ON u.id=m.user_id
        WHERE m.organization_id=org AND m.member_id=member AND m.user_id=scope_id('user_id')
          AND u.kind='human' AND u.disabled_at IS NULL AND g.state='active' AND m.state='active')
$$;
CREATE POLICY owner ON favorite_sets TO airedale_app
    USING (own_favorites(organization_id,organization_member_id))
    WITH CHECK (own_favorites(organization_id,organization_member_id));
CREATE POLICY owner ON workspace_favorites TO airedale_app
    USING (own_favorites(organization_id,organization_member_id) AND EXISTS (
        SELECT FROM auth_assignment_index a JOIN auth_workspace_index w USING (organization_id,workspace_id)
        WHERE a.organization_id=workspace_favorites.organization_id AND a.workspace_id=workspace_favorites.workspace_id
          AND a.member_id=organization_member_id AND w.state='active' AND a.state='active'));
GRANT SELECT, INSERT (organization_id,organization_member_id), UPDATE (revision) ON favorite_sets TO airedale_app;
GRANT SELECT, INSERT, DELETE ON workspace_favorites TO airedale_app;
REVOKE ALL ON FUNCTION own_favorites(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION own_favorites(uuid,uuid) TO airedale_app;

-- Revocation may be performed by another administrator. Only the trigger
-- may remove affected preferences and advance their independent revision.
CREATE POLICY revoke ON workspace_favorites TO airedale_app
    USING (pg_trigger_depth()>0 AND organization_id=scope_id('organization_id'))
    WITH CHECK (false);
CREATE POLICY revoke ON favorite_sets TO airedale_app
    USING (pg_trigger_depth()>0 AND organization_id=scope_id('organization_id'))
    WITH CHECK (pg_trigger_depth()>0 AND organization_id=scope_id('organization_id'));
CREATE FUNCTION revoke_favorites() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE member uuid; ws uuid;
BEGIN
    IF TG_TABLE_NAME='workspace_members' THEN
        member := NEW.member_id; ws := NEW.workspace_id;
    ELSIF TG_TABLE_NAME='organization_members' THEN
        member := NEW.id;
    ELSE
        ws := NEW.id;
    END IF;
    WITH removed AS (
        DELETE FROM workspace_favorites WHERE organization_id=NEW.organization_id
            AND (member IS NULL OR organization_member_id=member)
            AND (ws IS NULL OR workspace_id=ws)
        RETURNING organization_id,organization_member_id
    )
    UPDATE favorite_sets s SET revision=revision+1 FROM removed r
        WHERE (s.organization_id,s.organization_member_id)=(r.organization_id,r.organization_member_id);
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION revoke_favorites() FROM PUBLIC;
CREATE TRIGGER revoke_favorites AFTER UPDATE OF state ON workspace_members FOR EACH ROW
    WHEN (NEW.state <> 'active') EXECUTE FUNCTION revoke_favorites();
CREATE TRIGGER revoke_favorites AFTER UPDATE OF state ON organization_members FOR EACH ROW
    WHEN (NEW.state <> 'active') EXECUTE FUNCTION revoke_favorites();
CREATE TRIGGER revoke_favorites AFTER UPDATE OF state ON workspaces FOR EACH ROW
    WHEN (NEW.state <> 'active') EXECUTE FUNCTION revoke_favorites();

-- Organization directory. No authorization query consumes these memberships.
CREATE TABLE organization_groups (
    id uuid PRIMARY KEY CHECK (id::text ~ '^.{14}7...-[89ab]'),
    organization_id uuid NOT NULL REFERENCES organizations(id),
    name text NOT NULL CHECK (name=btrim(name) AND length(name) BETWEEN 1 AND 128),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    UNIQUE (organization_id,id)
);
CREATE UNIQUE INDEX organization_group_name ON organization_groups (organization_id,lower(name));
CREATE TRIGGER version BEFORE UPDATE ON organization_groups FOR EACH ROW EXECUTE FUNCTION bump_version();
CREATE TABLE organization_group_members (
    organization_id uuid NOT NULL,
    group_id uuid NOT NULL,
    organization_member_id uuid NOT NULL,
    PRIMARY KEY (organization_id,group_id,organization_member_id),
    FOREIGN KEY (organization_id,group_id) REFERENCES organization_groups (organization_id,id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id,organization_member_id) REFERENCES organization_members (organization_id,id)
);
CREATE INDEX organization_group_roster ON organization_group_members (organization_id,organization_member_id,group_id);

ALTER TABLE organization_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_groups FORCE ROW LEVEL SECURITY;
ALTER TABLE organization_group_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_group_members FORCE ROW LEVEL SECURITY;
CREATE POLICY directory_admin ON organization_groups TO airedale_app
    USING (organization_id=scope_id('organization_id') AND EXISTS (
        SELECT FROM auth_member_index m JOIN auth_org_index g USING (organization_id)
        JOIN users u ON u.id=m.user_id WHERE m.organization_id=organization_groups.organization_id
        AND m.role='organization_admin' AND g.state='active' AND u.kind='human'))
    WITH CHECK (organization_id=scope_id('organization_id') AND EXISTS (
        SELECT FROM auth_member_index m JOIN auth_org_index g USING (organization_id)
        JOIN users u ON u.id=m.user_id WHERE m.organization_id=organization_groups.organization_id
        AND m.role='organization_admin' AND g.state='active' AND u.kind='human'));
CREATE POLICY directory_admin ON organization_group_members TO airedale_app
    USING (organization_id=scope_id('organization_id') AND EXISTS (
        SELECT FROM organization_groups g WHERE g.id=group_id))
    WITH CHECK (organization_id=scope_id('organization_id') AND EXISTS (
        SELECT FROM organization_groups g WHERE g.id=group_id) AND EXISTS (
        SELECT FROM organization_members o JOIN users u ON u.id=o.user_id
        WHERE o.id=organization_member_id AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL));
GRANT SELECT, INSERT (id,organization_id,name), UPDATE (name), DELETE ON organization_groups TO airedale_app;
GRANT SELECT, INSERT, DELETE ON organization_group_members TO airedale_app;
