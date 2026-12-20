package verification

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

// QAInput returns the stable wire encoding to use for agent.Request.Input
// before Dispatch (also on retry). R6 hashes bytes, while jsonb drops key order.
func QAInput(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil || fields["role"] != "qa" {
		return nil, ErrBlocked
	}
	return json.Marshal(fields)
}

// QAKey binds the recipient and every ordered test, attempt and artifact.
func QAKey(q Subject, runs []Run) string { return "qa:" + digest([]any{q, runs}) }

// R6 keeps the first input on agent_tasks. Only attempt_ref and instruction_revision may change on
// retry. Check the terminal snapshot against the latest attempt, never search
// backwards for a successful result.
const completedQA = `select o.result,o.request_digest,a.ended_at
 from agent_tasks t join work_items w on w.id=t.work_id
 join workflow_runs f on f.id=w.run_id and f.policy_id=t.policy_id
 join tickets x on x.id=f.ticket_id join source_bindings b on b.id=x.binding_id
 join policies p on p.id=t.policy_id
 join environments e on e.id=$5 and e.workspace_id=x.workspace_id
 join connection_grants g on g.id=e.whippet_grant_id and g.workspace_id=e.workspace_id
 join connections c on c.id=g.connection_id and c.organization_id=g.organization_id
 join agent_attempts a on a.task_id=t.id
 join agent_definitions d on d.id=a.definition_id and d.role='qa'
 join instructions i on i.id=d.instruction_id and i.role='qa'
 join operation_receipts o on o.id=a.receipt_id
 where x.id=$4 and f.version_id=t.input_version_id and f.state='running' and f.stopped_at is null and p.enabled
 and e.whippet_grant_id=$6 and e.project_ref=$7 and e.test_plan_ref=$8
 and g.revoked_at is null and g.resource_ref=e.project_ref and g.actions @> array['read','run']::text[]
 and c.enabled and c.kind='whippet' and (c.private_workspace_id is null or c.private_workspace_id=e.workspace_id)
 and t.operation_key=$1 and w.run_id=$2 and t.input_version_id=$3
 and w.stage='verification' and (w.state='completed' or w.state='leased' and w.lease_until>clock_timestamp())
 and b.enabled_at is not null and b.writer_epoch=w.writer_epoch and 'read'=any(b.allowed_actions)
 and t.role='qa' and t.state='completed' and t.cancelled_at is null
 and a.number=(select max(number) from agent_attempts where task_id=t.id)
 and a.ended_at>=a.started_at and a.state='completed' and a.ended_at<=clock_timestamp() and a.lease_token=w.lease_token
 and o.actor_ref='agent' and o.action='agent.dispatch' and o.state='recorded'
 and o.operation_key=a.id::text and o.target_ref=t.id::text and o.external_ref=a.external_ref
 and o.checked_at between a.ended_at and clock_timestamp() and o.request_digest ~ '^[a-f0-9]{64}$'
 and o.result @> jsonb_build_object('Task',t.id,'Attempt',a.id,'ReceiptID',o.id,'Number',a.number,
 'State','completed','Phase','verification','Work',w.id,'WorkLease',w.lease_token,'Lease',a.lease_token,
 'WriterEpoch',b.writer_epoch,'Version',t.input_version_id,'Policy',p.id,'Key',t.operation_key,
 'External',a.external_ref,'Context',a.context_ref,'Tokens',a.tokens,'Cost',a.cost*100000000,'Currency',a.currency,
 'Route',jsonb_build_object('Instance',coalesce(a.instance_id::text,''),'Definition',d.id,'Instruction',i.id,'Provider',d.provider_id))
 and (o.result->>'Until')::timestamptz=a.lease_until
 and o.result->'Required'='["text"]'::jsonb
 and jsonb_typeof(a.output->'evidence_refs')='array' and jsonb_typeof(o.result->'Input'->'evidence_refs')='array'
 and (o.result->>'Deadline')::timestamptz<=t.deadline
 and (a.number>1 or o.result->>'Authorization'=t.authorization_digest)
 and (o.result->'Input')-'attempt_ref'-'instruction_revision'=t.input-'attempt_ref'-'instruction_revision'
 and (a.number>1 or o.result->'Input'=t.input)
 and o.result->'Result'=a.output
 and o.result->'Input' @> jsonb_build_object('schema_version','1.0','role','qa','ticket_ref',x.id,
 'task_ref',t.id,'attempt_ref',a.id,'input_revision',x.current_revision::text,
 'policy_revision',p.version::text,'instruction_revision',i.version::text)
 and a.output-'summary'-'evidence_refs'-'outcome'-'coverage'-'gaps'-'run_refs' =
 (o.result->'Input')-'summary'-'evidence_refs'-'ticket_ref'-'acceptance_criteria'-'deployment_ref'-'run_refs'
 for share of w,t,a,o,b,f,p,x,e,g,c`

type QAReceipt struct {
	Task               agent.Task
	Pin                string
	Ended              time.Time
	Criteria, Coverage []string
	Outcome            string
}

// CompletedQA reads only the latest attempt. Creation and invitation use the
// same snapshot checks, including the input bytes originally hashed by R6.
func CompletedQA(ctx context.Context, tx pgx.Tx, q Subject, runs []Run) (QAReceipt, error) {
	var rec QAReceipt
	var request string
	var t agent.Task
	if len(runs) == 0 {
		return rec, ErrBlocked
	}
	if err := tx.QueryRow(ctx, completedQA, QAKey(q, runs), q.RunID, q.VersionID, q.TicketID,
		q.EnvironmentID, runs[0].GrantID, runs[0].ProjectRef, runs[0].TestPlanRef).Scan(&t, &request, &rec.Ended); err != nil {
		return rec, err
	}
	raw, err := QAInput(t.Input)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != request {
		return rec, ErrBlocked
	}
	var in struct {
		Criteria   []string `json:"acceptance_criteria"`
		Deployment string   `json:"deployment_ref"`
		Refs       []string `json:"run_refs"`
	}
	var out struct {
		Outcome, Summary string
		Coverage, Gaps   []string
		Refs             []string `json:"run_refs"`
		Evidence         []string `json:"evidence_refs"`
	}
	for _, field := range []string{t.Proof, t.External, t.Context, t.Authorization} {
		if strings.TrimSpace(field) == "" {
			return rec, ErrBlocked
		}
	}
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Result, &out) != nil ||
		strings.TrimSpace(out.Summary) == "" || in.Deployment != runs[0].DeploymentDigest ||
		!unique(in.Criteria) || !unique(out.Coverage) || out.Gaps == nil || len(out.Gaps) != 0 || !validResult(out.Outcome) ||
		out.Evidence == nil || len(out.Evidence) > 0 && !unique(out.Evidence) {
		return rec, ErrBlocked
	}
	var refs []string
	for _, r := range runs {
		if r.GrantID != runs[0].GrantID || r.ProjectRef != runs[0].ProjectRef || r.TestPlanRef != runs[0].TestPlanRef ||
			r.DeploymentDigest != in.Deployment || !unique(r.ArtifactRefs) || r.State != "passed" && (r.State != "failed" || out.Outcome == "passed") {
			return rec, ErrBlocked
		}
		refs = append(refs, r.RunRef)
	}
	if !slices.Equal(in.Refs, refs) || !same(out.Refs, refs) {
		return rec, ErrBlocked
	}
	rec.Task, rec.Pin = t, digest([]any{t, request})
	rec.Criteria, rec.Coverage, rec.Outcome = in.Criteria, out.Coverage, out.Outcome
	return rec, nil
}

// VerifyQAProof binds the later evidence row to the original R6 receipt.
// The provider cannot know this row's ID when producing its output.
func VerifyQAProof(ctx context.Context, tx pgx.Tx, q Subject, runs []Run, att Attestation) (QAReceipt, error) {
	rec, err := CompletedQA(ctx, tx, q, runs)
	if err != nil {
		return QAReceipt{}, err
	}
	if rec.Outcome != att.Result || !slices.Equal(rec.Coverage, att.Coverage) {
		return QAReceipt{}, ErrBlocked
	}
	var ok bool
	err = tx.QueryRow(ctx, `select true from evidence where id=$1 and ticket_id=$2 and revision=$3 and kind='qa'
 and visibility='internal' and expires_at>clock_timestamp() and created_at between $4 and $5
 and $5<=clock_timestamp() and source_ref=$6 and digest=$7`,
		att.ProofID, q.TicketID, q.VersionID, rec.Ended, att.ExecutedAt, rec.Task.ReceiptID, rec.Pin).Scan(&ok)
	if err != nil {
		return QAReceipt{}, err
	}
	return rec, nil
}
