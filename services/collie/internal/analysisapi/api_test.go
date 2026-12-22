package analysisapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/agentadmin"
	"collie/internal/analysis"
	"collie/internal/integration/mcp"
	"collie/internal/queue"
	"collie/internal/repository"
	"collie/internal/source"
	"collie/internal/ticket"
	"collie/internal/workflow"
	"collie/internal/workspace"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInput(t *testing.T) {
	if n, e := costUnits("92233720368.54775807"); n != 1<<63-1 || e != nil {
		t.Fatal(n, e)
	}
	v := analysis.Policy{Mode: "observe", AutoScore: 8, MaxAttempts: 1, MaxParallel: 1, Minutes: 1, QuestionsPerRound: 1, CostLimit: "0", Routes: []analysis.RoleRoute{{Role: "pm", DefinitionID: id()}}}
	b, _ := json.Marshal(v)
	for _, bad := range []string{strings.Replace(string(b), `"enabled":false,`, "", 1), strings.Replace(string(b), `"enabled":false`, `"enabled":null`, 1), strings.Replace(string(b), `"role"`, `"protocol":"bridge","role"`, 1), strings.Replace(string(b), `"role"`, `"role":"pm","role"`, 1), strings.Replace(string(b), `"0"`, `"92233720368.54775808"`, 1)} {
		if _, e := decode(httptest.NewRequest("PUT", "/", strings.NewReader(bad))); e == nil {
			t.Fatal(bad)
		}
	}
}

type fake struct{ hidden bool }

func (f *fake) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	if f.hidden || r.Project != "demo" || r.Actor != "verified" {
		return source.Snapshot{}, source.Hidden
	}
	return source.Snapshot{TicketID: r.ExternalID, ReporterRef: "verified", Summary: "demo", Description: "body", Version: "r2", ETag: `"opaque"`, Control: "active", SourceState: "open", Status: "open"}, nil
}

func TestFresh(t *testing.T) {
	pw := os.Getenv("T17_FRESH")
	if pw == "" {
		t.Skip("run test-postgres.sh")
	}
	ctx := context.Background()
	p, e := pgxpool.New(ctx, "postgres://collie_app:"+pw+"@127.0.0.1:5432/collie?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("fresh database required", e)
	}
	org, ws, admin := id(), id(), id()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	scope := func() {
		exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, admin)
	}
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	scope()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	for _, role := range []string{"admin", "reporter", "reviewer", "developer", "viewer"} {
		u, om, wm := id(), id(), id()
		if role == "admin" {
			u = admin
		}
		exec("select set_config('app.user_id',$1,true)", u)
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", u)
		sum := sha256.Sum256([]byte(role))
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '5 minutes')", id(), u, base64.RawURLEncoding.EncodeToString(sum[:]))
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
		if role == "admin" {
			exec("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'site','verified',now())", id(), org, ws, wm)
		}
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), org, ws, wm, role)
	}
	scope()
	conn := id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','demo','https://example.invalid','site',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{read,sync,comment}')", id(), org, ws, conn)
	ai, grant, instruction, bridge, externalGrant := id(), id(), id(), id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','fake','https://fake.invalid','fake',true,'healthy')", ai, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{invoke}')", grant, org, ws, ai)
	exec("insert into instructions values($1,now(),$2,$3,'pm',1,'demo','{}','{}','{}')", instruction, org, ws)
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'bridge','bridge','https://bridge.invalid','bridge',true,'healthy')", bridge, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'bridge','{invoke}')", externalGrant, org, ws, bridge)
	commit := func() {
		if e := tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
	}
	begin := func() {
		tx, e = p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		scope()
	}
	commit()
	mux := http.NewServeMux()
	f := &fake{}
	pins := workflow.Pins{}
	cfg := ticket.Config{Reader: f, Reviews: pins.Reviews()}
	ticket.Register(mux, p, cfg)
	Register(mux, p, cfg)
	agentadmin.Register(mux, p)
	workspace.RegisterConnections(mux, p)
	repository.Register(mux, p, cfg)
	call := func(role, method, path, tag, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/workspaces/"+ws+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+role)
		if tag != "" {
			r.Header.Set("If-Match", tag)
		}
		if method == "POST" {
			r.Header.Set("Idempotency-Key", id())
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s %d %s", role, path, w.Code, w.Body)
		}
		return w
	}
	const path = "/analysis-policy"
	call("viewer", "GET", path, "", "", 403)
	call("unknown", "GET", path, "", "", 401)
	w := call("admin", "GET", path, "", "", 200)
	var v analysis.PolicyView
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.PolicyRevision != "0" || v.Policy.Enabled || v.Policy.MaxRounds != 2 || v.Policy.QuestionsPerRound != 3 {
		t.Fatal(v)
	}
	tag := w.Header().Get("ETag")
	var manual analysis.Receipt
	if json.Unmarshal(call("reporter", "POST", "/tickets", "", `{"summary":"manual","description":"body"}`, 202).Body.Bytes(), &manual) != nil {
		t.Fatal("manual ticket")
	}
	ticketPath := "/tickets/" + manual.ResourceID
	manualTag := call("reporter", "GET", ticketPath, "", "", 200).Header().Get("ETag")
	call("reporter", "POST", ticketPath+"/messages", manualTag, `{"visibility":"public","body":"update"}`, 202)

	vault, e := pgxpool.New(ctx, "postgres://collie_vault:"+os.Getenv("T17_VAULT")+"@127.0.0.1:5432/collie?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	defer vault.Close()
	ref := id()
	vs := source.Scope{Pool: vault, Org: org, Workspace: ws, User: admin}
	if e = vs.Within(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'synthetic','1','synthetic-ref')", ref, org)
		return err
	}); e != nil {
		t.Fatal(e)
	}
	begin()
	exec("update connections set secret_id=$1 where id=$2", ref, ai)
	commit()
	create := func(path, tag, body string) map[string]any {
		var out map[string]any
		if json.Unmarshal(call("admin", "POST", path, tag, body, 200).Body.Bytes(), &out) != nil {
			t.Fatal(path)
		}
		return out
	}
	register := func(grant, protocol string) (string, string) {
		provider := create("/agent-providers", "", fmt.Sprintf(`{"kind":%q,"grantId":%q,"protocol":%q}`, map[string]string{"responses": "managed", "bridge": "external"}[protocol], grant, protocol))["resourceId"].(string)
		def := create("/agents", "", fmt.Sprintf(`{"providerId":%q,"role":"pm","capabilities":["text"],"instructionRevision":1}`, provider))["resourceId"].(string)
		return provider, def
	}
	provider, def := register(grant, "responses")
	_, external := register(externalGrant, "bridge")
	agentPath := "/agents/" + external
	pairing := create(agentPath+"/pairings", call("admin", "GET", agentPath, "", "", 200).Header().Get("ETag"), `{"instanceName":"test","concurrency":1}`)
	payload, _ := json.Marshal(map[string]any{"instanceRef": pairing["resourceId"], "code": pairing["code"]})
	for _, want := range []int{200, 401} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/agent-pairings/exchange", strings.NewReader(string(payload))))
		if rec.Code != want {
			t.Fatal("pair exchange", rec.Code)
		}
		if want == 200 {
			var token struct{ Credential string }
			if json.Unmarshal(rec.Body.Bytes(), &token) != nil || token.Credential == "" {
				t.Fatal("missing credential")
			}
			server := mcp.Server{Store: agent.Store{DB: p}}
			if server.Scope.OrganizationID.Scan(org) != nil || server.Scope.WorkspaceID.Scan(ws) != nil || server.Scope.UserID.Scan(admin) != nil {
				t.Fatal("scope")
			}
			for _, body := range []string{`{"jsonrpc":"2.0","id":1,"method":"initialize"}`, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"task_list","arguments":{"cursor":""}}}`} {
				r := httptest.NewRequest("POST", "/bridge", strings.NewReader(body))
				r.Header.Set("Authorization", "Bearer "+token.Credential)
				reply := httptest.NewRecorder()
				server.ServeHTTP(reply, r)
				if reply.Code != 200 {
					t.Fatal("bridge", reply.Code)
				}
			}
		}
	}
	v.Policy.Enabled = true
	v.Policy.TokenBudget = 99
	v.Policy.CostLimit = "0.00000001"
	v.Policy.Routes = []analysis.RoleRoute{{Role: "pm", DefinitionID: def, Enabled: true}}
	body := func() string { b, _ := json.Marshal(v.Policy); return string(b) }
	call("developer", "PUT", path, tag, body(), 403)
	call("admin", "PUT", path, "", body(), 428)
	call("admin", "PUT", path, "W/"+tag, body(), 400)
	call("admin", "PUT", path, tag, strings.Replace(body(), def, id(), 1), 422)
	v.Policy.Routes = append(v.Policy.Routes, v.Policy.Routes[0])
	call("admin", "PUT", path, tag, body(), 422)
	v.Policy.Routes[1].Priority = 1
	call("admin", "PUT", path, tag, body(), 422)
	v.Policy.Routes = v.Policy.Routes[:1]
	w = call("admin", "PUT", path, tag, body(), 200)
	call("admin", "PUT", path, tag, body(), 412)
	tag = w.Header().Get("ETag")
	if !strings.Contains(w.Body.String(), def) || !strings.Contains(w.Body.String(), "0.00000001") {
		t.Fatal(w.Body)
	}
	rdInstruction := id()
	begin()
	exec("insert into instructions values($1,now(),$2,$3,'rd',1,'demo','{}','{read,modify}','{}')", rdInstruction, org, ws)
	commit()
	rd := create("/agents", "", fmt.Sprintf(`{"providerId":%q,"role":"rd","capabilities":["text","read","modify"],"instructionRevision":1}`, provider))["resourceId"].(string)
	v.Policy.Routes = append(v.Policy.Routes, analysis.RoleRoute{Role: "rd", DefinitionID: rd, Enabled: true})
	v.Policy.Mode = "controlled_repair"
	v.Policy.MaxRisk = 3
	v.Policy.TokenBudget = 10000
	v.Policy.CostLimit = "1"
	tag = call("admin", "PUT", path, tag, body(), 200).Header().Get("ETag")
	begin()
	exec("update organization_members set role='admin' where user_id=$1", admin)
	git := id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,'git','git','https://git.invalid','git',true,'healthy',$3)", git, org, ref)
	commit()
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", "https://git.invalid")
	testManagedPM(t, pins, source.Scope{Pool: p, Org: org, Workspace: ws, User: id()}, call, ai, provider, def, instruction, rd, rdInstruction, git)
	w = call("reporter", "POST", "/tickets", "", `{"summary":"demo","description":"demo"}`, 202)
	var receipt analysis.Receipt
	if e = json.Unmarshal(w.Body.Bytes(), &receipt); e != nil {
		t.Fatal(e)
	}
	tid := receipt.ResourceID
	view := "/tickets/" + tid + "/analysis"
	call("viewer", "GET", view, "", "", 403)
	call("reporter", "GET", view, "", "", 403)
	call("developer", "GET", "/tickets/"+id()+"/analysis", "", "", 404)
	w = call("reviewer", "GET", view, "", "", 200)
	if !strings.Contains(w.Body.String(), `"capabilities":["read","pm","rd"]`) {
		t.Fatal(w.Body)
	}
	begin()
	var version string
	if e = tx.QueryRow(ctx, "select id::text from ticket_versions where ticket_id=$1", tid).Scan(&version); e != nil {
		t.Fatal(e)
	}
	job, e := queue.ScheduleAnalysis(ctx, tx, version, "demo")
	if e != nil || job == "" {
		t.Fatal(e)
	}
	task, op, comment := id(), id(), id()
	exec(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 select $1,r.organization_id,r.workspace_id,w.id,'pm',r.version_id,r.policy_id,'fake','fake','{}','completed',now()+interval '1 minute'
 from workflow_runs r join work_items w on w.run_id=r.id where w.id=$2`, task, job)
	exec(`insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body) values($1,$2,$3,$4,$5,'pm','public','v1','why?')`, comment, org, ws, tid, op)
	exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result) values($1,$2,$3,'pm','demo','postMessage',$4,'demo','accepted','{}')`, op, org, ws, tid)
	pm := analysis.PM{Classification: "needs_information", Summary: "private", EvidenceRefs: []string{comment}, NextAction: "ask", Questions: []string{"why?"}, Delivery: &analysis.Delivery{OperationID: op, State: "delivered", ReceiptRef: "untrusted"}}
	exec(`insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route) select $1,organization_id,workspace_id,run_id,$2,'needs_information','private',$3,0,'ask' from work_items where id=$4`, id(), task, pm, job)
	commit()
	check := func(rounds int64, delivery string) {
		t.Helper()
		w := call("developer", "GET", view, "", "", 200)
		var out analysis.Analysis
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.DeliveredRounds != rounds || strings.Contains(w.Body.String(), "untrusted") || delivery == "" && out.Pm != nil || delivery != "" && (out.Pm == nil || out.Pm.Delivery == nil || out.Pm.Delivery.State != delivery) {
			t.Fatal(w.Body)
		}
	}
	check(0, "pending")
	begin()
	exec("update operation_receipts set state='recorded' where id=$1", op)
	commit()
	check(1, "delivered")
	begin()
	exec("update ticket_comments set deleted_at=now() where id=$1", comment)
	commit()
	check(1, "")
	v.Policy.Routes = []analysis.RoleRoute{}
	w = call("admin", "PUT", path, tag, body(), 200)
	if !strings.Contains(w.Body.String(), `"routes":[]`) {
		t.Fatal(w.Body)
	}
	begin()
	var ok bool
	if e = tx.QueryRow(ctx, `select (select count(*) from audit_logs where action='replaceAnalysisPolicy')=3 and not exists(select from role_routes where enabled) and (select state='cancelled' from work_items where id=$1)`, job).Scan(&ok); e != nil || !ok {
		t.Fatal(ok, e)
	}
	commit()

	src := fmt.Sprintf(`{"connectionRef":%q,"projectRef":"demo","mode":"api","trigger":{"kind":"manual"},"permissions":{"level":"comment"},"filters":{},"enabled":true}`, conn)
	w = call("admin", "POST", "/sources", "", src, 200)
	var binding struct{ ConnectionID string }
	if e = json.Unmarshal(w.Body.Bytes(), &binding); e != nil {
		t.Fatal(e)
	}
	ext := fmt.Sprintf(`{"connectionId":%q,"externalId":"42","sourceRevision":"r2"}`, binding.ConnectionID)
	w = call("admin", "POST", "/tickets", "", ext, 202)
	if e = json.Unmarshal(w.Body.Bytes(), &receipt); e != nil {
		t.Fatal(e)
	}
	view = "/tickets/" + receipt.ResourceID + "/analysis"
	call("admin", "GET", view, "", "", 200)
	f.hidden = true
	call("admin", "GET", view, "", "", 404)
}
