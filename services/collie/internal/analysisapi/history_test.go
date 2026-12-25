package analysisapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/ticket"
	"collie/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// Exercise the actual reader with the same session before and after each fence.
func checkHistoryAccess(t *testing.T, s source.Scope, pins workflow.Pins, path, binding string) {
	t.Helper()
	ctx := t.Context()
	mux := http.NewServeMux()
	Register(mux, s.Pool, ticket.Config{Reviews: pins.Reviews()})
	get := func(workspace string, status, count int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/workspaces/"+workspace+path+"/analysis", nil)
		r.Header.Set("Authorization", "Bearer reviewer")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var view analysis.Analysis
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &view) != nil || len(view.History) != count {
			t.Fatalf("history access: want status %d count %d, got %d %s", status, count, w.Code, w.Body)
		}
	}
	change := func(sql string, args ...any) {
		t.Helper()
		if err := s.Within(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			if err == nil && tag.RowsAffected() != 1 {
				return fmt.Errorf("fixture affected %d rows", tag.RowsAffected())
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	get(s.Workspace, 200, 1)
	// The same reviewer belongs to both workspaces. A valid role in the
	// second one must not let them address a ticket in the first.
	var wm, om string
	if err := s.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select m.id::text,m.member_id::text from workspace_members m
 join member_roles r on r.member_id=m.id where r.role='reviewer'`).Scan(&wm, &om)
	}); err != nil {
		t.Fatal(err)
	}
	home := s.Workspace
	s.Workspace = id()
	other := id()
	change("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'other','other','active','OTHER',1,false)", s.Workspace, s.Org)
	change("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", other, s.Org, s.Workspace, om)
	const role = "insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'reviewer')"
	change(role, id(), s.Org, s.Workspace, other)
	get(s.Workspace, 404, 0)
	s.Workspace = home
	change("delete from member_roles where member_id=$1 and role='reviewer'", wm)
	get(s.Workspace, 403, 0)
	change(role, id(), s.Org, s.Workspace, wm)
	const member = "update workspace_members set state=$1 where id=$2"
	change(member, "revoked", wm)
	get(s.Workspace, 404, 0)
	change(member, "active", wm)
	get(s.Workspace, 200, 1)
	change("update source_bindings set enabled_at=null where id=$1", binding)
	get(s.Workspace, 404, 0)
	change("update source_bindings set enabled_at=now(),allowed_actions='{comment}' where id=$1", binding)
	get(s.Workspace, 200, 0)
	change("update source_bindings set allowed_actions='{read,comment}' where id=$1", binding)
	get(s.Workspace, 200, 1)
}

func checkStoppedPlan(t *testing.T, s source.Scope, pins workflow.Pins, a analysis.Analysis) {
	t.Helper()
	ctx := t.Context()
	if err := s.Within(ctx, func(tx pgx.Tx) error {
		var scope platform.Scope
		if err := scope.OrganizationID.Scan(s.Org); err != nil {
			return err
		}
		if err := scope.WorkspaceID.Scan(s.Workspace); err != nil {
			return err
		}
		if err := scope.UserID.Scan(s.User); err != nil {
			return err
		}
		x := workflow.Execution{Ticket: a.TicketID, Plan: a.Plan.PlanID, Digest: a.Plan.Digest, Source: a.SourceRevision}
		if err := tx.QueryRow(ctx, "select run_id::text from repair_plans where id=$1", x.Plan).Scan(&x.Run); err != nil {
			return err
		}
		for _, r := range a.Plan.Targets {
			target, err := pins.Reviews().CheckTarget(ctx, tx, scope, x, r.RepositoryID, r.BaseCommit)
			if err != ticket.AnalysisError(412) || target != nil {
				return fmt.Errorf("stopped target returned %v, %v", target, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Advance only SQL wall-clock reads. The V1 evidence and decisions remain
// append-only, and PostgreSQL still evaluates the production predicates.
type laterTx struct{ pgx.Tx }

func (tx laterTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return tx.Tx.QueryRow(ctx, strings.ReplaceAll(sql, "clock_timestamp()", "(clock_timestamp()+interval '31 minutes')"), args...)
}

func withReviewer(t *testing.T, s source.Scope, a analysis.Analysis, check func(ticket.AnalysisAccess, platform.Scope)) {
	t.Helper()
	ctx := t.Context()
	if err := s.Within(ctx, func(tx pgx.Tx) error {
		var scope platform.Scope
		var user string
		if err := tx.QueryRow(ctx, `select set_config('app.user_id',m.user_id::text,true)
 from member_roles r join workspace_members w on w.id=r.member_id
 join organization_members m on m.id=w.member_id where r.role='reviewer'`).Scan(&user); err != nil {
			return err
		}
		if err := scope.OrganizationID.Scan(s.Org); err != nil {
			return err
		}
		if err := scope.WorkspaceID.Scan(s.Workspace); err != nil {
			return err
		}
		if err := scope.UserID.Scan(user); err != nil {
			return err
		}
		check(ticket.AnalysisAccess{Tx: tx, Org: s.Org, Workspace: s.Workspace, User: user, Ticket: a.TicketID, Input: a.InputRevision, Source: a.SourceRevision, Builtin: true}, scope)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func checkExpiredApproval(t *testing.T, s source.Scope, pins workflow.Pins, a analysis.Analysis, q analysis.Review) {
	withReviewer(t, s, a, func(access ticket.AnalysisAccess, scope platform.Scope) {
		ctx := t.Context()
		svc := pins.Reviews()
		if !svc.CanReview(ctx, access) {
			t.Fatal("fresh review denied")
		}
		if err := svc.ReviewPlan(ctx, laterTx{access.Tx}, scope, a.TicketID, q); err != ticket.AnalysisError(403) {
			t.Fatalf("approval after evidence expiry: %v", err)
		}
	})
}

func checkHistoryFences(t *testing.T, s source.Scope, pins workflow.Pins, a analysis.Analysis, connection, rd string) {
	withReviewer(t, s, a, func(access ticket.AnalysisAccess, scope platform.Scope) {
		ctx := t.Context()
		tx := access.Tx
		svc := pins.Reviews()
		var run analysis.Run
		if err := tx.QueryRow(ctx, "select w.id::text,w.version_id::text,w.policy_id::text from repair_plans p join workflow_runs w on w.id=p.run_id where p.id=$1", a.Plan.PlanID).Scan(&run.RunID, &run.Job.Version, &run.PolicyID); err != nil {
			t.Fatal(err)
		}
		run.Job.Ticket, run.InputRevision = a.TicketID, a.InputRevision
		view := func(t *testing.T, label string, db pgx.Tx, want bool) analysis.Approval {
			t.Helper()
			reader := access
			reader.Tx = db
			h, err := svc.ReadHistory(ctx, reader)
			if err != nil || len(h) != 1 || h[0].Effective != want || h[0].PlanDigest != a.Plan.Digest {
				t.Fatalf("%s: history count=%d want effective=%t err=%v", label, len(h), want, err)
			}
			if !want {
				_, err = svc.CheckExecution(ctx, db, scope, a.TicketID, run.RunID, a.Plan.PlanID, a.Plan.Digest, a.SourceRevision)
				if err != ticket.AnalysisError(403) && err != ticket.AnalysisError(412) {
					t.Fatalf("%s: execution returned %v", label, err)
				}
			}
			return h[0]
		}
		original := view(t, "initial", tx, true)
		t.Run("expiry", func(t *testing.T) {
			if _, ok, err := svc.Inspect(ctx, laterTx{tx}, run, a.Plan.Targets[0]); err != nil || ok {
				t.Fatalf("expired proof allowed=%v err=%v", ok, err)
			}
			view(t, "31 minutes later", laterTx{tx}, false)
		})
		repos := []string{}
		for _, r := range a.Plan.Targets {
			repos = append(repos, r.RepositoryID)
		}
		t.Run("decision", func(t *testing.T) {
			visible := func(label string, h analysis.Approval, want bool) {
				t.Helper()
				if ok, err := svc.Visible(ctx, access, h, repos); err != nil || ok != want {
					t.Errorf("%s: visible=%t err=%v", label, ok, err)
				}
			}
			visible("original", original, true)
			bad := original
			bad.PlanDigest = "sha256:" + strings.Repeat("0", 64)
			visible("wrong plan digest", bad, false)
			var issued, expired time.Time
			if err := tx.QueryRow(ctx, `select min(created_at),max(expires_at) from evidence where ticket_id=$1 and kind='repository_inspection'`, a.TicketID).Scan(&issued, &expired); err != nil {
				t.Fatal(err)
			}
			bad = original
			bad.DecidedAt = ""
			visible("missing decision time", bad, false)
			for _, at := range []time.Time{issued.Add(-time.Second), expired} {
				bad = original
				bad.DecidedAt = at.Format(time.RFC3339Nano)
				visible("decision outside proof lifetime", bad, false)
			}
		})
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec("savepoint ai")
		exec("update connections set health='unhealthy',checked_at=now() where id=$1", connection)
		view(t, "test connection", tx, false)
		exec("rollback to ai")
		exec("update connection_grants set revoked_at=now() where connection_id=$1", connection)
		view(t, "AI grant revoked", tx, false)
		exec("rollback to ai")
		exec("update policies set enabled=false where enabled")
		exec(`insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget)
 select $1,organization_id,workspace_id,version+1,max_risk,max_parallel,true,token_budget from policies where id=$2`, id(), run.PolicyID)
		view(t, "replacement policy", tx, false)
		exec("rollback to ai")
		exec("insert into agent_rule_sets(organization_id,workspace_id,role,phase,active_version) values($1,$2,'rd','analysis',1)", s.Org, s.Workspace)
		exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,priority,definition_id,enabled,data_level,tools,conditions,budget)
 values($1,$2,$3,'rd','analysis',0,$4,true,'development','{read,modify}','{"capabilities":["text","read","modify"]}','{"tokenLimit":10,"costLimit":1,"currency":"USD"}')`, id(), s.Org, s.Workspace, rd)
		view(t, "new RD rules", tx, false)
		exec("update agent_rules set enabled=false where role='rd'")
		exec("update agent_rule_sets set draft_version=2,active_version=2 where role='rd'")
		exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,priority,definition_id,enabled,data_level,tools,conditions,budget,policy_version)
 select $1,organization_id,workspace_id,role,phase,priority,definition_id,true,data_level,tools,conditions,budget,2 from agent_rules where role='rd' and policy_version=1`, id())
		view(t, "published RD version 2", tx, false)
		exec("rollback to ai")
	})
}
