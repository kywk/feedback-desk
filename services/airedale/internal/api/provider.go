package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"airedale/internal/gateway"
	agentprovider "airedale/internal/provider"
)

func registerProvider(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/agent-providers", "registerAgentProvider", agentProvider)
	add("GET /api/v1/workspaces/{workspaceId}/agent-providers/{providerId}", "readAgentProvider", agentProvider)
	add("POST /api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/binding", "setAgentBinding", agentProvider)
	add("POST /api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/sync", "syncAgentCatalog", agentProvider)
	add("GET /api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/catalog", "listAgentCatalog", agentProvider)
	add("POST /api/v1/workspaces/{workspaceId}/agent-trials", "startAgentTrial", agentProvider)
}

func agentProvider(q *request) {
	q.authenticate()
	q.enter()
	require(q.admin(), 403)
	q.actor = q.member
	require(q.op == "listAgentCatalog" || len(q.query) == 0, 400)
	switch q.op {
	case "registerAgentProvider":
		q.registerService()
	case "startAgentTrial":
		q.trial()
	default:
		pid := registryID(q.r.PathValue("providerId"))
		p := q.readProvider(pid)
		switch q.op {
		case "readAgentProvider":
			q.output = p
		case "listAgentCatalog":
			q.catalog(pid, p)
		default:
			q.configureProvider(pid, p)
		}
	}
}

func (q *request) registerService() {
	fields(q.input, "grantId kind protocol", "")
	c := gateway.Connection{OrganizationID: q.org, WorkspaceID: q.ws, GrantID: registryID(q.input["grantId"]), Kind: q.input["kind"].(string), Protocol: q.input["protocol"].(string)}
	choices([]string{c.Protocol}, map[string]string{"managed": "responses chat_completions", "external": "mcp bridge a2a_1.0", "corgi": "a2a_1.0"}[c.Kind])
	live, err := gateway.Resolve(c)
	require(err == nil && live.Approved, 403)
	if q.replay(q.ws) {
		return
	}
	pid := id()
	q.exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol) VALUES($1,$2,$3,$4,$5,$6)`, q.org, q.ws, pid, c.GrantID, c.Kind, c.Protocol)
	q.output = object{"resourceId": pid}
	q.finish(false)
}

func (q *request) readProvider(pid string) object {
	p := q.one(`SELECT jsonb_build_object('providerId',id,'version',row_version,
 'registration',jsonb_build_object('grantId',grant_id,'kind',kind,'protocol',protocol),
 'binding',jsonb_strip_nulls(jsonb_build_object('state',binding_state,'version',row_version,'parentRef',parent_ref,'subprojectRef',subproject_ref)),
 'sync',jsonb_build_object('state',sync_state,'lastSuccessAt',last_success_at))
 FROM providers WHERE id=$1`, pid)
	q.tag(q.session, p)
	return p
}

func bindingInput(m object, kind, old string) (bool, string) {
	enabled, ok := m["enabled"].(bool)
	require(ok, 400)
	parent := old
	for k, v := range m {
		switch k {
		case "enabled":
		case "parentRef":
			parent, ok = v.(string)
			require(ok && strings.TrimSpace(parent) != "", 400)
			require(enabled && kind == "corgi", 422)
		case "confirmParentChange":
			require(v == true && enabled && kind == "corgi", 422)
		default:
			require(false, 400)
		}
	}
	require(old == "" || old == parent || m["confirmParentChange"] == true, 409)
	require(!enabled || kind != "corgi" || parent != "", 422)
	return enabled, parent
}

func (q *request) configureProvider(pid string, p object) {
	b, r := p["binding"].(object), p["registration"].(object)
	parent, _ := b["parentRef"].(string)
	sub, _ := b["subprojectRef"].(string)
	c := gateway.Connection{OrganizationID: q.org, WorkspaceID: q.ws, ProviderID: pid, GrantID: r["grantId"].(string), Kind: r["kind"].(string), Protocol: r["protocol"].(string), ParentRef: parent, SubprojectRef: sub}
	bind := q.op == "setAgentBinding"
	enabled := true
	var version int64
	if bind {
		enabled, c.ParentRef = bindingInput(q.input, c.Kind, parent)
		if c.ParentRef != parent {
			c.SubprojectRef = ""
		}
	} else {
		require(len(q.input) == 1, 400)
		version = registryPositive(q.input["version"])
	}
	if enabled {
		live, err := gateway.Resolve(c)
		require(err == nil && live.Approved, 403)
		c = live
	}
	if q.replay(pid) {
		return
	}
	q.precondition()
	if !bind {
		require(float64(version) == p["version"], 412)
		require(b["state"] == "active", 422)
	}
	if !enabled {
		q.exec(`UPDATE providers SET enabled=false,binding_state='disabled',dispatch_allowed=false WHERE id=$1`, pid)
	} else {
		q.refreshProvider(c, bind)
	}
	updated := q.readProvider(pid)
	q.output = updated["sync"].(object)
	if bind {
		q.output = updated["binding"].(object)
	}
	q.finish(false)
}

func (q *request) refreshProvider(c gateway.Connection, bind bool) {
	client := gateway.Client{}
	discover := client.Discover
	if bind {
		discover = client.Bind
	}
	ctx, cancel := context.WithTimeout(q.ctx, 10*time.Second)
	defer cancel()
	cat, err := discover(ctx, c)
	if err != nil || !agentprovider.ValidCatalog(c, cat) {
		// Preserve the last complete snapshot for inspection, never for routing.
		q.exec(`UPDATE providers SET dispatch_allowed=false,
 sync_state=CASE WHEN last_success_at IS NULL THEN 'failed' ELSE 'stale' END,
 enabled=enabled AND NOT $2,binding_state=CASE WHEN $2 THEN 'reconciling' ELSE binding_state END WHERE id=$1`, c.ProviderID, bind)
		return
	}
	if cat.Targets == nil {
		cat.Targets = []gateway.Target{}
	}
	for i := range cat.Targets {
		t := &cat.Targets[i]
		if t.Capabilities == nil {
			t.Capabilities = []string{}
		}
		if t.Roles == nil {
			t.Roles = []string{}
		}
	}
	// A reused alias on another grant revision, project or card must not
	// inherit a prior definition. Keep the original cutoff on an unchanged sync.
	q.exec(`UPDATE providers SET enabled=true,binding_state='active',parent_ref=nullif($2,''),subproject_ref=nullif($3,''),
 sync_state='ready',last_success_at=clock_timestamp(),dispatch_allowed=$5,connection_version=$6,
 catalog=coalesce((SELECT jsonb_agg(n.item || jsonb_build_object('validFrom',
 coalesce(o.item->>'validFrom',clock_timestamp()::text)))
 FROM jsonb_array_elements($4::jsonb) n(item)
 LEFT JOIN jsonb_array_elements(providers.catalog) o(item) ON
 providers.connection_version=$6 AND providers.parent_ref IS NOT DISTINCT FROM nullif($2,'')
 AND providers.subproject_ref IS NOT DISTINCT FROM nullif($3,'')
 AND n.item->>'alias'=o.item->>'alias'
 AND n.item->>'cardDigest' IS NOT DISTINCT FROM o.item->>'cardDigest'
 AND n.item->>'mode'=o.item->>'mode'),'[]'::jsonb)
 WHERE id=$1`, c.ProviderID, c.ParentRef, cat.SubprojectRef, cat.Targets, cat.CanInvoke, c.Version)
}

func (q *request) catalog(pid string, p object) {
	if p["sync"].(object)["lastSuccessAt"] != nil {
		_, err := agentprovider.Lookup(q.ctx, q.tx, pid)
		require(err == nil, 403)
	}
	items := collect[object](q, `SELECT (t.item - 'validFrom') || jsonb_build_object('lastSuccessAt',p.last_success_at,
 'state',CASE WHEN p.sync_state<>'ready' THEN 'stale' WHEN NOT p.enabled OR NOT p.dispatch_allowed THEN 'denied' ELSE t.item->>'state' END,
 'definitions',coalesce((SELECT jsonb_agg(jsonb_build_object('role',d.role,'definitionId',d.id) ORDER BY d.id)
 FROM agent_definitions d WHERE d.provider_id=p.id AND d.target=t.item->>'alias' AND t.item->'roles' ? d.role
 AND d.created_at >= coalesce((t.item->>'validFrom')::timestamptz,'-infinity')
 AND t.item->'capabilities' @> to_jsonb(d.capabilities) AND p.enabled AND p.dispatch_allowed AND p.sync_state='ready'
 AND t.item->>'state'='available' AND t.item->>'mode'<>'disabled'),'[]'::jsonb))
 FROM providers p CROSS JOIN LATERAL jsonb_array_elements(p.catalog) t(item)
 WHERE p.id=$1 ORDER BY t.item->>'alias' COLLATE "C"`, pid)
	cursor := q.query.Get("cursor")
	start := 0
	if cursor != "" {
		for start < len(items) && hash(q.etag, items[start]["alias"]) != cursor {
			start++
		}
		require(start < len(items), 400)
		start++
	}
	end := min(start+q.limit, len(items))
	var next any
	if end < len(items) {
		next = hash(q.etag, items[end-1]["alias"])
	}
	q.output = object{"items": items[start:end], "nextCursor": next}
	q.tag(q.session, q.output)
}

func trialInput(m object) (string, string) {
	require(len(m) == 3 && m["confirmed"] == true, 422)
	sample, _ := m["sampleId"].(string)
	choices([]string{sample}, "synthetic_basic synthetic_deep")
	return registryID(m["definitionId"]), sample
}

func (q *request) trial() {
	def, sample := trialInput(q.input)
	definition := q.one(definitionsSQL+" WHERE id=$1", def)
	v, err := agentprovider.Resolve(q.ctx, q.tx, def)
	require(err == nil && v.Role == "pm" && v.Connection.TrialTokens > 0, 403)
	if q.replay(q.ws) {
		return
	}
	q.tag(q.session, definition)
	q.precondition()
	// Keep the gateway key stable even if the enclosing transaction is lost.
	h := hash(q.org, q.ws, q.actor, q.op, q.key)
	attempt := fmt.Sprintf("%s-%s-7%s-8%s-%s", h[:8], h[8:12], h[13:16], h[17:20], h[20:32])
	ctx, cancel := context.WithTimeout(q.ctx, 15*time.Second)
	defer cancel()
	client := gateway.Client{}
	req := gateway.Request{Connection: v.Connection, AttemptID: attempt, DefinitionID: def, Alias: v.Target.Alias, Role: v.Role, SampleID: sample, MaxTokens: v.Connection.TrialTokens}
	receipt, err := client.Trial(ctx, req)
	// Some gateways acknowledge the send before making the final receipt
	// available. Read that attempt once without resubmitting the sample.
	if receipt.Status == "running" && receipt.ExecutionRef != "" && err == nil {
		req.ExecutionRef = receipt.ExecutionRef
		receipt, err = client.Reconcile(ctx, req)
	}
	mode := "manual"
	switch receipt.Status {
	case "completed", "draft":
		if err == nil {
			mode = v.Target.Mode
			if receipt.Status == "draft" {
				mode = "consultation"
			}
		} else {
			receipt.Status = "unknown"
		}
	case "failed", "running", "unsent", "cancelled":
	default:
		receipt.Status = "unknown"
	}
	q.exec(`INSERT INTO agent_trials(organization_id,workspace_id,attempt_id,definition_id,sample_id,status,tokens)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, q.org, q.ws, attempt, def, sample, receipt.Status, receipt.Tokens)
	q.output = object{"mode": mode, "reason": "synthetic_" + receipt.Status}
	q.finish(false)
}
