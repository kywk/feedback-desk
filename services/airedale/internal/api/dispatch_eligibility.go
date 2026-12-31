package api

import (
	"slices"
)

func (c *dispatchCatalog) candidates(stage, usage object) []object {
	type choice struct {
		result object
		rank   []int64
	}
	choices := []choice{}
	for _, src := range dispatchValuesOf(c.sources) {
		if src["bound"] != true {
			continue
		}
		i := dispatchMap(src, "instance")
		v := c.evaluate(stage, src, usage)
		continuity := int64(1)
		if usage["last"] == i["instanceId"] {
			continuity = 0
		}
		priority, load := amount(i, "priority"), amount(i, "reserved")*1000000/amount(i, "capacity")
		rank := []int64{continuity, priority, load}
		switch c.policy["strategy"] {
		case "priority":
			rank = []int64{priority, load, continuity}
		case "load":
			rank = []int64{load, priority, continuity}
		case "cost":
			rank = append([]int64{amount(dispatchMap(src, "permissions"), "cost")}, rank...)
		case "capability":
			rank = append([]int64{-int64(len(asList(i["capabilities"])))}, rank...)
		}
		choices = append(choices, choice{v, rank})
	}
	slices.SortStableFunc(choices, func(a, b choice) int {
		if a.result["eligible"] != b.result["eligible"] {
			if a.result["eligible"] == true {
				return -1
			}
			return 1
		}
		return slices.Compare(a.rank, b.rank)
	})
	out := []object{}
	for _, x := range choices {
		out = append(out, x.result)
	}
	return out
}

func (c *dispatchCatalog) bindingReasons(stage, src object) ([]string, []string) {
	d, i, g := dispatchMap(src, "definition"), dispatchMap(src, "instance"), dispatchMap(src, "permissions")
	reasons, missing := []string{}, []string{}
	block := func(s string) {
		if !slices.Contains(reasons, s) {
			reasons = append(reasons, s)
		}
	}
	if src["enabled"] != true || g["dispatch"] != true || i["status"] == "revoked" {
		block("unauthorized")
	}
	if d["approval"] != "approved" {
		block("unapproved")
	}
	if !covers(d["roles"], stage["roles"]) {
		block("role")
	}
	if g["data"] != true {
		block("data_level")
	}
	if g["egress"] != true {
		block("egress")
	}
	if g["business"] == true {
		block("business")
	}
	needs := func(v object) {
		if !covers(i["capabilities"], v["capabilities"]) {
			block("capability")
		}
		if !covers(i["tools"], v["tools"]) || !covers(g["tools"], v["tools"]) {
			block("tool")
		}
	}
	for _, r := range stringList(stage["roles"]) {
		role := dispatchMap(dispatchMap(c.settings, "roles"), r)
		if role == nil {
			block("role")
		} else {
			needs(role)
		}
	}
	for _, k := range stringList(stage["skillVersionIds"]) {
		v := c.skills[k]
		if v["review"] == "revoked" {
			block("revoked_skill")
			continue
		}
		if v["enabled"] != true || v["review"] != "approved" || dispatchMap(src, "adapter")["dynamicSkills"] != true && !slices.Contains(stringList(i["installedSkillVersionIds"]), k) {
			block("missing_skill")
			missing = append(missing, k)
			continue
		}
		draft := dispatchMap(v, "draft")
		if !intersects(draft["roles"], stage["roles"]) || !slices.Contains(stringList(draft["stages"]), stage["nodeId"].(string)) {
			block("role")
		}
		needs(draft)
	}
	return reasons, missing
}

func (c *dispatchCatalog) evaluate(stage, src, u object) object {
	i, g := dispatchMap(src, "instance"), dispatchMap(src, "permissions")
	reasons, missing := c.bindingReasons(stage, src)
	block := func(s string) {
		if !slices.Contains(reasons, s) {
			reasons = append(reasons, s)
		}
	}
	if u["depthBlocked"] == true {
		block("depth")
	}
	if u["proposal"] == true {
		block("business")
	}
	if u["reconcile"] == true {
		block("reconciliation")
	}
	limits := dispatchMap(u, "limits")
	if u == nil {
		limits = dispatchMap(c.nodes[stage["nodeId"].(string)], "limits")
	}
	p := c.runPolicy(stage, u)
	tokens, cost, seconds := amount(g, "tokens"), amount(g, "cost"), amount(p, "timeoutSeconds")
	if !validRunPolicy(p) || amount(u, "attempts") > amount(p, "maxRetries") || tokens > amount(p, "tokenLimit")-amount(u, "usedTokens") || cost > amount(p, "costLimitMicros")-amount(u, "usedCost") {
		block("budget")
	}
	if amount(u, "depth") > amount(p, "maxDepth") {
		block("depth")
	}
	if tokens <= 0 || g["cost"] == nil || cost < 0 || seconds <= 0 || amount(u, "attempts") > amount(stage, "maxRetries") ||
		seconds > amount(c.policy, "itemSeconds")-amount(u, "seconds") || cost > amount(c.policy, "itemCostMicros")-amount(u, "cost") ||
		cost > amount(c.usage, "organizationCostMicros")-amount(c.usage, "spent") ||
		cost > amount(c.policy, "workspaceCostMicros")-amount(c.usage, "cost") ||
		tokens > amount(c.policy, "workspaceTokens")-amount(c.usage, "tokens") {
		block("budget")
	}
	for k, n := range map[string]int64{"maxRetries": amount(u, "attempts"), "maxTokens": tokens, "maxCostMicros": cost, "totalSeconds": seconds} {
		if limits[k] != nil && n > amount(limits, k) {
			block("budget")
		}
	}
	if i["status"] != "online" {
		block("offline")
	} else if src["ready"] != true {
		if dispatchMap(src, "catalog")["state"] == "timeout" {
			block("timeout")
		} else {
			block("stale")
		}
	}
	if amount(i, "reserved") >= amount(i, "capacity") || amount(c.usage, "reserved") >= amount(c.usage, "organizationConcurrency") || amount(c.usage, "workspace") >= amount(c.policy, "workspaceConcurrency") {
		block("capacity")
	}
	return object{"nodeId": stage["nodeId"], "instanceId": i["instanceId"], "eligible": len(reasons) == 0, "reasons": reasons, "missingSkillVersionIds": missing}
}
