package api

import (
	"regexp"
	"slices"
	"strings"

	agentprovider "airedale/internal/provider"
)

func registerPairing(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/agents", "listAgentRegistry", agentRegistry)
	add("POST /api/v1/workspaces/{workspaceId}/agents", "defineAgent", agentRegistry)
	add("GET /api/v1/workspaces/{workspaceId}/agents/{id}", "readAgentDefinition", agentRegistry)
	add("POST /api/v1/workspaces/{workspaceId}/agents/{id}/pairings", "issueAgentPairing", agentRegistry)
	add("POST /api/v1/agent-pairings/exchange", "exchangeAgentPairing", exchangeAgentPairing)
	add("GET /api/v1/workspaces/{workspaceId}/agent-instances/{id}", "readAgentInstance", agentRegistry)
	add("DELETE /api/v1/workspaces/{workspaceId}/agent-instances/{id}", "revokeAgentInstance", agentRegistry)
}

const definitionsSQL = `SELECT jsonb_strip_nulls(jsonb_build_object('id',id,'role',role,'providerId',provider_id,
 'targetAlias',target,'instructionRevision',instruction_revision,'capabilities',capabilities)) FROM agent_definitions`
const instancesSQL = `SELECT jsonb_build_object('id',id,'definitionId',definition_id,'instanceName',instance_name,
 'concurrency',concurrency,'state',CASE WHEN state='pending' AND expires_at<=clock_timestamp() THEN 'expired' ELSE state END,
 'version',row_version,'lastSeenAt',last_seen_at) FROM agent_instances`

var instanceName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$")

func registryID(v any) string {
	s, ok := v.(string)
	require(ok && uuid7.MatchString(s) && s == strings.ToLower(s), 400)
	return s
}

func registryPositive(v any) int64 {
	n, ok := v.(int64)
	require(ok && n > 0 && n <= 2147483647, 400)
	return n
}

func validateDefinition(m object) {
	role, _ := m["role"].(string)
	choices([]string{role}, "pm rd reviewer qa")
	registryID(m["providerId"])
	registryPositive(m["instructionRevision"])
	caps, _ := m["capabilities"].([]string)
	allowed := "text image structured read search command test"
	if role == "rd" {
		allowed += " modify commit mr"
	}
	choices(caps, allowed)
	require(slices.Contains(caps, "text") && (role == "pm" || slices.Contains(caps, "read")), 400)
	if alias, present := m["targetAlias"]; present {
		_, ok := alias.(string)
		require(ok && len(m) == 5, 400)
		return
	}
	require(len(m) == 4, 400)
}

func agentRegistry(q *request) {
	q.authenticate()
	q.enter()
	require(q.admin(), 403)
	require(len(q.query) == 0, 400)
	q.actor = q.member
	if q.op == "listAgentRegistry" {
		q.output = object{
			"providers": collect[object](q, `SELECT jsonb_build_object('id',id,'grantId',grant_id,'kind',kind,
 'protocol',protocol,'enabled',enabled) FROM providers ORDER BY id`),
			"definitions": collect[object](q, definitionsSQL+" ORDER BY id"),
			"instances":   collect[object](q, instancesSQL+" ORDER BY id"),
		}
		return
	}
	if q.op == "defineAgent" {
		validateDefinition(q.input)
		if q.replay(q.ws) {
			return
		}
		var enabled bool
		check(q.row("SELECT enabled FROM providers WHERE id=$1 AND ((kind='external' AND protocol IN ('bridge','mcp')) OR $2) FOR SHARE", q.input["providerId"], q.input["targetAlias"] != nil).Scan(&enabled))
		require(enabled, 403)
		def := id()
		q.exec(`INSERT INTO agent_definitions(id,organization_id,workspace_id,role,provider_id,instruction_revision,capabilities,target)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, def, q.org, q.ws, q.input["role"], q.input["providerId"], q.input["instructionRevision"], q.input["capabilities"], q.input["targetAlias"])
		if q.input["targetAlias"] != nil {
			_, err := agentprovider.Resolve(q.ctx, q.tx, def)
			require(err == nil, 422)
		}
		q.output = object{"resourceId": def}
		q.finish(false)
		return
	}
	target := registryID(q.r.PathValue("id"))
	sql := instancesSQL
	if q.op == "readAgentDefinition" || q.op == "issueAgentPairing" {
		sql = definitionsSQL
	}
	q.output = q.one(sql+" WHERE id=$1", target)
	q.tag(q.session, q.output)
	if q.r.Method == "GET" || q.replay(target) {
		return
	}
	q.precondition()
	if q.op == "issueAgentPairing" {
		q.issuePairing(target)
		return
	}
	require(q.output["state"] != "revoked", 409)
	q.exec("UPDATE agent_instances SET state='revoked',code_digest=NULL WHERE id=$1", target)
	q.stopAgentAttempts(target)
	q.output = object{"resourceId": target}
	q.finish(false)
}

func (q *request) issuePairing(def string) {
	name, _ := q.input["instanceName"].(string)
	require(len(q.input) == 2 && instanceName.MatchString(name), 400)
	concurrency := registryPositive(q.input["concurrency"])
	var enabled bool
	check(q.row(`SELECT enabled FROM providers WHERE id=$1 AND kind='external' AND protocol IN ('bridge','mcp') FOR SHARE`, q.output["providerId"]).Scan(&enabled))
	require(enabled, 403)
	instance, code := id(), token()
	q.exec(`INSERT INTO agent_instances(id,organization_id,workspace_id,definition_id,instance_name,concurrency,code_digest,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,clock_timestamp()+interval '10 minutes')`, instance, q.org, q.ws, def, name, concurrency, digest(code))
	// Only the ID may be replayed. Never persist the code in a receipt.
	q.output = object{"resourceId": instance}
	q.finish(false)
	q.output["code"] = code
}
