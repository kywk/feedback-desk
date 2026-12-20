package resolution

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"collie/internal/cases"
	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/ticket"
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
	engineer, reporter, reportToken := token, id(), id()
	mode := os.Getenv("R9_PATH")
	ext := &fixtureSource{Snapshot: source.Snapshot{TicketID: "a", ReporterRef: reporter, Version: "s1", Status: "open", Control: "active", Summary: "synthetic", ETag: `"r1"`}}
	external := mode == "external" || mode == "unresolved"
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
		om, wm := id(), id()
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','reporter',false)", reporter)
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, s.OrganizationID, reporter)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, s.OrganizationID, s.WorkspaceID, om)
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'reporter')", id(), s.OrganizationID, s.WorkspaceID, wm)
		rh := sha256.Sum256([]byte(reportToken))
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), reporter, base64.RawURLEncoding.EncodeToString(rh[:]))
		exec("update tickets set reporter_ref=$1", reporter)
		exec("update source_bindings set allowed_actions='{read,comment}' where kind='builtin'")
		if external {
			conn, grant := id(), id()
			exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','source','https://source.invalid','test-instance',true,'healthy')", conn, s.OrganizationID)
			exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read,comment,sync}')", grant, s.OrganizationID, s.WorkspaceID, conn, id())
			exec("insert into external_accounts(id,organization_id,workspace_id,instance_key,external_user_id,member_id,verified_at) select $1,w.organization_id,w.workspace_id,'test-instance','operator',w.id,now() from workspace_members w join organization_members m on m.id=w.member_id where m.user_id=$2", id(), s.UserID)
			exec("update source_bindings set grant_id=$1,kind='airedale',sync_mode='poll',allowed_actions='{read,comment,sync}'", grant)
			exec("update tickets set instance_key='test-instance'")
		}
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
	if external {
		c.Reader = func(platform.Scope) source.Reader { return ext }
	}
	mux := http.NewServeMux()
	ticket.Register(mux, pool, ticket.Config{Lifecycle: Register(mux, pool, c)})
	server := httptest.NewServer(mux)
	defer server.Close()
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
		path := server.URL + "/api/v1/workspaces/" + parts[1] + "/tickets/" + u.TicketID
		if op != "" {
			path += "/" + op
		}
		req, err := http.NewRequest(method, path, strings.NewReader(string(body)))
		must(err)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if tag != "" {
			req.Header.Set("If-Match", tag)
			req.Header.Set("Idempotency-Key", key)
		}
		w, err := server.Client().Do(req)
		must(err)
		defer w.Body.Close()
		var out obj
		must(json.NewDecoder(w.Body).Decode(&out))
		if w.StatusCode != want {
			t.Fatalf("%s %d %v", op, w.StatusCode, out)
		}
		return w.Header.Get("ETag"), out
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
	evidence := func(kind, ref, digest, visibility, proofID string) {
		within(func(tx pgx.Tx) {
			_, err := tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at) values($1,$2,$3,$4,$5,$6,$7,$8,$9,now()+interval '1 hour')`, proofID, s.OrganizationID, s.WorkspaceID, u.TicketID, kind, ref, u.VersionID, digest, visibility)
			must(err)
		})
	}
	owner := u
	recipient := u
	recipient.TicketID, recipient.VersionID, recipient.RunID = id(), id(), id()
	within(func(tx pgx.Tx) {
		_, err := tx.Exec(ctx, `insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision)
 select $1,organization_id,workspace_id,binding_id,instance_key,'b','b','b','open','deployment','active',1 from tickets where id=$2`, recipient.TicketID, owner.TicketID)
		must(err)
		_, err = tx.Exec(ctx, `insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot)
 values($1,$2,$3,$4,1,$5,'digest-b','B','','{}','{}')`, recipient.VersionID, s.OrganizationID, s.WorkspaceID, recipient.TicketID, recipient.SourceRevision)
		must(err)
		_, err = tx.Exec(ctx, `insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state)
 select $1,organization_id,workspace_id,$2,$3,policy_id,1,'test-b','running' from workflow_runs where id=$4`, recipient.RunID, recipient.TicketID, recipient.VersionID, owner.RunID)
		must(err)
	})
	u = recipient
	evidence("verification.coverage", u.PlanID, pin(u), "internal", id())
	tag, _ := call("resolution", "", "", nil, 200)
	if external {
		ext.Version = "drift"
		call("case-links", tag, id(), obj{"action": "confirm", "caseId": u.PlanID}, 404)
		ext.Version = "s1"
		// Drift after source lookup, before the locked Link transaction.
		changeReporter := func(value string) error {
			return platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "update tickets set reporter_ref=$1 where id=$2", value, owner.TicketID)
				return err
			})
		}
		ext.onReadA = func() error { return changeReporter("changed") }
		call("case-links", tag, id(), obj{"action": "confirm", "caseId": u.PlanID}, 404)
		ext.onReadA = nil
		must(changeReporter(reporter))
	}
	call("case-links", tag, id(), obj{"action": "confirm", "caseId": u.PlanID}, 202)
	u = owner
	tag, _ = read("blocked")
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
	ownerCheck := check
	u = recipient
	within(func(tx pgx.Tx) {
		if len(c.current(ctx, tx, u)) != 0 {
			t.Fatal("B observed A's deployment proofs before inspecting")
		}
	})
	tag, _ = read("blocked")
	call("verifications", tag, id(), inspect, 202)
	tag, check = read("deployed")
	var recipientDS []v.Deployment
	within(func(tx pgx.Tx) {
		recipientDS = c.current(ctx, tx, u)
		if len(ds) != 2 || len(recipientDS) != 2 {
			t.Fatal("missing deployment proofs")
		}
		for i, d := range recipientDS {
			if d.ProofID == ds[i].ProofID || d.Target != ds[i].Target {
				t.Fatal("expected separate proofs for the same repair")
			}
		}
	})
	at = time.Now().UTC()
	bad["deploymentDigest"], bad["executedAt"] = check["deploymentDigest"], at
	call("verifications", tag, id(), manual, 409) // A's manual proof cannot authorize B.
	bmid := id()
	evidence("verification.manual", parts[2], pin(u, recipientDS, parts[2], at, "passed", coverage), "internal", bmid)
	bad["proofId"] = bmid
	call("verifications", tag, id(), manual, 202)
	tag, check = read("passed")
	if check["deploymentDigest"] == ownerCheck["deploymentDigest"] || check["evidenceDigest"] == ownerCheck["evidenceDigest"] {
		t.Fatal("shared clearance")
	}
	within(func(tx pgx.Tx) {
		// Standalone proof mixing check outside the authenticated HTTP request.
		store := &cases.Store{DB: pool, Access: staffAccess, Observe: c.observe}
		engine := v.Engine{DB: pool, Sharing: store, Authorize: c.authorize, Validate: c.validate}
		clear, err := engine.Check(ctx, tx, s, u, recipientDS)
		must(err)
		if len(clear.VerificationIDs) != 2 || clear.EvidenceDigest != check["evidenceDigest"] {
			t.Fatal("incomplete recipient clearance")
		}
		mixed := append([]v.Deployment(nil), recipientDS...)
		mixed[1].ProofID = ds[1].ProofID
		if _, err := engine.Check(ctx, tx, s, u, mixed); !errors.Is(err, v.ErrBlocked) {
			t.Fatalf("mixed deployment proofs: %v", err)
		}
		store.Access = func(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
			if i.TicketID == owner.TicketID {
				return cases.Access{}
			}
			return staffAccess(ctx, tx, s, i)
		}
		if _, err := engine.Check(ctx, tx, s, u, recipientDS); !errors.Is(err, cases.Hidden) {
			t.Fatalf("owner access revoked: %v", err)
		}
	})
	if mode == "revoked" {
		call("case-links", tag, id(), obj{"action": "release", "caseId": u.PlanID}, 202)
		_, revoked := call("resolution", "", "", nil, 200)
		if len(revoked["checks"].([]any)) != 0 {
			t.Fatal("released ticket retained clearance")
		}
		call("verifications", tag, id(), inspect, 404)
	}
	assertIndependent := func() {
		t.Helper()
		within(func(tx pgx.Tx) {
			var ok bool
			must(tx.QueryRow(ctx, `select a.status='closed' and b.status='open' and b.current_revision=1 and b.phase='verification'
 and (select count(*) from case_links where case_id=$3 and ticket_id in ($1,$2) and released_at is null)=2
 and exists(select from workflow_runs where id=$4 and ticket_id=b.id and state='running' and stopped_at is null)
 and not exists(select from acceptances where run_id=$4)
 from tickets a,tickets b where a.id=$1 and b.id=$2`, owner.TicketID, recipient.TicketID, owner.PlanID, recipient.RunID).Scan(&ok))
			if !ok {
				t.Fatal("expected closed A and independently active B with both links intact")
			}
		})
	}
	u = owner
	tag, check = read("passed")
	if check["evidenceDigest"] != ownerCheck["evidenceDigest"] {
		t.Fatal("owner clearance changed")
	}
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
	if mode == "revoked" {
		within(func(tx pgx.Tx) {
			_, err := tx.Exec(ctx, "update connection_grants set revoked_at=now() where id=(select grant_id from repositories limit 1)")
			must(err)
		})
		_, out = call("resolution", "", "", nil, 200)
		if len(out["checks"].([]any)) != 0 {
			t.Fatal("revoked repository visible")
		}
		call("verifications", tag, key, inspect, 403)
		return
	}
	op := out["operationId"].(string)
	h := c.Handler(pool)
	if h.Handle(ctx, s, op) == nil {
		t.Fatal("missing delivery approval")
	}
	var observed observation
	var clear v.Clearance
	within(func(tx pgx.Tx) {
		observed, err = observeBinding(ctx, tx, s, u.TicketID)
		must(err)
		_, gate := compose(pool, c, observed.access)
		clear, err = gate.Check(ctx, tx, s, u, ds)
		must(err)
	})
	raw, err := json.Marshal(invitation.Approval{Clearance: clear, Public: cases.Public{Summary: "fixed", Version: "v2", Steps: steps}})
	must(err)
	evidence("case.delivery", string(raw), pin(parts[0], parts[1], parts[2], u), "internal", id())
	worker := s
	must(worker.UserID.Scan(id()))
	job := id()
	seedBusy := func() {
		within(func(tx pgx.Tx) {
			exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); must(err) }
			om, wm := id(), id()
			exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','worker',false)", worker.UserID)
			exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, s.OrganizationID, worker.UserID)
			exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, s.OrganizationID, s.WorkspaceID, om)
			exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", id(), s.OrganizationID, s.WorkspaceID, wm)

			exec(`insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch)
 values($1,$2,$3,$4,'repair','synthetic-reconcile','reconciling',0,now(),0,0,1)`, job, s.OrganizationID, s.WorkspaceID, u.RunID)
			exec(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 select $1,organization_id,workspace_id,$2,'rd',version_id,policy_id,'synthetic-task','synthetic','{}','running',now()+interval '1 hour' from workflow_runs where id=$3`, id(), job, u.RunID)
		})
	}
	verifyReclaim := func() {
		var version string
		within(func(tx pgx.Tx) {
			must(tx.QueryRow(ctx, `select payload->>'NewVersionID' from outbox_events where topic='case.reclaim' and delivered_at is null`).Scan(&version))
		})
		if c.Reclaim(ctx, pool, s, version) == nil {
			t.Fatal("human worker")
		}
		if err := c.Reclaim(ctx, pool, worker, version); !errors.Is(err, cases.Conflict) {
			t.Fatalf("busy: %v", err)
		}
		change := func(q string, args ...any) { within(func(tx pgx.Tx) { _, err := tx.Exec(ctx, q, args...); must(err) }) }
		change("update work_items set state='cancelled' where id=$1", job)
		if err := c.Reclaim(ctx, pool, worker, version); !errors.Is(err, cases.Conflict) {
			t.Fatalf("task still cancelling: %v", err)
		}
		change("update agent_tasks set state='cancelled',cancelled_at=now() where work_id=$1 and state='cancelling'", job)
		change("update users set disabled_at=now() where id=$1", s.UserID)
		if c.Reclaim(ctx, pool, worker, version) == nil {
			t.Fatal("revoked")
		}
		change("update users set disabled_at=null where id=$1", s.UserID)
		const eventState = `update ticket_events set state=$1 where ticket_id=$2 and kind in ('ticket.reopened','reopen','acceptance.unresolved')`
		change(eventState, "ignored", u.TicketID)
		if c.Reclaim(ctx, pool, worker, version) == nil {
			t.Fatal("ignored original event")
		}
		change(eventState, "processed", u.TicketID)
		if external {
			ext.onReadA = func() error {
				change("update users set disabled_at=now() where id=$1", worker.UserID)
				return nil
			}
			if c.Reclaim(ctx, pool, worker, version) == nil {
				t.Fatal("worker revoked during read")
			}
			ext.onReadA = nil
			change("update users set disabled_at=null where id=$1", worker.UserID)
			rev := ext.Version
			ext.Version = "drift"
			if !errors.Is(c.Reclaim(ctx, pool, worker, version), cases.Stale) {
				t.Fatal("source drift")
			}
			ext.Version = rev
		}
		calls := 0
		c.Analyze = func(_ context.Context, _ pgx.Tx, actor platform.Scope, cmp cases.Comparison) bool {
			calls++
			if actor != s || cmp.NewVersionID != version || cmp.PreviousRunID != u.RunID || cmp.EvidenceDigest == "" {
				t.Fatal("wrong comparison")
			}
			return mode != "unresolved"
		}
		must(c.Reclaim(ctx, pool, worker, version))
		if c.Reclaim(ctx, pool, worker, version) == nil || calls != 1 {
			t.Fatal("replay", calls)
		}
		within(func(tx pgx.Tx) {
			var delivered bool
			must(tx.QueryRow(ctx, `select delivered_at is not null from outbox_events where topic='case.reclaim' and event_key=$1`, "reclaim:"+version).Scan(&delivered))
			if !delivered {
				t.Fatal("reclaim not acknowledged")
			}
			var phase string
			var n int
			must(tx.QueryRow(ctx, `select phase,(select count(*) from work_items where dedup_key='ticket:'||$2::text||':analyze') from tickets where id=$1`, u.TicketID, version).Scan(&phase, &n))
			if mode == "unresolved" && (phase != "handoff" || n != 0) || mode != "unresolved" && (phase != "triage" || n != 1) {
				t.Fatal(phase, n)
			}
		})
	}
	if external {
		h.Writer = func(context.Context, platform.Scope, source.Binding) (source.Writer, error) { return ext, nil }
		h.Airedale = func(_ context.Context, ref source.Reference, key, posted string) ([]invitation.Message, error) {
			if posted != "" || key != op {
				return nil, source.Unknown
			}
			return []invitation.Message{{Operation: key, Receipt: id(), Ticket: ref.ExternalID, Author: ref.Actor, Body: ext.body, Public: true}}, nil
		}
		if !errors.Is(h.Handle(ctx, s, op), source.Unknown) {
			t.Fatal("lost ACK")
		}
		must(Dispatch(ctx, pool, s, h, op))
		if ext.posts != 1 {
			t.Fatal("resent")
		}
		seedBusy()
		e := ticket.SourceResponse{Organization: parts[0], Workspace: parts[1], Engineer: parts[2], Binding: observed.BindingID, InvitationID: op, Ticket: u.TicketID, VersionID: u.VersionID, EventID: id(), ExternalID: "a", Reporter: reporter, Revision: "s2", Outcome: "resolved", OccurredAt: time.Now().UTC()}
		ext.Version = "s2"
		if c.Apply(ctx, pool, s, e) == nil {
			t.Fatal("not closed")
		}
		if mode == "unresolved" {
			e.Outcome = "unresolved"
		} else {
			ext.Status = "closed"
		}
		must(c.Apply(ctx, pool, s, e))
		must(c.Apply(ctx, pool, s, e))
		changed := e
		changed.Comment = "different"
		if !errors.Is(c.Apply(ctx, pool, s, changed), cases.KeyConflict) {
			t.Fatal("event key reused")
		}
		if mode == "external" {
			assertIndependent()
			ext.Status = "open"
			ext.Version = "s3"
			e.Outcome, e.Revision, e.EventID = "reopen", "s3", id()
			must(c.Apply(ctx, pool, s, e))
		}
		within(func(tx pgx.Tx) {
			var ok bool
			must(tx.QueryRow(ctx, "select status='open' and current_revision=2 and phase='handoff' and (select count(*) from acceptances)=1 from tickets where id=$1", u.TicketID).Scan(&ok))
			if !ok {
				t.Fatal("external lifecycle")
			}
		})
		verifyReclaim()
		return
	}
	must(Dispatch(ctx, pool, s, h, ""))
	if h.Handle(ctx, s, op) == nil {
		t.Fatal("duplicate delivery")
	}
	tag, _ = call("", "", "", nil, 200)
	answer := obj{"outcome": "resolved"}
	call("acceptance", tag, id(), answer, 403)
	token = reportToken
	tag, _ = call("", "", "", nil, 200)
	disable := func(on bool) {
		within(func(tx pgx.Tx) {
			_, e := tx.Exec(ctx, "update users set disabled_at=case when $1 then now() end where id=$2", on, s.UserID)
			must(e)
		})
	}
	disable(true)
	call("acceptance", tag, id(), answer, 412)
	disable(false)
	responseKey := id()
	call("acceptance", tag, responseKey, answer, 202)
	call("acceptance", tag, responseKey, answer, 202)
	token = engineer
	tag, out = call("", "", "", nil, 200)
	if out["status"] != "closed" {
		t.Fatal(out)
	}
	assertIndependent()
	seedBusy()
	call("actions", tag, id(), obj{"action": "reopen", "reason": "regression"}, 202)
	_, out = call("", "", "", nil, 200)
	if out["status"] != "open" || out["inputRevision"] != "i2" || out["progress"] != "handoff" {
		t.Fatal(out)
	}
	verifyReclaim()
	within(func(tx pgx.Tx) {
		var n int
		must(tx.QueryRow(ctx, "select count(*) from ticket_comments where comment_ref=$1", op).Scan(&n))
		if n != 1 {
			t.Fatal(n)
		}
	})
}

type fixtureSource struct {
	source.Snapshot
	onReadA func() error
	posts   int
	body    string
}

func (*fixtureSource) Kind() string { return "airedale" }
func (f *fixtureSource) Read(_ context.Context, ref source.Reference) (source.Snapshot, error) {
	switch ref.ExternalID {
	case "a":
		if f.onReadA != nil {
			return f.Snapshot, f.onReadA()
		}
		return f.Snapshot, nil
	case "b":
		return source.Snapshot{TicketID: "b", ReporterRef: "b", Version: "s1", Status: "open", Control: "active", Summary: "synthetic B", ETag: `"b1"`}, nil
	default:
		return source.Snapshot{}, source.Hidden
	}
}
func (f *fixtureSource) Post(_ context.Context, m source.Comment) (string, error) {
	f.posts++
	f.body = m.Body
	return "", source.Unknown
}
func (*fixtureSource) Lookup(context.Context, source.Comment) (string, error) { panic("unsafe lookup") }
