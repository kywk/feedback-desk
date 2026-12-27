package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPairingDefinition(t *testing.T) {
	for _, tc := range []struct {
		role  string
		caps  []string
		valid bool
	}{
		{"pm", []string{"text"}, true},
		{"qa", []string{"text"}, false},
		{"reviewer", []string{"text", "read", "modify"}, false},
		{"rd", []string{"read", "text", "commit"}, true},
		{"rd", []string{"read", "text", "text"}, false},
		{"pm", []string{"read"}, false},
	} {
		t.Run(tc.role, func(t *testing.T) {
			defer func() {
				if v := recover(); v != nil {
					if f, ok := v.(failure); !ok || tc.valid || statusOf(f.err) != 400 {
						panic(v)
					}
				}
			}()
			validateDefinition(object{"role": tc.role, "capabilities": tc.caps, "providerId": id(), "instructionRevision": int64(1)})
			if !tc.valid {
				t.Fatal("accepted invalid capabilities")
			}
		})
	}
}

// Run only in a fresh local database. PGUSER provisions the synthetic
// provider. Every HTTP request uses the restricted application role.
func TestPairingPostgres(t *testing.T) {
	if os.Getenv("AIREDALE_PAIRING_EMPTY_DB") != "1" || !strings.HasPrefix(os.Getenv("PGHOST"), "/") {
		t.Skip("requires isolated empty pairing fixture")
	}
	ctx := t.Context()
	fixture, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	pool, err := pgxpool.New(ctx, "user=airedale_app")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	admin := Account{Login: "admin", DisplayName: "Admin", Password: token()}
	reporter := Account{Login: "reporter", DisplayName: "Reporter", Password: token()}
	init, err := bootstrap(ctx, pool, Setup{Organization: "Synthetic", Project: "Pair", Slug: "pair", KeyPrefix: "P", Admin: admin, Members: []Account{reporter}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	provider := id()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := fixture.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled)
 VALUES($1,$2,$3,$4,'external','bridge',true)`, init["organizationId"], init["workspaceId"], provider, id())
	h := handler(pool)
	var tag, auth string
	call := func(want int, method, path, key, match string, body object) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		if key == "" {
			key = id()
		}
		if path != "/agents/claims" {
			r.Header.Set("Idempotency-Key", key)
		}
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		tag = w.Header().Get("ETag")
		var m object
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		return m
	}
	signIn := func(admin Account) {
		auth = ""
		auth = call(200, "POST", "/auth/local", "", "", object{"login": admin.Login, "password": admin.Password})["accessToken"].(string)
		call(200, "GET", "/auth/session", "", "", nil)
		auth = call(200, "POST", "/auth/session/workspace", "", tag, object{"workspaceId": init["workspaceId"]})["accessToken"].(string)
	}
	signIn(admin)
	session := auth
	ws := "/workspaces/" + init["workspaceId"].(string)
	agents := ws + "/agents"
	call(200, "GET", agents, "", "", nil)
	def := call(200, "POST", agents, "", "", object{"role": "pm", "providerId": provider, "instructionRevision": 1, "capabilities": []string{"text"}})["resourceId"].(string)
	call(200, "GET", agents+"/"+def, "", "", nil)
	match, key, path := tag, id(), agents+"/"+def+"/pairings"
	body := object{"instanceName": "bridge", "concurrency": 1}
	call(412, "POST", path, "", `"stale"`, body)
	issued := call(200, "POST", path, key, match, body)
	if replay := call(200, "POST", path, key, match, body); len(replay) != 1 || replay["resourceId"] != issued["resourceId"] {
		t.Fatal("unsafe replay")
	}
	instance := issued["resourceId"].(string)
	auth = ""
	exchange := "/agent-pairings/exchange"
	call(401, "POST", exchange, "", "", object{"code": issued["code"], "instanceRef": id()})
	data := object{"code": issued["code"], "instanceRef": instance}
	credential := call(200, "POST", exchange, key, "", data)["credential"].(string)
	call(401, "POST", exchange, key, "", data)
	var leaked bool
	if err := fixture.QueryRow(ctx, `SELECT EXISTS(SELECT FROM operation_receipts WHERE result::text LIKE '%'||$1||'%' OR result::text LIKE '%'||$2||'%')`, issued["code"], credential).Scan(&leaked); err != nil || leaked {
		t.Fatal("unsafe receipt", err)
	}
	auth = credential
	discovery := object{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	call(200, "POST", "/agents/claims", "", "", discovery)
	exec("UPDATE providers SET enabled=false WHERE id=$1", provider)
	call(401, "POST", "/agents/claims", "", "", discovery)
	exec("UPDATE providers SET enabled=true WHERE id=$1", provider)
	signIn(reporter)
	call(403, "GET", agents, "", "", nil)
	ticket := call(202, "POST", ws+"/tickets", "", "", object{"summary": "Pair", "description": "Synthetic", "labels": []string{"test"}})["resourceId"]
	task := id()
	exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT t.organization_id,t.workspace_id,$1,t.id,t.round,t.input_revision,t.source_revision,t.control_version,b.row_version,'synthetic_pm',$2
 FROM tickets t JOIN source_refs r ON r.id=t.source_ref_id JOIN source_bindings b ON b.id=r.binding_id WHERE t.id=$3`, task, def, ticket)
	auth = credential
	rpc := func(want int, name string, args object) object {
		t.Helper()
		return call(want, "POST", "/agents/claims", "", "", object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": name, "arguments": args}})
	}
	lease := rpc(200, "task_claim", object{"operationKey": id(), "taskId": task})["result"].(object)["structuredContent"].(object)
	heartbeat := object{"attemptId": lease["attemptId"], "leaseToken": lease["leaseToken"]}
	rpc(200, "task_heartbeat", heartbeat)
	auth = session
	resource := ws + "/agent-instances/" + instance
	call(200, "GET", resource, "", "", nil)
	call(200, "DELETE", resource, "", tag, nil)
	auth = credential
	rpc(401, "task_heartbeat", heartbeat)
	rpc(401, "task_submit", object{"attemptId": lease["attemptId"], "leaseToken": lease["leaseToken"], "operationKey": id(), "result": object{}})
	release := id()
	cleanup := object{"attemptId": lease["attemptId"], "leaseToken": lease["leaseToken"], "releaseRef": release, "stopRef": id(), "exitCode": 0}
	receipt := call(202, "POST", "/agents/cleanup", release, "", cleanup)
	if receipt["state"] != "reconciling" || call(202, "POST", "/agents/cleanup", release, "", cleanup)["receiptId"] != receipt["receiptId"] {
		t.Fatal("cleanup replay")
	}

	var fenced bool
	if err := fixture.QueryRow(ctx, `SELECT t.write_blocked AND a.phase='stopping' AND a.stop_receipt_id IS NULL FROM tasks t JOIN task_attempts a ON a.task_id=t.id WHERE t.id=$1`, task).Scan(&fenced); err != nil || !fenced {
		t.Fatal("missing revocation fence", err)
	}
	expired, code := id(), token()
	exec(`INSERT INTO agent_instances(organization_id,workspace_id,id,definition_id,instance_name,concurrency,code_digest,expires_at)
 VALUES($1,$2,$3,$4,'expired',1,$5,clock_timestamp()+interval '100 milliseconds')`, init["organizationId"], init["workspaceId"], expired, def, digest(code))
	exec("SELECT pg_sleep(0.11)")
	auth = ""
	call(401, "POST", exchange, "", "", object{"code": code, "instanceRef": expired})
	auth = session
	if call(200, "GET", ws+"/agent-instances/"+expired, "", "", nil)["state"] != "expired" {
		t.Fatal("not expired")
	}
	if call(200, "GET", resource, "", "", nil)["state"] != "revoked" {
		t.Fatal("not revoked")
	}
}
