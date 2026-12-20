package ticket

import (
	"collie/internal/source"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNativeSettings(t *testing.T) {
	api, hook := newID(), newID()
	for _, deployment := range []string{"jira_cloud", "jira_data_center", "gitlab_self_managed", "gitlab_com"} {
		b := binding{grant: newID(), kind: strings.Split(deployment, "_")[0], endpoint: "https://site.invalid"}
		raw, _ := json.Marshal(map[string]nativePolicy{b.grant: {Deployment: deployment, Endpoint: b.endpoint, SecretRef: api, VerifySecretRefs: []string{hook}}})
		t.Setenv("COLLIE_NATIVE_GRANTS", string(raw))
		n := obj{"deployment": deployment}
		m := obj{"native": n, "mode": "api"}
		check := func(want error) {
			t.Helper()
			a, e := b.nativeSettings(m, api, []string{"read", "sync", "comment", "update"})
			if e != want || e == nil && !slices.Equal(a, []string{"read", "sync"}) {
				t.Fatalf("%s: %v %v", deployment, a, e)
			}
		}
		check(nil)
		n["ingress"] = "direct"
		check(invalid)
		m["mode"] = "hybrid"
		check(invalid)
		n["verifySecretRef"] = api
		check(invalid)
		n["verifySecretRef"] = newID()
		check(hidden)
		n["verifySecretRef"] = hook
		check(nil)
		b.config = obj{"native": obj{"deployment": "other"}}
		check(invalid)
		b.kind = "airedale"
		check(invalid)
	}
}

// Run only with the app and vault roles of a newly migrated local fixture.
func TestNativeCRUD(t *testing.T) {
	if os.Getenv("T09_FRESH") == "" || os.Getenv("R5_VAULT_URL") == "" {
		t.Skip("fresh R5 fixture only")
	}
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	connect := func(name, user string) *pgx.Conn {
		cfg, e := pgx.ParseConfig(os.Getenv(name))
		must(e)
		if cfg.Host != "127.0.0.1" || cfg.User != user {
			t.Fatal("local fixture required")
		}
		c, e := pgx.ConnectConfig(ctx, cfg)
		must(e)
		t.Cleanup(func() { c.Close(ctx) })
		return c
	}
	app, vault := connect("T09_URL", "collie_app"), connect("R5_VAULT_URL", "collie_vault")
	if app.Config().Port != vault.Config().Port || app.Config().Database != vault.Config().Database {
		t.Fatal("different fixtures")
	}
	var empty bool
	must(app.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty))
	if !empty {
		t.Fatal("fresh database required")
	}
	s := request{Context: ctx, org: newID(), ws: newID(), user: newID(), member: newID(), action: "createSource", Config: Config{Origin: "https://direct.invalid"}}
	_, e := app.Exec(ctx, "insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", s.org)
	must(e)
	begin := func(c *pgx.Conn) pgx.Tx {
		tx, e := c.Begin(ctx)
		must(e)
		_, e = tx.Exec(ctx, "select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", s.org, s.ws, s.user)
		must(e)
		return tx
	}
	api, first, next, conn, grant := newID(), newID(), newID(), newID(), newID()
	v := begin(vault)
	for _, id := range []string{api, first, next} {
		_, e = v.Exec(ctx, "insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'fixture','1','fixture')", id, s.org)
		must(e)
	}
	must(v.Commit(ctx))
	s.tx = begin(app)
	defer s.tx.Rollback(ctx)
	must(s.exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", s.ws, s.org))
	must(s.exec("insert into connections(id,organization_id,kind,name,endpoint,secret_id,instance_key,enabled,health) values($1,$2,'jira','demo','https://site.invalid',$3,'site',true,'healthy')", conn, s.org, api))
	must(s.exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{read,sync,webhook,comment}')", grant, s.org, s.ws, conn))
	raw, _ := json.Marshal(map[string]nativePolicy{grant: {Deployment: "jira_cloud", Endpoint: "https://site.invalid", SecretRef: api, VerifySecretRefs: []string{first, next}, Capabilities: json.RawMessage(`{"level":"comment"}`)}})
	t.Setenv("COLLIE_NATIVE_GRANTS", string(raw))
	t.Setenv("COLLIE_RECEIVER_ORIGIN", "https://receiver.invalid")
	n := obj{"deployment": "jira_cloud", "ingress": "direct", "verifySecretRef": first}
	s.in = obj{"connectionRef": conn, "projectRef": "demo", "native": n, "mode": "hybrid", "trigger": obj{"kind": "label", "value": "ai"}, "permissions": obj{"level": "comment"}, "intervalSeconds": float64(60)}
	out, e := s.changeSource()
	must(e)
	if out["webhookUrl"] != s.Origin+"/webhooks/jira/"+s.id || out["capabilities"].(obj)["level"] != "comment" {
		t.Fatal("create")
	}
	s.action = "updateSource"
	s.match = s.etag
	delete(s.in, "connectionRef")
	delete(s.in, "projectRef")
	delete(s.in, "capabilities")
	n["verifySecretRef"] = next
	n["ingress"] = "receiver"
	out, e = s.changeSource()
	must(e)
	if out["webhookUrl"] != "https://receiver.invalid/webhooks/jira/"+s.id {
		t.Fatal("receiver")
	}
	var ok bool
	must(s.row("select webhook_secret_id=$2 and writer_epoch=2 and interval_seconds=60 and filters#>>'{native,verifySecretRef}'=$3 from source_bindings where id=$1", s.id, next, next).Scan(&ok))
	if !ok {
		t.Fatal("rotation")
	}
	if _, e = s.changeSource(); e != status(412) {
		t.Fatal("stale", e)
	}
	s.match = s.etag
	delete(s.in, "capabilities")
	s.in["native"] = obj{"deployment": "jira_cloud"}
	s.in["mode"] = "api"
	s.in["enabled"] = false
	out, e = s.changeSource()
	must(e)
	if out["webhookUrl"] != nil || out["enabled"] != false {
		t.Fatal("disable")
	}
	s.action = "deleteSource"
	s.match = s.etag
	_, e = s.changeSource()
	must(e)
	if _, e = s.sources(); e != pgx.ErrNoRows {
		t.Fatal("removed", e)
	}
}

func TestNativeWriteLimits(t *testing.T) {
	caps := obj{"level": "transition", "fields": []string{"priority"}, "transitions": []string{"close"}}
	if !allowsUpdate(caps, caps) || allowsUpdate(caps, obj{"level": "update", "fields": []string{"priority"}}) ||
		allowsUpdate(obj{"level": "update", "fields": []string{"description"}}, caps) {
		t.Fatal("write limits")
	}
}

type nativeProbe struct{ source.Scope }

func (p nativeProbe) Read(ctx context.Context, ref source.Reference) (source.Snapshot, error) {
	err := p.Within(ctx, func(pgx.Tx) error { return nil })
	if err != nil {
		return source.Snapshot{}, err
	}
	return (&fake{}).Read(ctx, ref)
}

type probeTx struct {
	pgx.Tx
	begins int
}

func (tx *probeTx) Begin(context.Context) (pgx.Tx, error) {
	tx.begins++
	return tx, nil
}
func (*probeTx) Commit(context.Context) error   { return nil }
func (*probeTx) Rollback(context.Context) error { return nil }

func TestNativeWriteReaderScope(t *testing.T) {
	tx := &probeTx{}
	s := request{Context: t.Context(), pool: new(pgxpool.Pool), tx: tx, write: true, org: newID(), ws: newID(), user: newID()}
	b := binding{kind: "jira", project: "demo", actor: "verified"}
	scope := source.Scope{Pool: s.pool, Org: s.org, Workspace: s.ws, User: s.user}
	s.Reader = nativeProbe{scope}
	if _, err := s.remote(b, "101"); err != nil || tx.begins != 1 {
		t.Fatalf("expected nested access check, begins=%d err=%v", tx.begins, err)
	}
	s.write = false
	if _, err := s.remote(b, "101"); err != nil || tx.begins != 2 {
		t.Fatalf("read scope: begins=%d err=%v", tx.begins, err)
	}
	pool, org, workspace, user := scope, scope, scope, scope
	pool.Pool = new(pgxpool.Pool)
	org.Org, workspace.Workspace, user.User = newID(), newID(), newID()
	for name, other := range map[string]source.Scope{"pool": pool, "org": org, "workspace": workspace, "user": user} {
		s.Reader = nativeProbe{other}
		if _, err := s.remote(b, "101"); err != source.Hidden || tx.begins != 2 {
			t.Fatalf("scope mismatch %s: begins=%d err=%v", name, tx.begins, err)
		}
	}
}
