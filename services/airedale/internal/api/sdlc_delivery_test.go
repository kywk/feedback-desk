package api

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSDLCReportingProjection(t *testing.T) {
	tid := id()
	m := object{"ticketId": tid, "displayKey": "S-1", "sourceKind": "builtin", "sourceState": "open", "reporterRef": "self", "status": "open", "progress": "received", "updatedAt": "now", "original": "private", "tasks": "private", "workItems": "private"}
	for _, q := range []*request{
		{kind: "session", actor: "self", roles: []string{"reporter"}},
		{kind: "ticket", actor: "self"},
		{kind: "api", actor: "self", roles: []string{"developer"}, rpcID: 1, scopes: []string{"tickets:write"}},
	} {
		for _, detail := range []bool{false, true} {
			got := q.present(m, detail)
			p := got["publicProgress"].(object)
			if len(got) != 4 || got["ticketId"] != tid || p["stage"] != "received" || !slices.Equal(p["allowedActions"].([]string), []string{"reply", "supplement", "help"}) {
				t.Fatal(got)
			}
		}
	}
}

func TestSDLCManualInput(t *testing.T) {
	v := object{"resultId": id(), "revision": int64(1)}
	pub := object{"version": v, "summary": "approved"}
	d := object{"target": "local", "verification": "passed", "confirmed": true, "results": []object{v}, "publicResults": []object{pub}}
	m := object{"action": "request_confirmation", "body": "answer", "delivery": d}
	confirmationInput(m)
	reject := func(f func()) {
		t.Helper()
		defer func() {
			p, ok := recover().(failure)
			if !ok || statusOf(p.err) != 400 {
				t.Fatal("invalid input accepted")
			}
		}()
		f()
	}
	pub["version"] = object{"resultId": v["resultId"], "revision": int64(2)}
	reject(func() { confirmationInput(m) })
	pub["version"] = v
	d["results"] = []object{v, v}
	reject(func() { confirmationInput(m) })
	for _, outcome := range []string{"help", "resolved", "unresolved"} {
		reject(func() { acceptanceInput(object{"outcome": outcome, "publicResultIds": []string{id()}}) })
	}
}

func TestSDLCManualPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	create := func(key string) string {
		m := object{"summary": "Synthetic", "description": "private input"}
		first := f.call(202, f.reporter, f.path+"/tickets", key, "", m)
		again := f.call(202, f.reporter, f.path+"/tickets", key, "", m)
		if hash(first) != hash(again) {
			t.Fatal("intake replay")
		}
		return f.path + "/tickets/" + first["ticketId"].(string)
	}
	get := func(auth, path string) object { return f.call(200, auth, path, "", "", nil) }
	pair := func(path string) (string, string) {
		detail := get(f.dev, path)
		cards := detail["workItems"].([]any)
		if len(cards) != 1 || len(detail["tasks"].([]any)) != 0 || !slices.Contains(detail["allowedActions"].([]any), any("create_work_item")) {
			t.Fatal("manual intake")
		}
		a := f.card(object{"item": cards[0]})
		f.ticket = f.parent(f.dev, path)
		b := f.card(f.call(201, f.dev, path+"/work-items", "", f.tag, f.create("Synthetic B")))
		return a, b
	}
	submit := func(view object) object {
		return object{"action": "submit", "ticket": view["ticket"], "expected": view["current"], "result": object{"summary": "private result", "changes": "private changes", "tests": "private tests"}}
	}
	complete := func(path string, view object, tag string) object {
		t.Helper()
		f.call(200, f.dev, path+"/actions", "", tag, submit(view))
		view = get(f.dev, path)
		records := view["detail"].(object)["results"].([]any)
		v := records[len(records)-1].(object)["version"].(object)
		f.call(200, f.dev, path+"/transitions", "", f.tag, completeItem(view))
		return v
	}
	path := create("manual")
	a, b := pair(path)
	get(f.reporter, path)
	f.call(409, f.reporter, path+"/acceptance", "", f.tag, object{"outcome": "resolved"})
	av := get(f.dev, a)
	at := f.tag
	bv := get(f.dev, b)
	bt := f.tag
	va := complete(a, av, at)
	delivery := object{"target": "synthetic", "verification": "checked", "confirmed": true, "results": []object{va}, "publicResults": []object{{"version": va, "summary": "Approved result"}}}
	invite := object{"action": "request_confirmation", "body": "Approved answer", "delivery": delivery}
	get(f.dev, path)
	stale := f.tag
	f.call(409, f.dev, path+"/actions", "", stale, object{"action": "request_confirmation", "body": "No evidence"})
	f.call(409, f.dev, path+"/actions", "", stale, invite)
	vb := complete(b, bv, bt)
	f.call(412, f.dev, path+"/actions", "", stale, invite)
	get(f.dev, path)
	tag := f.tag
	f.call(409, f.dev, path+"/actions", "", tag, invite)
	delivery["results"] = []object{va, vb}
	f.call(202, f.dev, path+"/actions", "invite", tag, invite)
	f.call(202, f.dev, path+"/actions", "invite", tag, invite)
	public := get(f.reporter, path)
	p := public["publicProgress"].(object)
	results := p["results"].([]any)
	raw, _ := json.Marshal(public)
	if len(public) != 4 || p["stage"] != "waiting_confirmation" || p["approvedSummary"].(object)["text"] != "Approved answer" || len(results) != 1 || strings.Contains(string(raw), "private") || strings.Contains(string(raw), va["resultId"].(string)) {
		t.Fatal("unsafe or incomplete public projection")
	}
	publicID := results[0].(object)["publicId"].(string)
	tag = f.tag
	ret := object{"outcome": "unresolved", "comment": "revise A", "publicResultIds": []string{id()}}
	f.call(409, f.reporter, path+"/acceptance", "", tag, ret)
	ret["publicResultIds"] = []string{publicID}
	f.call(202, f.reporter, path+"/acceptance", "", tag, ret)
	if get(f.dev, b)["state"] != "completed" || get(f.dev, path)["delivery"].(object)["acceptance"] != "returned" {
		t.Fatal("unrelated card returned")
	}
	av = get(f.dev, a)
	va = complete(a, av, f.tag)
	delivery["results"] = []object{va, vb}
	delete(delivery, "publicResults")
	get(f.dev, path)
	f.call(202, f.dev, path+"/actions", "", f.tag, invite)
	get(f.reporter, path)
	tag = f.tag
	f.call(409, f.reporter, path+"/acceptance", "", tag, ret)
	f.call(202, f.reporter, path+"/acceptance", "", tag, object{"outcome": "resolved"})
	final := get(f.dev, path)
	if final["sourceState"] != "closed" || final["round"] != float64(2) || final["delivery"].(object)["acceptance"] != "accepted" || get(f.reporter, path)["publicProgress"].(object)["stage"] != "accepted" {
		t.Fatal("manual acceptance")
	}
	f.call(409, f.reporter, path+"/supplements", "", f.tag, object{"body": "late"})
	for _, row := range get(f.reporter, f.path+"/tickets")["items"].([]any) {
		if len(row.(object)) != 4 || row.(object)["publicProgress"] == nil {
			t.Fatal("unsafe list")
		}
	}

	t.Run("help", func(t *testing.T) {
		f.t = t
		path := create("help")
		a, b := pair(path)
		av := get(f.dev, a)
		at := f.tag
		bv := get(f.dev, b)
		bt := f.tag
		get(f.reporter, path)
		tag := f.tag
		help := object{"outcome": "help"}
		first := f.call(202, f.reporter, path+"/acceptance", "help", tag, help)
		if first["control"] != "awaiting_human" || first["controlVersion"] != float64(2) || hash(first) != hash(f.call(202, f.reporter, path+"/acceptance", "help", tag, help)) {
			t.Fatal("help fence")
		}
		f.call(412, f.dev, a+"/actions", "", at, submit(av))
		f.call(412, f.dev, b+"/transitions", "", bt, completeItem(bv))
		var ok bool
		if err := f.owner.QueryRow(t.Context(), `SELECT write_blocked AND NOT EXISTS(SELECT FROM tasks) AND NOT EXISTS(SELECT FROM providers) FROM tickets WHERE id=$1`, first["ticketId"]).Scan(&ok); err != nil || !ok {
			t.Fatal("AI dependency or missing fence", err)
		}
	})
}

// Exercise the reporter boundary independently of the internal card API.
func TestSDLCHelpPostgres(t *testing.T) {
	if os.Getenv("AIREDALE_SDLC_EMPTY_DB") != "1" {
		t.Skip("requires isolated empty database")
	}
	ctx := t.Context()
	p, err := pgxpool.New(ctx, "host=/var/run/postgresql dbname=airedale user=airedale_app")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	a := Account{Login: "reporter", DisplayName: "Reporter", Password: token()}
	init, err := bootstrap(ctx, p, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "S", Admin: Account{Login: "admin", DisplayName: "Admin", Password: token()}, Members: []Account{a}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	f := sdlcFixture{t: t, h: handler(p)}
	ws := init["workspaceId"].(string)
	auth := f.call(200, "", "/auth/local", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
	f.call(200, auth, "/auth/session", "", "", nil)
	auth = f.call(200, auth, "/auth/session/workspace", "", f.tag, object{"workspaceId": ws})["accessToken"].(string)
	base := "/workspaces/" + ws
	created := f.call(202, auth, base+"/tickets", "", "", object{"summary": "Synthetic", "description": "private"})
	path := base + "/tickets/" + created["ticketId"].(string)
	before := f.call(200, auth, path, "", "", nil)
	tag := f.tag
	if len(before) != 4 || before["publicProgress"].(object)["stage"] != "received" {
		t.Fatal("reporter projection")
	}
	help := object{"outcome": "help"}
	result := f.call(202, auth, path+"/acceptance", "help", tag, help)
	if result["control"] != "awaiting_human" || result["controlVersion"] != float64(2) || hash(result) != hash(f.call(202, auth, path+"/acceptance", "help", tag, help)) {
		t.Fatal("help did not fence exactly once")
	}
	f.call(412, auth, path+"/supplements", "", tag, object{"body": "stale"})
	after := f.call(200, auth, path, "", "", nil)
	if f.tag == tag || after["publicProgress"].(object)["stage"] != "processing" {
		t.Fatal("stale progress")
	}
	changes := f.call(200, auth, base+"/changes", "", "", nil)["changes"].([]any)
	if len(changes) != 2 || changes[1].(object)["publicProgress"] == nil {
		t.Fatal("missing public change")
	}
	history := f.call(200, auth, path+"/acceptance", "", "", nil)["items"].([]any)
	if len(history) != 1 || history[0].(object)["outcome"] != "help" {
		t.Fatal("duplicate acceptance")
	}
}

// Legacy dialogue scenarios also use the public manual path to open a
// confirmation. A reply may cancel the invitation without changing the input.
func manualConfirmation(t *testing.T, ws, path, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	get := func(path string) object { return call(200, "GET", path, team, "", "", nil) }
	cards := get(path)["workItems"].([]any)
	if len(cards) != 1 {
		t.Fatal("expected a single manual card")
	}
	item := ws + "/work-items/" + cards[0].(object)["current"].(object)["workItemId"].(string)
	view := get(item)
	if view["state"] != "completed" {
		call(200, "POST", item+"/actions", team, "", *tag, object{"action": "submit", "ticket": view["ticket"], "expected": view["current"], "result": object{"summary": "fixture", "tests": "verified"}})
		view = get(item)
		call(200, "POST", item+"/transitions", team, "", *tag, completeItem(view))
	}
	results := view["detail"].(object)["results"].([]any)
	var version object
	for _, raw := range results {
		r := raw.(object)
		if r["valid"] == true {
			version = r["version"].(object)
		}
	}
	if version == nil {
		t.Fatal("missing result")
	}
	get(path)
	call(202, "POST", path+"/actions", team, "", *tag, object{"action": "request_confirmation", "body": "verify", "delivery": object{"target": "fixture", "confirmed": true, "verification": "checked", "results": []object{version}}})
}
