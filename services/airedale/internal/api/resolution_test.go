package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"airedale/internal/verification"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestResolutionInput(t *testing.T) {
	plan, env := id(), id()
	d := "sha256:" + digest("synthetic")
	valid := object{"planId": plan, "environmentId": env, "mode": "manual", "manual": object{"deploymentDigest": d, "proofId": id(), "result": "passed", "coverage": []string{"login"}, "executedAt": "2026-01-01T00:00:00Z"}}
	if r := resolutionInput("verifyDeployment", valid); r.Manual == nil || r.Manual.DeploymentDigest != d {
		t.Fatal("manual evidence lost")
	}
	for _, body := range []object{
		{"planId": plan, "environmentId": env, "mode": "manual"},
		{"planId": plan, "environmentId": env, "mode": "inspect", "manual": valid["manual"]},
		{"planId": plan, "environmentId": env, "mode": "whippet", "proofId": id()},
		{"planId": plan, "environmentId": env, "mode": "inspect", "repositoryId": id()},
		{"planId": plan, "environmentId": env, "mode": "manual", "manual": true},
	} {
		func() {
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != 400 {
					t.Fatal("accepted invalid verification")
				}
			}()
			resolutionInput("verifyDeployment", body)
		}()
	}
}

// Synthetic ledger rows exercise projection and the confirmation transaction.
// The Git and proof gates are deliberately not simulated by the HTTP handler.
func testResolution(t *testing.T, pool *pgxpool.Pool, q *request, devID, ws, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "resolution", "description": "synthetic", "steps": "login"})["ticketId"].(string)
	path := ws + "/tickets/" + tid
	read := func() object { t.Helper(); return call(200, "GET", path+"/resolution", team, "", "", nil) }
	call(403, "GET", path+"/resolution", reporter, "", "", nil)
	view := read()
	if view["inputRevision"] != "i1" || len(view["cases"].([]any))+len(view["checks"].([]any))+len(view["deliveries"].([]any)) != 0 {
		t.Fatal("unexpected prior resolution")
	}
	s := verification.Scope{TicketID: tid, PlanID: id(), EnvironmentID: id(), InputRevision: "i1"}
	inspect := object{"planId": s.PlanID, "environmentId": s.EnvironmentID, "mode": "inspect"}
	old := *tag
	call(403, "POST", path+"/verifications", reporter, "", old, inspect)
	call(428, "POST", path+"/verifications", team, "", "", inspect)
	call(409, "POST", path+"/verifications", team, "", old, inspect)
	d, e := "sha256:"+digest("deployment"), "sha256:"+digest("evidence")
	repo := id()
	target := object{"repositoryId": repo, "headCommit": digest("head"), "mergedCommit": digest("merged"), "deployedCommit": digest("merged"), "deployedAt": "2026-01-01T00:00:00Z", "private": "hidden"}
	fixture := func(fn func()) {
		t.Helper()
		if err := transaction(q, pool, func() { q.scope(devID); fn() }); err != nil {
			t.Fatal(err)
		}
	}
	appendCheck := func(env, state string) {
		q.exec(`INSERT INTO repair_verifications(organization_id,workspace_id,ticket_id,plan_id,environment_id,id,actor_id,mode,state,deployment_digest,evidence_digest,proof_id,snapshot)
 SELECT $1,$2,$3,$4,$5,$6,w.id,'manual',$7,$8,$9,$10,$11 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE o.user_id=$12`, q.org, q.ws, tid, s.PlanID, env, id(), state, d, e, id(), object{"targets": []object{target}, "proof": "hidden"}, devID)
	}
	fixture(func() {
		q.exec(`INSERT INTO repair_plans(organization_id,workspace_id,id,ticket_id,round,source_revision,input_revision,control_version,binding_version,policy_version,plan_revision,scope,bases,evidence,risk)
 SELECT organization_id,workspace_id,$2,id,round,source_revision,input_revision,control_version,(SELECT row_version FROM source_bindings WHERE kind='native'),0,'v1','fixture',$3,'{}','R1' FROM tickets WHERE id=$1`, tid, s.PlanID, []object{{"repositoryId": repo, "revision": digest("base")}})
		q.exec("INSERT INTO repositories(organization_id,workspace_id,id,mode,config) VALUES($1,$2,$3,'local','{}')", q.org, q.ws, repo)
		q.exec(`INSERT INTO repair_deliveries(organization_id,workspace_id,ticket_id,plan_id,repository_id,id,deploy_order,branch,base_commit,head_commit,request_digest)
 VALUES($1,$2,$3,$4,$5,$6,1,'repair/synthetic',$7,$8,$9)`, q.org, q.ws, tid, s.PlanID, repo, id(), digest("base"), digest("head"), d)
		appendCheck(s.EnvironmentID, "passed")
		appendCheck(id(), "failed")
	})
	call(412, "POST", path+"/verifications", team, "", old, inspect)
	view = read()
	raw, _ := json.Marshal(view)
	checks := view["checks"].([]any)
	if strings.Contains(string(raw), "hidden") || len(checks) != 2 || checks[0].(object)["evidenceDigest"] != nil || checks[1].(object)["evidenceDigest"] != e || len(view["deliveries"].([]any)) != 1 {
		t.Fatal("resolution evidence")
	}
	invite := object{"planId": s.PlanID, "environmentId": s.EnvironmentID, "evidenceDigest": e, "version": d, "summary": "synthetic", "steps": []string{"login"}}
	call(400, "POST", path+"/invitations", team, "", *tag, object{"planId": s.PlanID, "environmentId": s.EnvironmentID, "evidenceDigest": e, "version": d, "summary": "synthetic", "steps": "login"})
	read()
	call(409, "POST", path+"/invitations", team, "", *tag, invite)
	fixture(func() { appendCheck(s.EnvironmentID, "passed") })
	read()
	old = *tag
	// Missing approved chain must still block a forged passing row.
	call(409, "POST", path+"/invitations", team, "", old, invite)
	checkPeer := testCases(t, q, fixture, ws, reporter, team, tid, s.PlanID, tag, call)
	read()
	old = *tag
	key := id()
	r := httptest.NewRequest("POST", path+"/invitations", nil)
	r.SetPathValue("ticketId", tid)
	r.Header.Set("Authorization", "Bearer "+team)
	inviteRequest := &request{ctx: t.Context(), ws: q.ws, op: "inviteAcceptance", r: r, key: key, match: old, input: invite, receipt: id(), trace: id()}
	// Exercise only the post-gate transaction and then retry through real HTTP.
	if err := transaction(inviteRequest, pool, func() {
		inviteRequest.authorize("tickets:write")
		check(inviteRequest.resolutionAccess(t.Context(), s))
		require(!inviteRequest.replay(tid), 409)
		inviteRequest.invite(s, "open", e, d)
		inviteRequest.record(tid)
		inviteRequest.finish(false)
	}); err != nil {
		t.Fatal(err)
	}
	replay := call(202, "POST", path+"/invitations", team, key, old, invite)
	if replay["operationId"] != inviteRequest.receipt || replay["resourceId"] != tid {
		t.Fatal("receipt replay")
	}
	call(200, "GET", ws+"/operations/"+inviteRequest.receipt, team, "", "", nil)
	if read()["checks"].([]any)[0].(object)["invited"] != true {
		t.Fatal("missing invitation")
	}
	call(409, "POST", path+"/invitations", team, "", *tag, invite)
	fixture(func() {
		var ok bool
		check(q.row(`SELECT status='waiting' AND confirmation_started_at IS NOT NULL AND cardinality(reminded_days)=0
 AND (SELECT count(*) FROM messages WHERE report_id=$1 AND visibility='public')=1
 AND (SELECT count(*) FROM repair_invitations WHERE ticket_id=$1)=1 FROM reports WHERE id=$1`, tid).Scan(&ok))
		require(ok, 409)
	})
	// Repeating the same overdue sweep must not duplicate the reminder.
	now := time.Now().Add(4 * 24 * time.Hour)
	for range 2 {
		if err := runReminders(t.Context(), pool, q.org, q.ws, now); err != nil {
			t.Fatal(err)
		}
	}
	fixture(func() {
		var count int
		check(q.row("SELECT count(*) FROM report_events WHERE report_id=$1 AND kind='ticket.reminded'", tid).Scan(&count))
		require(count == 1, 409)
	})
	call(200, "GET", path, team, "", "", nil)
	call(202, "POST", path+"/actions", team, "", *tag, object{"action": "cancel"})
	if read()["deliveries"].([]any)[0].(object)["state"] != "stopped" {
		t.Fatal("missing stop")
	}
	call(409, "POST", path+"/verifications", team, "", *tag, inspect)
	checkPeer()
}
