package triage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"

	"airedale/internal/intake"
	"airedale/internal/notification"
	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Apply runs after PM has reauthorized routing, locked the report, ticket,
// task and attempt, and recorded the result receipt. Roll back on any error.
func Apply(ctx context.Context, tx pgx.Tx, org, ws, ticket, task, attempt string, raw []byte) error {
	return apply(ctx, tx, org, ws, ticket, task, attempt, raw, nil)
}

// SaveDraft keeps plain advisory text out of the structured decision path.
func SaveDraft(ctx context.Context, tx pgx.Tx, org, ws, ticket, task, attempt, body string) error {
	return apply(ctx, tx, org, ws, ticket, task, attempt, nil, &body)
}

// Manual priority persists across rounds until another classification replaces it.
const current = `SELECT r.revision,t.round>1,
 coalesce(t.severity='S1',false) OR coalesce((
   SELECT payload->>'priority'='P0' FROM report_events
   WHERE report_id=t.id AND kind='ticket.updated' AND payload->>'action'='classify'
   ORDER BY sequence DESC LIMIT 1),false),p.policy,
 a.receipt_id,o.operation_id,
 (SELECT count(*) FROM pm_publications WHERE ticket_id=t.id AND kind='ask')
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id AND r.id=t.id
 JOIN source_bindings b ON b.id=s.binding_id
 JOIN workspaces w ON w.id=t.workspace_id JOIN organizations g ON g.id=t.organization_id
 JOIN tasks k ON k.ticket_id=t.id JOIN task_attempts a ON a.task_id=k.id
 JOIN operation_receipts o ON o.id=a.receipt_id AND o.target_ref=a.id::text AND o.action='result' AND o.state='recorded'
 JOIN analysis_policies p ON (p.organization_id,p.workspace_id)=(t.organization_id,t.workspace_id)
 WHERE (t.organization_id,t.workspace_id,t.id,k.id,a.id)=($1,$2,$3,$4,$5)
 AND w.state='active' AND g.state='active' AND w.auto_triage AND b.enabled AND b.kind='native'
 AND r.deleted_at IS NULL AND NOT r.takeover AND r.status IN ('open','in_progress','reopened')
 AND t.control='active' AND NOT t.write_blocked AND t.source_revision=r.revision::text
 AND NOT k.write_blocked AND k.stage='pm' AND ` + intake.CurrentTask + ` AND k.target='pm:'||t.control_version||':'||p.revision
 AND (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
     =(k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 AND (a.source_revision,a.control_version,a.binding_version)=(k.source_revision,k.control_version,k.binding_version)
 AND a.phase='committed_unacked' AND a.lease_until>clock_timestamp()
 AND p.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'
 AND NOT EXISTS(SELECT FROM source_bindings WHERE kind='native' AND id<>b.id)
 AND o.request_digest=$6
 FOR UPDATE OF r,t,k,a FOR SHARE OF w,g,b,p`

func apply(ctx context.Context, tx pgx.Tx, org, ws, ticket, task, attempt string, raw []byte, draft *string) error {
	var revision int64
	var reassess, critical bool
	var p policy
	var receipt, operation string
	var rounds int
	payload := raw
	if draft != nil {
		payload = []byte(*draft)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	err := tx.QueryRow(ctx, current, org, ws, ticket, task, attempt, digest).Scan(&revision, &reassess, &critical, &p, &receipt, &operation, &rounds)
	if err != nil {
		return err
	}
	r := decide(raw, "report:"+ticket+":"+strconv.FormatInt(revision, 10), p, rounds, reassess, critical)
	if draft != nil && len(*draft) <= 65536 && validText(*draft) && !critical {
		r.Decision, r.Body = "draft", *draft
		r.PM.Summary = "純文字諮詢草稿，請人工確認。"
	}
	progress := map[string]string{
		"ask": "waiting_input", "reply": "waiting_confirmation", "draft": "waiting_review",
		"handoff": "manual", "technical_analysis": "analysis",
	}[r.Decision]
	public := r.Decision == "ask" || r.Decision == "reply"
	if public {
		r.PM.Delivery = map[string]string{"operationId": operation, "receiptRef": receipt, "state": "delivered"}
	}
	// The unique task key also fences retries which do not change the source
	// revision (drafts and technical analyses).
	_, err = tx.Exec(ctx, `INSERT INTO pm_results(organization_id,workspace_id,ticket_id,task_id,attempt_id,decision,result)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, org, ws, ticket, task, attempt, r.Decision, r)
	if err != nil {
		return err
	}
	if r.Decision == "draft" {
		_, err = tx.Exec(ctx, `INSERT INTO message_drafts(organization_id,workspace_id,report_id,id,origin,state,body)
 VALUES($1,$2,$3,$4,'ai_generated','draft',$5)`, org, ws, ticket, task, r.Body)
		if err != nil {
			return err
		}
	}
	if public {
		_, err = tx.Exec(ctx, `INSERT INTO pm_publications(organization_id,workspace_id,ticket_id,task_id,kind,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6)`, org, ws, ticket, task, r.Decision, receipt)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE reports SET revision=revision+1,latest_activity_at=clock_timestamp(),
 status=CASE WHEN $2 THEN 'waiting' ELSE 'in_progress' END,
 confirmation_started_at=CASE WHEN $2 THEN clock_timestamp() END,reminded_days='{}'
 WHERE id=$1 RETURNING revision`, ticket, r.Decision == "reply").Scan(&revision)
		if err != nil {
			return err
		}
	}
	var kind, severity, summary *string
	if c := r.Classification; c != nil {
		kind, severity, summary = &c.Kind, &c.Severity, &r.PM.Summary
	}
	// A human can explicitly confirm the previous AI grade. Equality alone
	// does not establish that the grade is still AI-controlled.
	tag, err := tx.Exec(ctx, `UPDATE tickets t SET progress=$2,source_revision=$3,
 classification=coalesce($4,classification),summary=coalesce($5,summary),
 severity=CASE WHEN EXISTS(SELECT FROM report_events WHERE report_id=t.id AND payload->>'action'='classify')
 THEN severity WHEN severity IS NULL OR severity=(SELECT result#>>'{classification,severity}'
 FROM pm_results WHERE ticket_id=t.id AND task_id<>$8 ORDER BY created_at DESC LIMIT 1)
 THEN coalesce($6,severity) ELSE severity END,
 control=CASE WHEN $7 THEN 'awaiting_human' ELSE control END,write_blocked=$7,
 control_version=control_version+CASE WHEN $7 THEN 1 ELSE 0 END
 WHERE id=$1 AND EXISTS(SELECT FROM task_attempts WHERE id=$9 AND lease_until>clock_timestamp())`,
		ticket, progress, strconv.FormatInt(revision, 10), kind, summary, severity, r.Decision == "handoff", task, attempt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("PM result lease lost")
	}
	if !public {
		return nil
	}
	mid := platform.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO messages(organization_id,workspace_id,report_id,id,author_ref,author_kind,agent,origin,revision,visibility,body,created_at)
 SELECT organization_id,workspace_id,id,$2,'agent:pm','agent','pm','ai_generated',revision,'public',$3,latest_activity_at FROM reports WHERE id=$1`, ticket, mid, r.Body)
	if err != nil {
		return err
	}
	event := func(kind string, message any, payload map[string]string) error {
		_, err := tx.Exec(ctx, `INSERT INTO report_events(organization_id,workspace_id,report_id,id,revision,kind,actor_ref,occurred_at,message_id,payload,snapshot)
 SELECT organization_id,workspace_id,id,$2,$3,$4,'agent:pm',clock_timestamp(),$5,$6,jsonb_build_object(
 'inputRevision',input_revision,'control',control,'progress',progress,'controlVersion',control_version,'round',round,'operationId',$7::text)
 FROM tickets WHERE id=$1`, ticket, platform.NewID(), revision, kind, message, payload, operation)
		return err
	}
	if err = event("comment.created", mid, map[string]string{}); err != nil {
		return err
	}
	if r.Decision == "reply" {
		if err = event("ticket.updated", nil, map[string]string{"action": "request_confirmation", "status": "waiting", "progress": progress, "receiptId": receipt}); err != nil {
			return err
		}
	}
	return notification.Enqueue(ctx, tx, org, ws, ticket, revision, "comment.created")
}
