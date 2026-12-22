package analysis

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"collie/internal/agent"
	"collie/internal/queue"

	"github.com/jackc/pgx/v5"
)

func (e Engine) handoff(ctx context.Context, j queue.Job) error {
	return e.Queue.Complete(ctx, j, func(tx pgx.Tx) error {
		r, err := e.run(ctx, tx, j)
		if err != nil {
			return err
		}
		return intent(ctx, tx, r, "handoff", "")
	})
}

func intent(ctx context.Context, tx pgx.Tx, r Run, phase, op string) error {
	_, err := tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 values($1,$2,$3,$4,(select coalesce(max(sequence),0)+1 from workflow_events where run_id=$4),$5,$6,$7,nullif($8,'')::uuid)`,
		id(), r.Scope.OrganizationID, r.Scope.WorkspaceID, r.RunID, r.Job.Stage, r.Scope.UserID.String(), "analysis."+phase, op)
	return err
}

func (e Engine) record(ctx context.Context, tx pgx.Tx, r Run, t agent.Task, etag string) error {
	if r.Job.Stage == "analysis" {
		rd, plan, err := e.Decision.RecordRD(agent.WithRepositoryRoute(ctx, t.Route), tx, r, t)
		if err != nil {
			return err
		}
		phase := "handoff"
		if r.Policy.Mode != "observe" && plan != nil && (rd.Decision == "approval_required" || rd.Decision == "repair_candidate") {
			phase = "approval"
		}
		return intent(ctx, tx, r, phase, "")
	}
	pm, msg, err := e.Conversation.RecordPM(ctx, tx, r, t)
	if err != nil {
		return err
	}
	phase, op := "handoff", ""
	pm.Delivery = nil
	if r.Policy.Mode != "observe" {
		switch pm.NextAction {
		case "technical_analysis":
			if e.Decision != nil && e.SelectRepositories != nil {
				phase = "analysis"
			}
		case "ask", "reply":
			if msg != nil {
				var rounds int64
				var pending bool
				err = tx.QueryRow(ctx, `select count(*) filter(where result->>'analysisAction'='ask' and state='recorded' and external_ref is not null),
 coalesce(bool_or(state in ('accepted','reconciling')),false)
 from operation_receipts where action='postMessage' and target_ref=$1 and result ? 'analysisAction'`, r.Job.Ticket).Scan(&rounds, &pending)
				if err != nil {
					return err
				}
				if pending || pm.NextAction == "ask" && rounds >= r.Policy.MaxRounds {
					break
				}
				if pm.NextAction == "ask" {
					if len(pm.Questions) < 1 || int64(len(pm.Questions)) > r.Policy.QuestionsPerRound {
						break
					}
					phase = "waiting_input"
				} else {
					phase = "acceptance"
				}
				pm.Delivery, err = e.post(ctx, tx, r, pm.NextAction, msg.Body, etag)
				if err != nil {
					return err
				}
				op = pm.Delivery.OperationID
				pm.Delivery.State = map[string]string{"accepted": "pending", "recorded": "delivered"}[pm.Delivery.State]
			}
		case "handoff":
		default:
			return agent.ErrInvalid
		}
	}
	// Persist exactly the delivery created in this transaction.
	_, err = tx.Exec(ctx, `insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route)
 values($1,$2,$3,$4,$5,$6,$7,$8,0,$9)`,
		id(), r.Scope.OrganizationID, r.Scope.WorkspaceID, r.RunID, t.Task, pm.Classification, pm.Summary, pm, pm.NextAction)
	if err != nil {
		return err
	}
	if err = intent(ctx, tx, r, phase, op); err != nil {
		return err
	}
	if phase == "analysis" {
		return schedule(ctx, tx, r, phase)
	}
	return nil
}

func (e Engine) post(ctx context.Context, tx pgx.Tx, r Run, action, body, etag string) (*Delivery, error) {
	if strings.TrimSpace(body) == "" {
		return nil, agent.ErrInvalid
	}
	j, q := r.Job, e.Queue
	var binding, external, version string
	err := tx.QueryRow(ctx, "select binding_id::text,external_id,'v'||row_version from tickets where id=$1", j.Ticket).Scan(&binding, &external, &version)
	if err != nil {
		return nil, err
	}
	b, err := q.Access(ctx, tx, binding, external, "comment")
	if err != nil {
		return nil, err
	}
	op, comment := id(), id()
	d := &Delivery{OperationID: op, State: "accepted"}
	if b.Kind == "builtin" {
		d.State = "recorded"
		d.ReceiptRef = op
	}
	_, err = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result)
 values($1,$2,$3,$4,$5,'postMessage',$6,$7,$8,nullif($9,''),jsonb_build_object('ticketId',$6::text,'commentId',$10::text,'analysisAction',$11::text))`,
		op, q.Org, q.Workspace, q.User, op, j.Ticket, fmt.Sprintf("%x", sha256.Sum256([]byte(body))), d.State, d.ReceiptRef, comment, action)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body)
 values($1,$2,$3,$4,$5,$6,'public','v1',$7)`, comment, q.Org, q.Workspace, j.Ticket, op, q.User, body)
	if err != nil {
		return nil, err
	}
	if b.Kind != "builtin" {
		_, err = tx.Exec(ctx, `insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 values($1,$2,$3,$4,'ticket.comment',jsonb_build_object('operationId',$4::text,'ticketId',$5::text,'commentId',$6::text,'connectionId',$7::text,'writerEpoch',$8::bigint,'sourceRevision',$9::text,'inputRevision',$10::text,'version',$11::text,'actorRef',$12::text,'sourceETag',$13::text),now(),0,0)`,
			id(), q.Org, q.Workspace, op, j.Ticket, comment, binding, j.Epoch, j.Revision, r.InputRevision, version, q.User, etag)
	}
	return d, err
}

// DeliveryHistory counts public receipts across inputs, including delivery
// committed before the worker could append its pm.delivered event.
func DeliveryHistory(ctx context.Context, tx pgx.Tx, ticket string) (rounds int64, pending bool, previous []string, err error) {
	err = tx.QueryRow(ctx, `with messages as (
 select a.route,coalesce(a.findings->'pm',a.findings) as pm,r.state,
 case when r.state='recorded' and (b.kind='builtin' or nullif(r.external_ref,'') is not null)
 and exists(select from ticket_comments c where c.ticket_id=t.id and c.comment_ref=r.id::text and c.visibility='public')
 then r.id end as receipt
 from tickets t join source_bindings b on b.id=t.binding_id
 join workflow_runs w on w.ticket_id=t.id join analyses a on a.run_id=w.id
 left join operation_receipts r on r.id::text=coalesce(a.findings->'pm',a.findings)#>>'{delivery,operationId}'
 and r.action='postMessage' and r.target_ref=t.id::text
 where t.id=$1 and a.route in ('ask','reply') and coalesce(a.findings->'pm',a.findings) ? 'delivery')
 select count(distinct receipt) filter(where route='ask'),
 exists(select from messages where receipt is null and state is distinct from 'failed'),
 array(select distinct jsonb_array_elements_text(case when jsonb_typeof(pm->'questions')='array' then pm->'questions' else '[]'::jsonb end) from messages where route='ask' and receipt is not null)
 from messages`, ticket).Scan(&rounds, &pending, &previous)
	return
}
