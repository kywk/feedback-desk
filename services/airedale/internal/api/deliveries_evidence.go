package api

import (
	"slices"
	"time"
)

func (q *request) activeEngineer(user any, role string, at any) bool {
	var ok bool
	check(q.row(`SELECT EXISTS(SELECT FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
 JOIN users u ON u.id=o.user_id JOIN member_roles m ON m.member_id=w.id
 WHERE u.id=$1 AND u.kind='human' AND u.disabled_at IS NULL AND o.state='active' AND w.state='active'
 AND w.updated_at<=$3 AND m.created_at<=$3 AND m.role=$2 FOR SHARE OF w,o,u)`, user, role, at).Scan(&ok))
	return ok
}

// The platform ledger is operator-owned. A session alone cannot manufacture
// evidence. The API reads the complete immutable observation, never a URL.
func (p *engineeringPlan) observe(q *request) {
	m := q.input
	r := p.row(m)
	workflowFields(m, "synthetic planId expected repositoryId actor operationId adapterReceiptId sequence observedAt result", "diagnosticId copy git ci environment")
	op := sdlcID(m, "operationId")
	receipt := sdlcID(m, "adapterReceiptId")
	sdlcPositive(m, "sequence")
	result := workflowEnum(m, "result", "observed failed sent_unknown confirmed_absent")
	if result == "failed" || m["diagnosticId"] != nil {
		sdlcID(m, "diagnosticId")
	}
	var valid bool
	check(q.row(`SELECT EXISTS(SELECT FROM delivery_evidence WHERE ticket_id=$1 AND id=$2 AND report=$3::jsonb FOR SHARE)`, p.ticket.id, receipt, m).Scan(&valid))
	require(valid, 403)
	at, err := time.Parse(time.RFC3339Nano, sdlcString(m, "observedAt"))
	require(err == nil && !at.After(p.now), 409)
	require(r.Pending == op, 409)
	for _, h := range r.History {
		require(h["adapterReceiptId"] != receipt, 409)
		if h["operationId"] == op {
			prev, _ := time.Parse(time.RFC3339Nano, str(h, "observedAt"))
			require(amount(h, "sequence") < amount(m, "sequence") && !at.Before(prev), 409)
		}
	}
	var step, actor, request, reconcile object
	var start string
	for _, x := range p.Requests {
		if opID(x) == op {
			request = x
			actor = dispatchMap(x, "actor")
			step = dispatchMap(dispatchMap(x, "request"), "step")
			start = str(x, "requestedAt")
		}
		if x["state"] == "pending" && dispatchMap(dispatchMap(x, "request"), "step")["operationId"] == op {
			reconcile = x
		}
	}
	role := "developer"
	for _, d := range p.Decisions {
		if opID(d) != op {
			continue
		}
		g := dispatchMap(dispatchMap(d, "request"), "gate")
		require(r.matches(g) && dispatchMap(d, "request")["decision"] == "approve", 409)
		actor = humanActor(d["reviewerId"])
		role = "reviewer"
		start = str(d, "decidedAt")
		step = object{"action": "merge"}
		if g["kind"] == "environment" {
			step = object{"action": "production", "environmentId": g["environmentId"]}
		}
	}
	since, err := time.Parse(time.RFC3339Nano, start)
	require(err == nil && !at.Before(since) && hash(m["actor"]) == hash(actor), 409)
	if actor["kind"] == "agent" {
		require(hash(r.actor) == hash(actor), 403)
	} else {
		require(q.activeEngineer(actor["principalId"], role, start), 403)
		if role == "developer" {
			require(r.holder == "" || actor["principalId"] == r.holder, 403)
		}
	}
	action := str(step, "action")
	if action == "deploy" || action == "verify" || action == "production" {
		e := r.config.Engineering.Environments[r.envIndex(step["environmentId"])]
		a := action
		if a == "production" {
			a = "deploy"
		}
		require(r.permits(q, actor, a, &e), 403)
	} else {
		a := action
		if a == "merge" {
			a = "open_request"
		}
		require(r.permits(q, actor, a, nil), 403)
	}
	if r.Unknown != "" {
		require(reconcile != nil && r.Unknown == op, 409)
	}
	if result == "observed" {
		// Platform IDs may not be borrowed from a sibling target.
		for _, peer := range p.Rows {
			if peer == r {
				continue
			}
			if build := dispatchMap(m, "ci")["buildId"]; build != nil {
				require(build != peer.CI["buildId"], 409)
			}
			if pr := dispatchMap(m, "git")["requestId"]; pr != nil {
				require(pr != peer.Git["requestId"], 409)
			}
			if env := dispatchMap(m, "environment"); env != nil {
				for _, other := range peer.Envs {
					for _, k := range []string{"deploymentId", "proofId"} {
						require(env[k] == nil || env[k] != other[k], 409)
					}
				}
			}
		}
		switch action {
		case "build":
			r.build(m)
		case "deploy", "verify", "production":
			p.deployment(q, r, m, step)
		default:
			r.gitObservation(p, m, action)
		}
	} else {
		require(m["git"] == nil && m["copy"] == nil && m["environment"] == nil && m["ci"] == nil, 400)
		if result == "failed" && r.Copy != nil && p.Invitation == "" {
			r.Copy["phase"] = "failed"
			r.Copy["diagnosticId"] = m["diagnosticId"]
		}
	}
	if result == "sent_unknown" && reconcile != nil {
		reconcile["state"] = "observed"
		reconcile = nil
	}
	if request != nil {
		request["state"] = result
	}
	if reconcile != nil {
		reconcile["state"] = result
	}
	r.Unknown = ""
	r.Pending = ""
	if result == "sent_unknown" {
		r.Unknown = op
	}
	r.Failed = result == "failed" && request != nil
	r.History = append(r.History, m)
}

func digestField(m object, k string) { require(grantDigest.MatchString(sdlcString(m, k)), 400) }
func checks(m object, keys ...string) {
	for _, k := range keys {
		workflowEnum(m, k, "pending passed failed unknown")
	}
}

func (r *engineeringRow) gitObservation(p *engineeringPlan, m object, action string) {
	require(m["environment"] == nil && m["ci"] == nil, 400)
	c := dispatchMap(m, "copy")
	if m["copy"] != nil {
		require(c != nil, 400)
	}
	if c != nil {
		workflowFields(c, "copyId branch ownership changes phase capacity cleanupAllowed", "retainUntil diagnosticId")
		require(c["copyId"] == r.Copy["copyId"] && c["branch"] == r.Copy["branch"], 409)
		workflowEnum(c, "ownership", "dedicated shared unknown")
		workflowEnum(c, "changes", "clean uncommitted unknown")
		workflowEnum(c, "phase", "running waiting failed awaiting_merge retained expired removed unknown")
		workflowEnum(c, "capacity", "held released unknown")
		_, ok := c["cleanupAllowed"].(bool)
		require(ok, 400)
		require(c["phase"] != "waiting" || c["capacity"] == "released", 400)
		if c["phase"] == "failed" || c["diagnosticId"] != nil {
			sdlcID(c, "diagnosticId")
		}
		if c["retainUntil"] != nil {
			_, err := time.Parse(time.RFC3339Nano, str(c, "retainUntil"))
			require(err == nil, 400)
		}
		require((c["phase"] == "removed") == (action == "cleanup"), 409)
		if action == "cleanup" {
			until, _ := time.Parse(time.RFC3339Nano, str(r.Copy, "retainUntil"))
			require(p.canClean(r, until) && c["retainUntil"] == r.Copy["retainUntil"] && c["ownership"] == "dedicated" && c["changes"] == "clean" && c["capacity"] == "released", 409)
		}
		c["cleanupAllowed"] = false
		r.Copy = c
	}
	switch action {
	case "provision", "release_capacity", "cleanup":
		require(c != nil && m["git"] == nil, 400)
		if action == "release_capacity" {
			require(c["capacity"] == "released", 409)
		}
		return
	case "modify":
		require(c != nil && c["changes"] == "uncommitted", 409)
	case "commit":
		require(c != nil && c["changes"] == "clean", 409)
	}
	g := workflowObject(m["git"])
	workflowFields(g, "diffDigest actualScopeIds conflict review tests dependencyTests", "commit requestId requestKind mergedBy mergeCommit")
	digestField(g, "diffDigest")
	scopes := workflowStrings(g["actualScopeIds"], true)
	require(len(scopes) > 0, 409)
	for _, s := range scopes {
		require(slices.Contains(stringList(r.Target["scopeIds"]), s), 403)
	}
	workflowEnum(g, "conflict", "clear overlap queued manual")
	checks(g, "review", "tests", "dependencyTests")
	if action != "modify" {
		require(g["diffDigest"] == r.Git["diffDigest"] && hash(scopes) == hash(r.Git["actualScopeIds"]), 409)
	}
	if action == "modify" {
		require(g["tests"] != "passed" && g["dependencyTests"] != "passed", 409)
	}
	if action == "modify" || action == "test" {
		require(g["commit"] == nil, 409)
	} else {
		validCommit(g, "commit")
		require(g["tests"] == "passed" && g["dependencyTests"] == "passed" && g["conflict"] == "clear", 409)
		if action != "commit" {
			require(g["commit"] == r.Git["commit"], 409)
		}
	}
	if action == "open_request" || action == "merge" {
		sdlcID(g, "requestId")
		workflowEnum(g, "requestKind", "pr mr")
		require(g["review"] == "passed" && p.approval(r, "review", "") != nil, 409)
	} else {
		require(g["requestId"] == nil && g["requestKind"] == nil, 409)
	}
	if action == "merge" {
		validCommit(g, "mergeCommit")
		require(g["mergedBy"] == dispatchMap(m, "actor")["principalId"] && g["requestId"] == r.Git["requestId"] && g["requestKind"] == r.Git["requestKind"], 409)
	} else {
		require(g["mergeCommit"] == nil && g["mergedBy"] == nil, 409)
	}
	if action == "push_branch" {
		r.Pushed = true
	}
	r.Git = g
}

func (r *engineeringRow) build(m object) {
	require(m["git"] == nil && m["copy"] == nil && m["environment"] == nil, 400)
	c := workflowObject(m["ci"])
	workflowFields(c, "buildId commit build tests", "artifactDigest")
	sdlcID(c, "buildId")
	checks(c, "build", "tests")
	require(c["commit"] == r.Git["mergeCommit"] && r.gitReady(), 409)
	if c["build"] == "passed" || c["artifactDigest"] != nil {
		digestField(c, "artifactDigest")
	}
	r.CI = c
}

func (p *engineeringPlan) deployment(q *request, r *engineeringRow, m, step object) {
	require(m["git"] == nil && m["copy"] == nil && m["ci"] == nil, 400)
	i := r.envIndex(step["environmentId"])
	env := r.config.Engineering.Environments[i]
	e := workflowObject(m["environment"])
	workflowFields(e, "environmentId tier gate fingerprintRequired deployment versionCheck verification", "approvalReceiptId schemaFingerprint buildId deploymentId deployedDigest executedBy proofId")
	require(p.readyFor(r, i) && e["environmentId"] == env.ID && e["tier"] == env.Tier && e["gate"] == env.Gate && e["fingerprintRequired"] == env.Fingerprint, 409)
	checks(e, "deployment", "versionCheck", "verification")
	if env.Gate != "automatic" {
		d := p.approval(r, "environment", env.ID)
		require(d != nil && e["approvalReceiptId"] == opID(d), 409)
	} else {
		require(e["approvalReceiptId"] == nil, 409)
	}
	for _, k := range []string{"deploymentId", "buildId", "proofId"} {
		if e[k] != nil {
			sdlcID(e, k)
		}
	}
	if e["schemaFingerprint"] != nil {
		digestField(e, "schemaFingerprint")
	}
	if e["deployedDigest"] != nil {
		digestField(e, "deployedDigest")
	}
	if e["buildId"] != nil {
		require(e["buildId"] == r.CI["buildId"], 409)
	}
	expected := m["actor"]
	if step["action"] == "verify" {
		old := r.Envs[i]
		require(e["deploymentId"] == old["deploymentId"] && e["deployedDigest"] == old["deployedDigest"], 409)
		expected = old["executedBy"]
	}
	if e["executedBy"] != nil {
		require(hash(expected) == hash(e["executedBy"]), 409)
	}
	if e["deployment"] == "passed" {
		require(e["deploymentId"] != nil && e["buildId"] != nil && e["executedBy"] != nil && e["deployedDigest"] != nil, 409)
	}
	if e["versionCheck"] == "passed" {
		require(e["deployment"] == "passed" && e["deployedDigest"] == r.CI["artifactDigest"], 409)
	}
	if e["verification"] == "passed" {
		require(r.permits(q, dispatchMap(m, "actor"), "verify", &env), 403)
		require(e["versionCheck"] == "passed" && e["proofId"] != nil && (!env.Fingerprint || e["schemaFingerprint"] != nil), 409)
	}
	r.Envs[i] = e
}
