package api

import (
	"slices"
	"time"

	"airedale/internal/verification"
)

func publicCheck(c object, invited bool) object {
	out := object{"invited": invited}
	for _, k := range []string{"planId", "environmentId", "mode", "state", "createdAt", "targets", "deploymentDigest", "evidenceDigest", "proofId"} {
		if c[k] != nil {
			out[k] = c[k]
		}
	}
	return out
}

func (p *engineeringPlan) targets(q *request, env string) []object {
	targets := []object{}
	for _, r := range p.Rows {
		for i, e := range r.config.Engineering.Environments {
			if e.ID != env {
				continue
			}
			require(r.permits(q, humanActor(q.user), "verify", &e), 403)
			require(r.built() && r.Pending == "" && r.Unknown == "" && !r.Failed, 409)
			gap := r.envGap(i)
			require(gap == "" || gap == "verification", 409)
			var at any
			for _, h := range r.History {
				if dispatchMap(h, "environment")["deploymentId"] == r.Envs[i]["deploymentId"] {
					at = h["observedAt"]
					break
				}
			}
			require(at != nil, 409)
			targets = append(targets, object{"repositoryId": r.repo(), "headCommit": r.Git["commit"], "mergedCommit": r.Git["mergeCommit"], "deployedCommit": r.CI["commit"], "deployedAt": at})
		}
	}
	require(len(targets) > 0, 409)
	return targets
}

func (p *engineeringPlan) resolve(q *request, s verification.Scope, req verification.Request, status string) {
	require(!p.stale && p.Invitation == "" && p.approval(nil, "plan", "") != nil, 409)
	targets := p.targets(q, s.EnvironmentID)
	if q.op == "inviteAcceptance" {
		v := p.view(q)
		require(v["canInvite"] == true && !q.deliveryState(s.TicketID).blocked, 409)
		require(v["deploymentDigest"] == q.input["version"] && v["evidenceDigest"] == q.input["evidenceDigest"], 412)
		for _, c := range p.Checks {
			s2 := s
			s2.EnvironmentID = str(c, "environmentId")
			s2.ActorID = str(c, "member")
			require(hash(p.targets(q, s2.EnvironmentID)) == hash(c["targets"]) && q.activeEngineer(c["user"], "developer", c["createdAt"]), 403)
			var manual *verification.Manual
			if c["mode"] == "manual" {
				manual = &verification.Manual{ProofID: str(c, "proofId"), DeploymentDigest: str(c, "deploymentDigest"), Coverage: stringList(c["coverage"]), ExecutedAt: str(c, "executedAt"), Result: "passed"}
			}
			state, proof, d, err := verification.DeliveryProof(q.ctx, q.tx, s2, verification.Request{Mode: str(c, "mode"), Manual: manual}, str(c, "deploymentDigest"), time.Time{})
			checkVerification(err)
			require(state == "passed" && proof == c["proofId"] && d == c["evidenceDigest"], 409)
		}
		p.Invitation = q.receipt
		p.Acceptance = "invited"
		q.invite(s, status, str(v, "evidenceDigest"), str(v, "deploymentDigest"))
	} else {
		i := slices.IndexFunc(p.Checks, func(c object) bool { return c["environmentId"] == s.EnvironmentID })
		var since time.Time
		version := "sha256:" + hash(p.ID, q.receipt, s.EnvironmentID, targets)
		if req.Mode != "inspect" {
			require(i >= 0 && p.Checks[i]["state"] == "deployed" && hash(p.Checks[i]["targets"]) == hash(targets), 409)
			_, _, grant, err := verification.DeliveryProof(q.ctx, q.tx, s, verification.Request{Mode: "inspect"}, "", time.Time{})
			checkVerification(err)
			require(p.Checks[i]["grant"] == grant && q.activeEngineer(p.Checks[i]["user"], "developer", p.Checks[i]["createdAt"]), 403)
			version = str(p.Checks[i], "deploymentDigest")
			since, _ = time.Parse(time.RFC3339Nano, str(p.Checks[i], "createdAt"))
		}
		state, proof, evidence, err := verification.DeliveryProof(q.ctx, q.tx, s, req, version, since)
		checkVerification(err)
		c := object{"planId": p.ID, "environmentId": s.EnvironmentID, "createdAt": p.now, "targets": targets, "mode": req.Mode, "state": state, "deploymentDigest": version, "user": q.user, "member": q.member}
		if req.Mode == "inspect" {
			c["grant"] = evidence
		}
		if req.Manual != nil {
			c["coverage"] = req.Manual.Coverage
			c["executedAt"] = req.Manual.ExecutedAt
		}
		if proof != "" {
			c["proofId"] = proof
		}
		if state == "passed" {
			c["evidenceDigest"] = evidence
		}
		if i >= 0 {
			p.Checks = slices.Delete(p.Checks, i, i+1)
		}
		p.Checks = append([]object{c}, p.Checks...)
		for _, r := range p.Rows {
			for j, e := range r.Envs {
				if e["environmentId"] == s.EnvironmentID {
					if state == "passed" {
						e["verification"] = "passed"
						e["proofId"] = proof
					} else {
						e["verification"] = "pending"
						delete(e, "proofId")
					}
					r.Envs[j] = e
				}
			}
		}
	}
	p.save(q)
}
