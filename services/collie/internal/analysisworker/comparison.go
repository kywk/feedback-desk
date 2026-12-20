package analysisworker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/cases"
	"collie/internal/conversation"
	"github.com/jackc/pgx/v5"
)

// comparison is local only. Bind the immutable T22 event to the actual pair
// of versions, and check the T22 digest before consuming the outbox payload.
func (w *Worker) comparison(ctx context.Context, tx pgx.Tx, t agent.Task) (delta, error) {
	var trigger, ticket string
	err := tx.QueryRow(ctx, `select r.trigger_ref,r.ticket_id::text from work_items j join workflow_runs r on r.id=j.run_id
 where j.id=$1 and r.version_id=$2`, t.Work, t.Version).Scan(&trigger, &ticket)
	if err != nil || !strings.HasPrefix(trigger, "compare:") {
		return delta{}, err
	}
	if w.AuthorizeComparison == nil || trigger != "compare:"+t.Version {
		return delta{}, agent.ErrDenied
	}
	var c cases.Comparison
	var reason, old, current string
	var changed bool
	err = tx.QueryRow(ctx, `select o.payload,f.reason,p.input_digest,n.input_digest,
 (p.title,p.description,p.environment_name,p.environment_version) is distinct from (n.title,n.description,n.environment_name,n.environment_version)
 from work_items j join workflow_runs r on r.id=j.run_id
 join workflow_events f on f.run_id=r.id and f.sequence=1 and f.stage='analysis'
 join outbox_events o on o.event_key=r.trigger_ref and o.topic='case.comparison'
 join workflow_runs b on b.ticket_id=r.ticket_id and b.round=r.round-1 and b.id::text=o.payload->>'PreviousRunID'
 join ticket_versions p on p.id=b.version_id
 join ticket_versions n on n.id=r.version_id and n.revision>p.revision
 where j.id=$1 and r.trigger_ref=$2`, t.Work, trigger).Scan(&c, &reason, &old, &current, &changed)
	if err != nil {
		return delta{}, agent.ErrDenied
	}
	raw, err := json.Marshal(c)
	if err != nil || reason != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) || c.TicketID != ticket || c.NewVersionID != t.Version || c.PreviousInput != old || c.NewInput != current || old == current || !w.AuthorizeComparison(ctx, tx, w.engine.Scope, c) {
		return delta{}, agent.ErrDenied
	}
	verified := c.PlanDigest != "" && c.DeploymentDigest != "" && c.EvidenceDigest != "" && len(c.VerificationIDs) > 0 && c.PublicVersion != ""
	return delta{revision: reason, changed: changed, verified: verified, decision: c.Decision}, nil
}

type delta struct {
	revision, decision string
	changed, verified  bool
}

type review struct {
	conversation.Service
	worker *Worker
}

func (x review) RecordPM(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task) (analysis.PM, *analysis.PublicMessage, error) {
	d, err := x.worker.comparison(ctx, tx, t)
	if err != nil {
		return analysis.PM{}, nil, err
	}
	p, msg, err := x.Service.RecordPM(ctx, tx, r, t)
	if err != nil {
		return p, nil, err
	}
	p, msg = d.apply(p, msg)
	return p, msg, nil
}

// A generic reply cannot settle a recurrence after verification. Preserve
// explicit handoffs and questions, and never copy historical content to PM.
func (d delta) apply(p analysis.PM, msg *analysis.PublicMessage) (analysis.PM, *analysis.PublicMessage) {
	if d.revision != "" && p.NextAction == "reply" {
		p.ReplyDraft = ""
		p.NextAction = "handoff"
		if d.verified && (d.decision == "unresolved" || d.decision == "resolved" && !d.changed) {
			p.NextAction = "technical_analysis"
		}
		msg = nil
	}
	return p, msg
}
