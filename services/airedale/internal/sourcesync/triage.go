package sourcesync

import (
	"context"
	"errors"

	"airedale/internal/automation"
	"airedale/internal/intake"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

// Consume only a newly inserted request, in the same transaction. Historical
// requests can never be resurrected by enabling a policy or retrying an ACK.
func enqueue(ctx context.Context, tx pgx.Tx, org, ws, ticket, event string, b source.Binding) error {
	if err := intake.ReenterPM(ctx, tx, org, ws, ticket); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO tasks
 (organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,
 work_item_id,visit_id,subtask_key,item_input_revision,item_control_version)
 SELECT t.organization_id,t.workspace_id,$4,t.id,t.round,t.input_revision,t.source_revision,t.control_version,$5,
 'pm','external:'||t.control_version||':'||p.revision||':'||$6::bigint||':'||$7::bigint,
 wi.id,wi.current_visit_id,'pm',wi.input_revision,wi.control_version
 FROM tickets t JOIN workspaces w ON w.id=t.workspace_id AND w.auto_triage
 JOIN analysis_policies p ON p.workspace_id=w.id
`+intake.FirstAgentItem+` WHERE (t.organization_id,t.workspace_id,t.id)=($1,$2,$3) AND t.control='active' AND NOT t.write_blocked
 AND p.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'
 FOR SHARE OF p,wi ON CONFLICT (organization_id,workspace_id,visit_id,subtask_key) DO NOTHING`, org, ws, ticket, event, b.Version, b.Grant.Version, b.Grant.GrantVersion)
	return err
}

// Re-read on claim, dispatch, polling and result acceptance. A revision
// timestamp alone cannot detect a changed comment or edited description.
func (w worker) readPM(ctx context.Context, tx pgx.Tx, task string) (automation.ExternalReport, error) {
	var binding, external, revision, tid string
	var saved snapshot
	err := tx.QueryRow(ctx, `SELECT r.binding_id,r.external_id,t.source_revision,t.id,r.external_snapshot
 FROM tasks k JOIN tickets t ON t.id=k.ticket_id JOIN source_refs r ON r.id=t.source_ref_id
 JOIN workspaces w ON w.id=t.workspace_id JOIN organizations o ON o.id=w.organization_id
 JOIN source_bindings b ON b.id=r.binding_id JOIN analysis_policies p ON p.workspace_id=w.id
 JOIN connections c ON c.id=b.connection_id JOIN connection_grants g ON g.id=b.grant_id
 WHERE k.id=$1 AND k.stage='pm' AND `+intake.CurrentTask+` AND NOT k.write_blocked AND t.control='active' AND NOT t.write_blocked
 AND NOT r.external_closed AND NOT r.external_deleted AND w.auto_triage AND w.state='active' AND o.state='active'
 AND b.config @> '{"autoTriage":true}' AND p.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 = (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 AND k.target='external:'||t.control_version||':'||p.revision||':'||c.row_version||':'||g.row_version
 FOR SHARE OF r,b,p,c,g,o`, task).Scan(&binding, &external, &revision, &tid, &saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return automation.ExternalReport{}, automation.ErrFenced
	}
	if err != nil {
		return automation.ExternalReport{}, err
	}
	b, err := source.Resolve(ctx, tx, w.org, w.ws, binding)
	if err != nil {
		return automation.ExternalReport{}, automation.ErrFenced
	}
	var i tracker.Issue
	err = w.authorized(ctx, tx, b, func(c tracker.Config) error {
		var e error
		i, e = tracker.Read(ctx, c, external)
		if e != nil {
			return e
		}
		if i.ID != external || i.Closed || i.Revision != revision {
			return automation.ErrFenced
		}
		match, e := tracker.Matches(ctx, c, i, b.Config)
		if e != nil {
			return e
		}
		if !match {
			return tracker.ErrDenied
		}
		return nil
	})
	if err != nil {
		return automation.ExternalReport{}, automation.ErrFenced
	}
	ok, err := MatchesInput(ctx, tx, tid, i, saved.Input)
	if err != nil {
		return automation.ExternalReport{}, err
	}
	if !ok {
		return automation.ExternalReport{}, automation.ErrFenced
	}
	return automation.ExternalReport{Title: i.Title, Description: i.Description, IssueType: i.IssueType}, nil
}

// MatchesInput compares a freshly authorized issue with its stored digest,
// excluding only acknowledged outbound comments, as at intake.
func MatchesInput(ctx context.Context, tx pgx.Tx, tid string, i tracker.Issue, saved string) (bool, error) {
	echo, err := echoes(ctx, tx, tid, i)
	if err != nil {
		return false, err
	}
	return saved != "" && summarize(i, echo).Input == saved, nil
}
