package api

import "regexp"

func registerTemplates(add routes) {
	add("GET /api/v1/organizations/{organizationId}/templates", "listTemplates", templates)
	add("GET /api/v1/organizations/{organizationId}/templates/{templateId}", "readTemplate", templates)
	add("POST /api/v1/workspaces/{workspaceId}/templates", "createTemplate", templates)
}

const templateProjection = `jsonb_build_object('templateId',id,'name',name,'version',version,'defaults',defaults)`

func templates(q *request) {
	q.authenticate()
	if q.op == "createTemplate" {
		q.enter()
		require(q.admin(), 403)
		q.actor = q.member
		fields(q.input, "name defaults", "")
		validateTemplateDefaults(q.input["defaults"].(object))
		if q.replay(q.ws) {
			return
		}
		// enter locks the organization before the workspace, serializing
		// same-name publications even from different workspaces.
		q.output = q.one(`INSERT INTO templates(id,organization_id,name,version,defaults)
 VALUES($1,$2,$3,(SELECT coalesce(max(version),0)+1 FROM templates WHERE organization_id=$2 AND name=$3),$4)
 RETURNING `+templateProjection, id(), q.org, q.input["name"], q.input["defaults"])
		q.finish(false)
		return
	}

	q.orgAdmin()
	if q.op == "readTemplate" {
		q.output = q.one("SELECT "+templateProjection+" FROM templates WHERE organization_id=$1 AND id=$2", q.org, q.r.PathValue("templateId"))
		q.tag(q.output)
		return
	}
	items := collect[object](q, "SELECT "+templateProjection+` FROM templates
 WHERE organization_id=$1 AND id::text>$2 ORDER BY id LIMIT $3`, q.org, q.cursor(), q.limit+1)
	q.page(items, "templateId")
}

// Portable command forms carry no user-supplied arguments, credentials or
// shell expressions. A snapshot grants no permission to run them.
var templateCommand = regexp.MustCompile(`^(make (build|test|lint|check)|go (build|test|vet)( \./\.\.\.)?|(npm|pnpm|yarn) (run )?(build|test|lint|check)|cargo (build|test|check)|pytest|mvn (test|package)|gradle (build|test))$`)

func validateTemplateDefaults(m object) {
	require(len(m) == 10, 400)
	routes, ok := m["routes"].([]object)
	require(ok && len(routes) >= 1 && len(routes) <= 4, 400)
	seen := map[[2]string]bool{}
	for _, r := range routes {
		fields(r, "role mode", "")
		role, mode := r["role"].(string), r["mode"].(string)
		choices([]string{role}, "pm rd reviewer qa")
		choices([]string{mode}, "hosted_llm mcp_bridge external_a2a corgi_a2a")
		key := [2]string{role, mode}
		require(!seen[key], 400)
		seen[key] = true
	}
	confidence, ok := m["minimumConfidence"].(float64)
	require(ok && confidence >= 0 && confidence <= 1, 400)
	for key, allowed := range map[string]string{
		"riskCeiling":  "low medium high",
		"repair":       "disabled proposal isolated",
		"mergeRequest": "disabled draft review",
	} {
		value, ok := m[key].(string)
		require(ok, 400)
		choices([]string{value}, allowed)
	}
	for key, allowed := range map[string]string{
		"analysisTriggers":    "type label command manual",
		"repositorySelection": "module keyword dependency manual",
		"notifications":       "question review failure completion",
	} {
		values, ok := m[key].([]string)
		require(ok, 400)
		if key != "notifications" || len(values) > 0 {
			choices(values, allowed)
		}
	}
	for _, key := range []string{"buildCommands", "testCommands"} {
		commands, ok := m[key].([]string)
		require(ok, 400)
		unique := map[string]bool{}
		for _, command := range commands {
			require(templateCommand.MatchString(command), 422)
			require(!unique[command], 400)
			unique[command] = true
		}
	}
}
