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
