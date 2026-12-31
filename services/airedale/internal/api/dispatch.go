package api

import (
	"context"
	"slices"
	"sort"
	"strings"

	agentdiscovery "airedale/internal/discovery"
)

func registerDispatch(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/runs", "listRuns", listRuns)
	add("GET /api/v1/workspaces/{workspaceId}/runs/{id}", "readRun", readRun)
	add("POST /api/v1/workspaces/{workspaceId}/runs/{id}/events", "reportRunEvent", writeRun)
	add("POST /api/v1/workspaces/{workspaceId}/runs/{id}/actions", "controlRun", writeRun)
	add("GET /api/v1/workspaces/{workspaceId}/agent-resources", "readAgentResources", readAgentResources)
	add("POST /api/v1/workspaces/{workspaceId}/agent-resources/preview", "previewAgentChange", previewAgentChange)
	add("POST /api/v1/workspaces/{workspaceId}/agent-resources/apply", "applyAgentChange", applyAgentChange)
	add("POST /api/v1/workspaces/{workspaceId}/agent-resources/trials", "trialAgentBinding", trialAgentBinding)
	add("GET /api/v1/workspaces/{workspaceId}/skills", "listSkills", listSkills)
	add("POST /api/v1/workspaces/{workspaceId}/skills", "createSkillVersion", createSkillVersion)
	add("GET /api/v1/workspaces/{workspaceId}/work-items/{id}/claim", "readAgentClaim", readAgentClaim)
	add("POST /api/v1/workspaces/{workspaceId}/work-items/{id}/claim", "claimWorkItem", claimWorkItem)
	add("POST /api/v1/workspaces/{workspaceId}/work-items/{id}/claim/acceptance", "confirmAgentAcceptance", confirmAgentAcceptance)
}

type dispatchCatalog struct {
	draft, settings, policy, usage object
	sources, skills, nodes         map[string]object
}

func dispatchMap(m object, k string) object { v, _ := m[k].(object); return v }
func amount(m object, k string) int64 {
	switch v := m[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case int:
		return int64(v)
	}
	return 0
}
func dispatchValues(m object) []object {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	a := []object{}
	for _, k := range keys {
		a = append(a, m[k].(object))
	}
	return a
}
func (q *request) dispatchAccess() {
	q.authenticate()
	q.enter()
	q.actor = q.member
	require(q.admin() || q.editor(), 403)
}

func (q *request) dispatchCatalogView() *dispatchCatalog {
	c := &dispatchCatalog{draft: q.workflowDraft(), sources: map[string]object{}, skills: map[string]object{}}
	c.nodes = workflowStages(dispatchMap(c.draft, "definition"))
	c.settings = q.one(`SELECT coalesce((SELECT settings FROM dispatch_settings),
 '{"roles":{},"bindings":{},"stages":{},"policy":{"strategy":"default","workspaceConcurrency":4,"workspaceTokens":100000,"workspaceCostMicros":1000000,"itemSeconds":3600,"itemCostMicros":100000}}'::jsonb)`)
	c.policy = dispatchMap(c.settings, "policy")
	c.usage = q.one(`SELECT jsonb_build_object('organizationConcurrency',coalesce(b.concurrency,8),'organizationCostMicros',coalesce(b.budget,10000000),
 'reserved',coalesce(b.reserved,0),'spent',coalesce(b.spent,0),'workspace',u.n,'tokens',u.tokens,'cost',u.cost,
 'revision',coalesce((SELECT revision FROM dispatch_settings),0)) FROM
 (SELECT count(*) n,coalesce(sum(tokens),0) tokens,coalesce(sum(cost),0) cost FROM dispatch_runs WHERE released_at IS NULL) u
 LEFT JOIN dispatch_budget b ON true`)
	claim := deliveryOperation(q.op) || q.op == "readAgentClaim" || q.op == "claimWorkItem" || q.op == "confirmAgentAcceptance" || runOperation(q.op) || q.op == "readOperation"
	c.loadBindings(q, claim)
	return c
}

func (c *dispatchCatalog) loadBindings(q *request, claim bool) {
	for _, s := range collect[object](q, `SELECT jsonb_build_object('id',s.id,'revision',s.revision,'enabled',s.enabled,
 'key',jsonb_build_object('connectionId',s.id,'bindingVersion',s.binding_version),'adapter',adapter,
 'definition',definition,'instance',instance,'permissions',permissions,
 'ownerActive',EXISTS(SELECT FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
 JOIN users u ON u.id=o.user_id JOIN member_roles r ON r.member_id=w.id
 WHERE u.id::text=s.definition->>'ownerId' AND u.disabled_at IS NULL AND o.state='active' AND w.state='active' AND r.role='developer'),
 'reserved',coalesce(held.n,0))
 FROM dispatch_sources s LEFT JOIN (
 SELECT instance_id::text AS instance_id,count(*) n FROM dispatch_runs WHERE released_at IS NULL GROUP BY instance_id
 ) held ON held.instance_id=s.instance->>'instanceId'
 ORDER BY s.id FOR SHARE OF s`) {
		d := dispatchMap(s, "definition")
		if d["scope"] == "personal" && d["ownerId"] != q.user && (!q.admin() || claim) {
			continue
		}
		if !q.admin() && !claim && d["scope"] != "personal" {
			continue
		}
		if claim && (s["enabled"] != true || dispatchMap(s, "permissions")["dispatch"] != true) {
			continue
		}
		key := s["id"].(string)
		b := dispatchMap(dispatchMap(c.settings, "bindings"), key)
		i := dispatchMap(s, "instance")
		i["reserved"], i["key"], i["definitionId"] = s["reserved"], s["key"], d["definitionId"]
		if b != nil && hash(b["key"]) == hash(s["key"]) && b["definitionId"] == d["definitionId"] {
			s["bound"] = true
			s["sourceCapacity"] = i["capacity"]
			i["capacity"] = min(amount(i, "capacity"), amount(b, "capacity"))
			i["priority"] = b["priority"]
			if d["scope"] == "personal" {
				if !covers(d["roles"], b["roles"]) || d["approval"] == "revoked" {
					i["status"] = "revoked"
				}
				d["name"], d["roles"], d["approval"] = b["name"], b["roles"], b["approval"]
			}
		}
		if s["enabled"] != true || d["scope"] == "personal" && s["ownerActive"] != true {
			i["status"] = "revoked"
		}
		c.sources[key] = s
	}
	for _, v := range collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('skillVersionId',s.id,'draft',draft,'review',review,
 'enabled',enabled AND EXISTS(SELECT FROM workflow_resource_versions r WHERE r.id=s.id AND r.kind='skill' AND r.state='active'),
 'reviewEvidenceId',evidence_id,'workflowVersionIds',ARRAY(SELECT v.id FROM workflow_versions v WHERE $1 AND EXISTS
 (SELECT FROM jsonb_array_elements(v.definition->'nodes') n WHERE n#>'{processor,skillVersionIds}' ? s.id::text) ORDER BY v.id)))
 FROM dispatch_skills s ORDER BY s.id FOR SHARE OF s`, !claim) {
		c.skills[v["skillVersionId"].(string)] = v
	}
}

func (c *dispatchCatalog) stages() object {
	out := object{}
	for k, n := range c.nodes {
		p := workflowProcessor(n)
		if p["type"] != "ai" {
			continue
		}
		s := dispatchMap(dispatchMap(c.settings, "stages"), k)
		if s == nil {
			s = object{"nodeId": k, "mode": "manual", "autoReassign": false, "timeoutSeconds": 300, "maxRetries": 0, "delegation": "L0", "maxDepth": 0}
		}
		s["roles"], s["skillVersionIds"] = p["roles"], p["skillVersionIds"]
		out[k] = s
	}
	return out
}

func syntheticProbe(online bool) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) { return online, ctx.Err() }
}
func (c *dispatchCatalog) discover(q *request, stage object) {
	for key, s := range c.sources {
		i, d := dispatchMap(s, "instance"), dispatchMap(s, "definition")
		if s["enabled"] != true || i["status"] == "revoked" {
			continue
		}
		if stage != nil && (s["bound"] != true || d["approval"] != "approved" || !covers(d["roles"], stage["roles"])) {
			continue
		}
		k := agentdiscovery.Key{Workspace: q.ws, Connection: key, Version: amount(dispatchMap(s, "key"), "bindingVersion"), Scope: hash(s["revision"], i["instanceId"], i["definitionId"], i["status"], i["installedSkillVersionIds"], i["capabilities"], i["tools"], s["adapter"])}
		st, err := agentdiscovery.Default.Resolve(q.ctx, k, syntheticProbe(i["status"] == "online"))
		check(err)
		a := object{"key": s["key"], "adapter": s["adapter"], "state": st.State}
		if !st.LastSuccess.IsZero() {
			a["lastSuccessAt"] = st.LastSuccess
			a["validUntil"] = st.ValidUntil
		}
		s["catalog"], s["ready"] = a, st.Ready
	}
}

func covers(have, need any) bool {
	a := stringList(have)
	for _, k := range stringList(need) {
		if !slices.Contains(a, k) {
			return false
		}
	}
	return true
}
func (c *dispatchCatalog) resources(q *request) object {
	roles, defs, instances, catalogs := []object{}, object{}, []object{}, []object{}
	stages := []object{}
	results := []object{}
	if q.admin() {
		roles = dispatchValues(dispatchMap(c.settings, "roles"))
		stages = dispatchValues(c.stages())
	}
	for _, s := range dispatchValuesOf(c.sources) {
		d := dispatchMap(s, "definition")
		defs[d["definitionId"].(string)] = d
		if s["bound"] == true {
			instances = append(instances, dispatchMap(s, "instance"))
		}
		if a := dispatchMap(s, "catalog"); a != nil {
			catalogs = append(catalogs, a)
		}
	}
	for _, stage := range stages {
		results = append(results, c.candidates(stage, nil)...)
	}
	policy := object{}
	for k, v := range c.policy {
		policy[k] = v
	}
	for _, k := range []string{"organizationConcurrency", "organizationCostMicros"} {
		policy[k] = c.usage[k]
	}
	return object{"synthetic": true, "roles": roles, "definitions": dispatchValues(defs), "instances": instances, "catalogs": catalogs,
		"stages": stages, "eligibility": results, "draftRevision": c.draft["draftRevision"], "policy": policy}
}
func dispatchValuesOf(m map[string]object) []object {
	o := object{}
	for k, v := range m {
		o[k] = v
	}
	return dispatchValues(o)
}
func (q *request) resourceCatalog() *dispatchCatalog {
	q.dispatchAccess()
	c := q.dispatchCatalogView()
	c.discover(q, nil)
	q.output = c.resources(q)
	q.tag(q.actor, q.roles, c.draft, c.settings, c.sources, c.skills, c.usage)
	return c
}
func readAgentResources(q *request) { q.resourceCatalog() }
func (q *request) dispatchReplay(target string) bool {
	require(q.match != "", 428)
	if q.replay(target) {
		return true
	}
	q.precondition()
	return false
}
func trialAgentBinding(q *request) {
	c := q.resourceCatalog()
	require(q.admin(), 403)
	m := q.input
	workflowFields(m, "synthetic nodeId instanceId sampleId", "")
	require(m["synthetic"] == true, 400)
	workflowEnum(m, "sampleId", "synthetic_basic synthetic_deep")
	node, instance := workflowKey(m, "nodeId"), sdlcID(m, "instanceId")
	if q.dispatchReplay(instance) {
		return
	}
	stage := dispatchMap(c.stages(), node)
	require(stage != nil, 404)
	usage := object{"limits": c.nodes[node]["limits"]}
	if m["sampleId"] == "synthetic_deep" {
		usage["depthBlocked"] = amount(stage, "maxDepth") < 2
		usage["proposal"] = stage["delegation"] == "L1"
	}
	for _, v := range c.candidates(stage, usage) {
		if v["instanceId"] == instance {
			q.output = object{"synthetic": true, "eligibility": v, "controlModelCalls": 0}
			q.recordWorkflow("agent.trialed", object{"instanceId": instance, "nodeId": node}, "")
			return
		}
	}
	require(false, 404)
}

func dispatchStrings(m object, k string, keys bool) {
	a := workflowStrings(m[k], false)
	require(!keys || len(a) > 0, 400)
	for _, s := range a {
		require(strings.TrimSpace(s) != "" && (!keys || sdlcNode.MatchString(s)), 400)
	}
}

func (q *request) hasDispatchStage(node string) bool {
	var exists bool
	check(q.row("SELECT EXISTS(SELECT FROM dispatch_settings WHERE settings->'stages' ? $1)", node).Scan(&exists))
	return exists
}
func (q *request) dispatchAvailable(node string, p object) bool {
	tag := q.etag
	c := q.dispatchCatalogView()
	q.etag = tag
	stage := dispatchMap(dispatchMap(c.settings, "stages"), node)
	if stage == nil || hash(stage["roles"], stage["skillVersionIds"]) != hash(p["roles"], p["skillVersionIds"]) {
		return false
	}
	c.discover(q, stage)
	for _, v := range c.candidates(stage, nil) {
		if v["eligible"] == true || slices.Equal(v["reasons"].([]string), []string{"capacity"}) {
			return true
		}
	}
	return false
}

func (c *dispatchCatalog) byInstance(id any) object {
	for _, src := range c.sources {
		if dispatchMap(src, "instance")["instanceId"] == id {
			return src
		}
	}
	return nil
}
