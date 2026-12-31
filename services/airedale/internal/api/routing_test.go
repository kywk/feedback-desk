package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"airedale/internal/automation"
	"airedale/internal/routing"
	"airedale/internal/testfixture"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRoutingPostgres(t *testing.T) {
	if os.Getenv("AIREDALE_ROUTING_EMPTY_DB") != "1" || !strings.HasPrefix(os.Getenv("PGHOST"), "/") {
		t.Skip("requires fresh isolated routing fixture")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	p, e := pgxpool.New(ctx, "user=airedale_app sslmode=disable")
	must(e)
	defer p.Close()
	a := Account{Login: "admin", Password: token(), DisplayName: "Admin"}
	init, e := bootstrap(ctx, p, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "T", Admin: a}, "fixture")
	must(e)
	ws := init["workspaceId"].(string)
	org := init["organizationId"].(string)
	h := handler(p)
	var auth, tag string
	call := func(method, path string, body object, status int) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			must(json.NewEncoder(&b).Encode(body))
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if method != "GET" {
			r.Header.Set("Idempotency-Key", id())
			if tag != "" {
				r.Header.Set("If-Match", tag)
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s status %d expected %d", method, path, w.Code, status)
		}
		tag = w.Header().Get("ETag")
		var m object
		must(json.Unmarshal(w.Body.Bytes(), &m))
		return m
	}
	auth = call("POST", "/auth/local", object{"login": a.Login, "password": a.Password}, 200)["accessToken"].(string)
	call("GET", "/auth/session", nil, 200)
	auth = call("POST", "/auth/session/workspace", object{"workspaceId": ws}, 200)["accessToken"].(string)
	base := "/workspaces/" + ws
	call("GET", base, nil, 200)
	call("PUT", base, object{"name": "Synthetic", "state": "active", "defaultProductId": id()}, 200)
	pid, grant, def, backup := id(), id(), id(), id()
	cfg, err := json.Marshal([]object{{"organizationId": org, "workspaceId": ws, "grantId": grant, "kind": "managed", "protocol": "responses", "approved": true, "secret": token(), "endpoint": "http://127.0.0.1:1/v1", "authType": "bearer", "version": 1}})
	must(err)
	t.Setenv("AIREDALE_GATEWAY_CONFIG", string(cfg))
	scope := func(fn func(*request)) error {
		q := &request{ctx: ctx, org: org, ws: ws}
		return transaction(q, p, func() { q.scope(id()); fn(q) })
	}
	must(scope(func(q *request) {
		q.exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,binding_state,sync_state,last_success_at,dispatch_allowed,enabled,connection_version,catalog)
 VALUES($1,$2,$3,$4,'managed','responses','active','ready',now(),true,true,1,$5)`, org, ws, pid, grant, []object{{"alias": "model", "name": "model", "roles": []string{"pm"}, "capabilities": []string{"text"}, "mode": "execution", "state": "available"}})
		for _, d := range []string{def, backup} {
			q.exec("INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,target,instruction_revision,capabilities) VALUES($1,$2,$3,$4,'pm','model',1,ARRAY['text'])", org, ws, d, pid)
		}
	}))
	rules := base + "/agent-rules"
	call("GET", rules+"?role=pm&phase=pm&state=draft", nil, 200)
	c := object{"definitionId": def, "priority": 0, "ticketTypes": []string{}, "repositoryIds": []string{}, "capabilities": []string{"text"}, "dataLevel": "basic", "tools": []string{}, "fallback": true, "tokenLimit": 100, "costLimit": 100, "currency": "USD"}

	second := maps.Clone(c)
	second["definitionId"] = backup
	second["priority"] = 1
	second["fallback"] = false
	call("POST", rules, object{"role": "pm", "phase": "pm", "candidates": []object{c, second}}, 200)
	call("POST", rules+"/activate", object{"role": "pm", "phase": "pm", "version": 1}, 200)
	// Rejected drafts must never replace the current active set.
	second["priority"] = 0
	call("POST", rules, object{"role": "pm", "phase": "pm", "candidates": []object{c, second}}, 200)
	call("POST", rules+"/activate", object{"role": "pm", "phase": "pm", "version": 2}, 422)
	live := call("GET", rules+"?role=pm&phase=pm&state=active", nil, 200)
	if live["version"] != float64(1) {
		t.Fatal("failed activation changed policy")
	}
	call("POST", rules, object{"role": "pm", "phase": "pm", "candidates": []object{}}, 200)
	draft := call("GET", rules+"?role=pm&phase=pm&state=draft", nil, 200)
	if draft["version"] != float64(3) || len(draft["candidates"].([]any)) != 0 {
		t.Fatal("empty draft lost")
	}

	call("GET", base+"/budget", nil, 200)
	call("PUT", base+"/budget", object{"currency": "USD", "maxTokens": 160, "maxCost": 175}, 202)
	ap := call("GET", base+"/analysis-policy", nil, 200)["policy"].(object)
	ap["routes"] = []object{{"role": "pm", "priority": 0, "definitionId": def, "enabled": true}, {"role": "pm", "priority": 1, "definitionId": backup, "enabled": true}}
	ap["tokenBudget"] = 200
	ap["costLimit"] = "1"
	call("PUT", base+"/analysis-policy", ap, 200)
	call("GET", base+"/tickets/"+id()+"/agent-selection", nil, 403)
	must(scope(func(q *request) {
		var member string
		check(q.row("select id from workspace_members").Scan(&member))
		q.addRole(member, "developer")
		testfixture.PublishPM(q.exec, org, ws)
	}))
	tid := call("POST", base+"/tickets", object{"summary": "synthetic", "description": "test"}, 202)["resourceId"].(string)
	path := base + "/tickets/" + tid + "/agent-selection"

	view := call("GET", path, nil, 200)
	if len(view["items"].([]any)) != 2 {
		t.Fatal("no choices")
	}
	firstTag := tag
	call("POST", path, object{"definitionId": def, "policyVersion": 1, "role": "pm", "phase": "pm"}, 200)
	if tag == firstTag {
		t.Fatal("choice did not bump ticket ETag")
	}
	tag = firstTag
	call("POST", path, object{"definitionId": backup, "policyVersion": 1, "role": "pm", "phase": "pm"}, 412)
	attempt := id()
	claim := func(q *request, task, attempt string, n int) {
		q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$2,id,$3,source_revision,control_version,binding_version,'pm-worker',now()+interval '60 seconds' FROM tasks WHERE id=$1`, task, attempt, n)
	}
	var task string
	must(scope(func(q *request) {
		check(q.row("select id from tasks where ticket_id=$1 and stage='pm'", tid).Scan(&task))
		claim(q, task, attempt, 1)

		for i := 0; i < 2; i++ {
			s, e := routing.Reserve(ctx, q.tx, tid, attempt)
			check(e)
			require(s.MaxTokens == 100, 409)
		}
		require(errors.Is(routing.Release(ctx, q.tx, attempt), routing.ErrUnavailable), 409)
		_, e := routing.Lookup(ctx, q.tx, attempt)
		check(e)
	}))
	call("GET", base+"/tasks/"+task+"/events", nil, 200)
	call("GET", base+"/agent-audit", nil, 200)
	call("GET", base+"/budget", nil, 200)
	call("PUT", base+"/budget", object{"currency": "USD", "maxTokens": 160, "maxCost": 175}, 202)
	must(scope(func(q *request) {
		_, e := routing.Reserve(ctx, q.tx, tid, attempt)
		require(errors.Is(e, routing.ErrUnavailable), 409)
		tokens := int64(30)
		for i := 0; i < 2; i++ {
			check(routing.Settle(ctx, q.tx, attempt, &tokens, nil))
		}
		tokens++
		require(errors.Is(routing.Settle(ctx, q.tx, attempt, &tokens, nil), routing.ErrUnavailable), 409)
	}))
	usage := call("GET", base+"/agent-usage?limit=1", nil, 200)
	if usage["items"].([]any)[0].(object)["amount"] != nil {
		t.Fatal("unknown treated as zero")
	}
	usage = call("GET", base+"/agent-usage?limit=1&cursor="+usage["nextCursor"].(string), nil, 200)
	if usage["items"].([]any)[0].(object)["amount"] != float64(30) {
		t.Fatal("usage")
	}

	// A verified unsent attempt releases its hold. The next attempt uses the
	// authorized backup and cannot exceed the workspace's remaining budget.
	tid = call("POST", base+"/tickets", object{"summary": "retry", "description": "test"}, 202)["resourceId"].(string)
	must(scope(func(q *request) {
		check(q.row("select id from tasks where ticket_id=$1 and stage='pm'", tid).Scan(&task))
		first, next := id(), id()
		claim(q, task, first, 1)
		s, e := routing.Reserve(ctx, q.tx, tid, first)
		check(e)
		require(s.DefinitionID == def, 409)
		lease := automation.Lease{TaskID: task, AttemptID: first, Holder: "pm-worker", Token: 1}
		check(automation.RecordVerification(ctx, q.tx, org, ws, lease, automation.Verification{Status: "not_sent", ProofRef: "synthetic"}))
		check(routing.Release(ctx, q.tx, first))
		check(routing.Release(ctx, q.tx, first))
		claim(q, task, next, 2)
		s, e = routing.Reserve(ctx, q.tx, tid, next)
		check(e)
		require(s.DefinitionID == backup && s.MaxCost == 75, 409)
		q.exec("UPDATE providers SET enabled=false WHERE id=$1", pid)
		_, e = routing.Reserve(ctx, q.tx, tid, next)
		require(errors.Is(e, routing.ErrUnavailable), 409)
	}))

	// The retry on the other ticket still holds 100 tokens. Leave 120
	// tokens across all engineering stages, with a tighter per-ticket cap.
	rd, review, qa, self, repo := id(), id(), id(), id(), id()
	caps := []string{"text", "structured", "read", "modify", "test"}
	readonly := caps[:3]
	target := func(alias string, roles ...string) object {
		return object{"alias": alias, "name": alias, "roles": roles, "capabilities": caps, "mode": "execution", "state": "available"}
	}
	must(scope(func(q *request) {
		q.exec("UPDATE providers SET enabled=true,catalog=$1 WHERE id=$2", []object{target("builder", "rd", "reviewer"), target("audit", "reviewer"), target("verify", "qa")}, pid)
		for _, d := range []struct {
			key, role, alias string
			capabilities     []string
		}{
			{rd, "rd", "builder", caps}, {self, "reviewer", "builder", readonly}, {review, "reviewer", "audit", readonly}, {qa, "qa", "verify", readonly},
		} {
			q.exec("INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,target,instruction_revision,capabilities) VALUES($1,$2,$3,$4,$5,$6,1,$7)", org, ws, d.key, pid, d.role, d.alias, d.capabilities)
		}
	}))
	call("GET", base+"/budget", nil, 200)
	call("PUT", base+"/budget", object{"currency": "USD", "maxTokens": 250, "maxCost": 400}, 202)
	policy := call("GET", base+"/analysis-policy", nil, 200)["policy"].(object)
	routes := []object{}
	for i, d := range []struct{ role, key string }{{"pm", def}, {"rd", rd}, {"reviewer", self}, {"reviewer", review}, {"qa", qa}} {
		routes = append(routes, object{"role": d.role, "priority": i, "definitionId": d.key, "enabled": true})
	}
	policy["routes"] = routes
	policy["maxParallel"], policy["tokenBudget"], policy["maxRisk"], policy["mode"] = 2, 110, 2, "controlled_repair"
	must(scope(func(q *request) { q.exec("UPDATE analysis_policies SET revision=revision+1,policy=$1", policy) }))
	for role, d := range map[string]string{"rd": rd, "reviewer": review, "qa": qa} {
		candidate := maps.Clone(c)
		candidate["definitionId"], candidate["repositoryIds"], candidate["dataLevel"] = d, []string{repo}, "development"
		candidate["tools"] = []string{"read"}
		entries := []object{candidate}
		if role == "rd" {
			candidate["tools"] = []string{"read", "modify", "test"}
		}
		if role == "reviewer" {
			other := maps.Clone(candidate)
			other["definitionId"] = self
			candidate["priority"] = 1
			entries = []object{other, candidate}
		}
		call("GET", rules+"?role="+role+"&phase="+role+"&state=draft", nil, 200)
		call("POST", rules, object{"role": role, "phase": role, "candidates": entries}, 200)
		call("POST", rules+"/activate", object{"role": role, "phase": role, "version": 1}, 200)
	}
	ticket := call("POST", base+"/tickets", object{"summary": "engineering", "description": "synthetic"}, 202)["resourceId"].(string)
	endpoint := base + "/tickets/" + ticket + "/agent-selection"
	choose := func(role, definition string, status int) {
		call("GET", endpoint, nil, 200)
		call("POST", endpoint, object{"role": role, "phase": role, "definitionId": definition, "policyVersion": 1}, status)
	}
	// Replay in separate transactions to exercise both lock contention
	// and idempotency after the first transaction commits.
	twice := func(fn func(*request)) {
		done := make(chan error, 2)
		for range 2 {
			go func() { done <- scope(fn) }()
		}
		first, second := <-done, <-done
		must(first)
		must(second)
	}
	choose("rd", rd, 200)
	choose("qa", qa, 200)
	for i, step := range []struct{ role, stage, definition string }{
		{"rd", "analysis", rd}, {"reviewer", "plan", review}, {"rd", "repair", rd}, {"reviewer", "diff", review}, {"qa", "qa", qa},
	} {
		if i == 1 {
			choose("reviewer", self, 409)
		}
		t.Log(step.stage)
		attemptID, taskID := id(), id()
		must(scope(func(q *request) {
			q.exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,work_item_id,visit_id,item_input_revision,item_control_version,subtask_key)
 SELECT k.organization_id,k.workspace_id,$1,k.ticket_id,k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version,$2,'eng:'||$3||':'||k.id||':'||ap.revision,
 k.work_item_id,k.visit_id,k.item_input_revision,k.item_control_version,'eng:'||$3
 FROM tasks k JOIN analysis_policies ap USING(organization_id,workspace_id) WHERE k.ticket_id=$4 AND k.stage='pm'`, taskID, step.role, step.stage, ticket)
			q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$2,id,1,source_revision,control_version,binding_version,'engineering-worker',now()+interval '1 minute' FROM tasks WHERE id=$1`, taskID, attemptID)
		}))
		twice(func(q *request) {
			s, err := routing.Reserve(ctx, q.tx, ticket, attemptID)
			check(err)
			require(s.Role == step.role && s.DefinitionID == step.definition && s.AnalysisVersion > 0 && s.DataLevel == "development" && len(s.RepositoryIDs) == 1 && s.RepositoryIDs[0] == repo, 409)
			require(s.MaxTokens == min(100, int64(110-20*i)) && (len(s.Tools) == 3) == (step.stage == "repair"), 409)
		})
		if i == 0 {
			choose("rd", rd, 409)
			must(scope(func(q *request) {
				q.exec("UPDATE providers SET enabled=false WHERE id=$1", pid)
				_, err := routing.Reserve(ctx, q.tx, ticket, attemptID)
				require(errors.Is(err, routing.ErrUnavailable), 409)
				q.exec("UPDATE providers SET enabled=true WHERE id=$1", pid)
			}))
		}
		twice(func(q *request) {
			spent := int64(20)
			check(routing.Settle(ctx, q.tx, attemptID, &spent, &spent))
		})
		must(scope(func(q *request) {
			_, err := routing.Reserve(ctx, q.tx, ticket, attemptID)
			require(errors.Is(err, routing.ErrUnavailable), 409)
		}))
	}
}

func TestRoutingInvalidCandidates(t *testing.T) {
	valid := object{"definitionId": id(), "priority": int64(0), "ticketTypes": []string{}, "repositoryIds": []string{}, "capabilities": []string{"text"}, "dataLevel": "basic", "tools": []string{}, "fallback": false, "tokenLimit": int64(10), "costLimit": int64(1), "currency": "USD"}
	if len(parseCandidates([]object{valid})) != 1 {
		t.Fatal("valid candidate lost")
	}
	for key, bad := range (object{"priority": int64(-1), "fallback": "true", "capabilities": []string{"text", "text"}, "tools": []string{" "}, "currency": "usd", "repositoryIds": []string{"bad"}, "extra": true}) {
		t.Run(key, func(t *testing.T) {
			m := maps.Clone(valid)
			m[key] = bad
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != 400 {
					t.Fatal("expected 400")
				}
			}()
			parseCandidates([]object{m})
		})
	}
}
