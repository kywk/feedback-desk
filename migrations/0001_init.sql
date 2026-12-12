-- Airedale D1. Timestamps use ISO-8601 UTC with millisecond precision.

CREATE TABLE projects (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    client_display_name TEXT,
    owner_token_hash TEXT NOT NULL,
    client_token_hash TEXT,
    login_prefill_username TEXT,
    login_prefill_password TEXT,
    public_reporting_enabled INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    chat_version_owner INTEGER NOT NULL DEFAULT 0,
    chat_version_client INTEGER NOT NULL DEFAULT 0,
    report_categories TEXT
);

CREATE TABLE developers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    disabled_at TEXT,
    password_set_by_self INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE client_accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    username TEXT NOT NULL,
    name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    password_set_by_self INTEGER NOT NULL DEFAULT 0,
    disabled_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE reports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    public_id TEXT NOT NULL UNIQUE,
    reporter_token_hash TEXT NOT NULL,
    report_revision INTEGER NOT NULL DEFAULT 1,
    manual_takeover INTEGER NOT NULL DEFAULT 0 CHECK (manual_takeover IN (0, 1)),
    reporter_name TEXT,
    creator_type TEXT NOT NULL DEFAULT 'client',
    creator_developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    page_url TEXT,
    status TEXT NOT NULL DEFAULT 'new',
    completed_at TEXT,
    client_deleted_at TEXT,
    latest_activity_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    owner_last_read_at TEXT,
    client_last_read_at TEXT,
    creator_client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE SET NULL,
    creator_agent TEXT,
    claimed_by_developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    claimed_agent TEXT,
    claimed_at TEXT,
    category TEXT,
    shared_with_client INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    author_type TEXT NOT NULL,
    author_name TEXT,
    body TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    author_client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE SET NULL,
    author_developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    author_agent TEXT,
    is_completion_request INTEGER NOT NULL DEFAULT 0,
    deleted_at TEXT
);

CREATE TABLE attachments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    message_id INTEGER REFERENCES messages(id) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT 'feedback' CHECK (kind = 'feedback'),
    object_key TEXT NOT NULL,
    original_name TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    uploader_client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE SET NULL,
    uploader_developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL
);

CREATE TABLE uploads (
    id TEXT PRIMARY KEY,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    report_id INTEGER REFERENCES reports(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('report', 'public', 'message')),
    object_key TEXT NOT NULL,
    original_name TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE device_codes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_code_hash TEXT NOT NULL UNIQUE,
    user_code TEXT NOT NULL UNIQUE,
    client_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    developer_id INTEGER REFERENCES developers(id) ON DELETE CASCADE,
    last_polled_at INTEGER,
    expires_at INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    requester_ip TEXT,
    token_days INTEGER,
    client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE CASCADE
);

CREATE TABLE rate_limits (
    key TEXT PRIMARY KEY,
    count INTEGER NOT NULL,
    reset_at INTEGER NOT NULL
);

CREATE TABLE report_deletions (
    project_id INTEGER NOT NULL,
    public_id TEXT PRIMARY KEY NOT NULL,
    report_revision INTEGER NOT NULL,
    deleted_at TEXT NOT NULL
);

CREATE TABLE used_upload_nonces (
    nonce TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL
);

CREATE TABLE client_reads (
    client_account_id INTEGER NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    last_read_at TEXT NOT NULL,
    PRIMARY KEY (client_account_id, report_id)
) WITHOUT ROWID;

CREATE TABLE api_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    developer_id INTEGER REFERENCES developers(id) ON DELETE CASCADE,
    client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    -- AI tool the token was made for by `mcp install` ('Claude Code' or 'Codex'); NULL for CLI logins.
    agent TEXT,
    token_hash TEXT NOT NULL UNIQUE,
    last_used_at TEXT,
    expires_at TEXT,
    created_at TEXT NOT NULL,
    mcp_client TEXT,
    CHECK ((developer_id IS NULL) <> (client_account_id IS NULL))
);

CREATE TABLE handoff_notes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    author_name TEXT NOT NULL,
    agent TEXT,
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE report_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('created', 'message', 'draft', 'message_edit', 'status', 'claim', 'release', 'takeover', 'handoff')),
    developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    client_account_id INTEGER REFERENCES client_accounts(id) ON DELETE SET NULL,
    actor_name TEXT NOT NULL,
    agent TEXT,
    detail TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE patrol_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    developer_id INTEGER NOT NULL REFERENCES developers(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    last_used_at TEXT,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE patrol_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    patrol_token_id INTEGER NOT NULL REFERENCES patrol_tokens(id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    project_slug TEXT,
    report_public_id TEXT,
    succeeded INTEGER NOT NULL,
    detail TEXT,
    ip TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE message_drafts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id INTEGER NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
    replaces_message_id INTEGER REFERENCES messages(id) ON DELETE CASCADE,
    author_developer_id INTEGER REFERENCES developers(id) ON DELETE SET NULL,
    author_name TEXT NOT NULL,
    author_agent TEXT,
    body TEXT NOT NULL,
    attachments TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX reports_project_created_idx ON reports (project_id, created_at, id);

CREATE INDEX reports_project_status_activity_idx ON reports (project_id, status, latest_activity_at);

CREATE INDEX reports_creator_type_idx ON reports (creator_type);

CREATE INDEX messages_report_created_idx ON messages (report_id, created_at);

CREATE INDEX attachments_report_idx ON attachments (report_id, kind);

CREATE INDEX uploads_created_idx ON uploads (created_at);

CREATE INDEX rate_limits_reset_idx ON rate_limits (reset_at);

CREATE INDEX uploads_purpose_created_idx ON uploads (purpose, created_at);

CREATE UNIQUE INDEX client_accounts_project_username_idx ON client_accounts (project_id, username);

CREATE INDEX client_accounts_username_idx ON client_accounts (username);

CREATE INDEX client_reads_report_idx ON client_reads (report_id);

CREATE INDEX api_tokens_developer_idx ON api_tokens (developer_id);

CREATE INDEX api_tokens_client_account_idx ON api_tokens (client_account_id);

CREATE INDEX handoff_notes_report_idx ON handoff_notes (report_id, id);

CREATE INDEX report_events_report_idx ON report_events (report_id, id);

CREATE INDEX patrol_tokens_developer_idx ON patrol_tokens (developer_id);

CREATE INDEX patrol_logs_token_idx ON patrol_logs (patrol_token_id, id);

CREATE INDEX message_drafts_report_idx ON message_drafts (report_id, id);

-- Keep the final source revision after cascading deletion of report events.
CREATE TRIGGER reports_record_deletion AFTER DELETE ON reports
BEGIN
    INSERT INTO report_deletions (project_id, public_id, report_revision, deleted_at)
    VALUES (OLD.project_id, OLD.public_id, OLD.report_revision + 1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
END;

CREATE TRIGGER attachments_revision_insert AFTER INSERT ON attachments
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = NEW.report_id;
END;

CREATE TRIGGER attachments_revision_delete AFTER DELETE ON attachments
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = OLD.report_id;
END;

CREATE TRIGGER reports_chat_version_insert AFTER INSERT ON reports
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id = NEW.project_id;
END;

CREATE TRIGGER reports_chat_version_update AFTER UPDATE ON reports
WHEN NEW.updated_at IS NOT OLD.updated_at
    OR NEW.latest_activity_at IS NOT OLD.latest_activity_at
    OR NEW.title IS NOT OLD.title
    OR NEW.status IS NOT OLD.status
    OR NEW.client_deleted_at IS NOT OLD.client_deleted_at
    OR NEW.creator_type IS NOT OLD.creator_type
    OR NEW.project_id IS NOT OLD.project_id
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id IN (NEW.project_id, OLD.project_id);
END;

CREATE TRIGGER reports_chat_version_owner_read AFTER UPDATE OF owner_last_read_at ON reports
WHEN NEW.owner_last_read_at IS NOT OLD.owner_last_read_at
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1 WHERE id = NEW.project_id;
END;

CREATE TRIGGER reports_chat_version_client_read AFTER UPDATE OF client_last_read_at ON reports
WHEN NEW.client_last_read_at IS NOT OLD.client_last_read_at
BEGIN
    UPDATE projects SET chat_version_client = chat_version_client + 1 WHERE id = NEW.project_id;
END;

CREATE TRIGGER reports_chat_version_delete AFTER DELETE ON reports
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id = OLD.project_id;
END;

CREATE TRIGGER messages_chat_version_insert AFTER INSERT ON messages
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id = (SELECT project_id FROM reports WHERE id = NEW.report_id);
END;

CREATE TRIGGER messages_chat_version_delete AFTER DELETE ON messages
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id = (SELECT project_id FROM reports WHERE id = OLD.report_id);
END;

-- Assignment and read markers do not change source input or transfer control.
CREATE TRIGGER reports_revision_update AFTER UPDATE ON reports
WHEN NEW.title IS NOT OLD.title
    OR NEW.description IS NOT OLD.description
    OR NEW.category IS NOT OLD.category
    OR NEW.page_url IS NOT OLD.page_url
    OR NEW.reporter_name IS NOT OLD.reporter_name
    OR NEW.status IS NOT OLD.status
    OR NEW.completed_at IS NOT OLD.completed_at
    OR NEW.client_deleted_at IS NOT OLD.client_deleted_at
    OR NEW.shared_with_client IS NOT OLD.shared_with_client
    OR NEW.creator_type IS NOT OLD.creator_type
    OR NEW.project_id IS NOT OLD.project_id
    OR NEW.manual_takeover IS NOT OLD.manual_takeover
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = NEW.id;
END;

CREATE TRIGGER message_drafts_chat_version_insert AFTER INSERT ON message_drafts
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1 WHERE id = (SELECT project_id FROM reports WHERE id = NEW.report_id);
END;

CREATE TRIGGER message_drafts_chat_version_update AFTER UPDATE ON message_drafts
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1 WHERE id = (SELECT project_id FROM reports WHERE id = NEW.report_id);
END;

CREATE TRIGGER message_drafts_chat_version_delete AFTER DELETE ON message_drafts
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1 WHERE id = (SELECT project_id FROM reports WHERE id = OLD.report_id);
END;

CREATE TRIGGER messages_chat_version_update AFTER UPDATE ON messages
BEGIN
    UPDATE projects SET chat_version_owner = chat_version_owner + 1, chat_version_client = chat_version_client + 1 WHERE id = (SELECT project_id FROM reports WHERE id = NEW.report_id);
END;

CREATE TRIGGER messages_revision_insert AFTER INSERT ON messages
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = NEW.report_id;
END;

CREATE TRIGGER messages_revision_update AFTER UPDATE OF body, deleted_at ON messages
WHEN NEW.body IS NOT OLD.body OR NEW.deleted_at IS NOT OLD.deleted_at
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = NEW.report_id;
END;
