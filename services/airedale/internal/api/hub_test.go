package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (f *sdlcFixture) hubPath() string {
	return "/organizations/" + f.call(200, f.dev, "/auth/session", "", "", nil)["organizationId"].(string) + "/me"
}

func (f *sdlcFixture) renew(auth, ws string) string {
	f.call(200, auth, "/auth/session", "", "", nil)
	return f.call(200, auth, "/auth/session/workspace", "", f.tag, object{"workspaceId": ws})["accessToken"].(string)
}

func (f *sdlcFixture) addHubZone(slug string) string {
	org := strings.TrimSuffix(f.hubPath(), "/me")
	ws := f.call(200, f.dev, org+"/workspaces", "", "", object{"name": slug, "slug": slug, "autoTriage": false})["workspaceId"].(string)
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT $1,organization_id,workspace_id,id,'developer' FROM workspace_members WHERE workspace_id=$2`, id(), ws)
	f.dev = f.renew(f.dev, ws)
	f.call(202, f.dev, "/workspaces/"+ws+"/tickets", "", "", object{"summary": "Synthetic", "description": "fixture"})
	return ws
}

func (f *sdlcFixture) assignHubCards() {
	f.sql(`UPDATE work_items i SET assignee_id=w.id,control_version=i.control_version+1 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE w.workspace_id=i.workspace_id AND o.user_id=$1 AND i.assignee_id IS NULL`, f.user)
}

func (f *sdlcFixture) writeHub(want int, auth, path, key, tag string, body object) object {
	f.t.Helper()
	method := "PUT"
	if strings.HasSuffix(path, "lookup") {
		method = "POST"
	}
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+auth)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	if tag != "" {
		r.Header.Set("If-Match", tag)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	var out object
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		f.t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
	}
	return out
}

func TestHubPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	me := f.hubPath()
	overview, fav := me+"/overview", me+"/favorites"
	get := func() object { return f.call(200, f.dev, overview, "", "", nil) }
	f.call(401, "", overview, "", "", nil)
	f.call(404, f.dev, "/organizations/"+id()+"/me/overview", "", "", nil)
	for _, query := range []string{"?userId=" + f.user, "?kind=other", "?limit=1&limit=1", "?include=alerts,alerts", "?include=health", "?cursor=abc"} {
		f.call(400, f.other, overview+query, "", "", nil)
	}
	// R11: the initial session predates workspace two.
	f.call(404, f.dev, overview, "", "", nil)
	f.dev = f.renew(f.dev, f.ws)
	f.assignHubCards()
	// R02/R06: the admin role alone grants no count. A viewer cannot inherit developer actions.
	for _, role := range []string{"viewer", "workspace_admin"} {
		f.sql("DELETE FROM member_roles WHERE workspace_id=$1 AND role<>'workspace_admin'", f.ws2)
		if role == "viewer" {
			f.sql("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) SELECT $1,organization_id,workspace_id,id,'viewer' FROM workspace_members WHERE workspace_id=$2", id(), f.ws2)
		}
		out := get()
		if amount(out, "total") != 1 {
			t.Fatal(out)
		}
		for _, raw := range asList(out["workspaces"]) {
			row := raw.(object)
			if row["workspaceId"] == f.ws2 && (row["pendingCount"] == nil) != (role == "workspace_admin") {
				t.Fatal(row)
			}
		}
	}
	f.sql("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) SELECT $1,organization_id,workspace_id,id,'developer' FROM workspace_members WHERE workspace_id=$2", id(), f.ws2)
	if amount(get(), "total") != 2 {
		t.Fatal("missing second workspace")
	}
	// R07: both source and repository denial remove the card before counting.
	cursor := f.call(200, f.dev, overview+"?limit=1", "", "", nil)["nextCursor"].(string)
	f.call(400, f.dev, overview+"?limit=1&include=alerts&cursor="+cursor, "", "", nil)
	f.sql("UPDATE source_bindings SET enabled=false WHERE workspace_id=$1", f.ws2)
	if amount(get(), "total") != 1 {
		t.Fatal("source")
	}
	f.call(400, f.dev, overview+"?limit=1&cursor="+cursor, "", "", nil)
	f.sql("UPDATE source_bindings SET enabled=true WHERE workspace_id=$1", f.ws2)
	repo := id()
	f.sql("INSERT INTO repositories(organization_id,workspace_id,id,mode,config) SELECT organization_id,id,$2,'local','{}' FROM workspaces WHERE id=$1", f.ws2, repo)
	f.sql("INSERT INTO item_repositories SELECT organization_id,workspace_id,id,$2 FROM work_items WHERE workspace_id=$1", f.ws2, repo)
	if amount(get(), "total") != 1 {
		t.Fatal("repository")
	}
	f.sql("DELETE FROM item_repositories WHERE workspace_id=$1", f.ws2)
	third := f.addHubZone("third")
	empty := get()
	if len(asList(empty["workspaces"])) != 3 || amount(asList(empty["workspaces"])[2].(object), "pendingCount") != 0 {
		t.Fatal(empty)
	}
	f.assignHubCards()
	f.dev = f.renew(f.dev, f.ws)
	for _, pair := range [][2]string{{f.dev, f.ws}, {f.other, f.ws2}} {
		path := "/workspaces/" + pair[1] + "/tickets/"
		if pair[1] == f.ws {
			path += f.tid
		} else {
			path += f.tid2
		}
		f.ticket = f.parent(pair[0], path)
		body := f.create("assigned")
		body["assigneeId"] = f.user
		f.call(201, pair[0], path+"/work-items", "", f.tag, body)
	}
	if out := get(); amount(out, "total") != 5 || len(asList(out["workspaces"])) != 3 {
		t.Fatal(out)
	}
	out := f.call(200, f.dev, overview+"?kind=review", "", "", nil)
	if amount(out, "total") != 5 || amount(out, "filteredTotal") != 0 {
		t.Fatal(out)
	}
	if out = f.call(200, f.dev, fav, "", "", nil); out["workspaceIds"] == nil || len(asList(out["workspaceIds"])) != 0 {
		t.Fatal(out)
	}
	tag, key := f.tag, id()
	body := object{"workspaceIds": []string{third, f.ws, third}}
	f.writeHub(428, f.dev, fav, key, "", body)
	f.writeHub(428, f.dev, fav, "", tag, body)
	f.writeHub(404, f.dev, fav, key, tag, object{"workspaceIds": []string{f.ws, id()}})
	receipt := f.writeHub(200, f.dev, fav, key, tag, body)
	f.writeHub(409, f.dev, fav, key, tag, object{"workspaceIds": []string{}})
	f.writeHub(412, f.dev, fav, id(), tag, body)
	if hash(receipt) != hash(f.writeHub(200, f.dev, fav, key, tag, body)) {
		t.Fatal("replay")
	}
	lookup := object{"operation": "replaceFavorites", "target": "me/favorites", "idempotencyKey": key}
	if hash(receipt) != hash(f.writeHub(200, f.dev, fav+"/receipt-lookup", "", "", lookup)) {
		t.Fatal("lookup")
	}
	f.writeHub(404, f.viewer, fav+"/receipt-lookup", "", "", lookup)
	f.writeHub(400, f.dev, fav+"/receipt-lookup", key, "", lookup)
	if got := f.call(200, f.dev, fav, "", "", nil); hash(got["workspaceIds"]) != hash([]string{third, f.ws}) {
		t.Fatal(got)
	}
	previous := f.tag
	for _, raw := range asList(get()["workspaces"]) {
		row := raw.(object)
		expected := int64(2)
		if row["workspaceId"] == third {
			expected = 1
		}
		if amount(row, "pendingCount") != expected || row["favorite"] != (row["workspaceId"] != f.ws2) {
			t.Fatal(row)
		}
	}
	if got := f.call(200, f.viewer, fav, "", "", nil); len(asList(got["workspaceIds"])) != 0 {
		t.Fatal("foreign favorites")
	}

	// Exercise administrator cleanup under FORCE RLS as the app role.
	var viewer string
	if err := f.owner.QueryRow(t.Context(), "SELECT id FROM users WHERE login='viewer'").Scan(&viewer); err != nil {
		t.Fatal(err)
	}
	f.sql(`INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state)
 SELECT $1,organization_id,$2,id,'active' FROM organization_members WHERE user_id=$3`, id(), third, viewer)
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT $1,w.organization_id,w.workspace_id,w.id,'workspace_admin' FROM workspace_members w
 JOIN organization_members o ON o.id=w.member_id WHERE w.workspace_id=$2 AND o.user_id=$3`, id(), third, viewer)
	actor := &request{ctx: t.Context(), org: strings.Split(me, "/")[2], ws: third, user: viewer}
	if err := transaction(actor, f.app, func() {
		actor.scope(actor.user)
		require(actor.membership() && actor.admin() && !actor.exists("SELECT FROM workspace_favorites"), 403)
		actor.exec("UPDATE workspace_members SET state='disabled' WHERE workspace_id=$1 AND id<>$2", third, actor.member)
	}); err != nil {
		t.Fatal(err)
	}
	var revision, audits, receipts int
	if err := f.owner.QueryRow(t.Context(), `SELECT revision,(SELECT count(*) FROM system_audit WHERE action='replaceFavorites'),
 (SELECT count(*) FROM identity_receipts WHERE action='replaceFavorites') FROM favorite_sets`).Scan(&revision, &audits, &receipts); err != nil || revision != 2 || audits != 1 || receipts != 1 {
		t.Fatal(err, revision, audits, receipts)
	}
	if got := f.call(200, f.dev, fav, "", "", nil); hash(got["workspaceIds"]) != hash([]string{f.ws}) || f.tag == previous {
		t.Fatal(got)
	}
	f.writeHub(404, f.dev, fav, key, tag, body)
	f.sql("UPDATE workspace_members SET state='active' WHERE workspace_id=$1", third)
	f.call(404, f.dev, overview, "", "", nil)
	f.dev = f.renew(f.dev, f.ws)
	if got := f.call(200, f.dev, fav, "", "", nil); hash(got["workspaceIds"]) != hash([]string{f.ws}) {
		t.Fatal(got)
	}
	f.writeHub(200, f.dev, fav, id(), f.tag, object{"workspaceIds": []string{}})
	if len(asList(f.call(200, f.dev, fav, "", "", nil)["workspaceIds"])) != 0 {
		t.Fatal("clear")
	}
	f.sql("REVOKE SELECT ON work_items FROM airedale_app")
	f.call(503, f.dev, overview, "", "", nil)
}

type overviewTracer struct{ queries atomic.Int64 }

func (m *overviewTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	m.queries.Add(1)
	return ctx
}
func (*overviewTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestHubScalePostgres(t *testing.T) {
	f := newSDLCFixture(t)
	path := f.hubPath() + "/overview"
	f.sql("UPDATE workspace_members SET state='disabled' WHERE workspace_id=$1", f.ws2)
	var meter overviewTracer
	cfg := f.app.Config()
	cfg.ConnConfig.Tracer = &meter
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h := handler(pool)
	zones := 1
	for _, n := range []int{1, 10, 50} {
		for zones < n {
			f.addHubZone(fmt.Sprintf("area%d", zones))
			zones++
		}
		f.assignHubCards()
		var samples []time.Duration
		var size int
		for i := 0; i <= 20; i++ {
			r := httptest.NewRequest("GET", "/api/v1"+path, nil)
			r.Header.Set("Authorization", "Bearer "+f.dev)
			w := httptest.NewRecorder()
			meter.queries.Store(0)
			start := time.Now()
			h.ServeHTTP(w, r)
			elapsed := time.Since(start)
			var out object
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || int(amount(out, "total")) != n || len(asList(out["workspaces"])) != n {
				t.Fatalf("n=%d status=%d total=%v", n, w.Code, out["total"])
			}
			if i > 0 {
				samples = append(samples, elapsed)
			}
			size = w.Body.Len()
		}
		slices.Sort(samples)
		t.Logf("overview workspaces=%d cards=%d queries=%d response_bytes=%d p50=%v p95=%v", n, n, meter.queries.Load(), size, samples[9], samples[18])
	}
	before := meter.queries.Load()
	f.h = h
	f.dev = f.renew(f.dev, f.ws)
	f.ticket = f.parent(f.dev, f.path+"/tickets/"+f.tid)
	body := f.create("extra")
	body["assigneeId"] = f.user
	f.call(201, f.dev, f.path+"/tickets/"+f.tid+"/work-items", "", f.tag, body)
	meter.queries.Store(0)
	first := f.call(200, f.dev, path, "", "", nil)
	if meter.queries.Load() != before {
		t.Fatalf("extra card changed SQL count: %d -> %d", before, meter.queries.Load())
	}
	cursor := first["nextCursor"].(string)
	for _, suffix := range []string{"x", "&limit=1", "&kind=execute"} {
		f.call(400, f.dev, path+"?cursor="+cursor+suffix, "", "", nil)
	}
	f.call(400, f.viewer, path+"?cursor="+cursor, "", "", nil)
	last := f.call(200, f.dev, path+"?cursor="+cursor, "", "", nil)
	seen := map[any]bool{}
	for _, raw := range append(asList(first["items"]), asList(last["items"])...) {
		item := raw.(object)
		seen[item["workItemId"]] = true
		if len(item) != 12 || item["ticketId"] == nil {
			t.Fatal(item)
		}
	}
	if len(seen) != 51 || last["nextCursor"] != nil || amount(last, "total") != 51 {
		t.Fatal("pagination")
	}
}
