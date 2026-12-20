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
