package intake

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// The existing PM dispatcher cannot execute S3 skills or rules. Only
// allow the unversioned PM path until autonomous execution is enabled.
const pmVisit = ` EXISTS (SELECT FROM stage_visits fv JOIN workflow_versions fw ON fw.id=fv.workflow_version_id
 CROSS JOIN LATERAL jsonb_array_elements(fw.definition->'nodes') fn
 WHERE fv.id=wi.current_visit_id AND fv.work_item_id=wi.id AND fn->>'nodeId'=fv.node_id
 AND NOT (fw.dispatch ? fv.node_id) AND fn->'ruleVersionIds'='[]' AND (fn#>>'{processor,type}'='human' OR
 (fn#>'{processor,roles}'='["pm"]' AND fn#>'{processor,skillVersionIds}'='[]'))) `

// Ticket-level intake targets only the first item. Filter AFTER choosing it:
// another card must never receive a dispatch intended for a blocked card.
const FirstAgentItem = ` JOIN work_items wi ON
 (wi.organization_id,wi.workspace_id,wi.ticket_id,wi.workflow_version_id)=
 (t.organization_id,t.workspace_id,t.id,t.workflow_version_id)
 AND wi.id=(SELECT first_item.id FROM work_items first_item
 WHERE (first_item.organization_id,first_item.workspace_id,first_item.ticket_id)=(t.organization_id,t.workspace_id,t.id)
 ORDER BY first_item.created_at,first_item.id LIMIT 1)
 AND wi.state='waiting_agent' AND wi.processor='ai' AND NOT wi.write_blocked AND ` + pmVisit

// CurrentTask is correlated with tasks k. The ticket and source checks remain
// mandatory. Reconciliation can still identify a fenced execution for cleanup.
const CurrentTask = ` EXISTS (SELECT FROM work_items wi
 WHERE (wi.organization_id,wi.workspace_id,wi.ticket_id,wi.id,wi.current_visit_id,wi.input_revision,wi.control_version)
 = (k.organization_id,k.workspace_id,k.ticket_id,k.work_item_id,k.visit_id,k.item_input_revision,k.item_control_version)
 AND wi.state IN ('waiting_agent','agent_running') AND NOT wi.write_blocked AND ` + pmVisit + `) `

// LockItem runs after locking the ticket but before locking the task. Do not
// require a current visit here, since a stale attempt still needs a stop.
const LockItem = `SELECT wi.id FROM work_items wi JOIN tasks k
 ON (wi.organization_id,wi.workspace_id,wi.ticket_id,wi.id)=(k.organization_id,k.workspace_id,k.ticket_id,k.work_item_id)
 WHERE k.id=$1 FOR SHARE OF wi`

// ReenterPM is called under the ticket lock. A new input or an explicit
// control change can supersede a fenced PM. A target change alone cannot.
// An ordinary retry after verified non-delivery keeps its task and attempt count.
func ReenterPM(ctx context.Context, tx pgx.Tx, org, ws, ticket string) error {
	visit := id()
	var item, version, node string
	err := tx.QueryRow(ctx, `SELECT wi.id,wi.workflow_version_id,v.node_id
 FROM tickets t `+FirstAgentItem+`
 JOIN stage_visits v ON v.id=wi.current_visit_id AND v.work_item_id=wi.id
 JOIN tasks k ON k.visit_id=v.id AND k.work_item_id=wi.id AND k.subtask_key='pm'
 WHERE (t.organization_id,t.workspace_id,t.id)=($1,$2,$3)
 AND t.control='active' AND NOT t.write_blocked AND k.write_blocked
 AND (k.item_input_revision,k.item_control_version)=(wi.input_revision,wi.control_version)
 AND (k.round,k.input_revision,k.control_version)<>(t.round,t.input_revision,t.control_version)
 FOR UPDATE OF wi`, org, ws, ticket).Scan(&item, &version, &node)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `UPDATE work_items SET current_visit_id=$4
 WHERE (organization_id,workspace_id,id)=($1,$2,$3) RETURNING id`, org, ws, item, visit).Scan(nil)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT $1,$2,$3,$4,$5,$6,coalesce(max(sequence),0)+1 FROM stage_visits
 WHERE (organization_id,workspace_id,work_item_id,node_id)=($1,$2,$4,$6)`, org, ws, visit, item, version, node)
	return err
}

// SamePMVisit binds each engineering task k to its PM parent pm.
const SamePMVisit = `(k.work_item_id,k.visit_id,k.item_input_revision,k.item_control_version)
 = (pm.work_item_id,pm.visit_id,pm.item_input_revision,pm.item_control_version)`
