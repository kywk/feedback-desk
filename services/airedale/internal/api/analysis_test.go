package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"airedale/internal/automation"
	"airedale/internal/routing"
	"airedale/internal/triage"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAnalysisPolicyInput(t *testing.T) {
	def := id()
	route := `{"role":"pm","priority":0,"enabled":true,"definitionId":"` + def + `"}`
	decode := func(s string) object { return readObject(json.NewDecoder(strings.NewReader(s)), 0, false) }
	withRoute := strings.Replace(defaultAnalysisPolicy, "[]", "["+route+"]", 1)
	if got := validateAnalysisPolicy(decode(withRoute)); len(got) != 1 || got[0]["definitionId"] != def {
		t.Fatal(got)
	}
	for _, role := range []string{"rd", "reviewer", "qa"} {
		if got := validateAnalysisPolicy(decode(strings.Replace(withRoute, `"pm"`, `"`+role+`"`, 1))); got[0]["role"] != role {
			t.Fatal(role)
		}
	}
	for _, tc := range []struct{ from, to string }{
		{`"pm"`, `"developer"`},
		{`"maxRounds":2`, `"maxRounds":3`}, {`"questionsPerRound":3`, `"questionsPerRound":4`},
		{`"priority":0`, `"priority":0,"priority":1`}, {`"priority":0`, `"priority":"0"`},
		{route, route + "," + route}, {`"mode":"collaborative"`, `"mode":"other"`},
		{`"costLimit":"0"`, `"costLimit":"0.000000001"`}, {`"tokenBudget":0`, `"tokenBudget":0.1`},
		{`"enabled":true`, `"enabled":null`}, {`"maxRisk":0`, `"maxRisk":5`},
	} {
		t.Run(tc.to, func(t *testing.T) {
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != 400 {
					t.Fatal("expected invalid input")
				}
			}()
			validateAnalysisPolicy(decode(strings.Replace(withRoute, tc.from, tc.to, 1)))
		})
	}
}

// Publish a synthetic PM entry for subsequent reports only. Existing tickets
// stay pinned to the manual workflow, even after the policy is enabled.
func publishPMFixture(q *request) {
	const flow = `{"entryNodeId":"pm","nodes":[
 {"nodeId":"pm","kind":"stage","name":"PM","processor":{"type":"ai","roles":["pm"],"skillVersionIds":[],"manualNodeId":"work","exceptionNodeId":"work"},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"work","kind":"stage","name":"Manual","processor":{"type":"human","role":"developer","approvalRequired":false},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"end","kind":"end"}],"edges":[
 {"from":"pm","to":"work","event":"complete","priority":0},
 {"from":"work","to":"end","event":"complete","priority":0}]}`
	version, receipt := id(), id()
	var workflow string
	check(q.row(`UPDATE workflows SET definition=$1,draft_revision=draft_revision+1
 WHERE organization_id=$2 AND workspace_id=$3 RETURNING id`, flow, q.org, q.ws).Scan(&workflow))
	q.exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 VALUES($1,$2,$3,$3,'fixture','pm','publishWorkflowVersion',$4,$5,'recorded','{}')`, q.org, q.ws, receipt, workflow, hash(flow))
	q.exec(`INSERT INTO workflow_versions(organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id)
 SELECT organization_id,workspace_id,$4,id,2,draft_revision,$5,definition,$6 FROM workflows
 WHERE organization_id=$1 AND workspace_id=$2 AND id=$3`, q.org, q.ws, workflow, version, id(), receipt)
	q.exec("UPDATE workflows SET active_version_id=$3 WHERE organization_id=$1 AND workspace_id=$2", q.org, q.ws, version)
}

// Exercise actual intake, policy and draft endpoints. Simulate PM results and
// drafts. No worker, provider connection or outbound call.
func testPMDrafts(t *testing.T, pool *pgxpool.Pool, q *request, devID, ws, admin, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	get := func(path, auth string) object { t.Helper(); return call(200, "GET", path, auth, "", "", nil) }
	fixture := func(fn func()) {
		t.Helper()
		if err := transaction(q, pool, func() { q.scope(devID); fn() }); err != nil {
			t.Fatal(err)
		}
	}
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "manual", "description": "synthetic"})["ticketId"].(string)
	path := ws + "/tickets/" + tid
	act := func(want int, body object) object {
		t.Helper()
		get(path, team)
		return call(want, "POST", path+"/actions", team, "", *tag, body)
	}
	testResolution(t, pool, q, devID, ws, reporter, team, tag, call)
	override := object{"action": "classify", "severity": "S2", "priority": "P0", "reason": "review"}
	get(path, reporter)
	call(403, "POST", path+"/actions", reporter, "", *tag, override)
	act(400, object{"action": "classify", "severity": "S2", "priority": "P4", "reason": "invalid"})
	act(202, override)
	for _, item := range []object{get(path, team), get(path+"/analysis", team)} {
		applied := item["appliedClassification"].(object)
		if item["pm"] != nil || applied["origin"] != "human" || applied["severity"] != "S2" || applied["priority"] != "P0" || item["suggestedClassification"] != nil {
			t.Fatal("manual classification")
		}
	}
	if get(path, reporter)["appliedClassification"] != nil {
		t.Fatal("internal classification exposed")
	}
	act(409, object{"action": "analyze"})
	act(404, object{"action": "retry", "operationId": id()})
	act(202, object{"action": "reconcile"})
	if act(202, object{"action": "cancel"})["control"] != "paused" {
		t.Fatal("cancel did not fence")
	}
	act(409, object{"action": "retry", "operationId": id()})
	act(409, object{"action": "analyze"})
	fixture(func() { publishPMFixture(q) })
	// Configure a synthetic local catalog after a ticket was received.
	tid = call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "late policy", "description": "synthetic"})["ticketId"].(string)
	path = ws + "/tickets/" + tid
	pid, grant := id(), id()
	t.Setenv("AIREDALE_GATEWAY_CONFIG", fmt.Sprintf(`[{"organizationId":"%s","workspaceId":"%s","grantId":"%s","kind":"managed","protocol":"chat_completions","endpoint":"http://127.0.0.1:1/v1","authType":"bearer","secret":"synthetic-only","version":1,"approved":true}]`, q.org, q.ws, grant))
	fixture(func() {
		q.exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled,binding_state,sync_state,dispatch_allowed,connection_version,last_success_at,catalog)
 VALUES($1,$2,$3,$4,'managed','chat_completions',true,'active','ready',true,1,now(),'[{"alias":"testmodel","name":"testmodel","roles":["pm"],"state":"available","mode":"execution","capabilities":["text"]}]')`, q.org, q.ws, pid, grant)
	})
	def := call(200, "POST", ws+"/agents", admin, "", "", object{"providerId": pid, "role": "pm", "targetAlias": "testmodel", "capabilities": []string{"text"}, "instructionRevision": 1})["resourceId"]
	policy := get(ws+"/analysis-policy", admin)["policy"].(object)
	policy["routes"] = []object{{"role": "pm", "enabled": true, "priority": 0, "definitionId": def}}
	policy["mode"], policy["tokenBudget"], policy["costLimit"] = "observe", 50000, "1"
	call(200, "PUT", ws+"/analysis-policy", admin, "", *tag, policy)
	fixture(func() {
		q.exec(`INSERT INTO agent_budgets(organization_id,workspace_id,currency,max_tokens,max_cost,revision) VALUES($1,$2,'USD',50000,100000,1)`, q.org, q.ws)
		q.exec(`INSERT INTO agent_rules(organization_id,workspace_id,role,phase,revision,draft,active_version,active) VALUES($1,$2,'pm','pm',1,'[]',1,$3)`, q.org, q.ws, []object{{"definitionId": def, "dataLevel": "basic", "currency": "USD", "tokenLimit": 16000, "costLimit": 1000}})
	})
	task := act(202, object{"action": "analyze"})["resourceId"].(string)
	act(409, object{"action": "analyze"})
	attempt := id()
	var op string
	fixture(func() {
		q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,binding_version,'pm-worker',now()+interval '1 minute' FROM tasks WHERE id=$2`, attempt, task)
		_, err := routing.Reserve(q.ctx, q.tx, tid, attempt)
		check(err)
		q.exec("UPDATE task_attempts SET phase='stopping' WHERE id=$1", attempt)
		check(automation.RecordVerification(q.ctx, q.tx, q.org, q.ws, automation.Lease{AttemptID: attempt, Holder: "pm-worker", Token: 1}, automation.Verification{Status: "failed", ProofRef: "proof", StopRef: "stop", ReleaseRef: "release"}))
		check(routing.Settle(q.ctx, q.tx, attempt, nil, nil))
		check(q.row("SELECT operation_id FROM operation_receipts WHERE action='reconcile' AND target_ref=$1", attempt).Scan(&op))
	})
	retry := object{"action": "retry", "operationId": op}
	act(409, retry)
	act(202, object{"action": "reconcile"})
	if act(202, retry)["resourceId"] == task || len(get(path, team)["tasks"].([]any)) != 2 {
		t.Fatal("retry requires a new fenced task")
	}
	act(404, retry)
	// Feed synthetic worker output through the real PM decision and read paths.
	for _, risk := range []string{"R4", ""} {
		ticket := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "risk", "description": "synthetic"})["ticketId"].(string)
		path := ws + "/tickets/" + ticket
		task := get(path, team)["tasks"].([]any)[0].(object)["taskId"].(string)
		raw := fmt.Sprintf(`{"kind":"defect","severity":"S4","priority":"P3","confidence":0.9,"impact":"個人","rationale":"合成","summary":"摘要","evidenceRefs":["report:%s:1"],"gaps":[],"missingTools":[],"risk":"%s","questions":[]}`, ticket, risk)
		fixture(func() {
			attempt, receipt := id(), id()
			q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,binding_version,'pm-worker',now()+interval '1 minute' FROM tasks WHERE id=$2`, attempt, task)
			q.exec("UPDATE task_attempts SET phase='running',execution_ref=id::text,started_at=clock_timestamp() WHERE id=$1", attempt)
			q.exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result,checked_at)
 VALUES($1,$2,$3,$4,'worker',$5,'result',$6,$7,'recorded',$5,'{}',clock_timestamp())`, q.org, q.ws, receipt, id(), receipt, attempt, fmt.Sprintf("%x", sha256.Sum256([]byte(raw))))
			q.exec("UPDATE task_attempts SET phase='committed_unacked',receipt_id=$1 WHERE id=$2", receipt, attempt)
			check(triage.Apply(q.ctx, q.tx, q.org, q.ws, ticket, task, attempt, []byte(raw)))
		})
		call(403, "GET", path+"/analysis", reporter, "", "", nil)
		view := get(path+"/analysis", team)
		got, present := view["pm"].(object)["risk"]
		if present != (risk != "") || (present && got != risk) || view["rd"] != nil {
			t.Fatalf("PM risk: got %v (present=%t), want %q without RD", got, present, risk)
		}
	}
	for _, want := range []string{"ai_confirmed", "ai_assisted", "stale", "takeover"} {
		tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "draft", "description": "synthetic"})["ticketId"].(string)
		path := ws + "/tickets/" + tid
		tasks := get(path, team)["tasks"].([]any)
		if len(tasks) != 1 || tasks[0].(object)["state"] != "queued" {
			t.Fatal("missing PM task")
		}
		did := tasks[0].(object)["taskId"].(string)
		fixture(func() {
			q.exec(`INSERT INTO message_drafts(organization_id,workspace_id,report_id,id,origin,state,body)
 VALUES($1,$2,$3,$4,'ai_generated','draft','synthetic')`, q.org, q.ws, tid, did)
		})
		dp := path + "/drafts/" + did
		if get(path+"/drafts", team)["items"].([]any)[0].(object)["origin"] != "ai_generated" {
			t.Fatal("draft origin")
		}
		call(403, "GET", path+"/drafts", reporter, "", "", nil)
		switch want {
		case "ai_assisted":
			get(path, team)
			call(200, "PUT", dp, team, "", *tag, object{"body": "edited", "attachmentIds": []string{}})
		case "stale":
			get(path, reporter)
			call(202, "POST", path+"/supplements", reporter, "", *tag, object{"body": "updated"})
			if len(get(path, team)["tasks"].([]any)) != 2 {
				t.Fatal("supplement not queued")
			}
		case "takeover":
			get(path, team)
			call(202, "POST", path+"/actions", team, "", *tag, object{"action": "takeover"})
		}
		get(path, team)
		if want == "stale" || want == "takeover" {
			call(409, "POST", dp+"/actions", team, "", *tag, object{"action": "publish"})
			continue
		}
		call(200, "POST", dp+"/actions", team, "", *tag, object{"action": "publish"})
		if got := get(path+"/messages", reporter)["items"].([]any)[0].(object)["origin"]; got != want {
			t.Fatalf("origin: got %v want %s", got, want)
		}
	}
}
