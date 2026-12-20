// Package conversation records PM decisions inside the worker's guarded RLS transaction.
package conversation

import (
	"context"
	"encoding/json"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Service struct{}

var _ analysis.Conversation = Service{}

func id() string { return uuid.Must(uuid.NewV7()).String() }

// R6 Apply already verified the receipt, input snapshot and visible references.
// Project explicitly so the executor cannot supply a delivery or operation ID.
func project(t agent.Task) (analysis.PM, error) {
	var v struct {
		Role, Classification, Summary, Title, Actual, Expected, Impact, Urgency string
		Steps, Missing, Questions                                               []string
		Repositories                                                            []string `json:"suggested_repositories"`
		Evidence                                                                []string `json:"evidence_refs"`
		Action                                                                  string   `json:"next_action"`
		Draft                                                                   string   `json:"reply_draft"`
		Task                                                                    string   `json:"task_ref"`
		Attempt                                                                 string   `json:"attempt_ref"`
	}
	if t.State != "completed" || json.Unmarshal(t.Result, &v) != nil || v.Role != "pm" ||
		v.Task != t.Task || v.Attempt != t.Attempt ||
		v.Questions == nil || v.Evidence == nil || strings.TrimSpace(v.Summary) == "" ||
		(v.Action == "ask") != (len(v.Questions) > 0) || (v.Action == "reply" && strings.TrimSpace(v.Draft) == "") {
		return analysis.PM{}, agent.ErrInvalid
	}
	p := analysis.PM{Classification: v.Classification, Summary: v.Summary, Title: v.Title,
		Actual: v.Actual, Expected: v.Expected, Impact: v.Impact, Urgency: v.Urgency,
		Steps: v.Steps, Missing: v.Missing, Questions: v.Questions, SuggestedRepositories: v.Repositories,
		EvidenceRefs: v.Evidence, NextAction: v.Action}
	if v.Action == "reply" {
		p.ReplyDraft = v.Draft
	}
	return p, nil
}

type review struct {
	mode, visible           string
	comment                 bool
	rounds, limit, perRound int64
	pending                 bool
	previous                []string
}

// RecordPM returns the only publishable text. Use PM.Delivery.OperationID for
// both comment_ref and postMessage in this same transaction.
func (Service) RecordPM(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task) (analysis.PM, *analysis.PublicMessage, error) {
	var zero analysis.PM
	p, err := project(t)
	if err != nil {
		return zero, nil, err
	}
	var x review
	err = tx.QueryRow(ctx, `select p.mode,p.max_rounds,p.questions_per_round,
 'comment'=any(b.allowed_actions) and (b.kind='builtin' or exists(
 select from connection_grants g join connections c on c.id=g.connection_id
 where g.id=b.grant_id and g.revoked_at is null and c.enabled and 'comment'=any(g.actions))),
 concat_ws(E'\n',v.title,v.description,
 case when v.environment_name is not null or v.environment_version is not null then '環境' end,
 case when exists(select from ticket_attachments f join objects o on o.id=f.object_id
 where f.ticket_id=k.id and f.withdrawn_at is null and f.visibility='public' and o.state='available') then '附件' end,
 (select string_agg(m.body,E'\n') from ticket_comments m where m.ticket_id=k.id
 and m.visibility='public' and m.deleted_at is null and m.author_ref=k.reporter_ref
 and not exists(select from analyses a where a.findings#>>'{delivery,operationId}'=m.comment_ref)))
 from tickets k join ticket_versions v on v.ticket_id=k.id and v.revision=k.current_revision
 join source_bindings b on b.id=k.binding_id
 join workflow_runs w on w.ticket_id=k.id and w.version_id=v.id
 join policies p on p.id=w.policy_id
 join work_items j on j.run_id=w.id
 join agent_tasks a on a.work_id=j.id and a.input_version_id=v.id and a.policy_id=p.id
 where k.id=$1 and v.id=$2 and w.id=$3 and p.id=$4 and j.id=$5 and a.id=$6
 and a.state='completed' and a.role='pm' and j.stage='triage' and k.phase='triage'
 and j.state='leased' and j.lease_owner=$8 and j.lease_token=$9 and j.writer_epoch=$7
 and j.lease_until>clock_timestamp()
 and k.control='active' and k.status not in ('closed','cancelled') and k.deleted_at is null and k.closed_at is null
 and w.state in ('pending','running') and p.enabled and b.enabled_at is not null
 and b.writer_epoch=$7 and 'read'=any(b.allowed_actions) and not(b.filters ? '_deleted')
 for update of k`, r.Job.Ticket, r.Job.Version, r.RunID, r.PolicyID, r.Job.ID, t.Task, r.Job.Epoch, r.Job.Owner, r.Job.Token).Scan(&x.mode, &x.limit, &x.perRound, &x.comment, &x.visible)
	if err != nil {
		return zero, nil, err
	}
	if err = x.history(ctx, tx, r.Job.Ticket); err != nil {
		return zero, nil, err
	}
	msg := x.decide(&p)
	_, err = tx.Exec(ctx, `insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route)
 select $1,organization_id,workspace_id,id,$3,$4,$5,$6,0,$7 from workflow_runs where id=$2`, id(), r.RunID, t.Task, p.Classification, p.Summary, p, p.NextAction)
	if err != nil {
		return zero, nil, err
	}
	return p, msg, nil
}

func (x *review) history(ctx context.Context, tx pgx.Tx, ticket string) error {
	return tx.QueryRow(ctx, `with messages as (
 select a.route,a.findings,r.state,e.receipt_id
 from workflow_runs w join analyses a on a.run_id=w.id
 left join operation_receipts r on r.id::text=a.findings#>>'{delivery,operationId}'
 left join workflow_events e on e.run_id=w.id and e.stage='pm.delivered' and e.receipt_id=r.id
 where w.ticket_id=$1 and a.findings ? 'delivery')
 select count(distinct receipt_id) filter(where route='ask'),
 exists(select from messages where receipt_id is null and state is distinct from 'failed'),
 array(select jsonb_array_elements_text(findings->'questions') from messages where receipt_id is not null)
 from messages`, ticket).Scan(&x.rounds, &x.pending, &x.previous)
}

// RecordDelivery accepts only persisted proof. Builtin receipts use the
// operation UUID (comment_ref), external receipts use the source reference.
func (Service) RecordDelivery(ctx context.Context, tx pgx.Tx, ticket string, d analysis.Delivery) error {
	if d.State != "delivered" {
		return nil
	}
	var builtin bool
	if err := tx.QueryRow(ctx, `select b.kind='builtin' from tickets t join source_bindings b on b.id=t.binding_id where t.id=$1 for update of t`, ticket).Scan(&builtin); err != nil {
		return err
	}
	var run, route string
	err := tx.QueryRow(ctx, `select w.id::text,a.route from workflow_runs w join analyses a on a.run_id=w.id
 join operation_receipts r on r.id::text=a.findings#>>'{delivery,operationId}'
 join ticket_comments m on m.ticket_id=w.ticket_id and m.comment_ref=r.id::text
 where w.ticket_id=$1 and r.id=$2 and r.action='postMessage' and r.target_ref=w.ticket_id::text
 and r.result->>'ticketId'=w.ticket_id::text and r.state='recorded' and a.route in ('ask','reply')
 and m.visibility='public' and m.deleted_at is null
 and (case when $3 then m.comment_ref else r.external_ref end)=$4 for share of r`, ticket, d.OperationID, builtin, d.ReceiptRef).Scan(&run, &route)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 select $1,w.organization_id,w.workspace_id,w.id,
 (select coalesce(max(sequence),0)+1 from workflow_events where run_id=w.id),
 'pm.delivered','pm',$3,$4 from workflow_runs w where w.id=$2
 and not exists(select from workflow_events where stage='pm.delivered' and receipt_id=$4)`, id(), run, route, d.OperationID)
	return err
}
