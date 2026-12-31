package api

import (
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"
)

func workflowDecisionTarget(raw any) object {
	t := workflowObject(raw)
	switch workflowEnum(t, "type", "person group repository_maintainer role ticket_owner item_owner agent_owner reporter workspace_admin") {
	case "person", "group", "repository_maintainer":
		workflowFields(t, "type id", "")
		sdlcID(t, "id")
	case "role":
		workflowFields(t, "type role", "")
		deliveryText(t, "role")
	default:
		workflowFields(t, "type", "")
	}
	return t
}

func workflowPolicyShape(p object, required bool) {
	workflowFields(p, "kind owner fallbackGroupId calendarId dueMinutes reminderMinutes escalations", "approval")
	kind := workflowEnum(p, "kind", "clarification decision approval review assistance takeover acceptance memory exception")
	workflowDecisionTarget(p["owner"])
	sdlcID(p, "fallbackGroupId")
	sdlcID(p, "calendarId")
	sdlcPositive(p, "dueMinutes")
	minutes := map[int64]bool{}
	for _, raw := range workflowList(p["reminderMinutes"]) {
		n, ok := raw.(int64)
		require(ok && n > 0 && !minutes[n], 400)
		minutes[n] = true
	}
	for _, raw := range workflowList(p["escalations"]) {
		e := workflowObject(raw)
		workflowFields(e, "afterMinutes target", "")
		sdlcPositive(e, "afterMinutes")
		workflowDecisionTarget(e["target"])
	}
	raw, present := p["approval"]
	require(present == required && (kind != "approval" || present), 400)
	if !present {
		return
	}
	a := workflowObject(raw)
	workflowFields(a, "mode targets prohibitSelfApproval independentReview requiredEvidence", "minimum")
	mode := workflowEnum(a, "mode", "single any all quorum sequential")
	_, hasMinimum := a["minimum"]
	require(hasMinimum == (mode == "quorum"), 400)
	if hasMinimum {
		sdlcPositive(a, "minimum")
	}
	for _, key := range []string{"prohibitSelfApproval", "independentReview"} {
		_, ok := a[key].(bool)
		require(ok, 400)
	}
	for _, s := range workflowStrings(a["requiredEvidence"], false) {
		require(utf8.RuneCountInString(s) <= 4000, 400)
	}
	targets := workflowList(a["targets"])
	require(len(targets) > 0, 400)
	seen := map[string]bool{}
	for _, raw := range targets {
		t := workflowDecisionTarget(raw)
		require(mode != "single" || len(targets) == 1 && t["type"] == "person", 400)
		key := hash(t)
		require(!seen[key], 400)
		seen[key] = true
	}
}

// Request numbers are int64. JSONB snapshots decode numbers as float64.
func workflowPolicyNumber(v any) float64 {
	if n, ok := v.(int64); ok {
		return float64(n)
	}
	return v.(float64)
}

func (q *request) workflowPolicyDiagnostics(p object, ptr string, report func(string, string, string, ...string)) {
	people, repos := map[string][]string{}, map[string][]string{}
	reference := func(t object, path string) {
		switch t["type"] {
		case "person":
			id := t["id"].(string)
			people[id] = append(people[id], path+"/id")
		case "repository_maintainer":
			id := t["id"].(string)
			repos[id] = append(repos[id], path+"/id")
		}
	}
	reference(p["owner"].(object), ptr+"/owner")
	var last float64
	for i, raw := range p["escalations"].([]any) {
		e := raw.(object)
		path := fmt.Sprintf("%s/escalations/%d", ptr, i)
		n := workflowPolicyNumber(e["afterMinutes"])
		if n <= last {
			report("invalid_limits", path+"/afterMinutes", "逐級通知時間須嚴格遞增")
		}
		last = n
		reference(e["target"].(object), path+"/target")
	}
	if a, ok := p["approval"].(object); ok {
		targets := a["targets"].([]any)
		if a["mode"] == "quorum" && workflowPolicyNumber(a["minimum"]) > float64(len(targets)) {
			report("conflict", ptr+"/approval/minimum", "核准門檻超過指定對象數")
		}
		for i, raw := range targets {
			t := raw.(object)
			path := fmt.Sprintf("%s/approval/targets/%d", ptr, i)
			if a["mode"] == "sequential" && t["type"] != "person" {
				report("conflict", path, "依序核准須逐一指定不同人員")
			}
			reference(t, path)
		}
	}

	// Only fixed references can be checked before a ticket exists. Assignment
	// never grants access. Runtime resolves contextual targets and fallback.
	checkRefs := func(refs map[string][]string, sql string) {
		if len(refs) == 0 {
			return
		}
		ids := slices.Sorted(maps.Keys(refs))
		for _, id := range collect[string](q, sql, q.org, q.ws, ids) {
			delete(refs, id)
		}
		for _, id := range ids {
			for _, path := range refs[id] {
				report("conflict", path, "指定對象在此工作區無效")
			}
		}
	}
	checkRefs(people, `SELECT u.id FROM workspace_members w
 JOIN organization_members o ON o.id=w.member_id AND o.organization_id=w.organization_id
 JOIN users u ON u.id=o.user_id
 WHERE w.organization_id=$1 AND w.workspace_id=$2 AND u.id=ANY($3::uuid[])
 AND w.state='active' AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL
 ORDER BY u.id FOR SHARE OF w,o,u`)
	checkRefs(repos, `SELECT id FROM repositories WHERE organization_id=$1 AND workspace_id=$2
 AND id=ANY($3::uuid[]) ORDER BY id FOR SHARE`)
}
