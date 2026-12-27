package api

import (
	"strconv"
	"testing"

	"airedale/internal/review"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Reuse the conversation suite's scoped identities, real HTTP handler and V1.
func testReview(t *testing.T, pool *pgxpool.Pool, q *request, devID, ws, admin, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object, login func() string) {
	t.Helper()
	fixture := func(fn func()) {
		t.Helper()
		if err := transaction(q, pool, func() { q.scope(devID); fn() }); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path, auth string) object { t.Helper(); return call(200, "GET", path, auth, "", "", nil) }
	member := ws + "/members/" + devID
	roles := func(role string) {
		get(member, admin)
		call(200, "PUT", member, admin, "", *tag, object{"roles": []string{role}})
	}
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "review", "description": "synthetic"})["ticketId"].(string)
	path := ws + "/tickets/" + tid
	policy := get(ws+"/analysis-policy", admin)["policy"].(object)
	policy["mode"], policy["enabled"], policy["maxRisk"] = "controlled_repair", true, 3
	call(200, "PUT", ws+"/analysis-policy", admin, "", *tag, policy)
	p := review.Plan{TicketID: tid, Revision: "v1", Scope: "synthetic scope", Risk: "R3",
		Bases:    []review.Base{{RepositoryID: id(), Revision: "base"}},
		Evidence: review.Evidence{Refs: []string{"artifact"}, Impact: "synthetic impact"}}
	fixture(func() {
		check(q.row(`SELECT t.round,t.source_revision,t.input_revision,t.control_version,b.row_version,a.revision
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id JOIN source_bindings b ON b.id=s.binding_id
 JOIN analysis_policies a ON a.workspace_id=t.workspace_id WHERE t.id=$1`, tid).Scan(&p.Round, &p.SourceRevision, &p.InputRevision, &p.ControlVersion, &p.BindingVersion, &p.PolicyVersion))
	})
	propose := func() object {
		t.Helper()
		p.ID = id()
		fixture(func() { check(review.Propose(q.ctx, q.tx, p)) })
		return object{"action": "approve", "planId": p.ID, "planRevision": p.Revision, "inputRevision": p.InputRevision,
			"policyRevision": strconv.FormatInt(p.PolicyVersion, 10), "bases": p.Bases, "reason": "synthetic"}
	}
	queue := func(want bool) {
		t.Helper()
		for _, v := range get(ws+"/decisions?kind=review", team)["items"].([]any) {
			row := v.(object)
			if row["ticketId"] == tid {
				if !want || row["suggestion"] != p.Scope || row["risk"] != p.Risk || row["impact"] != p.Evidence.Impact {
					t.Fatal("incorrect queued review")
				}
				return
			}
		}
		if want {
			t.Fatal("missing review")
		}
	}
	body := propose()
	for _, actor := range []string{reporter, team} {
		if get(path, actor)["review"] != nil {
			t.Fatal("review details leaked")
		}
		call(403, "POST", path+"/actions", actor, "", *tag, body)
	}
	roles("reviewer")
	team = login()
	queue(true)
	get(path, team)
	stale := *tag
	call(409, "POST", path+"/actions", team, "", stale, body)
	body["action"] = "request_changes"
	call(202, "POST", path+"/actions", team, "", stale, body)
	queue(false)
	p.Risk = "R4"
	body = propose()
	get(path, team)
	version := *tag
	call(409, "POST", path+"/actions", team, "", version, body)
	body["action"] = "reject"
	call(202, "POST", path+"/actions", team, "", version, body)
	p.Risk, p.IndependentReview, p.Evidence.IndependentRef = "R3", true, "independent"
	body = propose()
	call(412, "POST", path+"/actions", team, "", stale, body)
	if get(path, team)["review"].(object)["planId"] != p.ID {
		t.Fatal("wrong version")
	}
	version = *tag
	body["bases"] = []review.Base{{RepositoryID: p.Bases[0].RepositoryID, Revision: "changed"}}
	call(409, "POST", path+"/actions", team, "", version, body)
	body["bases"] = p.Bases
	key := id()
	for range 2 {
		if call(202, "POST", path+"/actions", team, key, version, body)["resourceId"] != p.ID {
			t.Fatal("receipt")
		}
	}
	approved := func(plan review.Plan, want bool) {
		t.Helper()
		fixture(func() {
			ok, err := review.Approved(q.ctx, q.tx, plan)
			check(err)
			if ok != want {
				t.Error("unexpected approval", ok)
			}
		})
	}
	approved(p, true)
	changed := p
	changed.Evidence.Refs = []string{"replaced"}
	approved(changed, false)
	roles("developer")
	approved(p, false)
	call(404, "POST", path+"/actions", team, key, version, body)
	roles("reviewer")
	team = login()
	approved(p, false) // A new grant cannot resurrect the old approval.
	body = propose()
	queue(true)
	get(ws+"/analysis-policy", admin)
	call(200, "PUT", ws+"/analysis-policy", admin, "", *tag, policy)
	queue(false)
	p.PolicyVersion++
	body = propose()
	get(path, reporter)
	call(202, "POST", path+"/acceptance", reporter, "", *tag, object{"outcome": "help"})
	queue(false)
	if get(path, team)["review"] != nil {
		t.Fatal("plan survived stop")
	}
	call(409, "POST", path+"/actions", team, "", *tag, body)
	p.ID = id()
	fixture(func() {
		if err := review.Propose(q.ctx, q.tx, p); err != pgx.ErrNoRows {
			t.Errorf("proposal after help: %v", err)
		}
	})
	roles("developer")
}
