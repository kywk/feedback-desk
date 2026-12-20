package main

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
	"collie/internal/resolution"
	"collie/internal/source"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAttest(t *testing.T) {
	if os.Getenv("R9_ATTEST") == "" {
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
	c := resolution.Config{Sources: map[string]fs.FS{"stage": fstest.MapFS{u.EnvironmentID + ".json": file}}}
	mux := http.NewServeMux()
	resolution.Register(mux, pool, c)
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
	q := request{Subject: u, OrganizationID: parts[0], WorkspaceID: parts[1], Kind: coverage, OperationKey: id(), Coverage: []string{"accept"}}
	reject := func(x request) {
		t.Helper()
		if got, e := issue(ctx, pool, c, x, token); e == nil || got != "" {
			t.Fatal("unexpected issuance")
		}
	}
	approve := func(x request) string {
		t.Helper()
		got, e := issue(ctx, pool, c, x, token)
		must(e)
		again, e := issue(ctx, pool, c, x, token)
		must(e)
		if got == "" || again != got {
			t.Fatal("replay")
		}
		return got
	}
	stale := q
	stale.VersionID = id()
	reject(stale)
	approve(q)
	tag, _ := read("blocked")
	call("verifications", tag, id(), obj{"mode": "inspect", "planId": u.PlanID, "environmentId": u.EnvironmentID}, 202)
	tag, check := read("deployed")
	q.Kind = manual
	q.OperationKey = id()
	q.Result = "passed"
	q.DeploymentDigest = check["deploymentDigest"].(string)
	q.ExecutedAt = now.Add(-time.Minute).Format(time.RFC3339Nano)
	reject(q)
	q.ExecutedAt = time.Now().UTC().Format(time.RFC3339Nano)
	mid := approve(q)
	q.Result = "failed"
	reject(q)
	call("verifications", tag, id(), obj{"mode": "manual", "planId": u.PlanID, "environmentId": u.EnvironmentID, "manual": obj{"deploymentDigest": q.DeploymentDigest, "proofId": mid, "executedAt": q.ExecutedAt, "result": "passed", "coverage": q.Coverage}}, 202)
	tag, check = read("passed")
	in := request{Subject: u, OrganizationID: parts[0], WorkspaceID: parts[1], Kind: invitation, OperationKey: id(), Summary: "fixed", Version: "wrong", EvidenceDigest: check["evidenceDigest"].(string), Steps: []string{"refresh"}}
	reject(in)
	in.Version = "v2"
	stale = in
	stale.EvidenceDigest = "old"
	reject(stale)
	for _, role := range []string{"reviewer", "developer"} {
		var member string
		within(func(tx pgx.Tx) {
			must(tx.QueryRow(ctx, "delete from member_roles where role=$1 returning member_id::text", role).Scan(&member))
		})
		reject(in)
		within(func(tx pgx.Tx) {
			_, e := tx.Exec(ctx, "insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), s.OrganizationID, s.WorkspaceID, member, role)
			must(e)
		})
	}
	// Roll back the binding change so the deployment seal stays current.
	within(func(tx pgx.Tx) {
		probe, e := tx.Begin(ctx)
		must(e)
		_, e = probe.Exec(ctx, "update source_bindings set allowed_actions='{read}' where id=(select binding_id from tickets where id=$1)", u.TicketID)
		must(e)
		if _, e = in.check(ctx, probe, s, checks{Config: c}, map[string]origin{}, false); e == nil {
			t.Fatal("approved without comment permission")
		}
		must(probe.Rollback(ctx))
	})
	approve(in)
	duplicate := in
	duplicate.OperationKey = id()
	reject(duplicate)
	duplicate.Summary = "different"
	reject(duplicate)
	body := obj{"planId": u.PlanID, "environmentId": u.EnvironmentID, "evidenceDigest": in.EvidenceDigest, "summary": "changed", "version": in.Version, "steps": in.Steps}
	call("invitations", tag, id(), body, 403)
	body["summary"] = in.Summary
	_, out := call("invitations", tag, id(), body, 202)
	op := out["operationId"].(string)
	h := c.Handler(pool)
	must(resolution.Dispatch(ctx, pool, s, h, op))
	if h.Handle(ctx, s, op) == nil {
		t.Fatal("duplicate delivery")
	}
	within(func(tx pgx.Tx) {
		var n int
		must(tx.QueryRow(ctx, `select count(*) from tickets t join ticket_comments c on c.ticket_id=t.id
 join operation_receipts r on r.id::text=c.comment_ref and r.external_ref=c.id::text
 join outbox_events o on o.event_key=c.comment_ref and o.topic=r.action
 where t.id=$1 and t.phase='acceptance' and c.visibility='public' and c.comment_ref=$2
 and r.state='recorded' and o.delivered_at is not null`, u.TicketID, op).Scan(&n))
		if n != 1 {
			t.Fatalf("confirmed deliveries: %d", n)
		}
	})
	within(func(tx pgx.Tx) {
		var n int
		must(tx.QueryRow(ctx, `select count(*) from audit_logs a join evidence e on a.trace_id=e.id::text and e.digest=a.after_digest join operation_receipts r on r.external_ref=a.trace_id and r.action=a.action where a.target_ref=$1 and a.actor_ref=$2 and a.action like 'attest.%'`, q.TicketID, parts[2]).Scan(&n))
		if n != 3 {
			t.Fatal(n)
		}
	})
	reject(in)
}

type stub struct{ source.Snapshot }

func (r stub) Read(context.Context, source.Reference) (source.Snapshot, error) {
	return r.Snapshot, nil
}
func TestRefresh(t *testing.T) {
	ctx := context.Background()
	observed := map[string]origin{"t": {Recipient: true, Ref: source.Reference{Kind: "jira", Actor: "delegate", ExternalID: "a"}, Revision: "2", Reporter: "r"}}
	c := resolution.Config{}
	var s platform.Scope
	if refresh(ctx, c, s, observed) == nil {
		t.Fatal("missing reader")
	}
	snap := source.Snapshot{Control: "active", Status: "open", TicketID: "a", Version: "2", ReporterRef: "r"}
	c.Reader = func(platform.Scope) source.Reader { return stub{snap} }
	if refresh(ctx, c, s, observed) != nil {
		t.Fatal("valid source")
	}
	snap.Control = "paused"
	if refresh(ctx, c, s, observed) == nil {
		t.Fatal("paused source")
	}
	snap.Control = "active"
	snap.Version = "3"
	if refresh(ctx, c, s, observed) == nil {
		t.Fatal("stale source")
	}
}

func TestDecode(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	input := map[string]any{"OrganizationID": id(), "WorkspaceID": id(), "OperationKey": id(), "Kind": coverage, "TicketID": id(), "VersionID": id(), "RunID": id(), "SourceRevision": "1", "PlanID": id(), "PlanDigest": "digest", "EnvironmentID": id(), "Coverage": []string{"accept"}}
	b, _ := json.Marshal(input)
	if _, err := decode(strings.NewReader(string(b))); err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{`"Kind":"verification.coverage",`, `"Actor":"self",`, `"Steps":null,`} {
		if _, err := decode(strings.NewReader("{" + extra + string(b[1:]))); err == nil {
			t.Fatal(extra)
		}
	}
}
