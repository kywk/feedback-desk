-- Use the synthetic TestSynthetic member. Only the provisioner can seed an
-- approved endpoint. Exercise the actual application grants and RLS below.
BEGIN;
SELECT r.organization_id AS org, r.workspace_id AS ws, r.id AS report, m.id AS member
FROM reports r JOIN workspace_members m USING (organization_id, workspace_id)
JOIN organizations o ON o.id = r.organization_id
WHERE o.slug = 'a' AND r.display_key = 'A-1' \gset
INSERT INTO notification_endpoints(organization_id,workspace_id,id,member_id,url,secret_ref,approved,verified)
VALUES (:'org', :'ws', '00000000-0000-7000-8000-000000000001', :'member', 'https://example.invalid', 'fixture', true, true);
SET LOCAL ROLE airedale_app;
SET LOCAL app.organization_id = :'org';
SET LOCAL app.workspace_id = :'ws';
SET LOCAL app.user_id = '00000000-0000-7000-8000-000000000002';
DO $$
DECLARE
    ep notification_endpoints%ROWTYPE;
    sub subscriptions%ROWTYPE;
    r reports%ROWTYPE;
BEGIN
    SELECT * INTO STRICT ep FROM notification_endpoints FOR SHARE;
    SELECT * INTO STRICT r FROM reports WHERE display_key = 'A-1';
    BEGIN
        UPDATE notification_endpoints SET approved = false;
        RAISE EXCEPTION 'app changed endpoint approval';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    BEGIN
        INSERT INTO subscriptions(organization_id, workspace_id, id, member_id, endpoint_id)
        VALUES (ep.organization_id, ep.workspace_id, ep.id, r.id, ep.id);
        RAISE EXCEPTION 'accepted another member endpoint';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    INSERT INTO subscriptions(organization_id, workspace_id, id, member_id, endpoint_id)
    VALUES (ep.organization_id, ep.workspace_id, ep.id, ep.member_id, ep.id) RETURNING * INTO sub;
    BEGIN
        INSERT INTO subscriptions(organization_id, workspace_id, id, member_id, endpoint_id)
        VALUES (ep.organization_id, ep.workspace_id, r.id, ep.member_id, ep.id);
        RAISE EXCEPTION 'duplicate active subscription';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    INSERT INTO notifications(organization_id, workspace_id, id, subscription_id, ticket_id, revision)
    VALUES (sub.organization_id, sub.workspace_id, ep.id, sub.id, r.id, r.revision);
    BEGIN
        INSERT INTO notifications(organization_id, workspace_id, id, subscription_id, ticket_id, revision)
        VALUES (sub.organization_id, sub.workspace_id, r.id, sub.id, r.id, r.revision);
        RAISE EXCEPTION 'duplicate delivery';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    UPDATE notifications SET state = 'quarantined', attempts = attempts + 1 WHERE id = ep.id;
    UPDATE subscriptions SET enabled = false WHERE id = sub.id;
    IF NOT EXISTS (SELECT FROM notifications WHERE row_version = 2 AND state = 'quarantined')
       OR NOT EXISTS (SELECT FROM subscriptions WHERE row_version = 2 AND NOT enabled) THEN
        RAISE EXCEPTION 'missing notification version change';
    END IF;
    PERFORM set_config('app.workspace_id', r.id::text, true);
    IF EXISTS (SELECT FROM notifications) OR EXISTS (SELECT FROM subscriptions)
       OR EXISTS (SELECT FROM notification_endpoints) THEN
        RAISE EXCEPTION 'notification data leaked across workspaces';
    END IF;
    BEGIN
        INSERT INTO notifications(organization_id, workspace_id, id, subscription_id, ticket_id, revision)
        VALUES (sub.organization_id, sub.workspace_id, r.id, sub.id, r.id, r.revision + 1);
        RAISE EXCEPTION 'cross-workspace notification write';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
END
$$;
ROLLBACK;
