package repairworker

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"collie/internal/queue"
	"collie/internal/repair"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLeaseRecovery(t *testing.T) { testLease(t, "repair") }
func TestReviewLease(t *testing.T)   { testLease(t, "review") }

func testLease(t *testing.T, stage string) {
	if os.Getenv("T20_FRESH") == "" || (stage == "review") != (os.Getenv("T21_REVIEW_LEASE") == "1") {
		t.Skip("requires isolated V1 fixture")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T20_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" {
		t.Fatal("requires local fixture")
	}

	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("requires fresh database")
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws := newID(), newID()
	exec("insert into organizations(id,slug,name,state) values($1,$2,'demo','active')", org, newID())
	exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true)", org, ws)
	exec("select set_config('app.user_id',$1,true)", newID())
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	user, om, wm := newID(), newID(), newID()
	exec("select set_config('app.user_id',$1,true)", user)
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','demo',false)", user)
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
	seed := func(table, cols, values string, args ...any) {
		t.Helper()
		exec("insert into "+table+"(id,organization_id,workspace_id,"+cols+") values($1,$2,$3,"+values+")", append([]any{args[0], org, ws}, args[1:]...)...)
	}
	seed("workspace_members", "member_id,state", "$4,'active'", wm, om)
	seed("member_roles", "member_id,role", "$4,'reviewer'", newID(), wm)
	seed("member_roles", "member_id,role", "$4,'developer'", newID(), wm)
	binding, tid, version, pol, run := newID(), newID(), newID(), newID(), newID()
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "'builtin','builtin','manual','{}','{read}',now(),1", binding)
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$4,'builtin','a','a','a','open',$5,'active',1", tid, binding, stage)
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$4,1,'s1','digest','test','','{}','{}'", version, tid)
	seed("policies", "mode,version,max_risk,max_parallel,enabled,token_budget,cost_limit", "'autonomous_repair',1,2,1,true,200,1", pol)
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','running'", run, tid, version, pol)

	plan := newID()
	seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", "$4,1,'digest',2,'scope','strategy','accept','verify'", plan, run)
	if _, e = queue.Schedule(ctx, tx, version, "analysis", 5, 0); e != nil {
		t.Fatal(e)
	}
	job, e := queue.Schedule(ctx, tx, version, stage, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	q := queue.Store{Scope: source.Scope{Pool: p, Org: org, Workspace: ws, User: user}, Limit: 1, TTL: time.Second, MaxAttempts: 1}
	w := worker{owner: newID(), cfg: config{Binding: binding, Plan: repair.Key{Ticket: tid, Run: run, Plan: plan, Digest: "digest"}}, store: repair.Store{Queue: q}}
	if stage == "review" {
		if e = w.claim(ctx, "repair"); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("wrong stage", e)
		}
	}
	if e = w.claim(ctx, stage); e != nil {
		t.Fatal(e)
	}
	if w.job.Stage != stage || w.job.ID != job || w.job.Token != 1 || w.job.Attempts != 1 {
		t.Fatal("unexpected lease")
	}
	if e = q.Heartbeat(ctx, w.job); e != nil {
		t.Fatal(e)
	}
	if stage == "review" {
		if e = w.claim(ctx, "review"); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal("duplicate lease", e)
		}
		return
	}
	if e = w.recover(ctx); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("live lease recovery", e)
	}
	time.Sleep(q.TTL + 50*time.Millisecond)
	if e = w.recover(ctx); e != nil {
		t.Fatal(e)
	}
	if e = w.recover(ctx); e != nil {
		t.Fatal(e)
	}
	if e = w.claim(ctx, "repair"); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("reclaimed stopped job", e)
	}
	if e = q.Within(ctx, func(tx pgx.Tx) error {
		var ok bool
		return tx.QueryRow(ctx, "select true from tickets t join workflow_runs f on f.ticket_id=t.id where t.id=$1 and t.control='blocked' and t.phase='handoff' and f.state='cancelled'", tid).Scan(&ok)
	}); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("T20_RUNNER") != "" {
		t.Run("sandbox", func(t *testing.T) { testSandbox(t, q.Scope) })
	}
}
