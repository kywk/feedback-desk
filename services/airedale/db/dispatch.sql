-- A5. Existing v1 reservations have no Dispatch binding.
ALTER TABLE dispatch_runs ADD COLUMN dispatch_updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD CONSTRAINT dispatch_input_v2 CHECK (NOT (monitor ? 'Dispatch') OR (
        monitor#>>'{Dispatch,Input,attemptId}' = reservation->>'attemptId'
        AND monitor#>>'{Dispatch,Input,inputRevision}' = context#>>'{ticket,inputRevision}'
        AND monitor#>>'{Dispatch,Input,operationId}' = coalesce(nullif(monitor#>>'{Dispatch,Operation}',''),monitor#>>'{Dispatch,ClaimID}')
        AND monitor#>>'{Dispatch,Input,feedbackSetId}' <> ''
        AND (monitor#>>'{Dispatch,Feedback}' = '' OR monitor#>>'{Dispatch,Feedback}' = monitor#>>'{Dispatch,Input,feedbackSetId}')
        AND monitor->>'Lease' <> ''
        AND (acceptance IS NULL OR acceptance->>'state'='sent_unknown' OR (
            monitor->>'Adapter'=monitor#>>'{Dispatch,Session}'
            AND acceptance->'acceptedInput'=monitor#>'{Dispatch,Input}'
            AND acceptance ?& ARRAY['acceptanceReceiptId','evidenceId']))
        AND (monitor->'Result' IS NULL OR monitor->'Result'='null'::jsonb OR (
            monitor#>>'{Result,acceptanceReceiptId}'=acceptance->>'acceptanceReceiptId'
            AND (monitor#>>'{Result,result}' <> 'COMPLETED' OR monitor#>>'{Result,resultVersion,resultId}' <> '')))
    ) IS TRUE);

CREATE FUNCTION guard_dispatch_v2() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF NEW.monitor->'Dispatch' IS DISTINCT FROM OLD.monitor->'Dispatch'
       OR (OLD.monitor ? 'Dispatch' AND NEW.monitor->'Lease' IS DISTINCT FROM OLD.monitor->'Lease') THEN
        RAISE EXCEPTION 'immutable dispatch binding' USING ERRCODE='23514';
    END IF;
    IF OLD.monitor ? 'Dispatch' THEN
        IF NEW.acceptance IS DISTINCT FROM OLD.acceptance AND NEW.acceptance->>'state'='accepted'
           AND NOT EXISTS (SELECT FROM dispatch_evidence e
               WHERE e.organization_id=OLD.organization_id AND e.workspace_id=OLD.workspace_id
               AND e.run_id=OLD.id AND e.reservation=OLD.reservation AND e.acceptance=NEW.acceptance
               AND e.id::text=NEW.acceptance->>'evidenceId'
               AND e.signal=jsonb_build_object('kind','acceptance','leaseId',OLD.monitor->>'Lease')) THEN
            RAISE EXCEPTION 'missing dispatch acceptance evidence' USING ERRCODE='23514';
        END IF;
        IF NEW.monitor->'Result' IS DISTINCT FROM OLD.monitor->'Result'
           AND (OLD.monitor->'Result' <> 'null'::jsonb OR NOT EXISTS (
               SELECT FROM dispatch_evidence e
               WHERE e.organization_id=OLD.organization_id AND e.workspace_id=OLD.workspace_id
               AND e.run_id=OLD.id AND e.reservation=OLD.reservation AND e.acceptance=OLD.acceptance
               AND e.id::text=NEW.monitor#>>'{Result,evidenceId}' AND e.signal=NEW.monitor->'Result')) THEN
            RAISE EXCEPTION 'conflicting dispatch result' USING ERRCODE='23514';
        END IF;
    END IF;
    NEW.dispatch_updated_at := clock_timestamp();
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION guard_dispatch_v2() FROM PUBLIC;
CREATE TRIGGER dispatch_binding BEFORE UPDATE ON dispatch_runs FOR EACH ROW EXECUTE FUNCTION guard_dispatch_v2();

CREATE UNIQUE INDEX dispatch_acceptance_receipt_v2 ON dispatch_runs
    (organization_id,workspace_id,(acceptance->>'acceptanceReceiptId')) WHERE monitor ? 'Dispatch';
CREATE UNIQUE INDEX dispatch_result_receipt_v2 ON dispatch_runs
    (organization_id,workspace_id,(monitor#>>'{Result,receiptId}')) WHERE monitor ? 'Dispatch';
CREATE UNIQUE INDEX dispatch_result_version_v2 ON dispatch_runs
    (organization_id,workspace_id,(monitor#>>'{Result,resultVersion,resultId}'),(monitor#>>'{Result,resultVersion,revision}'))
    WHERE monitor ? 'Dispatch';
