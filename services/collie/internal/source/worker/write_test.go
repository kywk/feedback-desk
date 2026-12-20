package worker

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

func freshWrites(t *testing.T, s source.Scope, member, provider string) {
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	run := func(q string, args ...any) {
		t.Helper()
		must(s.Within(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, q, args...); return e }))
	}
	dir := t.TempDir()
	c := fixture(s.User)
	c.Mode = "poll"
	c.Ingress = ""
	c.VerifySecretRef = ""
	c.VerifyFile = ""
	c.EvidenceFile = dir + "/approval"
	c.Delegates["9"] = Delegate{s.User, dir + "/token"}
	must(os.WriteFile(dir+"/token", []byte("fixture"), 0600))
	c.Instance = provider
	c.Provider = provider
	field, transition := "title", "close"
	if provider == "jira" {
		c.Deployment = "jira_data_center"
		c.ProbeIssue = "101"
		field, transition = "summary", "7"
	}
	const at = "2026-01-01T00:00:00Z"
	var writes atomic.Int32
	var takeover atomic.Bool
	var ticket, external atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ext := external.Load().(string)
		path := strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/rest/api/2"), "/"+ext, "/101")
		reply := func(body string) { fmt.Fprint(w, strings.ReplaceAll(body, "101", ext)) }
		if r.Method != "GET" {
			n := writes.Add(1)
			raw, _ := io.ReadAll(r.Body)
			want := `{"title":"demo"}`
			method, target := "PUT", "/api/v4/projects/7/issues/1"
			if provider == "jira" {
				want = `{"fields":{"summary":"demo"}}`
				target = "/issue/101"
			}
			if n == 2 {
				want = `{"state_event":"close"}`
				if provider == "jira" {
					want = `{"transition":{"id":"7"}}`
					target += "/transitions"
					method = "POST"
				}
			}
			if strings.TrimSpace(string(raw)) != want || path != target || r.Method != method {
				t.Error("unexpected mutation")
			}
			if n == 3 {
				panic(http.ErrAbortHandler)
			}
			if provider == "jira" {
				w.WriteHeader(204)
				return
			}
			reply(`{"id":101,"iid":1,"project_id":7,"title":"demo","state":"closed","updated_at":"2026-01-02T00:00:00Z"}`)
			return
		}
		if takeover.Swap(false) {
			e := s.Within(ctx, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, "update tickets set control='manual_takeover' where id=$1", ticket.Load())
				return e
			})
			if e != nil {
				t.Error(e)
			}
		}
		switch path {
		case "/api/v4/user":
			fmt.Fprint(w, `{"id":9,"state":"active"}`)
		case "/api/v4/projects/7":
			fmt.Fprint(w, `{"id":7,"issues_access_level":"enabled","archived":false,"permissions":{"project_access":{"access_level":30}}}`)
		case "/api/v4/issues/101", "/api/v4/projects/7/issues/1":
			reply(`{"id":101,"iid":1,"project_id":7,"title":"old","state":"opened","author":{"id":8},"confidential":false,"updated_at":"2026-01-01T00:00:00Z","created_at":"2025-01-01T00:00:00Z"}`)
		case "/api/v4/projects/7/issues/1/notes":
			fmt.Fprint(w, "[]")
		case "/myself":
			fmt.Fprint(w, `{"key":"9","active":true}`)
		case "/issue/101":
			reply(`{"id":"101","fields":{"project":{"id":"7"},"summary":"old","updated":"2026-01-01T00:00:00Z","created":"2025-01-01T00:00:00Z","reporter":{"key":"8"},"status":{"name":"Ready","statusCategory":{"key":"new"}}}}`)
		case "/issue/101/comment":
			fmt.Fprint(w, `{"startAt":0,"total":0,"comments":[]}`)
		case "/issue/101/transitions":
			fmt.Fprint(w, `{"transitions":[{"id":"7"}]}`)
		case "/issue/101/editmeta":
			fmt.Fprint(w, `{"fields":{"summary":{"operations":["set"]}}}`)
		case "/mypermissions":
			fmt.Fprint(w, `{"permissions":{"BROWSE_PROJECTS":{"havePermission":true},"ADD_COMMENTS":{"havePermission":true},"EDIT_ISSUES":{"havePermission":true},"TRANSITION_ISSUES":{"havePermission":true}}}`)
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c.Endpoint = server.URL
	org, ws := s.Org, s.Workspace
	run("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,$5,'9',now())", id(), org, ws, member, provider)
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,$3,$3,$4,$3,true,'unknown',$5)", c.Connection, org, provider, c.Endpoint, c.SecretRef)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'7','{read,comment,update}')", c.Grant, org, ws, c.Connection)
	rights := fmt.Sprintf(`{"level":"transition","fields":[%q],"transitions":[%q]}`, field, transition)
	run(`insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,$5,'poll','manual',$6,'{read,comment,update}',now(),1)`, c.Binding, org, ws, c.Grant, provider, fmt.Sprintf(`{"native":{"deployment":%q},"permissions":%s,"capabilities":%s}`, c.Deployment, rights, rights))
	w, e := build(s, []Config{c}, server.Client().Transport)
	must(e)
	file := dir + "/request"
	for i, expected := range []string{"recorded", "recorded", "reconciling", ""} {
		tid, input := id(), id()
		ticket.Store(tid)
		ext := fmt.Sprint(101 + i)
		external.Store(ext)
		run(`insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,$5,$7,$6,'8','open','intake','active',1)`, tid, org, ws, c.Binding, provider, tid, ext)
		run(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,$5,'demo','old','','{}','{}')`, input, org, ws, tid, at)
		a := attempt{Operation: id(), Workspace: ws, User: s.User, Binding: c.Binding, Actor: "9", Ticket: tid, ExternalID: ext, InputID: input, SourceRevision: at, Epoch: 1, TicketVersion: 1, Field: field, Value: json.RawMessage(`"demo"`)}
		if i == 1 {
			a.Field = ""
			a.Transition = transition
			a.Value = nil
		}
		save := func() {
			raw, e := json.Marshal(a)
			must(e)
			must(os.WriteFile(file, raw, 0600))
			must(os.WriteFile(c.EvidenceFile, fmt.Appendf(nil, `{"Writes":{%q:"%x"}}`, a.Operation, sha256.Sum256(raw)), 0600))
		}
		if i == 0 {
			a.SourceRevision = "old"
			save()
			if _, e = w.Write(ctx, file); e == nil {
				t.Fatal("stale")
			}
			a.TicketVersion = 2
			a.SourceRevision = at
			save()
			if _, e = w.Write(ctx, file); e == nil {
				t.Fatal("ticket row")
			}
			a.TicketVersion = 1
			a.Field = "description"
			save()
			if _, e = w.Write(ctx, file); e == nil {
				t.Fatal("field")
			}
			a.Field = field
			save()
			a.Value = json.RawMessage(`"tampered"`)
			raw, e := json.Marshal(a)
			must(e)
			must(os.WriteFile(file, raw, 0600))
			a.Value = json.RawMessage(`"demo"`)
			if _, e = w.Write(ctx, file); e == nil {
				t.Fatal("approval")
			}
		}
		save()
		if i == 1 {
			run("update source_bindings set filters=jsonb_set(filters,'{capabilities,level}',to_jsonb('update'::text)) where id=$1", c.Binding)
			if _, e = w.Write(ctx, file); e == nil {
				t.Fatal("unprobed transition")
			}
			run("update source_bindings set filters=jsonb_set(filters,'{capabilities,level}',to_jsonb('transition'::text)) where id=$1", c.Binding)
		}
		takeover.Store(i == 3)
		for range 2 {
			state, e := w.Write(ctx, file)
			if state != expected || (e == nil) != (expected == "recorded") {
				t.Fatalf("case %d state %q error %v writes %d", i, state, e, writes.Load())
			}
		}
		original := a.Operation
		a.Operation = id()
		save()
		if _, e = w.Write(ctx, file); e == nil {
			t.Fatal("new key replay")
		}
		if writes.Load() != int32(min(i+1, 3)) {
			t.Fatal("duplicate or missing write")
		}
		if expected != "" {
			must(s.Within(ctx, func(tx pgx.Tx) error {
				var ok bool
				return tx.QueryRow(ctx, `select true from operation_receipts where id=$1 and state=$2 and (external_ref is not null)=($2='recorded') and expected_revision=$3`, original, expected, at).Scan(&ok)
			}))
		}
	}
}
