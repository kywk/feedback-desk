// Package testfixture seeds synthetic V1 rows for storage tests only.
package testfixture

import "github.com/google/uuid"

type Exec func(string, ...any)

func id() string { return uuid.Must(uuid.NewV7()).String() }

// Workflow publishes the initial workflow for workspaces created directly in SQL.
func Workflow(exec Exec, org, ws string) {
	flow, version, receipt := id(), id(), id()
	exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 VALUES($1,$2,$3,$4,'fixture','publish','publishWorkflowVersion',$5,'digest','recorded','{}')`, org, ws, receipt, id(), flow)
	exec(`INSERT INTO workflows(organization_id,workspace_id,id,definition)
 VALUES($1,$2,$3,'{"entryNodeId":"work","nodes":[
 {"nodeId":"work","name":"Work","kind":"stage","processor":{"type":"human","role":"developer","approvalRequired":false},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"end","kind":"end"}],"edges":[{"from":"work","to":"end","event":"complete","priority":0}]}')`, org, ws, flow)
	exec(`INSERT INTO workflow_versions(organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id)
 SELECT organization_id,workspace_id,$4,id,1,draft_revision,$5,definition,$6 FROM workflows
 WHERE organization_id=$1 AND workspace_id=$2 AND id=$3`, org, ws, flow, version, id(), receipt)
	exec("UPDATE workflows SET active_version_id=$3 WHERE organization_id=$1 AND workspace_id=$2", org, ws, version)
}

// PublishPM publishes a synthetic PM entry for subsequent reports only. Existing tickets
// stay pinned to the manual workflow, even after the policy is enabled.
func PublishPM(exec Exec, org, ws string) {
	const flow = `{"entryNodeId":"pm","nodes":[
 {"nodeId":"pm","kind":"stage","name":"PM","processor":{"type":"ai","roles":["pm"],"skillVersionIds":[],"manualNodeId":"work","exceptionNodeId":"work"},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"work","kind":"stage","name":"Manual","processor":{"type":"human","role":"developer","approvalRequired":false},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"end","kind":"end"}],"edges":[
 {"from":"pm","to":"work","event":"complete","priority":0},
 {"from":"work","to":"end","event":"complete","priority":0}]}`
	version, receipt := id(), id()
	exec(`UPDATE workflows SET definition=$1,draft_revision=draft_revision+1
 WHERE organization_id=$2 AND workspace_id=$3`, flow, org, ws)
	exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 SELECT organization_id,workspace_id,$3,$3,'fixture','pm','publishWorkflowVersion',id::text,encode(sha256(convert_to($4,'UTF8')),'hex'),'recorded','{}'
 FROM workflows WHERE organization_id=$1 AND workspace_id=$2`, org, ws, receipt, flow)
	exec(`INSERT INTO workflow_versions(organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id)
 SELECT organization_id,workspace_id,$3,id,2,draft_revision,$4,definition,$5 FROM workflows
 WHERE organization_id=$1 AND workspace_id=$2`, org, ws, version, id(), receipt)
	exec("UPDATE workflows SET active_version_id=$3 WHERE organization_id=$1 AND workspace_id=$2", org, ws, version)
}

// Ticket must run inside one transaction because the item points to its first visit.
func Ticket(exec Exec, org, ws, ticket, ref, receipt, key, revision string) {
	exec(`INSERT INTO tickets(organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,display_key,source_revision,input_revision)
 VALUES($1,$2,$3,(SELECT active_version_id FROM workflows WHERE organization_id=$1 AND workspace_id=$2),$4,$5,$6,$7,'i1')`, org, ws, ticket, ref, receipt, key, revision)
	exec(`INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,display_key,title,priority,processor,state,waiting_reason)
 SELECT organization_id,workspace_id,$4,id,workflow_version_id,$5,display_key||'-1','Synthetic','P2','human','waiting_human','work'
 FROM tickets WHERE organization_id=$1 AND workspace_id=$2 AND id=$3`, org, ws, ticket, id(), id())
	enterWork(exec, ticket, 1)
}

// Revisit starts another round on the same card within the caller's transaction.
func Revisit(exec Exec, ticket string, sequence int) {
	exec("UPDATE work_items SET current_visit_id=$2 WHERE ticket_id=$1", ticket, id())
	enterWork(exec, ticket, sequence)
}

func enterWork(exec Exec, ticket string, sequence int) {
	exec(`INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT organization_id,workspace_id,current_visit_id,id,workflow_version_id,'work',$2
 FROM work_items WHERE ticket_id=$1`, ticket, sequence)
}

// These legacy worker scenarios start with one card ready for dispatch.
const EnableAgent = `UPDATE work_items SET processor='ai', state='waiting_agent', waiting_reason='worker',
 control_version=control_version+1 WHERE ticket_id=$1 AND processor='human'`

// Dispatch takes task ID, ticket ID, stage, target and logical subtask key.
// Snapshot both control versions and the current visit at dispatch time.
const Dispatch = `INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,
 work_item_id,visit_id,item_input_revision,item_control_version,subtask_key)
 SELECT t.organization_id,t.workspace_id,$1,t.id,t.round,t.input_revision,t.source_revision,t.control_version,b.row_version,$3,$4,
 i.id,i.current_visit_id,i.input_revision,i.control_version,$5
 FROM tickets t JOIN work_items i ON (i.organization_id,i.workspace_id,i.ticket_id)=(t.organization_id,t.workspace_id,t.id)
 JOIN source_refs r ON (r.organization_id,r.workspace_id,r.id)=(t.organization_id,t.workspace_id,t.source_ref_id)
 JOIN source_bindings b ON (b.organization_id,b.workspace_id,b.id)=(r.organization_id,r.workspace_id,r.binding_id)
 WHERE t.id=$2`
