package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ticketFixture installs one workspace with an engineer and one report, which
// provisions the native binding. seed runs as the cluster owner.
func ticketFixture(b testing.TB, members ...Account) (list func(string) object, seed func(string), org, ws string) {
	b.Helper()
	ctx := b.Context()
	open := func(user string) *pgxpool.Pool {
		p, err := pgxpool.New(ctx, "host=/var/run/postgresql dbname=airedale user="+user)
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(p.Close)
		return p
	}
	app, owner := open("airedale_app"), open("postgres")
	admin := Account{Login: "admin", DisplayName: "Admin", Password: token()}
	init, err := bootstrap(ctx, app, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "bench", KeyPrefix: "B", Admin: admin, Members: members}, "fixture")
	if err != nil {
		b.Fatal(err)
	}
	h := handler(app)
	var tag, auth string
	call := func(want int, method, path string, body object) object {
		b.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &buf)
		r.Header.Set("Idempotency-Key", id())
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if tag != "" && method != "GET" {
			r.Header.Set("If-Match", tag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			b.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		var out object
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			b.Fatal("invalid response")
		}
		return out
	}
	exec := func(sql string, args ...any) {
		b.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			b.Fatal(err)
		}
	}
	org, ws = init["organizationId"].(string), init["workspaceId"].(string)
	exec(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,$1,$2,id,'developer' FROM workspace_members WHERE workspace_id=$2`, org, ws)
	auth = call(200, "POST", "/auth/local", object{"login": admin.Login, "password": admin.Password})["accessToken"].(string)
	call(200, "GET", "/auth/session", nil)
	auth = call(200, "POST", "/auth/session/workspace", object{"workspaceId": ws})["accessToken"].(string)
	call(200, "GET", "/workspaces/"+ws, nil)
	call(200, "PUT", "/workspaces/"+ws, object{"name": "Synthetic", "state": "active", "defaultProductId": id()})
	tag = ""
	path := "/workspaces/" + ws + "/tickets"
	call(202, "POST", path, object{"summary": "seed", "description": "seed"})
	list = func(query string) object {
		b.Helper()
		return call(200, "GET", path+"?"+query, nil)
	}
	return list, func(sql string) { b.Helper(); exec(sql) }, org, ws
}

// Run with: sh internal/api/test.sh bench
// 5,000 native tickets with two public messages each, assigned across 50
// members with every fifth ticket edited, listed by an engineer.
func BenchmarkTicketsPostgres(b *testing.B) {
	if os.Getenv("AIREDALE_TICKET_BENCH_DB") != "1" {
		b.Skip("run sh internal/api/test.sh bench")
	}
	members := make([]Account, 49)
	for i := range members {
		members[i] = Account{Login: fmt.Sprintf("member-%d", i), DisplayName: "Member", Password: token()}
	}
	list, exec, org, ws := ticketFixture(b, members...)
	exec(fmt.Sprintf(benchSeed, org, ws))
	exec("VACUUM ANALYZE")
	for _, c := range []struct{ name, query string }{
		{"first", ""}, {"keyword", "&keyword=ticket%20499"}, {"unread", "&unread=true"},
		{"progress", "&progress=waiting_input"}, {"received", "&progress=received"},
		{"awaiting", "&awaitingHuman=true"},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if len(list("limit=50" + c.query)["items"].([]any)) == 0 {
					b.Fatal("empty page")
				}
			}
		})
	}
}

const benchSeed = `CREATE TEMP TABLE seed AS
 SELECT n, overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS id,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS item,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS visit,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS receipt
 FROM generate_series(1,5000) n;
INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state)
 SELECT receipt,'%[1]s','%[2]s','bench',receipt,receipt::text,'createTicket',id::text,'bench','recorded' FROM seed;
INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at,created_at,product_id)
 SELECT id,'%[1]s','%[2]s','S-'||n,'bench','ticket '||n,repeat('synthetic ',40),'{}','open',false,false,1,
 now()-n*interval '1 minute',now()-n*interval '1 minute',(SELECT default_product_id FROM workspaces WHERE id='%[2]s') FROM seed;
INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id)
 SELECT '%[1]s','%[2]s',s.id,b.id,'native',s.id::text,s.id FROM seed s, source_bindings b WHERE b.workspace_id='%[2]s' AND b.kind='native';
INSERT INTO tickets(organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,display_key,source_revision,input_revision,progress,control)
 SELECT '%[1]s','%[2]s',id,(SELECT active_version_id FROM workflows WHERE organization_id='%[1]s' AND workspace_id='%[2]s'),id,receipt,'S-'||n,'1','i1',CASE WHEN n%%10=0 THEN 'waiting_input' ELSE 'received' END,
 CASE WHEN n%%20=0 THEN 'awaiting_human' ELSE 'active' END FROM seed;
` + seedFirstCards + `
INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,payload)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',id,1,'ticket.created','bench',now()-n*interval '1 minute',
 jsonb_build_object('summary','ticket '||n,'description',repeat('synthetic ',40)) FROM seed;
INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,payload)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',id,2,'ticket.updated','bench',now(),
 jsonb_build_object('summary','ticket '||n,'description',repeat('edited ',40)) FROM seed WHERE n%%5=0;
UPDATE reports r SET assignee_id=m.id FROM seed s, (SELECT id,row_number() OVER (ORDER BY id)-1 AS k FROM workspace_members WHERE workspace_id='%[2]s') m
 WHERE r.id=s.id AND m.k=s.n%%50;
INSERT INTO messages(id,organization_id,workspace_id,report_id,author_ref,revision,author_kind,visibility,body)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',id,'bench',1,'reporter','public','synthetic'
 FROM seed, generate_series(1,2);`

// Both bulk fixtures run in one transaction and share the API-created workflow.
const seedFirstCards = `
INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,display_key,title,priority,processor,state,waiting_reason)
 SELECT t.organization_id,t.workspace_id,s.item,t.id,t.workflow_version_id,s.visit,t.display_key||'-1','ticket '||s.n,'P2','human','waiting_human','work'
 FROM seed s JOIN tickets t ON t.id=s.id WHERE t.organization_id='%[1]s' AND t.workspace_id='%[2]s';
INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT i.organization_id,i.workspace_id,s.visit,s.item,i.workflow_version_id,'work',1
 FROM seed s JOIN work_items i ON i.id=s.item WHERE i.organization_id='%[1]s' AND i.workspace_id='%[2]s';`
