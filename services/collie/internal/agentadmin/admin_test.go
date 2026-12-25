package agentadmin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAdminPG(t *testing.T) {
	dsn := os.Getenv("R6_ADMIN_TEST_URL")
	if dsn == "" {
		t.Skip("requires disposable V1 superuser database")
	}
	ctx := context.Background()
	db, e := pgx.Connect(ctx, dsn)
	if e != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close(ctx)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal("test configuration")
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, e := c.Exec(ctx, "set session authorization collie_app")
		return e
	}
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("test pool")
	}
	defer pool.Close()
	org, ws, user, member, wm, conn, grant := id(), id(), id(), id(), id(), id(), id()
	session := random()
	hash := sha256.Sum256([]byte(session))
	exec("insert into organizations(id,slug,name,state) values($1,$2,'test','active')", org, id())
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','test',true)", user)
	exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), user, base64.RawURLEncoding.EncodeToString(hash[:]))
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", member, org, user)
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'test','test','active','T',1,false)", ws, org)
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, member)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, ws, wm)
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'bridge','test','synthetic','test',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'test','{invoke}')", grant, org, ws, conn)
	for _, role := range []string{"pm", "rd", "reviewer", "qa"} {
		exec("insert into instructions(id,organization_id,workspace_id,role,version,body,knowledge_refs,allowed_tools,allowed_commands) values($1,$2,$3,$4,1,'test','{}','{read}','{}')", id(), org, ws, role)
	}
	mux := http.NewServeMux()
	discovery := &syntheticCatalog{db: db}
	RegisterServices(mux, pool, Services{Discovery: discovery})
	base := "/api/v1/workspaces/" + ws + "/"
	call := func(status int, method, path, body, key, match string) object {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if !strings.HasSuffix(path, "/exchange") {
			r.Header.Set("Authorization", "Bearer "+session)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out object
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, status)
		}
		if tag := w.Header().Get("ETag"); tag != "" {
			out["etag"] = tag
		}
		return out
	}
	other := id()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'other','other','active','O',1,false)", other, org)
	otherBase := "/api/v1/workspaces/" + other + "/"
	call(404, "GET", otherBase+"agents", "", "", "")
	otherMember := id()
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", otherMember, org, other, member)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, other, otherMember)
	providers := base + "agent-providers"
	body := fmt.Sprintf(`{"grantId":"%s","kind":"external","protocol":"bridge"}`, grant)
	call(400, "POST", providers, body, "", "")
	call(400, "POST", providers, strings.Replace(body, "}", `,"apiKey":"synthetic"}`, 1), "k", "")
	call(400, "POST", providers, strings.Replace(body, "}", `,"protocol":"bridge"}`, 1), "k", "")
	call(422, "POST", providers, strings.Replace(body, "bridge", "mcp", 1), "k", "")
	p := call(200, "POST", providers, body, "k", "")["resourceId"]
	call(409, "POST", providers, strings.Replace(body, "bridge", "mcp", 1), "k", "")
	// An enabled managed connection still needs a controlled secret reference.
	managed, mg, ref := id(), id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','local','synthetic','local',true,'healthy')", managed, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'model','{invoke}')", mg, org, ws, managed)
	model := fmt.Sprintf(`{"grantId":"%s","kind":"managed","protocol":"responses"}`, mg)
	call(422, "POST", providers, model, "model", "")
	exec("insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'synthetic','1','synthetic-ref')", ref, org)
	exec("update connections set secret_id=$1 where id=$2", ref, managed)
	managedID := call(200, "POST", providers, model, "model", "")["resourceId"].(string)
	agents := base + "agents"
	var def string
	for _, role := range []string{"pm", "rd", "reviewer", "qa"} {
		data := fmt.Sprintf(`{"providerId":"%s","role":"%s","capabilities":["text","read"],"instructionRevision":1}`, p, role)
		call(422, "POST", agents, strings.Replace(data, `"text",`, "", 1), role, "")
		call(422, "POST", agents, strings.Replace(data, ":1}", ":2}", 1), role, "")
		def = call(200, "POST", agents, data, role, "")["resourceId"].(string)
	}
	path := agents + "/" + def
	tag := call(200, "GET", path, "", "", "")["etag"].(string)
	pair := path + "/pairings"
	input := `{"instanceName":"node","concurrency":2}`
	call(428, "POST", pair, input, "k", "")
	call(412, "POST", pair, input, "k", `"old"`)
	first := call(200, "POST", pair, input, "k", tag)
	again := call(200, "POST", pair, input, "k", tag)
	if first["code"] == nil || again["code"] != nil || first["resourceId"] != again["resourceId"] {
		t.Fatal("unsafe replay")
	}
	instance := base + "agent-instances/" + first["resourceId"].(string)
	call(404, "GET", otherBase+"agent-instances/"+first["resourceId"].(string), "", "", "")
	call(422, "POST", otherBase+"agent-providers", body, "k", "")
	old := call(200, "GET", instance, "", "", "")["etag"].(string)
	exchange := "/api/v1/agent-pairings/exchange"
	payload := func(x object) string {
		return fmt.Sprintf(`{"instanceRef":"%s","code":"%s"}`, x["resourceId"], x["code"])
	}
	call(401, "POST", exchange, strings.Replace(payload(first), first["resourceId"].(string), id(), 1), "", "")
	exec("update connection_grants set actions='{read}' where id=$1", grant)
	call(401, "POST", exchange, payload(first), "", "")
	exec("update connection_grants set actions='{invoke}' where id=$1", grant)
	token := call(200, "POST", exchange, payload(first), "", "")
	if len(token) != 1 || len(token["credential"].(string)) != 64 {
		t.Fatal("credential envelope")
	}
	call(401, "POST", exchange, payload(first), "", "")
	list := call(200, "GET", agents, "", "", "")
	if len(list["definitions"].([]any)) != 4 || len(list["instances"].([]any)) != 1 || strings.Contains(fmt.Sprint(list), "credential") {
		t.Fatal("inventory")
	}
	call(428, "DELETE", instance, "", "", "")
	call(412, "DELETE", instance, "", "", old)
	live := call(200, "GET", instance, "", "", "")
	if live["state"] != "paired" {
		t.Fatal("expected paired")
	}
	call(200, "DELETE", instance, "", "", live["etag"].(string))
	if call(200, "GET", instance, "", "", "")["state"] != "revoked" {
		t.Fatal("not revoked")
	}
	race := call(200, "POST", pair, strings.Replace(input, "node", "race", 1), "race", tag)
	results := make(chan int, 2)
	for range 2 {
		go func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("POST", exchange, strings.NewReader(payload(race))))
			results <- w.Code
		}()
	}
	a, b := <-results, <-results
	if !(a == 200 && b == 401 || a == 401 && b == 200) {
		t.Fatalf("concurrent exchange: %d %d", a, b)
	}
	pending := call(200, "POST", pair, strings.Replace(input, "node", "pending", 1), "pending", tag)
	pathPending := base + "agent-instances/" + pending["resourceId"].(string)
	pendingTag := call(200, "GET", pathPending, "", "", "")["etag"].(string)
	call(200, "DELETE", pathPending, "", "", pendingTag)
	call(401, "POST", exchange, payload(pending), "", "")
	late := call(200, "POST", pair, strings.Replace(input, "node", "late", 1), "late", tag)
	expired := org + "." + ws + "." + user + "." + random()
	exec("insert into pairing_codes(id,organization_id,workspace_id,instance_id,digest,created_at,expires_at) values($1,$2,$3,$4,$5,now()-interval '15 minutes',now()-interval '5 minutes')", id(), org, ws, late["resourceId"], "admin:"+digest(expired+"."+late["resourceId"].(string)))
	original := late["code"]
	late["code"] = expired
	call(401, "POST", exchange, payload(late), "", "")
	rules := base + "agent-rules"
	get := rules + "?role=qa&phase=verification&state="
	if call(200, "GET", get+"draft", "", "", "")["etag"] != `"v0"` {
		t.Fatal("empty collection")
	}
	empty := `{"role":"qa","phase":"verification","candidates":[]}`
	call(428, "POST", rules, empty, "draft", "")
	call(200, "POST", rules, empty, "draft", `"v0"`)
	call(422, "POST", rules+"/activate", `{"role":"qa","phase":"verification","version":1}`, "publish", `"v1"`)
	candidate := fmt.Sprintf(`{"definitionId":"%s","priority":1,"ticketTypes":[],"repositoryIds":[],"capabilities":["text"],"dataLevel":"basic","tools":[],"fallback":false,"tokenLimit":500,"costLimit":100,"currency":"USD"}`, def)
	otherQA := call(200, "POST", agents, fmt.Sprintf(`{"providerId":"%s","role":"qa","capabilities":["text","read"],"instructionRevision":1}`, managedID), "otherQA", "")["resourceId"].(string)
	primary := strings.NewReplacer(def, otherQA, `"priority":1`, `"priority":0`, `"fallback":false`, `"fallback":true`).Replace(candidate)
	draft := strings.Replace(empty, "[]", "["+primary+","+candidate+"]", 1)
	call(409, "POST", rules, draft, "draft", `"v0"`)
	call(412, "POST", rules, draft, "next", `"v0"`)
	call(200, "POST", rules, draft, "next", `"v1"`)
	call(200, "POST", rules+"/activate", `{"role":"qa","phase":"verification","version":2}`, "publish", `"v2"`)
	if call(200, "POST", rules, draft, "next", `"v1"`)["etag"] != `"v2"` {
		t.Fatal("replay")
	}
	active := call(200, "GET", get+"active", "", "", "")
	if active["etag"] != `"v3"` || len(active["candidates"].([]any)) != 2 {
		t.Fatal("active collection")
	}
	call(200, "GET", base+"agent-usage", "", "", "")
	if call(200, "GET", base+"agent-audit?limit=1", "", "", "")["nextCursor"] != "1" {
		t.Fatal("page")
	}
	binding, tid, inputID := id(), id(), id()
	exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read}',now(),1)", binding, org, ws)
	exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,'builtin','sample','T-1','synthetic','open','verification','active',1)", tid, org, ws, binding)
	exec("insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,'v1','synthetic','sample','','{}','{}')", inputID, org, ws, tid)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		s := request{Context: ctx, Tx: tx, org: org, ws: ws}
		s.actor.UserID = user
		if err := s.scope(); err != nil {
			return err
		}
		in := DispatchInput{Ticket: tid, Input: inputID, Role: "qa", Phase: "verification", Required: []string{"text"}, Permit: func(p Plan) bool { return p.Candidate.Definition == def }}
		plan, err := PlanDispatch(ctx, tx, in)
		if err != nil {
			return err
		}
		if plan.Reason != "fallback_before_send" || plan.Instance == "" {
			t.Fatal("pre-send fallback")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	selection := base + "tickets/" + tid + "/agent-selection"
	choose := fmt.Sprintf(`{"role":"qa","phase":"verification","definitionId":"%s","policyVersion":2}`, def)
	setRole := func(role string) { exec("update member_roles set role=$2 where member_id=$1", wm, role) }
	setRole("viewer")
	call(403, "GET", selection, "", "", "")
	setRole("reviewer")
	call(403, "GET", get+"active", "", "", "")
	call(404, "GET", otherBase+"tickets/"+tid+"/agent-selection", "", "", "")
	exec("update source_bindings set enabled_at=null where id=$1", binding)
	call(404, "GET", selection, "", "", "")
	exec("update source_bindings set enabled_at=now() where id=$1", binding)
	exec("update connection_grants set actions='{read}' where id=$1", mg)
	selectionPage := call(200, "GET", selection, "", "", "")
	items := selectionPage["items"].([]any)
	if len(selectionPage) != 2 || selectionPage["etag"] != `"v1"` || len(items) != 1 {
		t.Fatal("selection scope or version")
	}
	item := items[0].(map[string]any)
	if len(item) != 7 || item["definitionId"] != def || item["name"] != "qa-"+def || item["role"] != "qa" || item["phase"] != "verification" || item["mode"] != "execution" || item["policyVersion"] != float64(2) || item["dataLevel"] != "basic" {
		t.Fatal("selection projection")
	}
	exec("update connection_grants set actions='{invoke}' where id=$1", mg)
	setRole("developer")
	selectionPage = call(200, "GET", selection, "", "", "")
	if len(selectionPage["items"].([]any)) != 2 {
		t.Fatal("missing restored candidate")
	}
	call(422, "POST", selection, strings.Replace(choose, "qa", "pm", 1), "wrong-role", `"v1"`)
	call(412, "POST", selection, strings.Replace(choose, `"policyVersion":2`, `"policyVersion":1`, 1), "old-policy", `"v1"`)
	call(412, "POST", selection, choose, "choose", `"v2"`)
	call(200, "POST", selection, choose, "choose", selectionPage["etag"].(string))
	setRole("admin")
	call(412, "POST", selection, choose, "stale", `"v1"`)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		s := request{Context: ctx, Tx: tx, org: org, ws: ws}
		s.actor.UserID = user
		if err := s.scope(); err != nil {
			return err
		}
		in := DispatchInput{Ticket: tid, Input: inputID, Role: "qa", Phase: "verification", Required: []string{"text"}, Permit: func(p Plan) bool { return p.Candidate.Level == "basic" }}
		plan, err := PlanDispatch(ctx, tx, in)
		if err != nil {
			return err
		}
		if plan.Instance == "" || plan.Reason != "manual_selection" || plan.Policy != 2 || plan.Candidate.Definition != def {
			t.Fatal("selection ignored")
		}
		in.Permit = func(Plan) bool { return false }
		if _, err = PlanDispatch(ctx, tx, in); err == nil {
			t.Fatal("egress denied")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	policy, run, work, task, attempt := id(), id(), id(), id(), id()
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", policy, org, ws)
	exec("insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state) values($1,$2,$3,$4,$5,$6,1,'sample','running')", run, org, ws, tid, inputID, policy)
	exec("insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch) values($1,$2,$3,$4,'verification','sample','reconciling',1,now(),1,1,1)", work, org, ws, run)
	exec("insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'qa',$5,$6,'sample','sample','{}','reconciling',now())", task, org, ws, work, inputID, policy)
	exec("insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,lease_token,state,started_at) values($1,$2,$3,$4,1,$5,1,'reconciling',now())", attempt, org, ws, task, def)
	exec(`insert into agent_attempt_events(id,organization_id,workspace_id,attempt_id,event_key,kind,summary) values($1,$2,$3,$4,'sample','waiting','{"summary":"pending","stopVerified":true,"internal":"hidden"}')`, id(), org, ws, attempt)
	exec("insert into agent_usage(id,organization_id,workspace_id,attempt_id,meter_key,source,quality,unit) values($1,$2,$3,$4,'sample','bridge','unknown','cost')", id(), org, ws, attempt)
	call(409, "GET", selection, "", "", "")
	call(409, "POST", selection, choose, "unknown", `"v2"`)
	events := call(200, "GET", base+"tasks/"+task+"/events", "", "", "")["items"].([]any)
	if len(events) != 1 || strings.Contains(fmt.Sprint(events), "hidden") || events[0].(map[string]any)["releaseVerified"] != false || events[0].(map[string]any)["stopVerified"] != true {
		t.Fatal("event projection")
	}
	meters := call(200, "GET", base+"agent-usage", "", "", "")["items"].([]any)
	if value, ok := meters[0].(map[string]any)["amount"]; !ok || value != nil {
		t.Fatal("unknown cost")
	}
	exec("update tickets set control='manual_takeover' where id=$1", tid)
	call(409, "POST", selection, choose, "late", `"v3"`)
	trial := fmt.Sprintf(`{"definitionId":"%s","sampleId":"synthetic_basic","confirmed":true}`, def)
	call(422, "POST", base+"agent-trials", strings.Replace(trial, "true", "false", 1), "trial", tag)
	call(503, "POST", base+"agent-trials", trial, "trial", tag)
	gateway, gid := id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,'corgi','gateway','https://192.0.2.1','gateway',true,'healthy',$3)", gateway, org, ref)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'parent','{invoke,discover,create_subproject,read,cancel}')", gid, org, ws, gateway)
	reg := fmt.Sprintf(`{"kind":"corgi","protocol":"a2a_1.0","grantId":"%s"}`, gid)
	pid := call(200, "POST", providers, reg, "gateway", "")["resourceId"].(string)
	pathGateway := providers + "/" + pid
	bind := `{"parentRef":"parent","enabled":true}`
	if call(200, "POST", pathGateway+"/binding", bind, "bind", `"v1"`)["state"] != "active" {
		t.Fatal("binding")
	}
	call(200, "POST", pathGateway+"/binding", bind, "bind", `"v1"`)
	if discovery.calls != 1 {
		t.Fatal("duplicate discovery")
	}
	view := call(200, "GET", pathGateway, "", "", "")
	if view["etag"] != `"v3"` {
		t.Fatal("provider revision")
	}
	data := fmt.Sprintf(`{"providerId":"%s","role":"pm","capabilities":["text"],"instructionRevision":1,"targetAlias":"bot"}`, pid)
	aliasID := call(200, "POST", agents, data, "alias", "")["resourceId"].(string)
	checkAlias := func() error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			s := request{Context: ctx, Tx: tx, org: org, ws: ws}
			s.actor.UserID = user
			if err := s.scope(); err != nil {
				return err
			}
			return CheckCatalog(ctx, tx, aliasID, "pm")
		})
	}
	if err := checkAlias(); err != nil {
		t.Fatal(err)
	}
	page := call(200, "GET", pathGateway+"/catalog", "", "", "")
	if !strings.Contains(fmt.Sprint(page), "definitionId") {
		t.Fatal("catalog definition")
	}
	t.Run("Corgi trial recovery", func(t *testing.T) {
		original := mux
		defer func() { mux = original }()
		exec("update policies set max_parallel=3 where id=$1", policy)
		v := Site{Organization: org, Workspace: ws, Provider: pid, Connection: gateway, Grant: gid, GrantVersion: 1, ConnectionVersion: 1, Resource: "parent", Address: netip.MustParseAddr("192.0.2.1"), Endpoint: "https://192.0.2.1", SecretRef: ref, ScheduleUser: user, Trial: &Limits{Tokens: 4096, Currency: "USD"}}
		t.Setenv("COLLIE_CONNECTION_ENDPOINTS", v.Endpoint)
		h := &Integration{pool: pool, sites: map[string]Site{pid: v}}
		runner := sampleRunner{h, func(_ Site, ctx context.Context, r sampleRun, check func(context.Context) error) (trialResult, error) {
			if err := r.guard(check)(ctx, r.task, "lookup"); err != nil {
				t.Fatal(err)
			}
			return trialResult{}, nil
		}}
		mux = http.NewServeMux()
		RegisterServices(mux, pool, Services{Trials: runner})
		call(200, "POST", base+"agent-trials", strings.Replace(trial, def, aliasID, 1), "corgi", tag)
		pending, err := h.pendingTrials(ctx, v)
		if err != nil || len(pending) != 1 {
			t.Fatal("missing pending trial", len(pending), err)
		}
		r := pending[0]
		check := r.guard(func(ctx context.Context) error { return h.authorized(ctx, &r, false) })
		if check(ctx, r.task, "send") == nil || check(ctx, r.task, "lookup") != nil {
			t.Fatal("invalid recovery rights")
		}
		e := agent.Event{Action: "unaccepted", Attempt: r.task.Attempt, Proof: "local"}
		err = h.finish(ctx, r, trialResult{event: e, verify: func(context.Context, pgx.Tx, agent.Task, string) (authority.Receipt, error) {
			return authority.Receipt{Status: e.Action, Attempt: e.Attempt, Proof: e.Proof}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		var ended bool
		if err := db.QueryRow(ctx, "select state='failed' and ended_at is not null and output is null from agent_attempts where id=$1", e.Attempt).Scan(&ended); err != nil || !ended || check(ctx, r.task, "lookup") == nil {
			t.Fatal("negative trial did not close", err)
		}
	})
	schedule := Site{Organization: org, Workspace: ws, Provider: pid, ScheduleUser: user}
	if err := scheduledSync(ctx, pool, discovery, schedule); err != nil || discovery.calls != 2 {
		t.Fatal("scheduled sync", err)
	}
	schedule.ScheduleUser = id()
	if scheduledSync(ctx, pool, discovery, schedule) == nil || discovery.calls != 2 {
		t.Fatal("unprivileged schedule")
	}
	discovery.fail = true
	if call(200, "POST", pathGateway+"/sync", `{"version":3}`, "sync", `"v3"`)["state"] != "failed" {
		t.Fatal("failed refresh")
	}
	if checkAlias() == nil {
		t.Fatal("stale catalog allowed")
	}
	call(422, "POST", agents, data, "alias2", "")
	call(200, "POST", pathGateway+"/binding", `{"enabled":false}`, "disable", `"v3"`)
	discovery.fail = false
	call(200, "POST", pathGateway+"/binding", bind, "enable", `"v4"`)
	exec("update connections set health='unknown' where id=$1", gateway)
	call(422, "POST", agents, data, "alias3", "")
	exec("update connection_grants set actions='{discover}' where id=$1", gid)
	call(200, "POST", pathGateway+"/sync", `{"version":5}`, "discover-only", `"v5"`)
	only := call(200, "GET", pathGateway+"/catalog", "", "", "")["items"].([]any)
	if len(only) != 1 || only[0].(map[string]any)["mode"] != "disabled" || len(only[0].(map[string]any)["definitions"].([]any)) != 0 {
		t.Fatal("discover is not invoke")
	}
	call(422, "POST", agents, data, "discover-only", "")
	// An isolated consultation uses the real receipt, task, RLS and meter
	// paths. Replace only the outbound call.
	ai, ag, ap := id(), id(), id()
	endpoint := "https://fixture.invalid"
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", endpoint)
	exec("update policies set max_parallel=3 where id=$1", policy)
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id,auth_scheme) values($1,$2,'a2a','advisor',$3,'fixture',true,'unknown',$4,'bearer')", ai, org, endpoint, ref)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'advisor','{invoke,discover}')", ag, org, ws, ai)
	exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,endpoint_mode,enabled,config) values($1,$2,$3,$4,'external','a2a_1.0',true,'{}')", ap, org, ws, ag)
	targets := []Target{{Alias: "advisor", Name: "Advisor", Card: "fixture", Roles: []string{"pm"}, Capabilities: []string{"text"}, State: "available", Mode: "consultation"}}
	exec("insert into ai_catalogs(id,organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref,state,last_success_at,targets) values($1,$2,$3,$4,1,1,1,'advisor','ready',now(),$5)", id(), org, ws, ap, targets)
	advisor := call(200, "POST", agents, strings.Replace(strings.Replace(data, pid, ap, 1), "bot", "advisor", 1), "advisor", "")["resourceId"].(string)
	site := Site{Organization: org, Workspace: ws, Provider: ap, Connection: ai, Grant: ag, GrantVersion: 1, ConnectionVersion: 1, Resource: "advisor", Alias: "advisor", Address: netip.MustParseAddr("192.0.2.1"), Endpoint: endpoint, AuthScheme: "bearer", SecretRef: ref, Mode: "consultation", Trial: &Limits{Tokens: 4096, Currency: "USD"}}
	h := &Integration{pool: pool, sites: map[string]Site{ap: site}}
	calls := 0
	runner := sampleRunner{h, func(_ Site, ctx context.Context, r sampleRun, check func(context.Context) error) (trialResult, error) {
		calls++
		if err := check(ctx); err != nil {
			t.Fatal("trial guard", err)
		}
		if r.Mode != "consultation" || len(r.task.Assignment().Tools) != 0 || r.task.Version == inputID {
			t.Fatal("sample isolation")
		}
		if calls == 2 {
			exec("update connections set enabled=false where id=$1", ai)
			if check(ctx) == nil {
				t.Fatal("late authorization")
			}
		}
		return trialResult{complete: true, output: object{"draft": "untrusted", "requiresConfirmation": true}}, nil
	}}
	mux = http.NewServeMux()
	RegisterServices(mux, pool, Services{Trials: runner})
	bodySample := strings.Replace(trial, def, advisor, 1)
	call(422, "POST", base+"agent-trials", strings.Replace(bodySample, "basic", "deep", 1), "deep", tag)
	call(412, "POST", base+"agent-trials", bodySample, "old", `"v2"`)
	result := call(200, "POST", base+"agent-trials", bodySample, "confirmed", tag)
	if call(200, "POST", base+"agent-trials", bodySample, "confirmed", tag)["taskId"] != result["taskId"] || calls != 1 {
		t.Fatal("trial replay")
	}
	var count int
	if err := db.QueryRow(ctx, `select count(*) from agent_usage u join agent_attempts a on a.id=u.attempt_id join agent_tasks t on t.id=a.task_id join ticket_versions v on v.id=t.input_version_id join tickets x on x.id=v.ticket_id where a.task_id=$1 and a.trial and a.state='completed' and a.output->>'requiresConfirmation'='true' and x.deleted_at is not null and u.quality='unknown' and u.amount is null`, result["taskId"]).Scan(&count); err != nil || count != 2 {
		t.Fatal("trial meters", err, count)
	}
	lateTrial := call(200, "POST", base+"agent-trials", bodySample, "revoked", tag)
	if err := db.QueryRow(ctx, "select count(*) from agent_attempts where task_id=$1 and state='reconciling' and output is null", lateTrial["taskId"]).Scan(&count); err != nil || count != 1 {
		t.Fatal("late trial", err, count)
	}
	exec("delete from member_roles where member_id=$1", wm)
	late["code"] = original
	call(401, "POST", exchange, payload(late), "", "")
	call(403, "POST", pair, input, "k", tag)
	call(403, "GET", agents, "", "", "")
	exec("update workspace_members set state='suspended' where id=$1", wm)
	call(404, "GET", agents, "", "", "")
}

type syntheticCatalog struct {
	db    *pgx.Conn
	calls int
	key   string
	fail  bool
}

func (d *syntheticCatalog) Discover(ctx context.Context, q DiscoveryRequest) (Snapshot, error) {
	d.calls++
	if d.key == "" {
		d.key = q.CreationKey
	}
	if d.key == "" || d.key != q.CreationKey || d.fail {
		return Snapshot{}, fmt.Errorf("unavailable")
	}
	if _, err := d.db.Exec(ctx, "select id from ai_providers where id=$1 for update nowait", q.Provider); err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Subproject: "child", ETag: "catalog", Targets: []Target{{Alias: "bot", Name: "synthetic", Roles: []string{"pm"}, Capabilities: []string{"text"}, Mode: "execution", State: "available", Card: "digest"}}}, nil
}

type sampleRunner struct {
	h       *Integration
	execute runSample
}

func (r sampleRunner) Start(ctx context.Context, t Trial) (string, error) {
	key, err := r.h.start(ctx, t, r.execute)
	if err != nil {
		return "", err
	}
	return key, nil
}
