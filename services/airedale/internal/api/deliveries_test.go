package api

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"airedale/internal/engineering"
)

// MEM-101 uses only local directories and a separate, operator-bound session.
// No Git subprocess, remote runner, model or real deployment is involved.
func TestSDLCD11Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	path := f.path + "/tickets/" + f.tid
	base := path + "/deliveries"
	get := func() object { t.Helper(); return f.call(200, f.dev, base, "", "", nil) }
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) SELECT $1,organization_id,workspace_id,member_id,'reviewer' FROM member_roles WHERE workspace_id=$2 AND role='developer'`, id(), f.ws)
	adapter, session := token(), id()
	f.sql(`INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id) SELECT $1,user_id,kind,$2,expires_at,organization_id,workspace_id FROM credentials WHERE digest=$3`, session, digest(adapter), digest(f.dev))
	if get()["development"] != "unplanned" {
		t.Fatal("nonempty")
	}
	f.call(404, f.reporter, base, "", "", nil)
	root := t.TempDir()
	t.Setenv("AIREDALE_REPOSITORY_ROOT", root)
	runner, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	profiles := []string{}
	copies := []*engineering.LocalCopy{}
	req := id()
	envIDs := []string{id(), id(), id()}
	targets := []object{}
	cards := f.call(200, f.dev, path, "", "", nil)["workItems"].([]any)
	for i, name := range []string{"member-db", "member-api", "member-web"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
			t.Fatal(err)
		}
		rules := []object{}
		for _, a := range strings.Fields("read modify test command commit mr") {
			rules = append(rules, object{"action": a, "effect": "allow", "pathPattern": "src/**", "riskFloor": 1, "sources": []string{}, "modules": []string{}, "keywords": []string{}})
		}
		envs := []object{}
		for j, tier := range []string{"sit", "uat", "production"} {
			envs = append(envs, object{"environmentId": envIDs[j], "tier": tier, "gate": []string{"automatic", "human_approval", "human_execution"}[j], "credentialRefId": id(), "verifierId": id(), "agents": []string{}, "operators": []string{f.user}, "fingerprintRequired": i == 0 && j == 0, "provider": "runner"})
		}
		policy := object{"forcePush": false, "agents": []string{}, "buildProfileId": id(), "testProfileId": id(), "environments": envs, "grants": []object{{"principalId": f.user, "permissions": strings.Fields("read provision modify test commit push_branch open_request build deploy verify release_capacity reconcile cleanup")}}}
		deps := []string{}
		if i == 2 {
			deps = append(deps, str(targets[1], "repositoryId"))
		}
		config := object{"name": name, "mode": "local", "locator": dir, "baseBranch": "main", "purpose": "MEM-101", "stack": []string{}, "dependencies": deps, "rules": rules, "engineering": policy}
		if i == 0 {
			policy["forcePush"] = true
			f.call(422, f.dev, f.path+"/repositories", "", "", config)
			policy["forcePush"] = false
		}
		repo := f.call(201, f.dev, f.path+"/repositories", "", "", config)
		rid := repo["repositoryId"]
		profiles = append(profiles, str(policy, "buildProfileId"))
		var card string
		if i == 0 {
			card = f.card(object{"item": cards[0]})
			f.sql("INSERT INTO item_repositories SELECT organization_id,id,$2,$3 FROM workspaces WHERE id=$1", f.ws, cards[0].(object)["current"].(object)["workItemId"], rid)
		} else {
			f.ticket = f.parent(f.dev, path)
			m := f.create(name)
			m["repositoryIds"] = []any{rid}
			card = f.card(f.call(201, f.dev, path+"/work-items", "", f.tag, m))
		}
		current := f.call(200, f.dev, card, "", "", nil)["current"]
		scope := id()
		b := object{"executor": "local", "isolation": "clone", "locationId": id(), "baseBranch": "main", "baseCommit": digest(name), "paths": object{scope: "src/member"}, "buildProfileId": policy["buildProfileId"], "testProfileId": policy["testProfileId"]}
		f.sql("INSERT INTO delivery_bindings SELECT organization_id,id,$2,$3,$4,'i1',1,$5,$6 FROM workspaces WHERE id=$1", f.ws, f.tid, rid, req, session, b)
		targets = append(targets, object{"expected": object{"ticket": f.ticket, "current": current}, "repositoryId": rid, "ruleVersion": 1, "baseCommit": b["baseCommit"], "executor": "local", "isolation": "clone", "locationId": b["locationId"], "scopeIds": []string{scope}, "overlap": "exclusive", "environmentIds": envIDs, "dependsOn": deps})
	}
	plan := object{"ticket": f.ticket, "synthetic": true, "requirementVersionId": req, "targets": targets}
	get()
	tag := f.tag
	f.call(428, f.dev, base+"/plans", "", "", plan)
	f.call(412, f.dev, base+"/plans", "", `"old"`, plan)
	bad := maps.Clone(plan)
	bad["targets"] = targets[:2]
	f.call(412, f.dev, base+"/plans", "", tag, bad)
	bad["targets"] = append([]object{targets[0]}, targets...)
	f.call(422, f.dev, base+"/plans", "", tag, bad)
	targets[0]["dependsOn"] = []any{targets[1]["repositoryId"]}
	f.call(422, f.dev, base+"/plans", "", tag, plan)
	targets[0]["dependsOn"] = []string{}
	f.interruptOutbox()
	f.call(503, f.dev, base+"/plans", "plan", tag, plan)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if get()["planId"] != nil {
		t.Fatal("partial plan")
	}
	first := f.call(200, f.dev, base+"/plans", "plan", tag, plan)
	if hash(first) != hash(f.call(200, f.dev, base+"/plans", "plan", tag, plan)) {
		t.Fatal("plan replay")
	}
	pid := first["versionId"]
	f.call(409, f.dev, base+"/plans", "plan", tag, bad)
	if f.call(200, f.dev, f.path+"/operations/"+opID(first), "", "", nil)["resourceId"] != pid {
		t.Fatal("wrong operation")
	}
	// A second ticket cannot acquire the same exclusive scope.
	other := f.call(202, f.dev, f.path+"/tickets", "", "", object{"summary": "other", "description": "fixture"})["ticketId"].(string)
	otherPath := f.path + "/tickets/" + other
	otherTicket := f.parent(f.dev, otherPath)
	second := f.call(200, f.dev, otherPath, "", "", nil)["workItems"].([]any)[0].(object)["current"].(object)
	f.sql("INSERT INTO item_repositories SELECT organization_id,id,$2,$3 FROM workspaces WHERE id=$1", f.ws, second["workItemId"], targets[0]["repositoryId"])
	f.sql("INSERT INTO delivery_bindings SELECT organization_id,workspace_id,$1,repository_id,requirement_id,input_revision,rule_version,adapter_session,settings FROM delivery_bindings WHERE repository_id=$2", other, targets[0]["repositoryId"])
	x := maps.Clone(targets[0])
	x["expected"] = object{"ticket": otherTicket, "current": second}
	f.call(200, f.dev, otherPath+"/deliveries", "", "", nil)
	f.call(409, f.dev, otherPath+"/deliveries/plans", "", f.tag, object{"ticket": otherTicket, "synthetic": true, "requirementVersionId": req, "targets": []object{x}})
	post := func(sub string, m object) string {
		t.Helper()
		m["planId"] = pid
		m["synthetic"] = true
		return opID(f.call(200, f.dev, base+"/"+sub, "", f.tag, m))
	}
	decide := func(g object) string {
		t.Helper()
		return post("decisions", object{"gate": g, "ticket": f.ticket, "evidenceDigest": get()["evidenceDigest"], "confirmed": true, "decision": "approve"})
	}
	decide(object{"kind": "plan"})
	rows := func(i int) object { t.Helper(); return get()["rows"].([]any)[i].(object) }
	var seq int
	act := func(i int, a string) string {
		t.Helper()
		for _, v := range rows(i)["allowedActions"].([]any) {
			step := v.(object)
			if step["action"] == a {
				return post("actions", object{"step": step, "expected": targets[i]["expected"], "repositoryId": targets[i]["repositoryId"]})
			}
		}
		t.Fatalf("missing %s on %d: %v", a, i, rows(i)["allowedActions"])
		return ""
	}
	report := func(i int, op string, data object) {
		t.Helper()
		seq++
		m := object{"synthetic": true, "expected": targets[i]["expected"], "planId": pid, "repositoryId": targets[i]["repositoryId"], "operationId": op, "adapterReceiptId": id(), "actor": humanActor(f.user), "sequence": seq, "observedAt": time.Now().UTC(), "result": "observed"}
		maps.Copy(m, data)
		if seq == 1 {
			get()
			f.call(403, f.dev, base+"/evidence", "", f.tag, m)
			f.call(200, adapter, base, "", "", nil)
			f.call(403, adapter, base+"/evidence", "", f.tag, m)
		}
		f.sql("INSERT INTO delivery_evidence SELECT organization_id,id,$2,$3,$4 FROM workspaces WHERE id=$1", f.ws, f.tid, m["adapterReceiptId"], m)
		f.call(200, adapter, base, "", "", nil)
		tag := f.tag
		key := id()
		outcome := f.call(200, adapter, base+"/evidence", key, tag, m)
		if seq == 1 {
			if hash(f.call(200, adapter, base+"/evidence", key, tag, m)) != hash(outcome) {
				t.Fatal("receipt replay")
			}
			f.call(200, adapter, base, "", "", nil)
			f.call(409, adapter, base+"/evidence", "", f.tag, m)
		}
	}
	gate := func(i int, k string) object {
		return object{"kind": k, "repositoryId": targets[i]["repositoryId"], "workItemId": targets[i]["expected"].(object)["current"].(object)["workItemId"]}
	}
	for i, target := range targets {
		c := rows(i)["copy"].(object)
		scope := target["scopeIds"].([]string)[0]
		files := map[string][]byte{scope: []byte("baseline")}
		copyTree, err := engineering.Provision(runner, str(c, "copyId"), str(c, "branch"), files)
		if err != nil {
			t.Fatal(err)
		}
		defer copyTree.Close()
		copies = append(copies, copyTree)
		if _, err := engineering.Provision(runner, str(c, "copyId"), str(c, "branch"), files); err == nil {
			t.Fatal("adopted shared tree")
		}
		c["ownership"] = "dedicated"
		c["changes"] = "clean"
		c["capacity"] = "held"
		c["phase"] = "running"
		report(i, act(i, "provision"), object{"copy": c})
		if err := copyTree.Modify(id(), []byte("forbidden")); err == nil {
			t.Fatal("unscoped write")
		}
		if err := copyTree.Modify(scope, []byte("MEM-101")); err != nil {
			t.Fatal(err)
		}
		diff, err := copyTree.Diff()
		if err != nil || diff.Clean {
			t.Fatal("lost changes")
		}
		g := object{"diffDigest": diff.Digest, "actualScopeIds": diff.Scopes, "conflict": "clear", "review": "pending", "tests": "pending", "dependencyTests": "pending"}
		c["changes"] = "uncommitted"
		report(i, act(i, "modify"), object{"copy": c, "git": g})
		if i == 0 {
			report(i, act(i, "test"), object{"result": "failed", "diagnosticId": id()})
			if rows(i)["state"] != "failed" || rows(i)["copy"].(object)["cleanupAllowed"] != false {
				t.Fatal("unsafe copy")
			}
		}
		g["tests"] = "passed"
		g["dependencyTests"] = "passed"
		report(i, act(i, "test"), object{"git": g})
		c["changes"] = "clean"
		g["commit"], err = copyTree.Seal(diff)
		if err != nil {
			t.Fatal(err)
		}
		report(i, act(i, "commit"), object{"git": g, "copy": c})
		op := act(i, "push_branch")
		if i == 0 {
			report(i, op, object{"result": "sent_unknown"})
			if len(rows(i)["allowedActions"].([]any)) != 1 {
				t.Fatal("unknown resend")
			}
			get()
			f.call(409, f.dev, base+"/actions", "", f.tag, object{"synthetic": true, "planId": pid, "expected": target["expected"], "repositoryId": target["repositoryId"], "step": object{"action": "push_branch"}})
			act(i, "reconcile")
		}
		report(i, op, object{"git": g})
		decide(gate(i, "review"))
		g["review"] = "passed"
		g["requestId"] = id()
		g["requestKind"] = "pr"
		report(i, act(i, "open_request"), object{"git": g})
		g["mergedBy"] = f.user
		g["mergeCommit"] = digest(str(g, "commit"))
		report(i, decide(gate(i, "merge")), object{"git": g})
		artifact, err := copyTree.Artifact(str(g, "mergeCommit"), profiles[i])
		if err != nil {
			t.Fatal(err)
		}
		c["phase"] = "retained"
		c["capacity"] = "released"
		c["retainUntil"] = time.Now().Add(-time.Hour).UTC()
		if i == 1 {
			if err := copyTree.Modify(scope, []byte("unsaved")); err != nil {
				t.Fatal(err)
			}
			current, err := copyTree.Diff()
			if err != nil || current.Clean {
				t.Fatal("uncommitted copy lost")
			}
			c["changes"] = "uncommitted"
		}
		if i == 2 {
			c["retainUntil"] = time.Now().Add(time.Hour).UTC()
		}
		report(i, act(i, "release_capacity"), object{"copy": c})
		report(i, act(i, "build"), object{"ci": object{"buildId": id(), "build": "passed", "tests": "passed", "commit": g["mergeCommit"], "artifactDigest": artifact}})
	}
	for j, env := range envIDs {
		for i := range targets {
			row := rows(i)
			e := row["environments"].([]any)[j].(object)
			ci := row["ci"].(object)
			e["executedBy"] = humanActor(f.user)
			e["buildId"] = ci["buildId"]
			e["deploymentId"] = id()
			e["deployedDigest"] = ci["artifactDigest"]
			e["deployment"] = "passed"
			e["versionCheck"] = "passed"
			var op string
			if j > 0 {
				g := gate(i, "environment")
				g["environmentId"] = env
				op = decide(g)
				e["approvalReceiptId"] = op
			}
			if j != 2 {
				op = act(i, "deploy")
			}
			if i != 0 || j != 0 {
				e["verification"] = "passed"
				e["proofId"] = id()
			}
			report(i, op, object{"environment": e})
		}
		if j == 0 {
			v := get()
			if v["canInvite"] != false || len(v["gaps"].([]any)) == 0 || v["gaps"].([]any)[0].(object)["reason"] != "fingerprint" {
				t.Fatal("missing SIT fingerprint")
			}
			e := rows(0)["environments"].([]any)[0].(object)
			e["schemaFingerprint"] = "sha256:" + digest("schema")
			e["verification"] = "passed"
			e["proofId"] = id()
			report(0, act(0, "verify"), object{"environment": e})
		}
	}
	v := get()
	if v["canInvite"] != true {
		t.Fatal(v["gaps"])
	}
	// Re-inspection supersedes an earlier pass. Require a fresh immutable
	// receipt and re-read it in the invitation transaction.
	proofRoot := t.TempDir()
	if err := os.Chmod(proofRoot, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_VERIFICATION_ROOT", proofRoot)
	verify := object{"planId": pid, "environmentId": envIDs[2], "mode": "inspect"}
	readResolution := func() object { return f.call(200, f.dev, path+"/resolution", "", "", nil) }
	verify["deliveryRevision"] = readResolution()["deliveryRevision"]
	f.call(202, f.dev, path+"/verifications", "", f.tag, verify)
	if get()["canInvite"] != false {
		t.Fatal("inspection bypass")
	}
	inspected := readResolution()
	digestValue := inspected["checks"].([]any)[0].(object)["deploymentDigest"].(string)
	manual := object{"proofId": id(), "deploymentDigest": digestValue, "coverage": []string{"member"}, "executedAt": time.Now().UTC(), "result": "passed"}
	var member string
	if err := f.owner.QueryRow(t.Context(), "SELECT member_id FROM member_roles WHERE workspace_id=$1 AND role='developer'", f.ws).Scan(&member); err != nil {
		t.Fatal(err)
	}
	proof := maps.Clone(manual)
	proof["mode"] = "manual"
	proof["actorId"] = member
	proof["artifactDigest"] = "sha256:" + digest("artifact")
	raw, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	proofPath := filepath.Join(proofRoot, strings.TrimPrefix(digestValue, "sha256:")+".json")
	if err = os.WriteFile(proofPath, raw, 0400); err != nil {
		t.Fatal(err)
	}
	verify["mode"] = "manual"
	verify["manual"] = manual
	f.call(412, f.dev, path+"/verifications", "", f.tag, verify)
	verify["deliveryRevision"] = readResolution()["deliveryRevision"]
	f.call(202, f.dev, path+"/verifications", "", f.tag, verify)
	v = get()
	if v["canInvite"] != true {
		t.Fatal(v["gaps"])
	}
	invite := object{"planId": pid, "environmentId": envIDs[2], "summary": "MEM-101", "steps": []string{"check"}, "version": v["deploymentDigest"], "evidenceDigest": v["evidenceDigest"]}
	resolution := f.call(200, f.dev, path+"/resolution", "", "", nil)
	f.call(428, f.dev, path+"/invitations", "", f.tag, invite)
	invite["deliveryRevision"] = resolution["deliveryRevision"]
	f.call(200, f.dev, path+"/resolution", "", "", nil)
	if err := os.Chmod(proofPath, 0600); err != nil {
		t.Fatal(err)
	}
	f.call(409, f.dev, path+"/invitations", "", f.tag, invite)
	if err := os.Chmod(proofPath, 0400); err != nil {
		t.Fatal(err)
	}
	readResolution()
	f.call(202, f.dev, path+"/invitations", "", f.tag, invite)
	if get()["acceptance"] != "invited" {
		t.Fatal("automatic acceptance")
	}
	f.call(200, f.dev, path, "", "", nil)
	f.call(202, f.dev, path+"/acceptance", "", f.tag, object{"outcome": "resolved"})
	v = get()
	if v["acceptance"] != "accepted" || v["source"] != "closed" || v["sourceProofId"] == v["acceptanceProofId"] {
		t.Fatal("source proof")
	}
	summaryReport := f.call(200, f.dev, f.path+"/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z&includeSdlc=true", "", "", nil)
	metrics := asList(dispatchMap(summaryReport, "sdlc")["metrics"])
	for _, name := range []string{"completed", "verification_rate", "closed", "acceptance_passed"} {
		if metricByName(t, metrics, name)["value"] != float64(1) {
			t.Fatal(name, metrics)
		}
	}

	for i := range targets {
		c := rows(i)["copy"].(object)
		if i == 1 && copies[i].Cleanup(runner, str(c, "copyId")) == nil {
			t.Fatal("deleted uncommitted tree")
		}
		if c["cleanupAllowed"] != (i == 0) {
			t.Fatalf("cleanup %d", i)
		}
		if i == 0 {
			c["phase"] = "removed"
			c["cleanupAllowed"] = false
			op := act(i, "cleanup")
			if err := copies[i].Cleanup(runner, str(c, "copyId")); err != nil {
				t.Fatal(err)
			}
			report(i, op, object{"copy": c})
			if rows(i)["copy"].(object)["phase"] != "removed" {
				t.Fatal("cleanup not recorded")
			}
		}
	}
	f.sql("DELETE FROM delivery_bindings WHERE repository_id=$1", targets[2]["repositoryId"])
	f.call(404, f.dev, base, "", "", nil)
}

func TestSDLCD11RunPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, res object) {
		x := monitorFixture(f, res)
		live := x.get()
		expected := dispatchMap(dispatchMap(live, "run"), "context")
		ticket := dispatchMap(expected, "ticket")
		tid := str(ticket, "ticketId")
		item := str(dispatchMap(expected, "current"), "workItemId")
		path := f.path + "/tickets/" + tid + "/deliveries"
		root := t.TempDir()
		t.Setenv("AIREDALE_REPOSITORY_ROOT", root)
		dir := filepath.Join(root, "agent")
		if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
			t.Fatal(err)
		}
		f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) SELECT $1,organization_id,workspace_id,member_id,'reviewer' FROM member_roles WHERE workspace_id=$2 AND role='developer'`, id(), f.ws)
		f.sql(`UPDATE dispatch_sources SET permissions=permissions||'{"tools":["provision"]}',instance=instance||'{"tools":["provision"]}' WHERE id=$1`, dispatchMap(res, "key")["connectionId"])
		scope, env, req := id(), id(), id()
		grants := []object{}
		for _, u := range []any{f.user, res["instanceId"]} {
			grants = append(grants, object{"principalId": u, "permissions": []string{"read", "provision"}})
		}
		policy := object{"buildProfileId": id(), "testProfileId": id(), "forcePush": false, "agents": []any{res["instanceId"]}, "grants": grants, "environments": []object{{"environmentId": env, "tier": "test", "gate": "automatic", "credentialRefId": id(), "verifierId": id(), "agents": []any{res["instanceId"]}, "operators": []string{f.user}, "fingerprintRequired": false, "provider": "runner"}}}
		config := object{"name": "agent", "mode": "local", "locator": dir, "baseBranch": "main", "purpose": "fixture", "stack": []string{}, "dependencies": []string{}, "engineering": policy, "rules": []object{{"action": "read", "effect": "allow", "pathPattern": "**", "riskFloor": 0, "sources": []string{}, "modules": []string{}, "keywords": []string{}}}}
		rid := f.call(201, f.dev, f.path+"/repositories", "", "", config)["repositoryId"]
		f.sql("INSERT INTO item_repositories SELECT organization_id,id,$2,$3 FROM workspaces WHERE id=$1", f.ws, item, rid)
		b := object{"executor": "local", "isolation": "clone", "locationId": id(), "baseBranch": "main", "baseCommit": digest("base"), "paths": object{scope: "src/member"}, "buildProfileId": policy["buildProfileId"], "testProfileId": policy["testProfileId"]}
		f.sql("INSERT INTO delivery_bindings SELECT organization_id,id,$2,$3,$4,'i1',1,$5,$6 FROM workspaces WHERE id=$1", f.ws, tid, rid, req, id(), b)
		target := object{"expected": expected, "repositoryId": rid, "ruleVersion": 1, "baseCommit": b["baseCommit"], "executor": "local", "isolation": "clone", "locationId": b["locationId"], "scopeIds": []string{scope}, "overlap": "exclusive", "environmentIds": []string{env}, "dependsOn": []string{}}
		x.now = time.Now().UTC()
		get := func(auth string) object { t.Helper(); return f.call(200, auth, path, "", "", nil) }
		get(x.human)
		pid := f.call(200, x.human, path+"/plans", "", f.tag, object{"synthetic": true, "ticket": ticket, "requirementVersionId": req, "targets": []object{target}})["versionId"]
		decision := object{"confirmed": true, "synthetic": true, "planId": pid, "ticket": ticket, "gate": object{"kind": "plan"}, "decision": "approve", "evidenceDigest": get(x.human)["evidenceDigest"]}
		get(f.dev)
		f.call(403, f.dev, path+"/decisions", "", f.tag, decision)
		get(x.human)
		f.call(200, x.human, path+"/decisions", "", f.tag, decision)
		act := object{"synthetic": true, "planId": pid, "expected": expected, "repositoryId": rid, "step": object{"action": "provision"}}
		get(x.human)
		f.call(403, x.human, path+"/actions", "", f.tag, act)
		get(f.dev)
		tag := f.tag
		f.call(200, f.dev, path+"/actions", "agent-action", tag, act)
		actor := get(f.dev)["requests"].([]any)[0].(object)["actor"].(object)
		if actor["kind"] != "agent" || actor["leaseId"] != live["leaseId"] || hash(actor["reservation"]) != hash(res) || actor["acceptanceReceiptId"] == nil {
			t.Fatal("unbound agent action")
		}
		x.now = x.now.Add(2 * time.Hour)
		f.call(409, f.dev, path+"/actions", "agent-action", tag, act)
	})
}
