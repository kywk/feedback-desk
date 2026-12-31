package api

import (
	"slices"
	"time"

	"airedale/internal/repository"
)

func humanActor(id any) object { return object{"kind": "human", "principalId": id} }

func (r *engineeringRow) permits(q *request, actor object, action string, e *repository.Environment) bool {
	a := r.config.Engineering
	principal, _ := actor["principalId"].(string)
	if actor["kind"] == "agent" {
		principal, _ = dispatchMap(actor, "reservation")["instanceId"].(string)
		if !a.Allows(q.user, action) || !slices.Contains(r.tools, action) || !slices.Contains(a.Agents, principal) || r.config.InstanceID != "" && principal != r.config.InstanceID || e != nil && !slices.Contains(e.Agents, principal) {
			return false
		}
	} else if e != nil && !slices.Contains(e.Operators, principal) {
		return false
	}
	if !a.Allows(principal, "read") || !a.Allows(principal, action) {
		return false
	}
	for _, scope := range stringList(r.Target["scopeIds"]) {
		file, _ := dispatchMap(r.binding, "paths")[scope].(string)
		if !r.config.AllowsPath(q.binding, action, file) {
			return false
		}
	}
	return true
}
func (p *engineeringPlan) approval(r *engineeringRow, kind, env string) object {
	for _, d := range slices.Backward(p.Decisions) {
		m := dispatchMap(d, "request")
		g := dispatchMap(m, "gate")
		if g["kind"] != kind || kind != "plan" && !r.matches(g) || env != "" && g["environmentId"] != env {
			continue
		}
		if m["decision"] == "approve" {
			if r != nil && (kind == "merge" || kind == "environment") {
				for _, h := range slices.Backward(r.History) {
					if h["operationId"] == opID(d) {
						if h["result"] == "confirmed_absent" || h["result"] == "failed" {
							return nil
						}
						break
					}
				}
			}
			return d
		}
		break
	}
	return nil
}
func opID(d object) string { s, _ := dispatchMap(d, "receipt")["operationId"].(string); return s }
func (r *engineeringRow) gitReady() bool {
	g := r.Git
	return g["commit"] != nil && g["conflict"] == "clear" && g["tests"] == "passed" && g["dependencyTests"] == "passed" && g["review"] == "passed"
}
func (r *engineeringRow) built() bool {
	return r.Git["mergeCommit"] != nil && r.CI["commit"] == r.Git["mergeCommit"] && r.CI["build"] == "passed" && r.CI["tests"] == "passed" && r.CI["artifactDigest"] != nil
}
func (r *engineeringRow) envGap(i int) string {
	e := r.Envs[i]
	switch {
	case e["deployment"] != "passed" || e["buildId"] != r.CI["buildId"]:
		return "deployment"
	case e["versionCheck"] != "passed" || e["deployedDigest"] != r.CI["artifactDigest"]:
		return "version"
	case e["fingerprintRequired"] == true && e["schemaFingerprint"] == nil:
		return "fingerprint"
	case e["verification"] != "passed" || e["proofId"] == nil:
		return "verification"
	}
	return ""
}

func (p *engineeringPlan) readyFor(r *engineeringRow, i int) bool {
	if !r.built() {
		return false
	}
	for j := 0; j < i; j++ {
		if r.envGap(j) != "" {
			return false
		}
	}
	for _, d := range p.Rows {
		if !slices.Contains(stringList(r.Target["dependsOn"]), d.repo()) {
			continue
		}
		if !d.built() || d.Failed || d.Unknown != "" || d.Pending != "" {
			return false
		}
		found := false
		for j, e := range d.Envs {
			if e["environmentId"] != r.Envs[i]["environmentId"] {
				continue
			}
			found = true
			if d.envGap(j) != "" {
				return false
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (p *engineeringPlan) canClean(r *engineeringRow, until time.Time) bool {
	return p.Acceptance == "accepted" && p.closed && r.Copy["ownership"] == "dedicated" && r.Copy["changes"] == "clean" && r.Copy["capacity"] == "released" && !until.IsZero() && !p.now.Before(until) && (r.Copy["phase"] == "retained" || r.Copy["phase"] == "expired")
}
func (p *engineeringPlan) actions(q *request, r *engineeringRow) {
	r.allowed = []object{}
	add := func(action string, e *repository.Environment) {
		if q.session == r.session || !q.editor() || r.holder != "" && r.actor["kind"] == "human" && r.holder != q.user || !r.permits(q, r.actor, action, e) {
			return
		}
		step := object{"action": action}
		if e != nil {
			step["tier"], step["environmentId"] = e.Tier, e.ID
		}
		if action == "reconcile" {
			step["operationId"] = r.Unknown
		}
		r.allowed = append(r.allowed, step)
	}
	if r.Copy != nil {
		until, _ := time.Parse(time.RFC3339Nano, str(r.Copy, "retainUntil"))
		clean := p.canClean(r, until) && r.Pending == "" && r.Unknown == "" && !r.Failed
		r.Copy["cleanupAllowed"] = clean
		if clean {
			r.Copy["phase"] = "expired"
			add("cleanup", nil)
		}
	}
	if r.Pending != "" || p.approval(nil, "plan", "") == nil || p.stale && p.Acceptance != "accepted" {
		return
	}
	if r.Unknown != "" {
		add("reconcile", nil)
		return
	}
	if p.Invitation != "" {
		return
	}
	if r.Copy["capacity"] == "held" {
		add("release_capacity", nil)
	}
	if r.overlap {
		return
	}
	if r.Copy == nil || r.Copy["ownership"] == "unknown" {
		add("provision", nil)
		return
	}
	if r.Copy["ownership"] != "dedicated" || r.Copy["changes"] == "unknown" {
		return
	}
	g := r.Git
	if g["requestId"] == nil {
		if g["commit"] == nil {
			add("modify", nil)
			if g != nil && g["conflict"] == "clear" {
				add("test", nil)
				if g["tests"] == "passed" && g["dependencyTests"] == "passed" {
					add("commit", nil)
				}
			}
		} else if !r.Pushed {
			add("push_branch", nil)
		} else if r.gitReady() && p.approval(r, "review", "") != nil {
			add("open_request", nil)
		}
		return
	}
	if g["mergeCommit"] == nil {
		return
	}
	if !r.built() {
		add("build", nil)
		return
	}
	for i, e := range r.config.Engineering.Environments {
		if r.envGap(i) == "" {
			continue
		}
		if p.readyFor(r, i) && e.Gate != "human_execution" && (e.Gate == "automatic" || p.approval(r, "environment", e.ID) != nil) {
			if r.Envs[i]["deployment"] == "passed" && r.Envs[i]["versionCheck"] == "passed" {
				add("verify", &e)
			} else {
				add("deploy", &e)
			}
		}
		break
	}
}
func str(m object, k string) string { s, _ := m[k].(string); return s }

func (p *engineeringPlan) view(q *request) object {
	rows, gaps := []object{}, []object{}
	v := object{"ticket": p.ticket.version, "revision": p.revision, "development": "unplanned", "delivery": "pending", "acceptance": "pending", "source": "open", "canInvite": false, "rows": rows, "gaps": gaps, "requests": p.Requests, "decisions": p.Decisions}
	if p.closed {
		v["source"] = "closed"
		v["sourceProofId"] = p.sourceProof
	}
	if p.ID == "" {
		return v
	}
	v["planId"], v["requirementVersionId"], v["development"] = p.ID, p.Requirement, "complete"
	deployed := []any{}
	for _, r := range p.Rows {
		p.actions(q, r)
		row := object{"target": r.Target, "history": r.History, "environments": r.Envs, "allowedActions": r.allowed, "state": "verified"}
		for k, m := range map[string]object{"git": r.Git, "ci": r.CI, "copy": r.Copy} {
			if m != nil {
				row[k] = m
			}
		}
		gap := func(tab, reason, env string) {
			g := object{"tab": tab, "reason": reason, "workItemId": r.item(), "repositoryId": r.repo()}
			if env != "" {
				g["environmentId"] = env
			}
			gaps = append(gaps, g)
			row["state"] = "blocked"
		}
		if p.stale && p.Invitation == "" {
			gap("git", "stale", "")
		}
		if p.approval(nil, "plan", "") == nil {
			gap("git", "approval", "")
		}
		if r.overlap || r.Git != nil && r.Git["conflict"] != "clear" {
			gap("git", "conflict", "")
		}
		if r.Git["mergeCommit"] == nil {
			v["development"] = "working"
			reason := "missing_evidence"
			if r.Git != nil {
				reason = "review"
				if r.Git["tests"] != "passed" || r.Git["dependencyTests"] != "passed" {
					reason = "tests"
				}
			}
			gap("git", reason, "")
		} else if !r.built() {
			gap("ci_cd", "build", "")
		} else {
			for i, e := range r.config.Engineering.Environments {
				if e.Gate != "automatic" && p.approval(r, "environment", e.ID) == nil {
					gap("ci_cd", "approval", e.ID)
				}
				if reason := r.envGap(i); reason != "" {
					gap("ci_cd", reason, e.ID)
				}
			}
		}
		if r.Pending != "" && p.Invitation == "" {
			gap("git", "missing_evidence", "")
			row["state"] = "pending"
		}
		if r.Failed && p.Invitation == "" {
			gap("ci_cd", "missing_evidence", "")
			row["state"] = "failed"
		}
		if r.Unknown != "" {
			gap("git", "unknown_result", "")
			row["state"] = "sent_unknown"
			row["unknownOperationId"] = r.Unknown
		}
		rows = append(rows, row)
		deployed = append(deployed, []any{r.item(), r.repo(), r.Git, r.CI, r.Envs})
	}
	if p.Invitation == "" && len(gaps) == 0 {
		state := q.deliveryState(p.ticket.id)
		engineering := map[string]bool{}
		for _, r := range p.Rows {
			engineering[r.item()] = true
		}
		state.cards = slices.DeleteFunc(state.cards, func(c object) bool { return engineering[str(c, "id")] || c["optional"] == true })
		if state.blocked || len(state.cards) > 0 && !state.ready() {
			gaps = append(gaps, object{"tab": "acceptance", "reason": "missing_evidence", "workItemId": p.Rows[0].item(), "repositoryId": p.Rows[0].repo()})
		}
	}
	if p.Invitation == "" {
		for _, c := range p.Checks {
			if c["state"] != "passed" {
				gaps = append(gaps, object{"tab": "acceptance", "reason": "verification", "workItemId": p.Rows[0].item(), "repositoryId": p.Rows[0].repo(), "environmentId": c["environmentId"]})
			}
		}
	}
	v["rows"], v["gaps"] = rows, gaps
	v["evidenceDigest"] = "sha256:" + hash(p.ID, p.Ticket, p.Requirement, p.Rows, p.Decisions, p.Requests, p.Checks)
	if len(gaps) > 0 {
		v["delivery"] = "blocked"
	} else {
		v["delivery"] = "verified"
		v["deploymentDigest"] = "sha256:" + hash(p.ID, deployed)
		v["canInvite"] = p.Invitation == "" && !p.closed && !p.stale
		if p.Invitation != "" {
			v["acceptance"] = p.Acceptance
			if p.Proof != "" {
				v["acceptanceProofId"] = p.Proof
			}
		}
	}
	return v
}
