// Package intake creates workflow and ticket records in the caller's scoped
// transaction. Any error must roll back the entire intake.
package intake

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"airedale/internal/flow"
	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

const manual = `{"entryNodeId":"work","nodes":[
 {"nodeId":"work","name":"人工處理","kind":"stage","processor":{"type":"human","role":"developer","approvalRequired":false},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"end","kind":"end"}],
 "edges":[{"from":"work","to":"end","event":"complete","priority":0}]}`

func id() string { return platform.NewID().String() }

// InitWorkspace publishes the built-in manual path once, on workspace creation.
func InitWorkspace(ctx context.Context, tx pgx.Tx, org, ws string) error {
	flow, version, receipt := id(), id(), id()
	_, err := tx.Exec(ctx, `INSERT INTO workflows(organization_id,workspace_id,id,definition)
 VALUES($1,$2,$3,$4)`, org, ws, flow, manual)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 VALUES($1,$2,$3,$3,scope_id('user_id')::text,'initial','publishWorkflowVersion',$4,$5,'recorded',
 jsonb_build_object('workflowVersionId',$6::uuid,'version',1))`, org, ws, receipt, flow, fmt.Sprintf("%x", sha256.Sum256([]byte(manual))), version)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `INSERT INTO workflow_versions
 (organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id)
 SELECT organization_id,workspace_id,$4,id,1,draft_revision,$5,definition,$6 FROM workflows
 WHERE (organization_id,workspace_id,id)=($1,$2,$3) RETURNING id`, org, ws, flow, version, id(), receipt).Scan(nil)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `UPDATE workflows SET active_version_id=$4 WHERE (organization_id,workspace_id,id)=($1,$2,$3) RETURNING id`, org, ws, flow, version).Scan(nil)
	if err != nil {
		return err
	}
	return record(ctx, tx, org, ws, receipt, flow, "publishWorkflowVersion", "workflow.published", map[string]any{
		"workflowId": flow, "draftRevision": 1, "workflowVersionId": version,
	})
}

// Both intake operations use the author and operation ID of the scoped receipt.
// The SDLC event has its own ID, independent of the original ticket event.
func record(ctx context.Context, tx pgx.Tx, org, ws, receipt, target, action, kind string, fields map[string]any) error {
	event := id()
	err := tx.QueryRow(ctx, `INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 SELECT $4,organization_id,workspace_id,actor_ref,$5,$6,operation_id::text,'recorded'
 FROM operation_receipts WHERE (organization_id,workspace_id,id)=($1,$2,$3) RETURNING id`,
		org, ws, receipt, event, action, target).Scan(nil)
	if err != nil {
		return err
	}
	return tx.QueryRow(ctx, `INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 SELECT $4,organization_id,workspace_id,id,$4::uuid::text,$5,
 jsonb_build_object('schemaVersion','1.0','eventId',$4::uuid,'kind',$5::text,'organizationId',organization_id,
 'workspaceId',workspace_id,'occurredAt',clock_timestamp(),'operationId',operation_id,'receiptId',id) || $6::jsonb,
 now(),0,0 FROM operation_receipts WHERE (organization_id,workspace_id,id)=($1,$2,$3) RETURNING id`,
		org, ws, receipt, event, kind, fields).Scan(nil)
}

type Ticket struct {
	ID, SourceRef, Receipt, DisplayKey, Revision string
	Title, Priority                              string
	External, Closed, History                    bool
}

// Create pins the publication before inserting the ticket. Later publications
// never change the node or version of an existing item.
func Create(ctx context.Context, tx pgx.Tx, org, ws string, t Ticket) error {
	var version string
	var definition flow.Definition
	err := tx.QueryRow(ctx, `SELECT v.id,v.definition
 FROM workflows w JOIN workflow_versions v
 ON (v.organization_id,v.workspace_id,v.workflow_id,v.id)=(w.organization_id,w.workspace_id,w.id,w.active_version_id)
 CROSS JOIN LATERAL jsonb_array_elements(v.definition->'nodes') n
 WHERE (w.organization_id,w.workspace_id)=($1,$2) AND n->>'nodeId'=v.definition->>'entryNodeId'
 AND n->>'kind'='stage' FOR SHARE OF w`, org, ws).Scan(&version, &definition)
	if err != nil {
		return err
	}
	entry := definition.Node(definition.EntryNodeID)
	if !t.History && entry.Processor.Type == "ai" {
		enabled, err := flow.AIEnabled(ctx, tx, org, ws, t.SourceRef)
		if err != nil {
			return err
		}
		if !enabled {
			entry = definition.Node(entry.Processor.ManualNodeID)
			if !entry.Human() {
				return fmt.Errorf("missing manual entry")
			}
		}
	}
	node, processor := entry.NodeID, entry.Processor.Type
	progress, state, reason := "received", "waiting_human", "等待人工處理"
	if t.External {
		progress = "manual"
	}
	if t.Closed {
		progress, state, reason = "completed", "completed", ""
	} else if processor == "ai" {
		state, reason = "waiting_agent", "等待代理處理"
	}
	_, err = tx.Exec(ctx, `INSERT INTO tickets(organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,
 display_key,source_revision,input_revision,control,write_blocked,progress)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'i1',CASE WHEN $9 THEN 'paused' ELSE 'active' END,$9,$10)`,
		org, ws, t.ID, version, t.SourceRef, t.Receipt, t.DisplayKey, t.Revision, t.Closed, progress)
	if err != nil || t.History {
		return err
	}
	item, visit := id(), id()
	title := strings.TrimSpace(t.Title)
	if title == "" {
		title = t.DisplayKey
	}
	priority := strings.TrimSpace(t.Priority)
	if priority == "" {
		priority = "P2"
	}
	eligible, err := flow.Eligible(ctx, tx, org, ws, entry)
	if err != nil {
		return err
	}
	if !eligible && !t.Closed {
		state, reason = "paused", "階段資格已失效"
	}
	_, err = tx.Exec(ctx, `INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,
 display_key,title,priority,processor,state,waiting_reason,write_blocked)
 VALUES($1,$2,$3,$4,$5,$6,$7,left($8,300),$9,$10,$11,nullif($12,''),$13)`,
		org, ws, item, t.ID, version, visit, t.DisplayKey+"-1", title, priority, processor, state, reason, t.Closed || !eligible)
	if err != nil {
		return err
	}
	var entered time.Time
	err = tx.QueryRow(ctx, `INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 VALUES($1,$2,$3,$4,$5,$6,1) RETURNING entered_at`, org, ws, visit, item, version, node).Scan(&entered)
	if err != nil {
		return err
	}
	return RecordItem(ctx, tx, org, ws, t.Receipt, item, map[string]any{"ticketId": t.ID, "workflowVersionId": version, "sourceRevision": t.Revision, "inputRevision": "i1", "controlVersion": 1, "round": 1}, visit, node, entered)
}

// RecordItem includes each fork child in the initiating operation's audit
// trail and outbox, just like the initial card.
func RecordItem(ctx context.Context, tx pgx.Tx, org, ws, receipt, item string, ticket map[string]any, visit, node string, entered time.Time) error {
	return record(ctx, tx, org, ws, receipt, item, "createWorkItem", "work_item.created", map[string]any{
		"ticket": ticket,
		"current": map[string]any{"workItemId": item, "inputRevision": "i1", "controlVersion": 1,
			"visit": map[string]any{"visitId": visit, "nodeId": node, "sequence": 1, "enteredAt": entered.UTC()}},
	})
}
