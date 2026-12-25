package analysisapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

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
