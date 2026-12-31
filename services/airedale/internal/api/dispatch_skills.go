package api

import (
	"slices"
	"strings"
)

func skillShape(m object) {
	workflowFields(m, "skillKey name purpose version source sourceRef instructions references scripts tools capabilities roles stages expectedInput expectedOutput", "previousVersionId")
	workflowKey(m, "skillKey")
	for _, k := range strings.Fields("name purpose version instructions expectedInput expectedOutput") {
		sdlcString(m, k)
	}
	workflowEnum(m, "source", "workspace organization external")
	for _, k := range []string{"references", "scripts", "tools", "capabilities", "roles", "stages"} {
		dispatchStrings(m, k, k == "roles" || k == "stages")
	}
	refs := append(stringList(m["references"]), stringList(m["scripts"])...)
	for _, ref := range append(refs, sdlcString(m, "sourceRef")) {
		require(!strings.Contains(ref, "..") && !strings.HasPrefix(ref, "/") && !strings.ContainsAny(ref, "\\\r\n\t") && !strings.Contains(ref, "://"), 400)
	}
	if m["previousVersionId"] != nil {
		sdlcID(m, "previousVersionId")
	}
}
func (q *request) skillCatalog() *dispatchCatalog {
	q.routingAdmin()
	c := q.dispatchCatalogView()
	items := dispatchValuesOf(c.skills)
	for _, v := range items {
		d := dispatchMap(v, "draft")
		instances, defs := []string{}, []string{}
		for _, s := range dispatchValuesOf(c.sources) {
			if s["bound"] != true || s["enabled"] != true {
				continue
			}
			i, def := dispatchMap(s, "instance"), dispatchMap(s, "definition")
			installed := slices.Contains(stringList(i["installedSkillVersionIds"]), v["skillVersionId"].(string))
			if installed && !slices.Contains(defs, def["definitionId"].(string)) {
				defs = append(defs, def["definitionId"].(string))
			}
			if def["approval"] == "approved" && i["status"] != "revoked" && (installed || dispatchMap(s, "adapter")["dynamicSkills"] == true) && covers(i["capabilities"], d["capabilities"]) && covers(i["tools"], d["tools"]) && intersects(def["roles"], d["roles"]) {
				instances = append(instances, i["instanceId"].(string))
			}
		}
		v["compatibleInstanceIds"], v["usedByDefinitionIds"] = instances, defs
	}
	q.output = object{"items": items}
	q.tag(q.actor, q.roles, q.output)
	return c
}
func intersects(a, b any) bool {
	for _, v := range stringList(a) {
		if slices.Contains(stringList(b), v) {
			return true
		}
	}
	return false
}
func listSkills(q *request) { q.skillCatalog() }
func createSkillVersion(q *request) {
	c := q.skillCatalog()
	m := q.input
	skillShape(m)
	if q.dispatchReplay(q.ws) {
		return
	}
	prev := m["previousVersionId"]
	found := false
	for _, v := range c.skills {
		d := dispatchMap(v, "draft")
		if d["skillKey"] != m["skillKey"] {
			continue
		}
		require(d["version"] != m["version"] && prev != nil && d["previousVersionId"] != prev, 409)
		if v["skillVersionId"] == prev {
			found = true
		}
	}
	require((prev != nil) == found, 409)
	key := id()
	q.exec("INSERT INTO dispatch_skills(organization_id,workspace_id,id,draft) VALUES($1,$2,$3,$4)", q.org, q.ws, key, m)
	q.output = object{"skill": object{"skillVersionId": key, "draft": m, "review": "pending", "enabled": false, "compatibleInstanceIds": []string{}, "usedByDefinitionIds": []string{}, "workflowVersionIds": []string{}}}
	q.recordWorkflow("skill.submitted", object{"skillVersionId": key}, "")
}

func (c *dispatchCatalog) changeSkill(q *request, m object, apply bool) string {
	key := m["skillVersionId"].(string)
	v := c.skills[key]
	require(v != nil, 404)
	switch m["action"] {
	case "approve_skill", "reject_skill":
		require(v["review"] == "pending", 409)
		var passed, verified bool
		check(q.row("SELECT security_passed,source_verified FROM dispatch_reviews WHERE id=$1 AND skill_id=$2 FOR SHARE", m["reviewEvidenceId"], key).Scan(&passed, &verified))
		require(verified && (passed || m["action"] == "reject_skill"), 409)
		v["review"], v["reviewEvidenceId"] = "rejected", m["reviewEvidenceId"]
		if m["action"] == "approve_skill" {
			v["review"] = "approved"
		}
	case "enable_skill":
		require(v["review"] == "approved" && v["enabled"] == false, 409)
		var ok bool
		check(q.row("SELECT source_verified AND security_passed FROM dispatch_reviews WHERE id=$1 AND skill_id=$2 FOR SHARE", v["reviewEvidenceId"], key).Scan(&ok))
		require(ok, 409)
		v["enabled"] = true
	case "revoke_skill":
		require(v["review"] == "approved", 409)
		v["review"], v["enabled"] = "revoked", false
	}
	if apply {
		q.exec("UPDATE dispatch_skills SET review=$1,enabled=$2,evidence_id=$3 WHERE id=$4", v["review"], v["enabled"], v["reviewEvidenceId"], key)
		if v["enabled"] == true {
			q.exec("INSERT INTO workflow_resource_versions VALUES($1,$2,$3,'skill','active')", q.org, q.ws, key)
		} else if v["review"] == "revoked" {
			q.exec(`INSERT INTO workflow_resource_versions VALUES($1,$2,$3,'skill','revoked')
 ON CONFLICT (organization_id,workspace_id,id) DO UPDATE SET state='revoked' WHERE workflow_resource_versions.kind='skill'`, q.org, q.ws, key)
		}
	}
	return key
}
