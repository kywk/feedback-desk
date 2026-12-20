package resolution

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"collie/internal/platform"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestComposition(t *testing.T) {
	if os.Getenv("R9_COMPOSE") == "" {
		t.Skip("requires isolated T21 disconnect fixture")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	cfg, err := pgxpool.ParseConfig(os.Getenv("T21_URL"))
	must(err)
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" || os.Getenv("T21_FRESH") == "" {
		t.Fatal("fresh local PG only")
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	parts := strings.Split(os.Getenv("T23_SCOPE"), "|")
	var s platform.Scope
	must(s.OrganizationID.Scan(parts[0]))
	must(s.WorkspaceID.Scan(parts[1]))
	must(s.UserID.Scan(parts[2]))
	token := id()
	hash := sha256.Sum256([]byte(token))
	u := v.Subject{EnvironmentID: id()}
	now := time.Now().UTC().Truncate(time.Microsecond)
	r := proof.Release{Kind: "deployed", Source: "stage", EnvironmentID: u.EnvironmentID, EnvironmentVersion: 1, ReleaseRef: "v2", ObservedAt: now}
	within := func(fn func(pgx.Tx)) {
		must(platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error { fn(tx); return nil }))
	}
	within(func(tx pgx.Tx) {
		exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); must(err) }
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), s.UserID, base64.RawURLEncoding.EncodeToString(hash[:]))
		exec("update source_bindings set allowed_actions='{read,comment}' where kind='builtin'")
		exec("insert into environments(id,organization_id,workspace_id,name,deployment_source) values($1,$2,$3,'stage','stage')", u.EnvironmentID, s.OrganizationID, s.WorkspaceID)
		must(tx.QueryRow(ctx, `select w.ticket_id::text,w.version_id::text,w.id::text,i.source_revision,p.id::text,p.digest from workflow_runs w join ticket_versions i on i.id=w.version_id join repair_plans p on p.run_id=w.id`).Scan(&u.TicketID, &u.VersionID, &u.RunID, &u.SourceRevision, &u.PlanID, &u.PlanDigest))
		rows, err := tx.Query(ctx, `select x.repo_id::text,h.commit_ref from repair_targets x join repair_tasks h on h.target_id=x.id order by deploy_order`)
		must(err)
		for rows.Next() {
			item := proof.Component{DeployedAt: now}
			must(rows.Scan(&item.RepositoryID, &item.CommitRef))
			r.Components = append(r.Components, item)
		}
		must(rows.Err())
	})
	file := &fstest.MapFile{}
	file.Data, err = json.Marshal(r)
	must(err)
	c := Config{Sources: map[string]fs.FS{"stage": fstest.MapFS{u.EnvironmentID + ".json": file}}}
	mux := http.NewServeMux()
	Register(mux, pool, c)
	type obj = map[string]any
	call := func(op, tag, key string, data obj, want int) (string, obj) {
		t.Helper()
		method := "POST"
		body, err := json.Marshal(data)
		must(err)
		if data == nil {
			method = "GET"
			body = nil
		}
		req := httptest.NewRequest(method, "/api/v1/workspaces/"+parts[1]+"/tickets/"+u.TicketID+"/"+op, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if tag != "" {
			req.Header.Set("If-Match", tag)
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %d %s", op, w.Code, w.Body)
		}
		var out obj
		must(json.Unmarshal(w.Body.Bytes(), &out))
		return w.Header().Get("ETag"), out
	}
	read := func(state string) (string, obj) {
		t.Helper()
		tag, out := call("resolution", "", "", nil, 200)
		checks := out["checks"].([]any)
		if len(checks) != 1 || checks[0].(obj)["state"] != state {
			t.Fatalf("want %s got %v", state, checks)
		}
		return tag, checks[0].(obj)
	}
	tag, _ := read("blocked")
	call("case-links", tag, id(), obj{"action": "create", "title": "synthetic"}, 202)
	tag, _ = read("blocked")
	inspect := obj{"mode": "inspect", "planId": u.PlanID, "environmentId": u.EnvironmentID}
	key := id()
	call("verifications", tag, key, inspect, 202)
	call("verifications", tag, key, inspect, 202)
	call("verifications", tag, id(), inspect, 412)
	tag, check := read("deployed")
	call("verifications", tag, id(), inspect, 202)
	old := tag
	tag, check = read("deployed")
	if old == tag {
		t.Fatal("new round reused ETag")
	}
	at := time.Now().UTC()
	mid := id()
	evidence := func(kind, ref, digest, visibility, proofID string) {
		within(func(tx pgx.Tx) {
			_, err := tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at) values($1,$2,$3,$4,$5,$6,$7,$8,$9,now()+interval '1 hour')`, proofID, s.OrganizationID, s.WorkspaceID, u.TicketID, kind, ref, u.VersionID, digest, visibility)
			must(err)
		})
	}
	coverage := []string{"accept"}
	var ds []v.Deployment
	within(func(tx pgx.Tx) { ds = c.current(ctx, tx, u) })
	manual := obj{"mode": "manual", "planId": u.PlanID, "environmentId": u.EnvironmentID, "manual": obj{"deploymentDigest": check["deploymentDigest"], "proofId": mid, "coverage": coverage, "result": "passed", "executedAt": at}}
	bad := manual["manual"].(obj)
	bad["proofId"] = id()
	call("verifications", tag, id(), manual, 409)
	bad["proofId"] = mid
	evidence("verification.manual", parts[2], pin(u, ds, parts[2], at, "passed", coverage), "internal", mid)
	call("verifications", tag, id(), manual, 202)
	tag, check = read("passed")
	steps := []string{"refresh"}
	in := obj{"planId": u.PlanID, "environmentId": u.EnvironmentID, "evidenceDigest": check["evidenceDigest"], "summary": "fixed", "version": "v2", "steps": steps}
	call("invitations", tag, id(), in, 403)
	evidence("case.invitation", check["evidenceDigest"].(string), pin(u, check["evidenceDigest"], "fixed", "v2", steps), "public", id())
	_, out := call("invitations", tag, id(), in, 202)
	if out["state"] != "accepted" {
		t.Fatal(out)
	}
	file.Data = nil
	read("blocked")
	call("invitations", tag, id(), in, 412)
	file.Data, err = json.Marshal(r)
	must(err)
	within(func(tx pgx.Tx) {
		_, err := tx.Exec(ctx, "update connection_grants set revoked_at=now() where id=(select grant_id from repositories limit 1)")
		must(err)
	})
	_, out = call("resolution", "", "", nil, 200)
	if len(out["checks"].([]any)) != 0 {
		t.Fatal("revoked repository visible")
	}
	call("verifications", tag, key, inspect, 403)
}
