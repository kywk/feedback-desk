package api

import (
	"fmt"
	"strings"
	"time"
)

func registerWorkflowEditor(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/workflow/draft", "readWorkflowDraft", readWorkflowDraft)
	add("PUT /api/v1/workspaces/{workspaceId}/workflow/draft", "saveWorkflowDraft", saveWorkflowDraft)
	add("POST /api/v1/workspaces/{workspaceId}/workflow/validation", "validateWorkflowDraft", validateWorkflowDraft)
	add("POST /api/v1/workspaces/{workspaceId}/workflow/versions", "publishWorkflowVersion", publishWorkflowVersion)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/workflow-preview", "previewWorkflowTransfer", previewWorkflowTransfer)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/workflow-transfer", "transferTicketWorkflow", transferTicketWorkflow)
}

func (q *request) workflowDraft() object {
	d := q.one(`SELECT jsonb_strip_nulls(jsonb_build_object('workspaceId',workspace_id,'workflowId',id,
 'activeVersionId',active_version_id,'draftRevision',draft_revision,'definition',definition)) FROM workflows WHERE workspace_id=$1`, q.ws)
	q.tag(q.actor, d)
	return d
}
func readWorkflowDraft(q *request) {
	q.routingAdmin()
	d := q.workflowDraft()
	versions := collect[object](q, `SELECT jsonb_build_object('workflowVersionId',id,'version',version,'publishedAt',published_at)
 FROM workflow_versions WHERE workflow_id=$1 ORDER BY version DESC`, d["workflowId"])
	q.output = object{"draft": d, "versions": versions, "templates": workflowTemplates()}
	if v := strings.ToLower(q.query.Get("compareVersionId")); v != "" {
		old := q.one("SELECT definition FROM workflow_versions WHERE id=$1 AND workflow_id=$2", v, d["workflowId"])
		q.output["comparison"] = object{"workflowVersionId": v, "definition": old, "changes": workflowDiff(old, d["definition"].(object))}
		q.tag(q.actor, q.output)
	}
}

func (q *request) editWorkflow(extra string) object {
	q.routingAdmin()
	workflowFields(q.input, "draftRevision "+extra, "")
	sdlcPositive(q.input, "draftRevision")
	switch q.op {
	case "saveWorkflowDraft":
		workflowShape(workflowObject(q.input["definition"]))
	case "publishWorkflowVersion":
		sdlcID(q.input, "validationId")
		q.status = 201
	}
	d := q.workflowDraft()
	require(q.match != "", 428)
	if q.replay(d["workflowId"].(string)) {
		if q.op == "saveWorkflowDraft" {
			q.tag(q.actor, q.output["draft"])
		}
		return nil
	}
	q.precondition()
	require(hash(d["draftRevision"]) == hash(q.input["draftRevision"]), 412)
	return d
}

func saveWorkflowDraft(q *request) {
	d := q.editWorkflow("definition")
	if d == nil {
		return
	}
	q.exec("UPDATE workflows SET definition=$1,draft_revision=draft_revision+1 WHERE id=$2", q.input["definition"], d["workflowId"])
	d = q.workflowDraft()
	q.output = object{"draft": d}
	q.recordWorkflow("workflow.draft_saved", object{"workflowId": d["workflowId"], "draftRevision": d["draftRevision"]}, "")
}
func validateWorkflowDraft(q *request) {
	d := q.editWorkflow("")
	if d == nil {
		return
	}
	diagnostics := q.workflowDiagnostics(d["definition"].(object))
	valid := len(diagnostics) == 0
	q.output = object{"draftRevision": d["draftRevision"], "valid": valid, "diagnostics": diagnostics}
	if valid {
		q.output["validationId"] = q.receipt
	}
	q.recordWorkflow("workflow.validated", object{"workflowId": d["workflowId"], "draftRevision": d["draftRevision"], "valid": valid}, "")
}
func publishWorkflowVersion(q *request) {
	d := q.editWorkflow("validationId")
	if d == nil {
		return
	}
	// expected_revision hashes the complete draft, including the active pointer.
	var valid bool
	check(q.row(`SELECT EXISTS(SELECT FROM operation_receipts WHERE id=$1 AND action='validateWorkflowDraft'
 AND actor_ref=$2 AND target_ref=$3 AND expected_revision=$4 AND state='recorded'
 AND result->>'validationId'=id::text AND result->>'valid'='true' AND (result->>'draftRevision')::bigint=$5
 AND NOT EXISTS(SELECT FROM workflow_versions WHERE validation_id=$1))`, q.input["validationId"], q.actor, d["workflowId"], q.match, q.input["draftRevision"]).Scan(&valid))
	require(valid, 412)
	require(len(q.workflowDiagnostics(d["definition"].(object))) == 0, 409)
	version := id()
	q.output = q.one(`INSERT INTO workflow_versions(organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id,dispatch)
 SELECT organization_id,workspace_id,$1,id,(SELECT coalesce(max(version),0)+1 FROM workflow_versions WHERE workflow_id=$2),draft_revision,$3,definition,$4,coalesce((SELECT settings->'stages' FROM dispatch_settings),'{}'::jsonb)
 FROM workflows WHERE id=$2 RETURNING jsonb_build_object('workspaceId',workspace_id,'workflowId',workflow_id,'workflowVersionId',id,
 'version',version,'draftRevision',draft_revision,'validationId',validation_id,'definition',definition,'publishedAt',published_at)`, version, d["workflowId"], q.input["validationId"], q.receipt)
	q.exec("UPDATE workflows SET active_version_id=$1 WHERE id=$2", version, d["workflowId"])
	q.recordWorkflow("workflow.published", object{"workflowId": d["workflowId"], "draftRevision": d["draftRevision"], "workflowVersionId": version}, "")
}

func (q *request) recordWorkflow(kind string, event object, stamp string) {
	eid := id()
	q.output["receipt"] = object{"operationId": q.receipt, "receiptId": q.receipt, "eventId": eid, "state": "recorded"}
	for k, v := range (object{"schemaVersion": "1.0", "eventId": eid, "organizationId": q.org, "workspaceId": q.ws, "occurredAt": time.Now().UTC(), "operationId": q.receipt, "receiptId": q.receipt, "kind": kind}) {
		event[k] = v
	}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1,external_ref=nullif($2,'') WHERE id=$3", q.output, stamp, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$1::uuid::text,$5,$6,now(),0,0)`, eid, q.org, q.ws, q.receipt, kind, event)
}

func workflowDiff(old, next object) []object {
	out := []object{}
	change := func(kind, b, a string) {
		c := object{"kind": kind}
		if b != "" {
			c["before"] = b
		}
		if a != "" {
			c["after"] = a
		}
		out = append(out, c)
	}
	const entry = "/entryNodeId"
	if old["entryNodeId"] != next["entryNodeId"] {
		if next["entryNodeId"] == nil {
			change("removed", entry, "")
		} else if old["entryNodeId"] == nil {
			change("added", "", entry)
		} else {
			change("changed", entry, entry)
		}
	}
	for _, field := range []string{"nodes", "edges"} {
		key := func(v any) string {
			m := v.(object)
			if field == "nodes" {
				return m["nodeId"].(string)
			}
			return hash(m["from"], m["event"], m["to"], m["priority"])
		}
		ptr := func(i int) string { return fmt.Sprintf("/%s/%d", field, i) }
		before, after := old[field].([]any), next[field].([]any)
		indexes := map[string][]int{}
		for i, v := range before {
			k := key(v)
			indexes[k] = append(indexes[k], i)
		}
		matched := make([]bool, len(before))
		for i, v := range after {
			k := key(v)
			positions := indexes[k]
			if len(positions) == 0 {
				change("added", "", ptr(i))
				continue
			}
			j := positions[0]
			matched[j] = true
			indexes[k] = positions[1:]
			if hash(before[j]) != hash(v) {
				change("changed", ptr(j), ptr(i))
			}
			if i != j {
				change("moved", ptr(j), ptr(i))
			}
		}
		for j, ok := range matched {
			if !ok {
				change("removed", ptr(j), "")
			}
		}
	}
	return out
}
