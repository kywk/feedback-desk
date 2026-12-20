package resolution

import (
	"bytes"
	"collie/internal/cases"
	"collie/internal/platform"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type lostStart struct {
	v.Whippet
	v.QA
	starts, lookups, assessments, recoveries int
}

func (f *lostStart) Start(context.Context, platform.Scope, v.Subject, v.Test) (v.Run, error) {
	f.starts++
	return v.Run{}, v.ErrBlocked
}
func (f *lostStart) Lookup(_ context.Context, _ platform.Scope, _ v.Subject, x v.Test) (v.Run, error) {
	f.lookups++
	return v.Run{Test: x, RunRef: "run", AttemptRef: "attempt"}, nil
}
func (f *lostStart) Read(_ context.Context, _ platform.Scope, _ v.Subject, r v.Run) (v.Run, error) {
	r.State = "passed"
	r.ArtifactRefs = []string{"report"}
	return r, nil
}
func (f *lostStart) Assess(context.Context, platform.Scope, v.Subject, []v.Run) (v.Assessment, error) {
	f.assessments++
	return v.Assessment{}, v.ErrBlocked
}
func TestVerificationResume(t *testing.T) {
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
	worker := s
	must(worker.UserID.Scan(id()))
	conn, grant := id(), id()
	u := v.Subject{EnvironmentID: id()}
	now := time.Now().UTC().Truncate(time.Microsecond)
	r := proof.Release{Kind: "deployed", Source: "stage", EnvironmentID: u.EnvironmentID, EnvironmentVersion: 1, ReleaseRef: "v2", ObservedAt: now}
	within := func(fn func(pgx.Tx)) {
		must(platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error { fn(tx); return nil }))
	}
	within(func(tx pgx.Tx) {
		exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); must(err) }
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), s.UserID, base64.RawURLEncoding.EncodeToString(hash[:]))
		om, wm := id(), id()
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','worker',false)", worker.UserID)
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, s.OrganizationID, worker.UserID)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, s.OrganizationID, s.WorkspaceID, om)
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", id(), s.OrganizationID, s.WorkspaceID, wm)

		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'whippet','synthetic','fake','test',true,'healthy')", conn, s.OrganizationID)
		exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'project','{read,run}')", grant, s.OrganizationID, s.WorkspaceID, conn)
		exec("insert into environments(id,organization_id,workspace_id,name,deployment_source,whippet_grant_id,project_ref,test_plan_ref) values($1,$2,$3,'stage','stage',$4,'project','suite')", u.EnvironmentID, s.OrganizationID, s.WorkspaceID, grant)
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

	f := &lostStart{}
	c.Whippet, c.QA = f, f
	c.Published = func(context.Context, pgx.Tx, platform.Scope, v.Subject) ([]v.Test, error) {
		return []v.Test{{TestRef: "test", TestVersion: "1"}}, nil
	}
	c.ValidateRuns = func(context.Context, pgx.Tx, platform.Scope, v.Subject, []v.Run, v.Attestation) error { return nil }
	c.RecoverQA = func(_ context.Context, sc platform.Scope, sub v.Subject, key string) (v.Assessment, error) {
		if sc != s || sub != u || key == "" {
			t.Fatal("wrong QA scope")
		}
		f.recoveries++
		if f.recoveries == 2 {
			return v.Assessment{Evidence: v.Evidence{Result: "inconclusive"}}, nil
		}
		return v.Assessment{}, v.ErrBlocked
	}

	// A bare scope must not grant access, even for a builtin ticket.
	store, _ := compose(pool, c, access)
	within(func(tx pgx.Tx) {
		if _, err := store.ResolutionETag(ctx, tx, s, u.TicketID); !errors.Is(err, cases.Hidden) {
			t.Fatalf("ETag without source observation: %v", err)
		}
	})

	// Both requests must establish their own operator-scoped source observation.
	mux := http.NewServeMux()
	Register(mux, pool, c)
	path := "/api/v1/workspaces/" + s.WorkspaceID.String() + "/tickets/" + u.TicketID
	get := httptest.NewRequest(http.MethodGet, path+"/resolution", nil)
	get.Header.Set("Authorization", "Bearer "+token)
	view := httptest.NewRecorder()
	mux.ServeHTTP(view, get)
	if view.Code != http.StatusOK || view.Header().Get("ETag") == "" {
		t.Fatalf("resolution: %d %s", view.Code, view.Body)
	}
	body, err := json.Marshal(map[string]string{"planId": u.PlanID, "environmentId": u.EnvironmentID, "mode": "whippet"})
	must(err)
	post := httptest.NewRequest(http.MethodPost, path+"/verifications", bytes.NewReader(body))
	post.Header.Set("Authorization", "Bearer "+token)
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("If-Match", view.Header().Get("ETag"))
	post.Header.Set("Idempotency-Key", id())
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, post)
	if result.Code != http.StatusAccepted {
		t.Fatalf("verification: %d %s", result.Code, result.Body)
	}
	var rec v.Receipt
	must(json.Unmarshal(result.Body.Bytes(), &rec))
	if rec.State != "reconciling" || f.starts != 1 {
		t.Fatal("expected uncertain start")
	}
	if c.ResumeVerification(ctx, pool, s, rec.OperationID) == nil || c.ResumeVerification(ctx, pool, worker, id()) == nil || f.lookups != 0 {
		t.Fatal("untrusted worker or missing receipt")
	}
	for range 2 {
		if err = c.ResumeVerification(ctx, pool, worker, rec.OperationID); !errors.Is(err, v.ErrBlocked) {
			t.Fatalf("resume: %v", err)
		}
	}
	if f.starts != 1 || f.lookups != 1 || f.assessments != 1 || f.recoveries != 1 {
		t.Fatalf("calls %+v", f)
	}
	within(func(tx pgx.Tx) {
		_, err := tx.Exec(ctx, "update users set disabled_at=now() where id=$1", s.UserID)
		must(err)
	})
	if c.ResumeVerification(ctx, pool, worker, rec.OperationID) == nil || f.recoveries != 1 {
		t.Fatal("revoked engineer")
	}

	within(func(tx pgx.Tx) {
		_, err := tx.Exec(ctx, "update users set disabled_at=null where id=$1", s.UserID)
		must(err)
	})
	must(c.ResumeVerification(ctx, pool, worker, rec.OperationID))
	if c.ResumeVerification(ctx, pool, worker, rec.OperationID) == nil || f.recoveries != 2 || f.lookups != 1 || f.starts != 1 || f.assessments != 1 {
		t.Fatal("recorded receipt replayed")
	}
}
