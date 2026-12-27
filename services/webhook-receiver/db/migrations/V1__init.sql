CREATE TABLE routes (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    connection_ref text NOT NULL,
    provider text NOT NULL,
    verify_secret_ref text NOT NULL,
    consumer_ref text NOT NULL,
    enabled boolean NOT NULL
);

CREATE TABLE deliveries (
    id uuid PRIMARY KEY,
    route_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1,
    event_id text NOT NULL,
    digest text NOT NULL,
    envelope jsonb NOT NULL,
    received_at timestamptz NOT NULL,
    available_at timestamptz NOT NULL,
    lease_owner text,
    lease_until timestamptz,
    lease_token bigint NOT NULL DEFAULT 0,
    acked_at timestamptz,
    expires_at timestamptz NOT NULL,
    state text NOT NULL DEFAULT 'pending'
);

CREATE TABLE delivery_receipts (
    id uuid PRIMARY KEY,
    route_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    delivery_id uuid NOT NULL,
    consumer_ref text NOT NULL,
    operation_key text NOT NULL,
    lease_token bigint NOT NULL,
    receipt_id uuid NOT NULL,
    digest text NOT NULL,
    outcome text NOT NULL,
    acknowledged_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

ALTER TABLE routes
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (row_version > 0),
    ADD UNIQUE (connection_ref),
    ADD CHECK (provider IN ('jira','gitlab')),
    ADD CHECK (connection_ref ~ '\S' AND verify_secret_ref ~ '\S' AND consumer_ref ~ '\S');

ALTER TABLE deliveries
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD CHECK (row_version > 0),
    ADD FOREIGN KEY (route_id) REFERENCES routes(id),
    ADD UNIQUE (route_id, id),
    ADD UNIQUE (route_id, event_id),
    ADD CHECK (event_id ~ '\S' AND digest ~ '\S' AND jsonb_typeof(envelope) = 'object'),
    ADD CHECK (expires_at > received_at),
    ADD CHECK (
        (state = 'pending' AND lease_owner IS NULL AND lease_until IS NULL AND lease_token = 0 AND acked_at IS NULL)
        OR (state = 'leased' AND lease_owner IS NOT NULL AND lease_owner ~ '\S'
            AND lease_until IS NOT NULL AND lease_until <= expires_at AND lease_token > 0 AND acked_at IS NULL)
        OR (state = 'acked' AND lease_owner IS NULL AND lease_until IS NULL AND lease_token > 0 AND acked_at IS NOT NULL)
    );
CREATE INDEX deliveries_available ON deliveries(route_id, state, available_at, id);

ALTER TABLE delivery_receipts
    ADD CHECK (id::text ~ '^.{14}7...-[89ab]'),
    ADD UNIQUE (route_id, id),
    ADD UNIQUE (route_id, operation_key),
    ADD FOREIGN KEY (route_id, delivery_id) REFERENCES deliveries(route_id, id),
    ADD CHECK (consumer_ref ~ '\S' AND operation_key ~ '\S' AND digest ~ '\S'),
    ADD CHECK (lease_token > 0 AND outcome = 'acked');
CREATE INDEX delivery_receipts_delivery ON delivery_receipts(route_id, delivery_id);

ALTER TABLE deliveries ENABLE ROW LEVEL SECURITY;
ALTER TABLE deliveries FORCE ROW LEVEL SECURITY;
CREATE POLICY delivery_scope ON deliveries TO receiver_app
    USING (route_id = nullif(current_setting('app.route_id', true), '')::uuid)
    WITH CHECK (route_id = nullif(current_setting('app.route_id', true), '')::uuid);
ALTER TABLE delivery_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY receipt_scope ON delivery_receipts TO receiver_app
    USING (route_id = nullif(current_setting('app.route_id', true), '')::uuid)
    WITH CHECK (route_id = nullif(current_setting('app.route_id', true), '')::uuid);

CREATE FUNCTION bump_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.row_version := OLD.row_version + 1;
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END $$;
CREATE TRIGGER version_routes BEFORE UPDATE ON routes FOR EACH ROW EXECUTE FUNCTION bump_version();
CREATE TRIGGER version_deliveries BEFORE UPDATE ON deliveries FOR EACH ROW EXECUTE FUNCTION bump_version();

-- Only a fresh claim, a reclaim after timeout, or a matching receipt can advance a delivery.
CREATE FUNCTION guard_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    at_time timestamptz := clock_timestamp();
BEGIN
    -- Only erase_delivery runs as owner. The application has no envelope UPDATE grant.
    IF current_user = 'receiver_migrator' AND OLD.state = 'acked'
       AND OLD.expires_at <= at_time AND NEW.envelope = '{}'::jsonb
       AND (to_jsonb(NEW) - 'envelope') = (to_jsonb(OLD) - 'envelope') THEN
        RETURN NEW;
    END IF;
    IF OLD.state = 'acked' OR OLD.expires_at <= at_time THEN
        RAISE EXCEPTION 'lease_lost';
    END IF;
    IF NEW.state = 'leased' AND OLD.available_at <= at_time
       AND (OLD.state = 'pending' OR OLD.lease_until <= at_time)
       AND NEW.lease_token = OLD.lease_token + 1 AND NEW.lease_until > at_time
       AND EXISTS (SELECT FROM routes WHERE id = OLD.route_id AND enabled AND consumer_ref = NEW.lease_owner)
    THEN
        RETURN NEW;
    END IF;
    IF NEW.state = 'acked' AND OLD.state = 'leased' AND OLD.lease_until > at_time
       AND NEW.lease_token = OLD.lease_token AND EXISTS (
           SELECT FROM delivery_receipts WHERE route_id = OLD.route_id AND delivery_id = OLD.id
             AND consumer_ref = OLD.lease_owner AND lease_token = OLD.lease_token
             AND acknowledged_at = NEW.acked_at)
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'lease_lost';
END $$;
CREATE TRIGGER check_delivery BEFORE UPDATE ON deliveries FOR EACH ROW EXECUTE FUNCTION guard_delivery();

-- AFTER INSERT avoids acknowledging a discarded ON CONFLICT DO NOTHING row.
CREATE FUNCTION acknowledge_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE deliveries SET state = 'acked', acked_at = NEW.acknowledged_at,
        lease_owner = NULL, lease_until = NULL
    WHERE route_id = NEW.route_id AND id = NEW.delivery_id
      AND lease_owner = NEW.consumer_ref AND lease_token = NEW.lease_token
      AND EXISTS (SELECT FROM routes WHERE id = NEW.route_id AND enabled AND consumer_ref = NEW.consumer_ref);
    IF NOT FOUND THEN
        RAISE EXCEPTION 'lease_lost';
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER acknowledge AFTER INSERT ON delivery_receipts FOR EACH ROW EXECUTE FUNCTION acknowledge_delivery();

REVOKE ALL ON FUNCTION bump_version(), guard_delivery(), acknowledge_delivery() FROM PUBLIC;
GRANT SELECT ON flyway_schema_history, routes, deliveries, delivery_receipts TO receiver_app;
GRANT INSERT (id, route_id, event_id, digest, envelope, received_at, available_at, expires_at),
      UPDATE (state, lease_owner, lease_until, lease_token, acked_at) ON deliveries TO receiver_app;
GRANT INSERT (id, route_id, delivery_id, consumer_ref, operation_key, lease_token, receipt_id,
              digest, outcome) ON delivery_receipts TO receiver_app;

CREATE TABLE retention_policy (
    route_id uuid PRIMARY KEY REFERENCES routes,
    days integer NOT NULL DEFAULT 7 CHECK (days BETWEEN 1 AND 3650),
    enabled boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL DEFAULT 1
);
CREATE TABLE retention_holds (
    route_id uuid NOT NULL,
    delivery_id uuid NOT NULL,
    PRIMARY KEY (route_id, delivery_id),
    FOREIGN KEY (route_id, delivery_id) REFERENCES deliveries(route_id, id)
);
CREATE TABLE retention_audit (
    seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    route_id uuid NOT NULL REFERENCES routes,
    actor_id uuid NOT NULL,
    action text NOT NULL,
    target uuid NOT NULL,
    at timestamptz NOT NULL DEFAULT clock_timestamp(),
    key_hash bytea,
    request_hash bytea,
    operation_id uuid,
    receipt_id uuid,
    preview_count bigint CHECK (preview_count >= 0),
    CHECK ((key_hash IS NULL AND request_hash IS NULL AND operation_id IS NULL AND receipt_id IS NULL)
        OR (key_hash IS NOT NULL AND request_hash IS NOT NULL AND operation_id IS NOT NULL AND receipt_id IS NOT NULL)),
    UNIQUE (route_id, key_hash)
);
CREATE TABLE retention_previews (
    route_id uuid NOT NULL REFERENCES routes,
    actor_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    snapshot bytea NOT NULL,
    before_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '5 minutes',
    PRIMARY KEY (route_id, token_hash)
);
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['retention_policy','retention_holds','retention_audit','retention_previews']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY route_scope ON %I TO receiver_app, receiver_migrator
            USING (route_id = nullif(current_setting(''app.route_id'', true), '''')::uuid)', t);
    END LOOP;
END $$;
GRANT SELECT, INSERT ON retention_policy, retention_holds, retention_audit, retention_previews TO receiver_app;
GRANT UPDATE (days, enabled, revision) ON retention_policy TO receiver_app;
GRANT DELETE ON retention_holds, retention_previews TO receiver_app;

CREATE POLICY erase_scope ON deliveries TO receiver_migrator
    USING (route_id = nullif(current_setting('app.route_id', true), '')::uuid);
CREATE POLICY erase_receipt ON delivery_receipts FOR SELECT TO receiver_migrator
    USING (route_id = nullif(current_setting('app.route_id', true), '')::uuid);

-- Use the same predicate for previews and the privileged, version-checked write.
CREATE VIEW retention_candidates WITH (security_invoker = true) AS
SELECT d.route_id, d.id, d.row_version, octet_length(d.envelope::text) AS bytes
FROM deliveries d JOIN routes r ON r.id=d.route_id AND r.enabled
LEFT JOIN retention_policy p ON p.route_id=d.route_id
WHERE d.state='acked' AND d.available_at <> 'infinity' AND d.envelope <> '{}'
  AND d.expires_at <= statement_timestamp()
  AND d.received_at + coalesce(p.days,7) * interval '24 hours' <= statement_timestamp()
  AND EXISTS (SELECT FROM delivery_receipts a WHERE a.route_id=d.route_id AND a.delivery_id=d.id
              AND a.lease_token=d.lease_token AND a.acknowledged_at=d.acked_at)
  AND NOT EXISTS (SELECT FROM retention_holds h WHERE h.route_id=d.route_id AND h.delivery_id=d.id)
  AND (SELECT j.envelope->>'action' FROM deliveries j WHERE j.route_id=d.route_id
       AND j.available_at='infinity' AND j.envelope->>'target'=d.id::text
       ORDER BY (j.envelope->>'revision')::bigint DESC LIMIT 1) IS DISTINCT FROM 'quarantine';
GRANT SELECT ON retention_candidates TO receiver_app;

CREATE FUNCTION erase_delivery(target_id uuid, expected_version bigint, actor uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
    scope_id uuid;
BEGIN
    UPDATE deliveries d SET envelope='{}' FROM retention_candidates c
    WHERE d.id=target_id AND d.id=c.id AND d.row_version=expected_version
    RETURNING d.route_id INTO scope_id;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO retention_audit(route_id,actor_id,action,target)
        VALUES(scope_id,actor,'retention.erase',target_id);
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION erase_delivery(uuid,bigint,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION erase_delivery(uuid,bigint,uuid) TO receiver_app;
