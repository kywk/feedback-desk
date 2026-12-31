package api

import (
	"slices"
	"time"
)

var engineeringEvents = map[string]string{"planDelivery": "delivery.planned", "actOnDelivery": "delivery.requested", "decideDelivery": "delivery.decided", "reportDeliveryEvidence": "delivery.observed"}

func deliveryOperation(op string) bool { return engineeringEvents[op] != "" || op == "readDeliveries" }

func (q *request) currentEngineering(tid string) *engineeringPlan {
	t := q.loadItemTicket(tid)
	p := q.engineeringPlan(tid)
	p.ticket = t
	p.now = q.runTime()
	check(q.row(`SELECT coalesce((SELECT e.id::text FROM report_events e JOIN reports r ON r.id=e.report_id
 WHERE e.report_id=$1 AND e.kind='ticket.closed' AND r.completed_at IS NOT NULL ORDER BY e.revision DESC LIMIT 1),'')`, tid).Scan(&p.sourceProof))
	p.closed = p.sourceProof != ""
	if q.external != nil && q.external.issue.Closed {
		p.closed = true
		p.sourceProof = t.ref
	}
	if p.ID != "" {
		p.authorize(q, false)
	}
	return p
}

// An adapter may belong to a user who also has reviewer privileges.
// Only a separate human session can exercise those privileges.
func (q *request) engineeringAdapter() bool {
	return q.exists(`SELECT FROM dispatch_sources WHERE $1::text IN
 (permissions->>'acceptSession',permissions->>'pushSession',permissions->>'pullSession',permissions->>'verifySession')`, q.session)
}

func deliveries(q *request) {
	q.authorize("tickets:read")
	require(q.kind == "session" && (q.editor() || q.humanReviewer()), 403)
	tid := q.r.PathValue("ticketId")
	p := q.currentEngineering(tid)
	view := p.view(q)
	fence := []any{}
	for _, r := range p.Rows {
		fence = append(fence, []any{r.Pin, r.actor, r.holder, r.tools})
	}
	q.tag(q.actor, q.roles, fence, view)
	if q.op == "readDeliveries" {
		q.output = view
		return
	}
	m := q.input
	require(q.match != "", 428)
	require(m["synthetic"] == true, 400)
	if q.op != "reportDeliveryEvidence" {
		for _, r := range p.Rows {
			require(q.session != r.session, 403)
		}
	}
	if q.op == "decideDelivery" {
		require(q.activeEngineer(q.user, "reviewer", p.now), 403)
		require(q.humanReviewer() && !q.engineeringAdapter(), 403)
	} else {
		require(q.editor(), 403)
		if q.op != "reportDeliveryEvidence" {
			require(q.activeEngineer(q.user, "developer", p.now), 403)
		}
	}
	if q.op == "reportDeliveryEvidence" {
		r := p.row(m)
		require(r.session == q.session, 403)
	}
	if q.op != "planDelivery" {
		if p.stale {
			require(p.Acceptance == "accepted" && p.closed, 409)
			r := p.row(m)
			action := dispatchMap(m, "step")["action"]
			require(q.op == "actOnDelivery" && (action == "cleanup" || action == "reconcile") ||
				q.op == "reportDeliveryEvidence" && slices.ContainsFunc(p.Requests, func(x object) bool {
					return opID(x) == m["operationId"] && dispatchMap(dispatchMap(x, "request"), "step")["action"] == "cleanup" && dispatchMap(x, "request")["repositoryId"] == r.repo()
				}), 409)
		}
		require(sdlcID(m, "planId") == p.ID, 409)
	} else {
		require(p.ticket.writable, 409)
	}
	if q.op == "actOnDelivery" {
		r := p.row(m)
		require(r.actor != nil && (r.actor["kind"] == "agent" || !q.engineeringAdapter()), 403)
		if r.actor["kind"] == "agent" {
			// Even a receipt replay must belong to the same live attempt.
			for _, x := range p.Requests {
				if hash(x["request"]) == hash(m) && x["state"] == "pending" {
					require(hash(x["actor"]) == hash(r.actor), 409)
				}
			}
		}
	}
	if q.dispatchReplay(tid) {
		return
	}
	key := id()
	var entry object
	switch q.op {
	case "planDelivery":
		for _, r := range p.Rows {
			require(r.Pending == "" && r.Unknown == "" && r.Copy["capacity"] != "held", 409)
		}
		p = q.planEngineering(p, key)
		for _, r := range p.Rows {
			require(q.session != r.session, 403)
		}
	case "actOnDelivery":
		workflowFields(m, "synthetic expected planId repositoryId step", "")
		r := p.row(m)
		step := workflowObject(m["step"])
		action := workflowEnum(step, "action", "provision modify test commit push_branch open_request build deploy verify release_capacity cleanup reconcile")
		require(slices.ContainsFunc(r.allowed, func(v object) bool { return hash(v) == hash(step) }), 409)
		entry = object{"request": m, "actor": r.actor, "requestedAt": p.now, "state": "pending"}
		p.Requests = append(p.Requests, entry)
		r.Pending = q.receipt
		if action == "reconcile" {
			r.Pending = r.Unknown
		}
	case "decideDelivery":
		entry = p.decide(q, view)
		p.Decisions = append(p.Decisions, entry)
	case "reportDeliveryEvidence":
		p.observe(q)
	}
	q.output = object{"versionId": key, "revision": p.revision + 1}
	q.recordWorkflow(engineeringEvents[q.op], object{"ticketId": tid, "versionId": key, "revision": p.revision + 1}, "")
	if entry != nil {
		entry["receipt"] = q.output["receipt"]
	}
	p.save(q)
}

func (p *engineeringPlan) decide(q *request, v object) object {
	m := q.input
	workflowFields(m, "synthetic ticket planId evidenceDigest confirmed decision gate", "")
	validateTicketVersion(m)
	require(m["confirmed"] == true, 400)
	require(hash(m["ticket"]) == hash(p.Ticket) && m["evidenceDigest"] == v["evidenceDigest"], 412)
	workflowEnum(m, "decision", "approve reject")
	g := workflowObject(m["gate"])
	kind := workflowEnum(g, "kind", "plan review merge environment")
	if kind == "plan" {
		workflowFields(g, "kind", "")
		require(p.approval(nil, "plan", "") == nil, 409)
		if m["decision"] == "approve" {
			for _, r := range p.Rows {
				copyID := id()
				r.Copy = object{"copyId": copyID, "branch": "task/" + copyID, "ownership": "unknown", "changes": "unknown", "capacity": "unknown", "phase": "unknown", "cleanupAllowed": false}
			}
		}
	} else {
		fields := "kind repositoryId workItemId"
		if kind == "environment" {
			fields += " environmentId"
		}
		workflowFields(g, fields, "")
		i := slices.IndexFunc(p.Rows, func(r *engineeringRow) bool { return r.matches(g) })
		require(i >= 0 && p.approval(nil, "plan", "") != nil, 409)
		r := p.Rows[i]
		require(r.Pending == "" && r.Unknown == "" && !r.Failed && p.approval(r, kind, str(g, "environmentId")) == nil, 409)
		switch kind {
		case "review":
			require(r.Git["commit"] != nil && r.Git["conflict"] == "clear" && r.Git["tests"] == "passed" && r.Git["dependencyTests"] == "passed", 409)
			if m["decision"] == "approve" {
				r.Git["review"] = "passed"
			} else {
				r.Git["review"] = "failed"
			}
		case "merge":
			require(r.gitReady() && r.Git["requestId"] != nil && r.Git["mergeCommit"] == nil && p.approval(r, "review", "") != nil, 409)
			require(r.permits(q, humanActor(q.user), "open_request", nil), 403)
			if m["decision"] == "approve" {
				r.Pending = q.receipt
			}
		case "environment":
			j := r.envIndex(g["environmentId"])
			e := r.config.Engineering.Environments[j]
			require(e.Gate != "automatic" && p.readyFor(r, j), 409)
			require(r.permits(q, humanActor(q.user), "deploy", &e), 403)
			if e.Gate == "human_execution" && m["decision"] == "approve" {
				r.Pending = q.receipt
			}
		}
	}
	return object{"request": m, "reviewerId": q.user, "decidedAt": p.now.Format(time.RFC3339Nano)}
}

func (r *engineeringRow) envIndex(key any) int {
	i := slices.IndexFunc(r.Envs, func(e object) bool { return e["environmentId"] == key })
	require(i >= 0, 409)
	return i
}
