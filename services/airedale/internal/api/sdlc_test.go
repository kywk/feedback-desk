package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"airedale/internal/flow"
	"github.com/jackc/pgx/v5/pgxpool"
)

const manualWorkflow = `{"entryNodeId":"work","nodes":[
 {"nodeId":"work","kind":"stage","name":"人工處理","processor":{"type":"human","role":"developer","approvalRequired":false},"inputs":[],"outputs":[],"ruleVersionIds":[]},
 {"nodeId":"end","kind":"end"}],"edges":[{"from":"work","to":"end","event":"complete","priority":0}]}`

func TestSDLCManualFlow(t *testing.T) {
	var f manualFlow
	if err := json.Unmarshal([]byte(manualWorkflow), &f); err != nil {
		t.Fatal(err)
	}
	x := flow.Facts{Submitted: true}
	if got := f.Select("work", "complete", x); len(got) != 1 || got[0].To != "end" {
		t.Fatal(got)
	}
	*f.Nodes[0].Processor.ApprovalRequired = true
	if f.Nodes[0].Complete(x) || len(f.Select("work", "complete", x)) > 0 {
		t.Fatal("approval bypass")
	}
	*f.Nodes[0].Processor.ApprovalRequired = false
	f.Nodes[0].Outputs = []flow.Output{{Key: "evidence", Required: true}}
	if f.Nodes[0].Complete(x) {
		t.Fatal("missing evidence")
	}
	f.Edges[0].Event = "skip"
	if len(f.Select("work", "skip", x)) > 0 {
		t.Fatal("unprivileged skip")
	}
}

type sdlcFixture struct {
	t                                                                 *testing.T
	h                                                                 http.Handler
	owner, app                                                        *pgxpool.Pool
	dev, viewer, reporter, other, user, ws, ws2, tid, tid2, path, tag string
	ticket                                                            object
}

func (f *sdlcFixture) sql(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.owner.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *sdlcFixture) call(want int, auth, path, key, match string, body object) object {
	f.t.Helper()
	method := "GET"
	var b bytes.Buffer
	if body != nil {
		method = "POST"
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			f.t.Fatal(err)
		}
	}
	if body != nil && path == f.path+"/notification-preferences" {
		method = "PUT"
	}
	r := httptest.NewRequest(method, "/api/v1"+path, &b)
	if auth != "" {
		r.Header.Set("Authorization", "Bearer "+auth)
	}
	if key == "" {
		key = id()
	}
	r.Header.Set("Idempotency-Key", key)
	if match != "" {
		r.Header.Set("If-Match", match)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		f.t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
	}
	f.tag = w.Header().Get("ETag")
	var out object
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func newSDLCFixture(t *testing.T) *sdlcFixture {
	t.Helper()
	if os.Getenv("AIREDALE_SDLC_EMPTY_DB") != "1" {
		t.Skip("requires isolated S1 fixture")
	}
	ctx := t.Context()
	open := func(user string) *pgxpool.Pool {
		p, err := pgxpool.New(ctx, "host=/var/run/postgresql dbname=airedale user="+user)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	p := open("airedale_app")
	f := &sdlcFixture{t: t, h: handler(p), app: p, owner: open("postgres")}
	dev := Account{Login: "dev", DisplayName: "Developer", Password: token()}
	viewer := Account{Login: "viewer", DisplayName: "Viewer", Password: token()}
	reporter := Account{Login: "reporter", DisplayName: "Reporter", Password: token()}
	init, err := bootstrap(ctx, p, Setup{Organization: "Synthetic", Project: "One", Slug: "one", KeyPrefix: "S", Admin: dev, Members: []Account{viewer, reporter}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	org := init["organizationId"].(string)
	f.ws = init["workspaceId"].(string)
	f.path = "/workspaces/" + f.ws
	if err := f.owner.QueryRow(ctx, "SELECT id FROM users WHERE login='dev'").Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	login := func(a Account, ws string) string {
		auth := f.call(200, "", "/auth/local", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
		f.call(200, auth, "/auth/session", "", "", nil)
		return f.call(200, auth, "/auth/session/workspace", "", f.tag, object{"workspaceId": ws})["accessToken"].(string)
	}
	f.dev = login(dev, f.ws)
	// Use workspace creation to publish the initial workflow. Slug "s"
	// gives both workspaces the same display key prefix.
	other := f.call(200, f.dev, "/organizations/"+org+"/workspaces", "", "", object{"name": "Two", "slug": "s", "autoTriage": false})
	f.ws2 = other["workspaceId"].(string)
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,w.organization_id,w.workspace_id,w.id,
 CASE WHEN u.login='dev' THEN 'developer' ELSE 'viewer' END
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id WHERE u.login IN ('dev','viewer')`)
	f.sql("UPDATE workspaces SET auto_triage=false")
	f.other = login(dev, f.ws2)
	f.viewer = login(viewer, f.ws)
	f.reporter = login(reporter, f.ws)
	// Intake owns workflow and initial card creation. Never seed a second copy.
	create := func(auth, ws string) string {
		return f.call(202, auth, "/workspaces/"+ws+"/tickets", "seed", "", object{"summary": "Synthetic", "description": "fixture"})["ticketId"].(string)
	}
	f.tid = create(f.dev, f.ws)
	f.tid2 = create(f.other, f.ws2)
	f.ticket = f.parent(f.dev, f.path+"/tickets/"+f.tid)
	return f
}

func (f *sdlcFixture) parent(auth, path string) object {
	detail := f.call(200, auth, path, "", "", nil)
	ticket := object{}
	for _, k := range []string{"ticketId", "workflowVersionId", "sourceRevision", "inputRevision", "controlVersion", "round"} {
		ticket[k] = detail[k]
	}
	return ticket
}
func (f *sdlcFixture) create(title string) object {
	return object{"ticket": f.ticket, "title": title, "dependencies": object{"mode": "all", "itemIds": []string{}}}
}
func (f *sdlcFixture) card(result object) string {
	return f.path + "/work-items/" + result["item"].(object)["current"].(object)["workItemId"].(string)
}
func completeItem(view object) object {
	return object{"ticket": view["ticket"], "expected": view["current"], "transition": object{"event": "complete", "targetNodeId": "end"}, "reason": "人工完成"}
}

func (f *sdlcFixture) counts() [5]int {
	f.t.Helper()
	var n [5]int
	if err := f.owner.QueryRow(f.t.Context(), `SELECT (SELECT count(*) FROM work_items),(SELECT count(*) FROM stage_visits),
 (SELECT count(*) FROM operation_receipts),(SELECT count(*) FROM audit_logs),(SELECT count(*) FROM outbox_events)`).Scan(&n[0], &n[1], &n[2], &n[3], &n[4]); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *sdlcFixture) checkOperation(result object, action string) string {
	f.t.Helper()
	receipt := result["receipt"].(object)
	path := f.path + "/operations/" + receipt["operationId"].(string)
	got := f.call(200, f.dev, path, "", "", nil)
	if got["operationId"] != receipt["operationId"] || got["receiptId"] != receipt["receiptId"] ||
		got["resourceId"] != result["item"].(object)["current"].(object)["workItemId"] ||
		got["ticketId"] != f.tid || got["action"] != action || got["state"] != "recorded" ||
		got["item"] != nil || f.tag == "" {
		f.t.Fatal("unexpected work item receipt")
	}
	return path
}

func (f *sdlcFixture) interruptOutbox() {
	f.sql(`CREATE FUNCTION break_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'interrupt'; END $$;
 CREATE TRIGGER interrupt BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION break_event()`)
}

func (f *sdlcFixture) revokeDeveloper() {
	f.sql("UPDATE member_roles SET role='viewer' WHERE workspace_id=$1 AND role='developer'", f.ws)
}

func TestSDLCD01Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	path, tag := f.path+"/tickets/"+f.tid+"/work-items", f.tag
	root := t.TempDir()
	t.Setenv("AIREDALE_REPOSITORY_ROOT", root)
	dir := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
		t.Fatal(err)
	}
	config := object{"name": "Synthetic", "mode": "local", "locator": dir, "baseBranch": "main", "purpose": "fixture", "stack": []string{}, "dependencies": []string{},
		"rules": []object{{"action": "read", "effect": "allow", "pathPattern": "**", "riskFloor": 0, "sources": []string{}, "modules": []string{}, "keywords": []string{}}}}
	repo, otherRepo := id(), id()
	for ws, rid := range map[string]string{f.ws: repo, f.ws2: otherRepo} {
		f.sql("INSERT INTO repositories(organization_id,workspace_id,id,mode,config) SELECT organization_id,id,$2,'local',$3 FROM workspaces WHERE id=$1", ws, rid, config)
	}
	body := f.create("internal")
	body["assigneeId"] = f.user
	body["repositoryIds"] = []string{otherRepo}
	f.call(404, f.dev, path, "", tag, body)
	body["repositoryIds"] = []string{repo}
	f.call(428, f.dev, path, "", "", body)
	f.call(412, f.dev, path, "", `"stale"`, body)
	f.call(403, f.viewer, path, "", tag, body)
	before := f.counts()
	f.interruptOutbox()
	f.call(503, f.dev, path, "create", tag, body)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if f.counts() != before {
		t.Fatal("partial commit")
	}
	created := f.call(201, f.dev, path, "create", tag, body)
	card := f.card(created)
	f.board(f.dev, "?filter=requires_me&include=responsibility&search=internal", 1)
	f.sql("UPDATE repositories SET config=jsonb_set(config,'{rules,0,effect}',to_jsonb('deny'::text)) WHERE id=$1", repo)
	f.board(f.dev, "?filter=requires_me&include=responsibility&search=internal", 0)
	f.sql("UPDATE repositories SET config=$2 WHERE id=$1", repo, config)
	f.checkTicketCards(2)
	if hash(created) != hash(f.call(201, f.dev, path, "create", tag, body)) {
		t.Fatal("create replay")
	}
	body["title"] = "changed"
	f.call(409, f.dev, path, "create", tag, body)
	body["title"] = "internal"
	f.call(403, f.other, card, "", "", nil)
	f.call(404, f.other, "/workspaces/"+f.ws2+card[len(f.path):], "", "", nil)
	f.call(403, f.reporter, card, "", "", nil)
	viewer := f.call(200, f.viewer, card, "", "", nil)
	if viewer["assignee"] != nil || len(viewer["allowedActions"].([]any))+len(viewer["nextSteps"].([]any)) != 0 {
		t.Fatal("viewer projection")
	}
	view := f.call(200, f.dev, card, "", "", nil)
	if view["assignee"] != f.user || !slices.Contains(view["allowedActions"].([]any), any("submit")) || len(view["nextSteps"].([]any)) != 0 {
		t.Fatal("developer projection")
	}
	f.call(409, f.dev, card+"/transitions", "", f.tag, completeItem(view))
	view = f.submit(card)
	assignedTag := f.tag
	// A second developer can see the card but cannot act for its assignee.
	f.sql("UPDATE member_roles SET role='developer' WHERE workspace_id=$1 AND role='viewer'", f.ws)
	unassigned := f.call(200, f.viewer, card, "", "", nil)
	if unassigned["assignee"] != f.user || len(unassigned["allowedActions"].([]any)) != 0 {
		t.Fatal("non-assignee permissions")
	}
	f.call(403, f.viewer, card+"/transitions", "assigned", f.tag, completeItem(unassigned))
	createOp := f.checkOperation(created, "createWorkItem")
	f.call(404, f.viewer, createOp, "", "", nil)
	second := "/workspaces/" + f.ws2 + "/tickets/" + f.tid2
	alt := f.create("internal")
	alt["ticket"] = f.parent(f.other, second)
	alt["repositoryIds"] = []string{otherRepo}
	f.call(201, f.other, second+"/work-items", "create", f.tag, alt)
	transitioned := f.call(200, f.dev, card+"/transitions", "assigned", assignedTag, completeItem(view))
	transitionOp := f.checkOperation(transitioned, "transitionWorkItem")
	f.call(404, f.viewer, transitionOp, "", "", nil)
	replay := f.call(201, f.dev, path, "create", tag, body)
	if hash(created["receipt"]) != hash(replay["receipt"]) || replay["item"].(object)["state"] != "completed" {
		t.Fatal("replay returned stale projection")
	}
	f.sql("UPDATE repositories SET config=jsonb_set(config,'{rules,0,effect}',to_jsonb('deny'::text)) WHERE id=$1", repo)
	f.board(f.dev, "?search=internal", 0)
	f.checkTicketCards(1)
	f.call(404, f.dev, createOp, "", "", nil)
	f.call(404, f.dev, transitionOp, "", "", nil)
	f.call(404, f.dev, card, "", "", nil)
	f.call(404, f.dev, path, "create", tag, body)
	f.sql("UPDATE repositories SET config=$2 WHERE id=$1", repo, config)
	f.checkOperation(created, "createWorkItem")
	f.sql("UPDATE source_bindings SET enabled=false WHERE workspace_id=$1", f.ws)
	f.call(404, f.dev, createOp, "", "", nil)
	f.call(404, f.dev, transitionOp, "", "", nil)
	f.call(404, f.dev, card, "", "", nil)
	f.call(404, f.dev, path, "create", tag, body)
	f.sql("UPDATE source_bindings SET enabled=true WHERE workspace_id=$1", f.ws)
	f.revokeDeveloper()
	f.call(403, f.dev, path, "create", tag, body)
	f.call(404, f.dev, createOp, "", "", nil)
}

func TestSDLCD02Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	path, tag := f.path+"/tickets/"+f.tid+"/work-items", f.tag
	a := f.card(f.call(201, f.dev, path, "a", tag, f.create("A")))
	f.call(412, f.dev, path, "b", tag, f.create("B"))
	b := f.add("B")
	f.submit(a)
	f.submit(b)
	av := f.call(200, f.dev, a, "", "", nil)
	at := f.tag
	bv := f.call(200, f.dev, b, "", "", nil)
	bt := f.tag
	step := completeItem(av)
	tr := a + "/transitions"
	f.call(412, f.dev, tr, "", bt, step)
	stale := f.call(200, f.dev, a, "", "", nil)
	stale["current"].(object)["visit"].(object)["visitId"] = id()
	f.call(412, f.dev, tr, "", at, completeItem(stale))
	step["expected"] = bv["current"]
	f.call(412, f.dev, tr, "", at, step)
	step = completeItem(av)
	step["transition"].(object)["event"] = "skip"
	f.call(409, f.dev, tr, "", at, step)
	step = completeItem(av)
	before := f.counts()
	f.interruptOutbox()
	f.call(503, f.dev, tr, "finish", at, step)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if f.counts() != before || hash(f.call(200, f.dev, a, "", "", nil)) != hash(av) || f.tag != at {
		t.Fatal("partial transition")
	}
	result := f.call(200, f.dev, tr, "finish", at, step)
	transitionOp := f.checkOperation(result, "transitionWorkItem")
	if result["item"].(object)["state"] != "completed" || hash(result) != hash(f.call(200, f.dev, tr, "finish", at, step)) {
		t.Fatal("transition replay")
	}
	f.call(412, f.dev, tr, "", at, step)
	if hash(f.call(200, f.dev, b, "", "", nil)) != hash(bv) || f.tag != bt {
		t.Fatal("unrelated item invalidated")
	}
	f.call(200, f.dev, b+"/transitions", "finish", bt, completeItem(bv))
	var ok bool
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*)=6 AND (SELECT count(*) FROM stage_visits WHERE work_item_id::text IN ($1,$2))=4 AND
 bool_and(e.id::text=e.payload->>'eventId' AND e.topic=e.payload->>'kind' AND NOT e.payload?'title' AND e.payload->'current'=r.result#>'{item,current}')
 FROM outbox_events e JOIN operation_receipts r ON r.id=e.receipt_id JOIN audit_logs a ON a.id=r.id WHERE e.topic LIKE 'work_item.%' AND e.payload#>>'{current,workItemId}' IN ($1,$2)`, av["current"].(object)["workItemId"], bv["current"].(object)["workItemId"]).Scan(&ok); err != nil || !ok {
		t.Fatal("receipt/audit/event mismatch", err)
	}
	f.manualActions()
	f.itemStop()
	c := f.add("C")
	f.submit(c)
	cv := f.call(200, f.dev, c, "", "", nil)
	ct := f.tag
	dep := f.create("dependent")
	dep["dependencies"] = object{"mode": "any", "itemIds": []string{cv["current"].(object)["workItemId"].(string)}}
	f.parent(f.dev, f.path+"/tickets/"+f.tid)
	d := f.card(f.call(201, f.dev, path, "d", f.tag, dep))
	dv := f.call(200, f.dev, d, "", "", nil)
	if dv["state"] != "waiting_dependency" {
		t.Fatal("dependency bypass")
	}
	f.call(409, f.dev, d+"/transitions", "", f.tag, completeItem(dv))
	beforeDep := dv["current"]
	f.call(200, f.dev, c+"/actions", "", ct, object{"ticket": cv["ticket"], "expected": cv["current"], "action": "takeover", "reason": "接手"})
	dv = f.call(200, f.dev, d, "", "", nil)
	if hash(beforeDep) == hash(dv["current"]) || len(dv["allowedActions"].([]any)) != 0 {
		t.Fatal("dependency not fenced")
	}
	cv = f.submit(c)
	f.call(200, f.dev, c+"/transitions", "", f.tag, completeItem(cv))
	dv = f.call(200, f.dev, d, "", "", nil)
	if dv["state"] != "waiting_human" || !slices.Contains(dv["allowedActions"].([]any), any("submit")) {
		t.Fatal("dependency still blocked")
	}
	dv = f.submit(d)
	dt := f.tag
	f.sql("UPDATE tickets SET control_version=control_version+1,control='awaiting_human',write_blocked=true WHERE id=$1", f.tid)
	f.call(412, f.dev, d+"/transitions", "", dt, completeItem(dv))
	blocked := f.call(200, f.dev, d, "", "", nil)
	f.call(409, f.dev, d+"/transitions", "", f.tag, completeItem(blocked))
	f.revokeDeveloper()
	f.call(403, f.dev, tr, "finish", at, step)
	f.call(404, f.dev, transitionOp, "", "", nil)
}

func TestSDLCInput(t *testing.T) {
	ticket := object{"ticketId": id(), "workflowVersionId": id(), "sourceRevision": "1", "inputRevision": "i1", "controlVersion": 1, "round": 1}
	visit := object{"visitId": id(), "sequence": 1, "nodeId": "work", "enteredAt": "2026-12-31T12:00:00+00:00"}
	current := object{"workItemId": id(), "inputRevision": "i1", "controlVersion": 1, "visit": visit}
	validate := func(body object, create bool, want int) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if v := recover(); v != nil {
				if p, ok := v.(failure); !ok || statusOf(p.err) != want {
					t.Fatalf("unexpected input failure: %v", v)
				}
			} else if want != 200 {
				t.Fatal("invalid input accepted")
			}
		}()
		q := request{r: httptest.NewRequest("POST", "/", bytes.NewReader(raw)), op: "transitionWorkItem"}
		if create {
			q.op = "createWorkItem"
		}
		q.r.Header.Set("Idempotency-Key", id())
		q.parse(httptest.NewRecorder())
		validateItemInput(q.input, create)
	}
	body := completeItem(object{"ticket": ticket, "current": current})
	validate(body, false, 200)
	visit["sequence"] = 0
	validate(body, false, 400)
	deps := object{"mode": "all", "itemIds": []string{}}
	create := object{"ticket": ticket, "title": "工作", "dependencies": deps}
	validate(create, true, 200)
	deps["mode"] = "any"
	validate(create, true, 400)
}
