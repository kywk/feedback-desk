package review

import (
	"context"
	"encoding/json"

	"collie/internal/agent"
	"collie/internal/repair"
	"github.com/google/uuid"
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
 and t.input_version_id=$5 and t.policy_id=$6 and t.state='completed'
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

func (v Reviewer) record(ctx context.Context, tx pgx.Tx, p repair.Passed, policy Policy, ai *agent.Task, r *repair.Review) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	decision, task, receiptID, reason := "skipped", "", "", policy.SkipReason
	if r != nil {
		decision, task, receiptID, reason = r.Verdict, r.TaskID, ai.ReceiptID, ""
		_, err = tx.Exec(ctx, `insert into reviews(id,organization_id,workspace_id,repair_id,task_id,diff_digest,verdict,findings)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$4,$5,$6::jsonb)`,
			id.String(), p.RepairID, task, r.DiffDigest, decision, r.Findings)
		if err != nil {
			return err
		}
		// R6 carries plain strings without a severity field. Treat all as blocking.
		if decision != "pass" || len(r.Findings) > 0 {
			decision = "manual"
		}
	}
	audit, err := json.Marshal(struct {
		Repair, Attempt, Task, Risk, DiffDigest, ReportDigest, Decision, SkipReason string
		Checks                                                                      []string
	}{p.RepairID, p.Request.AttemptID, task, p.Risk, p.Output.DiffDigest, p.Output.ReportDigest, decision, reason, policy.Checks})
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 select $1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,coalesce(max(sequence),0)+1,
 'review',scope_id('app.user_id')::text,$3,nullif($4,'')::uuid
 from workflow_events where run_id=$2
 having not exists(select from workflow_events where run_id=$2 and stage='review' and reason like $5)
 and ($4<>'' or not exists(select from agent_tasks where work_id=$6 and role='reviewer'))`,
		id.String(), p.RunID, "review/"+p.Request.AttemptID+"/"+string(audit), receiptID, "review/"+p.Request.AttemptID+"/%", v.Job.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return repair.ErrStopped
	}
	if decision == "manual" {
		return ErrManual
	}
	return nil
}
