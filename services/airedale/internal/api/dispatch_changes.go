package api

import (
	"slices"
	"time"
)

func catalogKey(v any) object {
	k := workflowObject(v)
	workflowFields(k, "connectionId bindingVersion", "")
	sdlcID(k, "connectionId")
	sdlcPositive(k, "bindingVersion")
	return k
}
func changeShape(m object) {
	switch sdlcString(m, "action") {
	case "register_personal":
		workflowFields(m, "action name roles key", "")
		sdlcString(m, "name")
		dispatchStrings(m, "roles", true)
		catalogKey(m["key"])
	case "bind_agent":
		workflowFields(m, "action definitionId key capacity priority", "")
		sdlcID(m, "definitionId")
		catalogKey(m["key"])
		sdlcPositive(m, "capacity")
		workflowNonnegative(m["priority"])
	case "approve_agent", "reject_agent", "revoke_agent":
		workflowFields(m, "action definitionId reason", "")
		sdlcID(m, "definitionId")
		sdlcString(m, "reason")
	case "save_role":
		workflowFields(m, "action role", "")
		r := workflowObject(m["role"])
		workflowFields(r, "key name capabilities tools", "")
		workflowKey(r, "key")
		sdlcString(r, "name")
		dispatchStrings(r, "tools", false)
		dispatchStrings(r, "capabilities", false)
	case "bind_stage":
		workflowFields(m, "action stage draftRevision", "")
		sdlcPositive(m, "draftRevision")
		s := workflowObject(m["stage"])
		workflowFields(s, "nodeId roles skillVersionIds mode autoReassign timeoutSeconds maxRetries delegation maxDepth", "runPolicy")
		validateRunPolicy(s)
		workflowKey(s, "nodeId")
		dispatchStrings(s, "roles", true)
		workflowStrings(s["skillVersionIds"], true)
		workflowEnum(s, "mode", "push pull manual hybrid")
		_, ok := s["autoReassign"].(bool)
		require(ok, 400)
		sdlcPositive(s, "timeoutSeconds")
		workflowNonnegative(s["maxRetries"])
		workflowNonnegative(s["maxDepth"])
		require(workflowEnum(s, "delegation", "L0 L1 L2 L3") != "L0" || amount(s, "maxDepth") == 0, 400)
	case "set_policy":
		workflowFields(m, "action policy", "")
		p := workflowObject(m["policy"])
		workflowFields(p, "strategy workspaceConcurrency workspaceTokens workspaceCostMicros itemSeconds itemCostMicros", "runPolicy")
		validateRunPolicy(p)
		workflowEnum(p, "strategy", "default priority load capability cost continuity")
		sdlcPositive(p, "workspaceConcurrency")
		sdlcPositive(p, "itemSeconds")
		for _, k := range []string{"workspaceTokens", "workspaceCostMicros", "itemCostMicros"} {
			workflowNonnegative(p[k])
		}
	case "approve_skill", "reject_skill", "enable_skill", "revoke_skill":
		keys := "action skillVersionId reason"
		if m["action"] == "approve_skill" || m["action"] == "reject_skill" {
			keys += " reviewEvidenceId"
			sdlcID(m, "reviewEvidenceId")
		}
		workflowFields(m, keys, "")
		sdlcID(m, "skillVersionId")
		sdlcString(m, "reason")
	default:
		require(false, 400)
	}
}

func (q *request) authorizeChange(m object) {
	if m["action"] == "register_personal" {
		require(q.editor(), 403)
	} else {
		require(q.admin(), 403)
	}
}
func (c *dispatchCatalog) change(q *request, m object, apply bool) string {
	bindings, roles := dispatchMap(c.settings, "bindings"), dispatchMap(c.settings, "roles")
	resource := q.ws
	switch m["action"] {
	case "set_policy":
		c.settings["policy"] = m["policy"]
		c.policy = dispatchMap(m, "policy")
	case "save_role":
		r := dispatchMap(m, "role")
		roles[r["key"].(string)] = r
	case "bind_stage":
		require(hash(m["draftRevision"]) == hash(c.draft["draftRevision"]), 412)
		s := dispatchMap(m, "stage")
		key := s["nodeId"].(string)
		p := workflowProcessor(c.nodes[key])
		require(p["type"] == "ai", 409)
		for _, r := range stringList(s["roles"]) {
			require(roles[r] != nil, 409)
		}
		for _, k := range stringList(s["skillVersionIds"]) {
			require(c.skills[k]["enabled"] == true, 409)
		}
		p["roles"], p["skillVersionIds"] = s["roles"], s["skillVersionIds"]
		dispatchMap(c.settings, "stages")[key] = s
		resource = c.draft["workflowId"].(string)
		if apply {
			q.exec("UPDATE workflows SET definition=$1,draft_revision=draft_revision+1 WHERE id=$2", c.draft["definition"], resource)
		}
	case "bind_agent", "register_personal":
		key := dispatchMap(m, "key")["connectionId"].(string)
		src := c.sources[key]
		require(src != nil && src["enabled"] == true, 404)
		require(hash(src["key"]) == hash(m["key"]), 412)
		d, i := dispatchMap(src, "definition"), dispatchMap(src, "instance")
		require(i["status"] != "revoked", 409)
		resource = d["definitionId"].(string)
		b := object{"definitionId": resource, "key": m["key"], "priority": m["priority"], "capacity": m["capacity"]}
		if m["action"] == "register_personal" {
			require(d["scope"] == "personal" && d["ownerId"] == q.user && d["approval"] != "revoked" && src["ownerActive"] == true && bindings[key] == nil, 403)
			require(covers(d["roles"], m["roles"]), 403)
			for _, r := range stringList(m["roles"]) {
				require(roles[r] != nil, 409)
			}
			b["name"], b["roles"], b["approval"], b["capacity"], b["priority"] = m["name"], m["roles"], "pending", 1, 0
			d["approval"] = "pending"
		} else {
			require((d["scope"] == "workspace" || d["scope"] == "organization") && resource == m["definitionId"] && d["approval"] == "approved" && dispatchMap(src, "permissions")["dispatch"] == true, 403)
			require(amount(m, "capacity") <= max(amount(i, "capacity"), amount(src, "sourceCapacity")), 409)
		}
		bindings[key] = b
		src["bound"] = true
		i["capacity"], i["priority"] = b["capacity"], b["priority"]
	case "approve_agent", "reject_agent", "revoke_agent":
		resource = m["definitionId"].(string)
		found := false
		for key, src := range c.sources {
			d := dispatchMap(src, "definition")
			if d["definitionId"] != resource || src["bound"] != true {
				continue
			}
			found = true
			if d["scope"] != "personal" {
				require(m["action"] == "revoke_agent", 409)
				delete(bindings, key)
				src["bound"] = false
				continue
			}
			require(d["approval"] == "pending" || m["action"] == "revoke_agent" && d["approval"] == "approved", 409)
			state := map[any]string{"approve_agent": "approved", "reject_agent": "rejected", "revoke_agent": "revoked"}[m["action"]]
			if state == "approved" {
				require(src["enabled"] == true && src["ownerActive"] == true && dispatchMap(src, "instance")["status"] != "revoked" && dispatchMap(src, "permissions")["dispatch"] == true, 403)
			}
			dispatchMap(bindings, key)["approval"] = state
			d["approval"] = state
		}
		require(found, 404)
	default:
		resource = c.changeSkill(q, m, apply)
	}
	if apply {
		q.exec(`INSERT INTO dispatch_settings(organization_id,workspace_id,settings) VALUES($1,$2,$3)
 ON CONFLICT (organization_id,workspace_id) DO UPDATE SET settings=excluded.settings,revision=dispatch_settings.revision+1`, q.org, q.ws, c.settings)
	}
	return resource
}

func (c *dispatchCatalog) impacts(q *request, m object) object {
	nodes, items, lost := []string{}, []string{}, []string{}
	results := []object{}
	if q.admin() && m["action"] != "register_personal" {
		for _, stage := range dispatchValues(c.stages()) {
			k := stage["nodeId"].(string)
			require(validRunPolicy(c.runPolicy(stage, nil)), 400)
			if m["action"] == "bind_stage" && dispatchMap(m, "stage")["nodeId"] != k {
				continue
			}
			if m["action"] == "save_role" && !slices.Contains(stringList(stage["roles"]), dispatchMap(m, "role")["key"].(string)) {
				continue
			}
			if m["skillVersionId"] != nil && !slices.Contains(stringList(stage["skillVersionIds"]), m["skillVersionId"].(string)) {
				continue
			}
			nodes = append(nodes, k)
			results = append(results, c.candidates(stage, nil)...)
		}
		if q.editor() {
			// Published versions may still use a skill or role removed from
			// the current draft. Authorize their cards as on the board.
			items, nodes = q.affectedDispatchCards(m, nodes)
		}
		for _, raw := range q.output["eligibility"].([]object) {
			if raw["eligible"] != true || !slices.Contains(nodes, raw["nodeId"].(string)) {
				continue
			}
			if slices.ContainsFunc(results, func(v object) bool {
				return v["instanceId"] == raw["instanceId"] && v["nodeId"] == raw["nodeId"] && v["eligible"] == true
			}) {
				continue
			}
			for _, s := range c.sources {
				if i := dispatchMap(s, "instance"); i["instanceId"] == raw["instanceId"] {
					lost = append(lost, stringList(i["capabilities"])...)
				}
			}
		}
	}
	slices.Sort(lost)
	return object{"affectedNodes": nodes, "candidates": results, "affectedWorkItemIds": items, "lostCapabilities": slices.Compact(lost)}
}

func previewAgentChange(q *request) {
	c := q.resourceCatalog()
	m := q.input
	changeShape(m)
	q.authorizeChange(m)
	if q.dispatchReplay(q.ws) {
		return
	}
	c.change(q, m, false)
	q.output = c.impacts(q, m)
	expires := time.Now().UTC().Add(5 * time.Minute)
	q.exec(`INSERT INTO dispatch_previews VALUES($1,$2,$3,$4,$5,$6,$7)`, q.org, q.ws, q.receipt, q.actor, hash(q.match, m, q.output), m, expires)
	q.output["previewId"], q.output["expiresAt"] = q.receipt, expires
	q.recordWorkflow("agent.previewed", object{"previewId": q.receipt}, "")
}
func applyAgentChange(q *request) {
	c := q.resourceCatalog()
	workflowFields(q.input, "previewId confirmed", "")
	require(q.input["confirmed"] == true, 400)
	key := sdlcID(q.input, "previewId")
	var m object
	var valid bool
	var stamp string
	check(q.row("SELECT change,expires_at>clock_timestamp(),etag FROM dispatch_previews WHERE id=$1 AND actor=$2", key, q.actor).Scan(&m, &valid, &stamp))
	q.authorizeChange(m)
	if q.dispatchReplay(key) {
		return
	}
	require(valid, 412)
	resource := c.change(q, m, true)
	require(stamp == hash(q.match, m, c.impacts(q, m)), 412)
	q.output = object{"previewId": key, "resourceId": resource}
	q.recordWorkflow("agent.changed", object{"previewId": key}, "")
}

func (q *request) affectedDispatchCards(m object, nodes []string) ([]string, []string) {
	rows := collect[object](q, `SELECT jsonb_build_object('ticket',i.ticket_id,'item',i.id,'node',v.node_id,'native',s.kind='native')
 FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id JOIN workflow_versions w ON w.id=i.workflow_version_id
 JOIN tickets t ON t.id=i.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 WHERE i.state<>'completed' AND i.processor='ai' AND CASE
 WHEN $2::text IS NOT NULL THEN w.dispatch->v.node_id->'skillVersionIds' ? $2
 WHEN $3::text IS NOT NULL THEN w.dispatch->v.node_id->'roles' ? $3
 WHEN $4::boolean THEN v.node_id=ANY($1::text[])
 ELSE w.dispatch ? v.node_id END ORDER BY i.ticket_id,i.id`, nodes, m["skillVersionId"], dispatchMap(m, "role")["key"], m["action"] == "bind_stage")
	external := []string{}
	for _, r := range rows {
		if r["native"] != true {
			external = append(external, r["ticket"].(string))
		}
	}
	authorized := map[string]*externalTicket{}
	if len(external) > 0 {
		for _, e := range q.lookupExternals(collect[object](q, externalRows+" AND t.id=ANY($2::uuid[]) ORDER BY t.id", q.actor, external)) {
			authorized[e.tid] = e
		}
	}
	items := []string{}
	var parent itemTicket
	for _, r := range rows {
		tid := r["ticket"].(string)
		if parent.id != tid {
			q.external = authorized[tid]
			if r["native"] == true {
				if _, ok := q.ticketAccess(tid); !ok {
					continue
				}
				q.nativeBinding()
			} else if q.external == nil {
				continue
			} else {
				q.binding = q.external.binding.ID
			}
			parent = q.loadItemTicket(tid)
		}
		item := r["item"].(string)
		if q.visibleCard(parent, item) == nil {
			continue
		}
		items = append(items, item)
		node := r["node"].(string)
		if !slices.Contains(nodes, node) {
			nodes = append(nodes, node)
		}
	}
	return items, nodes
}
