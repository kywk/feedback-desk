-- Both attempts must identify the authenticated operator. The successful
-- attempt must target the first administrator, and the denial only 'account'.
SELECT count(*) = 2
    AND bool_and(actor_ref = (SELECT 'pg:' || oid::text FROM pg_roles WHERE rolname = 'airedale_qa_ops')
                 AND trace_id <> '')
    AND count(*) FILTER (WHERE outcome = 'denied' AND target_ref = 'account') = 1
    AND count(*) FILTER (WHERE outcome = 'recorded' AND target_ref IN
        (SELECT id::text FROM users WHERE platform_admin)) = 1
FROM system_audit WHERE action = 'bootstrap';
