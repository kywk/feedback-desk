package review

import (
	"context"

	"collie/internal/agent"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

// R6 Apply authenticates the original bytes. Read its final snapshot only,
// matching the latest attempt and its separately persisted output. JSONB
// cannot reconstruct the original wire bytes for signature verification.
func receipt(ctx context.Context, tx pgx.Tx, p repair.Passed, id, role, stage string) (agent.Task, error) {
	var t agent.Task
	err := tx.QueryRow(ctx, `select r.result
 from agent_tasks t join work_items w on w.id=t.work_id
 join agent_attempts a on a.task_id=t.id join operation_receipts r on r.id=a.receipt_id
 where t.id=$1 and t.role=$2 and w.run_id=$3 and w.stage=$4
 and t.input_version_id=$5 and t.policy_id=$6 and t.state='completed' and t.cancelled_at is null
 and a.number=(select max(number) from agent_attempts where task_id=t.id)
 and a.state='completed' and a.ended_at is not null
 and r.action='agent.dispatch' and r.actor_ref='agent' and r.state='recorded' and r.checked_at is not null
 and r.operation_key=a.id::text and r.target_ref=t.id::text and r.external_ref=a.external_ref
 and r.result->>'ReceiptID'=r.id::text and r.result->>'Attempt'=a.id::text
 and r.result->>'Task'=t.id::text and r.result->>'Work'=w.id::text and r.result->>'Key'=t.operation_key
 and r.result->>'Number'=a.number::text and r.result->>'Lease'=a.lease_token::text
 and r.result->>'External'=a.external_ref and r.result->>'Context'=a.context_ref
 and r.result->'Route'->>'Definition'=a.definition_id::text
 and r.result->'Route'->>'Instance'=coalesce(a.instance_id::text,'')
 and r.result->'Result'=a.output and (r.result->'Input')-'attempt_ref'-'instruction_revision'=t.input-'attempt_ref'-'instruction_revision'
 for share of t,a,r`, id, role, p.RunID, stage, p.VersionID, p.PolicyID).Scan(&t)
	return t, err
}
