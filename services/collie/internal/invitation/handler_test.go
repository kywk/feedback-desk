package invitation

import (
	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/source"
	v "collie/internal/verification"
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"os"
	"strings"
	"testing"
)

type fakeGate struct{ proof string }

func (g fakeGate) Check(_ context.Context, _ pgx.Tx, _ platform.Scope, b v.Subject, _ []v.Deployment) (v.Clearance, error) {
	return v.Clearance{Subject: b, DeploymentDigest: "deployment", EvidenceDigest: "evidence", VerificationIDs: []string{g.proof}}, nil
}
func id() string { return uuid.Must(uuid.NewV7()).String() }
func TestDelivery(t *testing.T) {
	if len(os.Getenv("INVITE_FRESH")) != 64 || !strings.Contains(os.Getenv("INVITE_URL"), "@127.0.0.1:") {
		t.Skip("run test-postgres.sh")
	}
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	db, e := pgx.Connect(ctx, os.Getenv("INVITE_URL"))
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
		seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "'builtin','builtin','manual','{}','{read,comment}',now(),1", binding)
		seed("policies", "version,max_risk,max_parallel,enabled", "1,2,1,true", pol)
		seed("environments", "name,deployment_source", "'demo','fake'", env)
		conn, grant, remote := id(), id(), id()
		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'jira','demo','fake','remote',true,'unknown')", conn, org)
		seed("connection_grants", "connection_id,resource_ref,actions", "$4,'demo','{read,comment}'", grant, conn)
		seed("external_accounts", "instance_key,external_user_id,member_id,verified_at", "'remote','actor',$4,now()", id(), wm)
		seed("source_bindings", "grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch,interval_seconds", "$4,'jira','poll','manual','{}','{read,comment}',now(),1,300", remote, grant)
		for _, p := range [][3]string{{a, av, ar}, {b, bv, br}} {
			bid, instance := binding, "builtin"
			if p[0] == b {
				bid, instance = remote, "remote"
			}
			seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$4,$7,$5,$5,$6,'open','verification','active',1", p[0], bid, p[0], user, instance)
			seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$4,1,'v1','digest','private','','{}','{}'", p[1], p[0])
			seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','running'", p[2], p[0], p[1], pol)
		}
		return nil
	}))
	gate := fakeGate{id()}
	approvals := map[string]Approval{}
	s := cases.Store{DB: db, Gate: gate,
		Access: func(context.Context, pgx.Tx, platform.Scope, cases.Input) cases.Access {
			return cases.Access{Read: true, Operate: true, Send: true, Revision: "grant"}
		},
		Observe: func(context.Context, pgx.Tx, platform.Scope, v.Subject) ([]v.Deployment, bool) {
			return []v.Deployment{{ReleaseRef: "v2"}}, true
		},
		Approved: func(_ context.Context, _ pgx.Tx, _ platform.Scope, c v.Clearance, in cases.Invitation) bool {
			return approvals[c.TicketID].Matches(c, in)
		},
	}
	w := &fakeWriter{kind: "jira"}
	h := Handler{DB: db, Refresh: func(_ context.Context, _ platform.Scope, b v.Subject) (cases.Store, Approval, error) {
		return s, approvals[b.TicketID], nil
	}, Writer: func(context.Context, platform.Scope, source.Binding) (source.Writer, error) { return w, nil }}
	for _, p := range [][3]string{{a, av, ar}, {b, bv, br}} {
		tid := p[0]
		plan = id()
		must(within(func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `insert into repair_plans(id,organization_id,workspace_id,run_id,version,digest,risk,scope,strategy,acceptance,verification) values($1,$2,$3,$4,1,'plan',1,'demo','demo','demo','demo')`, plan, org, ws, p[2])
			return err
		}))
		r, err := s.Read(ctx, sc, tid)
		must(err)
		c, _ := gate.Check(ctx, nil, sc, v.Subject{TicketID: tid, VersionID: p[1], RunID: p[2], SourceRevision: "v1", PlanID: plan, PlanDigest: "plan", EnvironmentID: env}, nil)
		pub := cases.Public{Summary: "fixed", Version: "v2", Steps: []string{"retry"}}
		approvals[tid] = Approval{c, pub}
		in := cases.Invitation{Write: cases.Write{TicketID: tid, IfMatch: r.ETag, IdempotencyKey: id()}, PlanID: plan, EnvironmentID: env, EvidenceDigest: c.EvidenceDigest, Summary: pub.Summary, Version: pub.Version, Steps: pub.Steps}
		receipt, err := s.Invite(ctx, sc, in)
		must(err)
		op := receipt.OperationID
		delete(approvals, tid)
		if err = h.Handle(ctx, sc, op); !errors.Is(err, cases.Denied) {
			t.Fatalf("revoked: %v", err)
		}
		approvals[tid] = Approval{c, pub}
		if tid == b {
			if err = h.Handle(ctx, sc, op); !errors.Is(err, source.Unknown) {
				t.Fatalf("lost response: %v", err)
			}
			epoch := func(n int) {
				must(within(func(tx pgx.Tx) error {
					_, e := tx.Exec(ctx, "update source_bindings set writer_epoch=$1 where kind='jira'", n)
					return e
				}))
			}
			epoch(2)
			if e := h.Handle(ctx, sc, op); !errors.Is(e, cases.Stale) {
				t.Fatalf("route drift: %v", e)
			}
			epoch(1)
			if w.posts != 1 || w.lookups != 0 {
				t.Fatal("unexpected attempt")
			}
		}
		must(h.Handle(ctx, sc, op))
		if h.Handle(ctx, sc, op) == nil {
			t.Fatal("consumed again")
		}
		must(within(func(tx pgx.Tx) error {
			var n int
			err := tx.QueryRow(ctx, `select count(*) from operation_receipts r join outbox_events o on o.event_key=r.id::text join tickets t on t.id::text=r.target_ref where r.id=$1 and r.state='recorded' and o.delivered_at is not null and t.phase='acceptance' and (t.instance_key='remote' or exists(select from ticket_comments where ticket_id=t.id and comment_ref=o.event_key and id::text=r.external_ref and body=$2))`, op, "fixed\n版本：v2\n驗收步驟\n1. retry").Scan(&n)
			if err == nil && n != 1 {
				t.Fatal("missing confirmation")
			}
			return err
		}))
	}
	if w.posts != 1 || w.lookups != 1 {
		t.Fatal("resent")
	}
}

type fakeWriter struct {
	kind           string
	posts, lookups int
	sent           source.Comment
}

func (w *fakeWriter) Kind() string { return w.kind }
func (w *fakeWriter) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	return source.Snapshot{TicketID: r.ExternalID, Version: "v1", Control: "active", Status: "open"}, nil
}
func (w *fakeWriter) Post(_ context.Context, m source.Comment) (string, error) {
	w.posts++
	w.sent = m
	if w.kind == "gitlab" {
		return "found", nil
	}
	return "", source.Unknown
}
func (w *fakeWriter) Lookup(_ context.Context, m source.Comment) (string, error) {
	w.lookups++
	if w.sent != m {
		return "", source.Unknown
	}
	return "found", nil
}

func TestAiredale(t *testing.T) {
	w := &fakeWriter{kind: "airedale"}
	m := source.Comment{Reference: source.Reference{Kind: w.kind, Actor: "actor", ExternalID: id()}, Operation: id(), Body: "fixed"}
	row := Message{Operation: m.Operation, Receipt: id(), Ticket: m.ExternalID, Author: m.Actor, Body: m.Body, Public: true}
	rows := []Message{row, row}
	h := Handler{Airedale: func(context.Context, source.Reference, string, string) ([]Message, error) { return rows, nil }}
	check := func(ok bool) {
		t.Helper()
		ref, err := h.deliver(context.Background(), w, m, false)
		if (err == nil) != ok || ok && ref != row.Receipt || w.posts+w.lookups != 0 {
			t.Fatal("unsafe lookup")
		}
	}
	check(false)
	rows = rows[:1]
	check(true)
	rows[0].Body = "changed"
	check(false)
	rows = nil
	check(false)
}

func TestGitLab(t *testing.T) {
	w := &fakeWriter{kind: "gitlab"}
	m := source.Comment{Reference: source.Reference{Kind: w.kind, Actor: "actor", ExternalID: "42"}, Operation: id(), Body: "fixed"}
	h := Handler{}
	ref, err := h.deliver(context.Background(), w, m, true)
	if err != nil || ref != "found" || w.posts != 1 || w.lookups != 1 {
		t.Fatal("missing readback")
	}
}
