package automation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"airedale/internal/engineering"
	"airedale/internal/gateway"
	"airedale/internal/platform"
	"airedale/internal/review"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

func (j *engineeringJob) accept(ctx context.Context, tx pgx.Tx, r gateway.Receipt) error {
	if r.ExecutionRef == "" {
		if j.execution != "" {
			return ErrFenced
		}
		r.ExecutionRef = j.AttemptID
	}
	if j.execution != "" && j.execution != r.ExecutionRef {
		return ErrFenced
	}
	if err := checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='running',execution_ref=coalesce(execution_ref,$2),
 started_at=coalesce(started_at,clock_timestamp()),lease_until=clock_timestamp()+interval '60 seconds'
 WHERE id=$1 AND phase IN ('sent_unknown','running') AND lease_until>clock_timestamp() RETURNING id`, j.AttemptID, r.ExecutionRef).Scan(nil)); err != nil {
		return err
	}
	result, err := engineering.Validate(j.Input, r.Output)
	if err == nil {
		j.output = r.Output
	}
	pass := err == nil && result.Pass
	if pass && j.stage == "plan" {
		if err = review.Propose(ctx, tx, j.Plan); err != nil {
			return err
		}
	}
	if pass && j.stage == "repair" {
		h, e := j.history(ctx, tx)
		if e != nil {
			return e
		}
		if len(h) != 2 || (j.Preauthorization != nil && result.Decision != "repair_candidate") || !matchesProposal(result, h[0].Output, j.Plan.Risk) {
			return j.finish(ctx, tx, false, r.Tokens, nil)
		}
		// Retain the reservation until the sandbox is reconciled. Persist usage
		// before leaving this transaction; never replay the RD invocation.
		_, err = tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 VALUES($1,$2,$3,$4,'worker','repair','engineering_usage',$5,$6,'recorded',$7,clock_timestamp())`,
			j.scope.OrganizationID, j.scope.WorkspaceID, platform.NewID(), platform.NewID(), j.AttemptID,
			fmt.Sprintf("%x", sha256.Sum256(j.output)), map[string]any{"tokens": r.Tokens})
		if err != nil {
			return err
		}
		return checked(tx.QueryRow(ctx, `UPDATE engineering_steps SET output=$2,state='sandbox'
 WHERE attempt_id=$1 AND state='pending' RETURNING state`, j.AttemptID, j.output).Scan(&j.state))
	}
	return j.finish(ctx, tx, pass, r.Tokens, nil)
}

func matchesProposal(r engineering.Result, original json.RawMessage, risk string) bool {
	var plan proposalOutput
	return json.Unmarshal(original, &plan) == nil && r.Risk == risk &&
		slices.Equal(r.ProposedChanges, plan.Changes) && slices.Equal(r.VerificationPlan, plan.Checks) && slices.Equal(r.AcceptanceCriteria, plan.Criteria)
}

func (j *engineeringJob) finish(ctx context.Context, tx pgx.Tx, pass bool, tokens *int64, proofs []engineeringProof) error {
	state := "failed"
	if pass {
		state = "passed"
	}
	var plan any
	if j.stage == "plan" && pass {
		plan = j.Plan.ID
	}
	if j.state == "sandbox" {
		if err := tx.QueryRow(ctx, `SELECT (result->>'tokens')::bigint FROM operation_receipts WHERE actor_ref='worker'
 AND operation_key='repair' AND action='engineering_usage' AND target_ref=$1 AND state='recorded'`, j.AttemptID).Scan(&tokens); err != nil {
			return err
		}
	}
	if err := routing.Settle(ctx, tx, j.AttemptID, tokens, nil); err != nil {
		return err
	}
	var evidence any
	if proofs != nil {
		evidence = proofs
	}
	if err := checked(tx.QueryRow(ctx, `UPDATE engineering_steps SET state=$2,output=$3,proofs=$4,plan_id=coalesce(plan_id,$5)
 WHERE attempt_id=$1 AND state=$6 RETURNING state`, j.AttemptID, state, j.output, evidence, plan, j.state).Scan(&j.state)); err != nil {
		return err
	}
	receipt := platform.NewID()
	data, err := json.Marshal([]any{state, j.output, proofs})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 VALUES($1,$2,$3,$4,'worker',$5,'result',$6,$7,'recorded',$8,clock_timestamp())`,
		j.scope.OrganizationID, j.scope.WorkspaceID, receipt, platform.NewID(), j.stage, j.AttemptID, fmt.Sprintf("%x", sha256.Sum256(data)), map[string]string{"status": state})
	if err != nil {
		return err
	}
	if err = checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='committed_unacked',receipt_id=$2
 WHERE id=$1 AND phase='running' AND lease_until>clock_timestamp() RETURNING id`, j.AttemptID, receipt).Scan(nil)); err != nil {
		return err
	}
	if !pass || j.stage == "qa" {
		_, err = tx.Exec(ctx, "UPDATE tickets SET progress='manual' WHERE id=$1", j.ticket)
	}
	return err
}
