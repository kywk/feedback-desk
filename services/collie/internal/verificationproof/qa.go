package verificationproof

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	v "collie/internal/verification"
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

// QAKey is the R6 Request.Key for this exact ordered Whippet round. Dispatch
// with deployment_ref = DeploymentDigest and run_refs = the actual Run IDs.
// Assess never dispatches, retries or synthesizes an agent result.
func QAKey(q v.Subject, runs []v.Run) string { return "qa:" + digest([]any{q, runs}) }

var pinPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func covers(values, required []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !nonempty(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	for _, v := range required {
		if !seen[v] {
			return false
		}
		delete(seen, v)
	}
	return len(required) > 0
}
func exact(values, required []string) bool {
	return len(values) == len(required) && covers(values, required)
}

func runRefs(env environment, runs []v.Run) ([]string, error) {
	var refs, tests, ops []string
	for _, r := range runs {
		if !nonempty(r.OperationID, r.GrantID, r.ProjectRef, r.TestPlanRef, r.TestRef, r.TestVersion, r.AttemptRef, r.RunRef) ||
			r.GrantID != env.grant || r.ProjectRef != env.project || r.TestPlanRef != env.plan ||
			!pinPattern.MatchString(r.DeploymentDigest) || r.DeploymentDigest != runs[0].DeploymentDigest ||
			!slices.Contains([]string{"passed", "failed"}, r.State) || slices.Contains(refs, r.RunRef) || slices.Contains(tests, r.TestRef) || slices.Contains(ops, r.OperationID) {
			return nil, ErrBlocked
		}
		refs = append(refs, r.RunRef)
		tests = append(tests, r.TestRef)
		ops = append(ops, r.OperationID)
	}
	if len(refs) == 0 {
		return nil, ErrBlocked
	}
	return refs, nil
}

// R6 keeps the first input on agent_tasks. Only attempt_ref and instruction_revision may change on
// retry. Check the terminal snapshot against the latest attempt, never search
// backwards for a successful result.
const completedQA = `select o.result,o.request_digest,a.ended_at
 from agent_tasks t join work_items w on w.id=t.work_id
 join workflow_runs f on f.id=w.run_id and f.policy_id=t.policy_id
 join tickets x on x.id=f.ticket_id join source_bindings b on b.id=x.binding_id
 join policies p on p.id=t.policy_id
 join agent_attempts a on a.task_id=t.id
 join agent_definitions d on d.id=a.definition_id and d.role='qa'
 join instructions i on i.id=d.instruction_id and i.role='qa'
 join operation_receipts o on o.id=a.receipt_id
 where t.operation_key=$1 and w.run_id=$2 and t.input_version_id=$3
 and w.stage='verification' and (w.state='completed' or w.state='leased' and w.lease_until>clock_timestamp())
 and b.enabled_at is not null and b.writer_epoch=w.writer_epoch and 'read'=any(b.allowed_actions)
 and t.role='qa' and t.state='completed' and t.cancelled_at is null
 and a.number=(select max(number) from agent_attempts where task_id=t.id)
 and a.state='completed' and a.ended_at<=clock_timestamp() and a.lease_token=w.lease_token
 and o.actor_ref='agent' and o.action='agent.dispatch' and o.state='recorded'
 and o.operation_key=a.id::text and o.target_ref=t.id::text and o.external_ref=a.external_ref
 and o.checked_at between a.ended_at and clock_timestamp() and o.request_digest ~ '^[a-f0-9]{64}$'
 and o.result @> jsonb_build_object('Task',t.id,'Attempt',a.id,'ReceiptID',o.id,'Number',a.number,
 'State','completed','Phase','verification','Work',w.id,'WorkLease',w.lease_token,'Lease',a.lease_token,
 'WriterEpoch',b.writer_epoch,'Version',t.input_version_id,'Policy',p.id,'Key',t.operation_key,
 'External',a.external_ref,'Context',a.context_ref,'Route',jsonb_build_object('Definition',d.id,'Instruction',i.id,'Provider',d.provider_id))
 and (a.number>1 or o.result->>'Authorization'=t.authorization_digest)
 and (o.result->'Input')-'attempt_ref'-'instruction_revision'=t.input-'attempt_ref'-'instruction_revision'
 and (a.number>1 or o.result->'Input'=t.input)
 and o.result->'Result'=a.output
 and o.result->'Input' @> jsonb_build_object('schema_version','1.0','role','qa','ticket_ref',x.id,
 'task_ref',t.id,'attempt_ref',a.id,'input_revision',x.current_revision::text,
 'policy_revision',p.version::text,'instruction_revision',i.version::text)
 and a.output-'summary'-'evidence_refs'-'outcome'-'coverage'-'gaps'-'run_refs' =
 (o.result->'Input')-'summary'-'evidence_refs'-'ticket_ref'-'acceptance_criteria'-'deployment_ref'-'run_refs'
 for share of w,t,a,o,b`

func (s Store) Assess(ctx context.Context, scope platform.Scope, q v.Subject, runs []v.Run) (v.Assessment, error) {
	var out v.Assessment
	err := s.scoped(ctx, scope, q, Access{Runs: runs}, func(tx pgx.Tx, env environment) error {
		refs, err := runRefs(env, runs)
		if err != nil {
			return err
		}

		var t agent.Task
		var ended time.Time
		var requestDigest string
		if err = tx.QueryRow(ctx, completedQA, QAKey(q, runs), q.RunID, q.VersionID).Scan(&t, &requestDigest, &ended); err != nil {
			return err
		}
		raw, err := QAInput(t.Input)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != requestDigest {
			return ErrBlocked
		}
		var in struct {
			Criteria   []string `json:"acceptance_criteria"`
			Deployment string   `json:"deployment_ref"`
			Refs       []string `json:"run_refs"`
		}
		var result struct {
			Outcome, Summary string
			Coverage, Gaps   []string
			Refs             []string `json:"run_refs"`
		}
		if !nonempty(t.Proof, t.External, t.Context, t.Authorization) || json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Result, &result) != nil ||
			!nonempty(result.Summary) || in.Deployment != runs[0].DeploymentDigest || !exact(in.Refs, refs) || !exact(result.Refs, refs) ||
			result.Gaps == nil || len(result.Gaps) != 0 || !slices.Contains([]string{"passed", "failed", "inconclusive"}, result.Outcome) {
			return ErrBlocked
		}
		if result.Outcome == "passed" {
			for _, r := range runs {
				if r.State != "passed" {
					return ErrBlocked
				}
			}
		}
		id, err := record(ctx, tx, scope, q, "qa", t.ReceiptID, q.VersionID, digest([]any{t, requestDigest}), ended.Add(s.ProofTTL))
		if err != nil {
			return err
		}
		criteria, err := s.Check(ctx, tx, scope, q, Access{Runs: runs, Task: t, ProofID: id})
		if err != nil {
			return err
		}
		if !exact(in.Criteria, criteria) || !covers(result.Coverage, criteria) {
			return ErrBlocked
		}
		out = v.Assessment{Evidence: v.Evidence{ProofID: id, Result: result.Outcome, Coverage: result.Coverage}, TaskID: t.Task, ReceiptID: t.ReceiptID, RunRefs: refs, Gaps: result.Gaps}
		return nil
	})
	if err != nil {
		return v.Assessment{}, err
	}
	return out, nil
}
