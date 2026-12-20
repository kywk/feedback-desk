package cases

import (
	"collie/internal/platform"
	v "collie/internal/verification"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"os"
	"strings"
	"testing"
)

type fakeGate struct{ proof string }

func (g fakeGate) Check(_ context.Context, _ pgx.Tx, _ platform.Scope, b v.Subject, _ []v.Deployment) (v.Clearance, error) {
	return v.Clearance{Subject: b, DeploymentDigest: digest("deployment"), EvidenceDigest: digest(b), VerificationIDs: []string{g.proof}}, nil
}
func TestV20(t *testing.T) {
	if len(os.Getenv("T22_FRESH")) != 64 || !strings.Contains(os.Getenv("T22_URL"), "@127.0.0.1:") {
		t.Skip("run test-postgres.sh")
	}
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	db, e := pgx.Connect(ctx, os.Getenv("T22_URL"))
	must(e)
	defer db.Close(ctx)
	org, ws, user, om, wm, binding, pol, plan, env := id(), id(), id(), id(), id(), id(), id(), id(), id()
	a, b, ar, br, av, bv := id(), id(), id(), id(), id(), id()
	uid := func(s string) pgtype.UUID { var u pgtype.UUID; must(u.Scan(s)); return u }
	sc := platform.Scope{OrganizationID: uid(org), WorkspaceID: uid(ws), UserID: uid(user)}
	within := func(fn func(pgx.Tx) error) error { return platform.WithScope(ctx, db, sc, fn) }
	must(within(func(tx pgx.Tx) error {
		exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); must(err) }
		exec("insert into organizations(id,slug,name,state) values($1,$2,'demo','active')", org, id())
		exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", user)
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
		seed := func(table, cols, values string, args ...any) {
			t.Helper()
			exec("insert into "+table+"(id,organization_id,workspace_id,"+cols+") values($1,$2,$3,"+values+")", append([]any{args[0], org, ws}, args[1:]...)...)
		}
		seed("workspace_members", "member_id,state", "$4,'active'", wm, om)
		seed("member_roles", "member_id,role", "$4,'developer'", id(), wm)
		seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "'builtin','builtin','manual','{}','{read}',now(),1", binding)
		seed("policies", "version,max_risk,max_parallel,enabled", "1,2,1,true", pol)
		seed("environments", "name,deployment_source", "'demo','fake'", env)
		for _, p := range [][3]string{{a, av, ar}, {b, bv, br}} {
			seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$4,'builtin',$5,$5,$6,'open','verification','active',1", p[0], binding, p[0], user)
			seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$4,1,'v1','digest','private','','{}','{}'", p[1], p[0])
			seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','running'", p[2], p[0], p[1], pol)
		}
		return nil
	}))
	hidden := ""
	var compared Comparison
	s := Store{DB: db, Gate: fakeGate{id()},
		Access: func(_ context.Context, _ pgx.Tx, _ platform.Scope, i Input) Access {
			return Access{i.TicketID != hidden, true, true, true, "grant1"}
		},
		Observe: func(context.Context, pgx.Tx, platform.Scope, v.Subject) ([]v.Deployment, bool) {
			return []v.Deployment{{ReleaseRef: "v2"}}, true
		},
		Approved: func(_ context.Context, _ pgx.Tx, _ platform.Scope, _ v.Clearance, in Invitation) bool {
			return in.Summary == "fixed" && in.Version == "v2" && strings.Join(in.Steps, ",") == "retry"
		},
		Current: func(context.Context, pgx.Tx, platform.Scope, v.Clearance) bool { return true },
		Analyze: func(_ context.Context, _ pgx.Tx, _ platform.Scope, c Comparison) bool { compared = c; return true }}
	read := func(tid string) Resolution { t.Helper(); r, e := s.Read(ctx, sc, tid); must(e); return r }
	write := func(tid string) Write { return Write{tid, read(tid).ETag, id()} }
	create := Link{Write: write(a), Action: "create", Title: "demo"}
	first, e := s.Link(ctx, sc, create)
	must(e)
	replay, e := s.Link(ctx, sc, create)
	must(e)
	if replay != first {
		t.Fatal("replay")
	}
	create.Title = "changed"
	if _, e = s.Link(ctx, sc, create); !errors.Is(e, Conflict) {
		t.Fatal(e)
	}
	c := read(a).Cases[0].CaseID
	link := Link{Write: write(b), Action: "confirm", CaseID: c}
	hidden = a
	if _, e = s.Link(ctx, sc, link); !errors.Is(e, Hidden) {
		t.Fatal(e)
	}
	hidden = ""
	_, e = s.Link(ctx, sc, link)
	must(e)
	must(within(func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `insert into repair_plans(id,organization_id,workspace_id,run_id,case_id,version,digest,risk,scope,strategy,acceptance,verification) values($1,$2,$3,$4,$5,1,'plan',1,'demo','demo','demo','demo')`, plan, org, ws, ar, c)
		return e
	}))
	hidden = a
	if r := read(b); len(r.Cases[0].TicketIDs) != 1 || r.Cases[0].TicketIDs[0] != b || len(r.Checks) != 0 {
		t.Fatal("leaked")
	}
	hidden = ""
	invite := func(tid string) {
		t.Helper()
		r := read(tid)
		if len(r.Checks) != 1 {
			t.Fatal(r)
		}
		in := Invitation{Write{tid, r.ETag, id()}, plan, env, r.Checks[0].EvidenceDigest, "private", "v2", []string{"retry"}}
		if _, e := s.Invite(ctx, sc, in); !errors.Is(e, Denied) {
			t.Fatal(e)
		}
		in.Summary = "fixed"
		op, e := s.Invite(ctx, sc, in)
		must(e)
		hidden = a
		if _, e = s.Claim(ctx, sc, op.OperationID); !errors.Is(e, Hidden) {
			t.Fatal(e)
		}
		hidden = ""
		_, e = s.Claim(ctx, sc, op.OperationID)
		must(e)
		if _, e = s.Claim(ctx, sc, op.OperationID); !errors.Is(e, Conflict) {
			t.Fatal(e)
		}
		must(s.Confirm(ctx, sc, op.OperationID, "source-"+tid))
	}
	accept := func(tid, version, outcome string) error {
		return within(func(tx pgx.Tx) error {
			op := id()
			_, e := tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state) values($1,$2,$3,$4,$5,'acceptTicket',$6,'digest','recorded')`, op, org, ws, user, id(), tid)
			if e != nil {
				return e
			}
			return s.Accept(ctx, tx, sc, Response{tid, version, "v1", op, user, outcome, "synthetic"})
		})
	}
	subject := v.Subject{TicketID: b, VersionID: bv, RunID: br, SourceRevision: "v1", PlanID: plan, PlanDigest: "plan", EnvironmentID: env}
	share := func(tx pgx.Tx) error { return s.CheckShare(ctx, tx, sc, subject) }
	must(within(share))
	release := Link{Write: write(b), Action: "release", CaseID: c}
	_, e = s.Link(ctx, sc, release)
	must(e)
	if e = within(share); !errors.Is(e, Hidden) {
		t.Fatal("released", e)
	}
	if len(read(a).Cases[0].TicketIDs) != 1 || len(read(b).Cases) != 0 {
		t.Fatal("release isolation")
	}
	release.IdempotencyKey = id()
	if _, e = s.Link(ctx, sc, release); !errors.Is(e, Stale) {
		t.Fatal("stale", e)
	}
	link.Write = write(b)
	_, e = s.Link(ctx, sc, link)
	must(e)
	invite(a)
	must(accept(a, av, "resolved"))
	invite(b)
	if e = accept(b, av, "resolved"); !errors.Is(e, Stale) {
		t.Fatal("wrong input", e)
	}
	must(accept(b, bv, "unresolved"))
	if compared.PreviousRunID != br || compared.Decision != "unresolved" || compared.PlanDigest != "plan" || compared.NewInput == compared.PreviousInput || len(compared.VerificationIDs) != 1 {
		t.Fatal(compared)
	}
	must(within(func(tx pgx.Tx) error {
		var ok bool
		e := tx.QueryRow(ctx, `select (select status='closed' from tickets where id=$1) and
 (select status='open' and current_revision=2 from tickets where id=$2) and
 (select count(*)=2 from acceptances) and exists(select from workflow_runs w join work_items j on w.id=j.run_id where w.ticket_id=$2 and w.round=2 and j.stage='analyze' and j.state='pending')`, a, b).Scan(&ok)
		if !ok {
			t.Fatal("isolation", e)
		}
		return e
	}))
	t.Log("A closed, B unresolved, comparison and new analysis queued", ar, br, compared.NewVersionID)

	next := id()
	reopen := Reanalysis{TicketID: a, PreviousRunID: ar, NewVersionID: next, EvidenceDigest: digest(v.Subject{TicketID: a, VersionID: av, RunID: ar, SourceRevision: "v1", PlanID: plan, PlanDigest: "plan", EnvironmentID: env})}
	manual := s
	manual.Analyze = nil
	must(within(func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot)
 values($1,$2,$3,$4,2,'v2','changed','demo','','{}','{}')`, next, org, ws, a)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `update tickets set current_revision=2,closed_at=null,status='open',phase='intake' where id=$1`, a)
		if e != nil {
			return e
		}
		return manual.Reopen(ctx, tx, sc, reopen)
	}))
	must(within(func(tx pgx.Tx) error {
		var ok bool
		if e := tx.QueryRow(ctx, `select phase='handoff' and not exists(select from workflow_runs where version_id=$2) from tickets where id=$1`, a, next).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			t.Fatal("manual handoff")
		}
		return s.Reopen(ctx, tx, sc, reopen)
	}))
	must(within(func(tx pgx.Tx) error { return s.Reopen(ctx, tx, sc, reopen) }))
	if compared.Decision != "resolved" || compared.PreviousRunID != ar {
		t.Fatal("reopen", compared)
	}
}
