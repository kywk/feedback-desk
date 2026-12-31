package api

import (
	"context"
	"errors"
	"maps"
	"strings"

	"airedale/internal/verification"
)

func registerResolution(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/resolution", "readResolution", resolution)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/verifications", "verifyDeployment", resolution)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/invitations", "inviteAcceptance", resolution)
}

func resolution(q *request) {
	tid := q.r.PathValue("ticketId")
	if q.op == "readResolution" {
		q.engineer()
		q.output = q.resolutionView(tid)
		return
	}
	q.authorize("tickets:write")
	require(q.kind == "session" && q.editor(), 403)
	req := resolutionInput(q.op, q.input)
	// Serialize verification, invitation and replay with source updates and delivery.
	var status string
	check(q.row("SELECT status FROM reports WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", tid).Scan(&status))
	var input string
	check(q.row("SELECT input_revision FROM tickets WHERE id=$1 FOR UPDATE", tid).Scan(&input))
	q.status = 202
	p := q.engineeringPlan(tid)
	if p.ID != "" {
		p = q.currentEngineering(tid)
		require(q.input["deliveryRevision"] != nil, 428)
		require(q.input["planId"] == p.ID, 412)
		require(!q.engineeringAdapter(), 403)
		for _, r := range p.Rows {
			require(q.session != r.session, 403)
		}
	}
	if q.replay(tid) {
		return
	}
	view := q.resolutionView(tid)
	q.precondition()
	s := verification.Scope{OrganizationID: q.org, WorkspaceID: q.ws, TicketID: tid, ActorID: q.member, InputRevision: input,
		PlanID: q.input["planId"].(string), EnvironmentID: q.input["environmentId"].(string)}
	if p.ID != "" {
		require(amount(q.input, "deliveryRevision") == p.revision, 412)
		p.resolve(q, s, req, status)
		q.record(tid)
		q.finish(false)
		return
	}
	require(q.input["deliveryRevision"] == nil, 412)
	s.Authorize = func(ctx context.Context) error { return q.resolutionAccess(ctx, s) }
	if req.Mode != "inspect" {
		q.requireLatest(view, s)
	}
	s.RepositoryIDs = collect[string](q, `SELECT repository_id::text FROM repair_deliveries
 WHERE ticket_id=$1 AND plan_id=$2 ORDER BY deploy_order`, tid, s.PlanID)
	require(len(s.RepositoryIDs) > 0, 409)
	if q.op == "verifyDeployment" {
		_, err := verification.Record(q.ctx, q.tx, s, req)
		checkVerification(err)
	} else {
		evidence, version := q.input["evidenceDigest"].(string), q.input["version"].(string)
		checkVerification(verification.Gate(q.ctx, q.tx, s, evidence, version))
		q.invite(s, status, evidence, version)
	}
	q.record(tid)
	q.finish(false)
}

// The verification adapter rechecks the engineering chain and each repository.
// Revalidate the calling session and source at every observation and final write.
func (q *request) resolutionAccess(ctx context.Context, s verification.Scope) error {
	var actor, active bool
	err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM credentials c JOIN workspace_members w ON w.workspace_id=c.workspace_id
 JOIN member_roles m ON m.member_id=w.id AND m.role='developer'
 WHERE c.id=$1 AND w.id=$2 AND c.user_id=$3 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp()
 AND w.state='active' AND c.created_at>=w.updated_at),
 EXISTS(SELECT FROM tickets t JOIN source_refs r ON r.id=t.source_ref_id AND r.report_id=t.id
 JOIN source_bindings b ON b.id=r.binding_id AND b.kind='native' AND b.enabled
 JOIN reports a ON a.id=t.id AND a.revision::text=t.source_revision
 WHERE t.id=$4 AND t.control='active' AND NOT t.write_blocked AND NOT a.takeover
 AND a.completed_at IS NULL AND a.deleted_at IS NULL AND a.status IN ('open','in_progress','reopened')
 AND t.input_revision=$5 AND b.id=$6 AND $7::uuid=(SELECT id FROM repair_plans
 WHERE ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1)
 AND NOT EXISTS(SELECT FROM repair_stops WHERE ticket_id=t.id AND plan_id=$7))`,
		q.session, q.member, q.user, s.TicketID, s.InputRevision, q.binding, s.PlanID).Scan(&actor, &active)
	if err != nil {
		return err
	}
	if !actor {
		return verification.ErrDenied
	}
	if !active {
		return verification.ErrBlocked
	}
	return nil
}

func checkVerification(err error) {
	switch {
	case errors.Is(err, verification.ErrDenied):
		require(false, 403)
	case errors.Is(err, verification.ErrInvalid):
		require(false, 400)
	case errors.Is(err, verification.ErrStale):
		require(false, 412)
	case errors.Is(err, verification.ErrBlocked):
		require(false, 409)
	default:
		check(err)
	}
}

func resolutionInput(op string, m object) verification.Request {
	var r verification.Request
	if m["deliveryRevision"] != nil {
		sdlcPositive(m, "deliveryRevision")
		m = maps.Clone(m)
		delete(m, "deliveryRevision")
	}
	registryID(m["planId"])
	registryID(m["environmentId"])
	if op == "inviteAcceptance" {
		// Direct reports also have a steps field, but their value is plain text.
		steps, ok := m["steps"].([]string)
		require(ok, 400)
		rest := maps.Clone(m)
		delete(rest, "steps")
		fields(rest, "planId environmentId evidenceDigest summary version", "")
		require(grantDigest.MatchString(m["evidenceDigest"].(string)) && grantDigest.MatchString(m["version"].(string)), 400)
		uniqueItems(steps)
		return r
	}
	fields(m, "planId environmentId mode", "manual")
	r.Mode = m["mode"].(string)
	choices([]string{r.Mode}, "manual inspect whippet")
	require((r.Mode == "manual") == (m["manual"] != nil), 400)
	if r.Mode == "manual" {
		a := m["manual"].(object)
		fields(a, "deploymentDigest executedAt proofId coverage result", "")
		r.Manual = &verification.Manual{DeploymentDigest: a["deploymentDigest"].(string), ExecutedAt: a["executedAt"].(string),
			ProofID: registryID(a["proofId"]), Coverage: a["coverage"].([]string), Result: a["result"].(string)}
		uniqueItems(r.Manual.Coverage)
		require(grantDigest.MatchString(r.Manual.DeploymentDigest), 400)
		choices([]string{r.Manual.Result}, "passed failed inconclusive")
	}
	return r
}

func uniqueItems(items []string) {
	require(len(items) > 0, 400)
	seen := map[string]bool{}
	for _, item := range items {
		require(!seen[item], 400)
		seen[item] = true
	}
}

// A newer inspection in any environment supersedes a previously passing one.
func (q *request) requireLatest(view object, s verification.Scope) {
	checks := view["checks"].([]any)
	require(len(checks) > 0, 409)
	latest := checks[0].(object)
	require(latest["planId"] == s.PlanID && latest["environmentId"] == s.EnvironmentID && latest["invited"] == false, 409)
	if q.op == "inviteAcceptance" {
		require(latest["state"] == "passed", 409)
	} else {
		require(latest["state"] == "deployed", 409)
	}
	// A replacement grant cannot attest a result recorded under a revoked one.
	var valid bool
	check(q.row(`SELECT EXISTS(SELECT FROM (
 SELECT actor_id,created_at FROM repair_verifications WHERE ticket_id=$1
 ORDER BY created_at DESC,id DESC LIMIT 1) v
 JOIN workspace_members w ON w.id=v.actor_id AND w.state='active' AND w.updated_at<=v.created_at
 JOIN organization_members o ON o.id=w.member_id AND o.state='active'
 JOIN users u ON u.id=o.user_id AND u.disabled_at IS NULL
 JOIN member_roles m ON m.member_id=w.id AND m.role='developer' AND m.created_at<=v.created_at
 FOR SHARE OF w,o,u)`, s.TicketID).Scan(&valid))
	require(valid, 403)
}

func (q *request) invite(s verification.Scope, previous, evidence, version string) {
	if q.input["deliveryRevision"] == nil {
		q.exec(`INSERT INTO repair_invitations(organization_id,workspace_id,ticket_id,plan_id,environment_id,receipt_id,evidence_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, q.org, q.ws, s.TicketID, s.PlanID, s.EnvironmentID, q.receipt, evidence)
	}
	var rev int64
	check(q.row(`UPDATE reports SET status='waiting',confirmation_started_at=clock_timestamp(),reminded_days='{}',
 revision=revision+1,latest_activity_at=clock_timestamp() WHERE id=$1 RETURNING revision`, s.TicketID).Scan(&rev))
	q.confirmationControl(s.TicketID, "request_confirmation", "waiting_confirmation")
	body := q.input["summary"].(string) + "\n版本：" + version + "\n驗收步驟：\n- " + strings.Join(q.input["steps"].([]string), "\n- ")
	q.message(s.TicketID, rev, body, "public")
	q.event(s.TicketID, rev, "ticket.updated", nil, object{"action": "request_confirmation", "previousStatus": previous, "status": "waiting", "progress": "waiting_confirmation", "receiptId": q.receipt})
}
