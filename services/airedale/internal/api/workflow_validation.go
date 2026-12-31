package api

import (
	"fmt"
	"maps"
	"slices"
)

// Only positive predicates are allowed. Intersect sets on each field while
// exploring OR alternatives. Bound the search and fail closed on exhaustion.
func workflowPossible(budget *int, artifacts map[string]bool, conditions ...any) bool {
	var solve func([]any, map[string][]string) bool
	solve = func(todo []any, domains map[string][]string) bool {
		for len(todo) > 0 {
			*budget--
			if *budget < 0 {
				return false
			}
			raw := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if raw == nil {
				continue
			}
			c := raw.(object)
			switch c["operator"] {
			case "or":
				for _, child := range c["conditions"].([]any) {
					if *budget < 0 {
						return false
					}
					if solve(append(slices.Clone(todo), child), maps.Clone(domains)) {
						return true
					}
				}
				return false
			case "and":
				todo = append(slices.Clone(todo), c["conditions"].([]any)...)
			case "equals", "in":
				field := c["field"].(string)
				values := []any{c["value"]}
				if c["operator"] == "in" {
					values = c["values"].([]any)
				}
				var next []string
				for _, v := range values {
					if domains[field] == nil || slices.Contains(domains[field], v.(string)) {
						next = append(next, v.(string))
					}
				}
				if len(next) == 0 {
					return false
				}
				domains[field] = next
			default:
				if !artifacts[c["artifact"].(string)] {
					return false
				}
			}
		}
		return true
	}
	return solve(conditions, map[string][]string{})
}

type workflowGraph map[string][]string

func (g workflowGraph) reach(start string, stop string) map[string]bool {
	seen := map[string]bool{}
	queue := []string{start}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if seen[n] || n == stop {
			continue
		}
		seen[n] = true
		queue = append(queue, g[n]...)
	}
	return seen
}
func workflowProcessor(n object) object { p, _ := n["processor"].(object); return p }
func workflowStages(d object) map[string]object {
	stages := map[string]object{}
	for _, raw := range d["nodes"].([]any) {
		n := raw.(object)
		if n["kind"] == "stage" {
			stages[n["nodeId"].(string)] = n
		}
	}
	return stages
}
func workflowLimitsOK(l object) bool {
	var last float64
	for _, k := range []string{"warnAfterSeconds", "stallSeconds", "totalSeconds"} {
		if v, ok := l[k].(float64); ok {
			if v <= last {
				return false
			}
			last = v
		}
	}
	return true
}
func workflowEquivalent(n, alt object) bool {
	if workflowProcessor(alt)["type"] != "human" {
		return false
	}
	for _, output := range n["outputs"].([]any) {
		if output.(object)["required"] == true && !slices.ContainsFunc(alt["outputs"].([]any), func(v any) bool { return hash(v) == hash(output) }) {
			return false
		}
	}
	return true
}

// The version registry is the only authority for imported references.
// Lock the matching grants through validation, publication or transfer.
func (q *request) workflowResourceIssue(kind string, refs []any) string {
	if len(refs) == 0 {
		return ""
	}
	ids := make([]string, len(refs))
	for i, v := range refs {
		ids[i] = v.(string)
	}
	active := collect[string](q, `SELECT id FROM workflow_resource_versions
 WHERE organization_id=$1 AND workspace_id=$2 AND kind=$3 AND state='active' AND id=ANY($4::uuid[])
 ORDER BY id FOR SHARE`, q.org, q.ws, kind, ids)
	if len(active) == len(ids) {
		return ""
	}
	if kind == "skill" {
		var revoked bool
		check(q.row(`SELECT EXISTS(SELECT FROM workflow_resource_versions WHERE organization_id=$1 AND workspace_id=$2
 AND kind='skill' AND state='revoked' AND id=ANY($3::uuid[]))`, q.org, q.ws, ids).Scan(&revoked))
		if !revoked {
			return "missing_skill"
		}
	}
	return "revoked_" + kind
}

func (q *request) workflowDiagnostics(d object) []object {
	nodes, edges := d["nodes"].([]any), d["edges"].([]any)
	index := map[string]object{}
	pointers := map[string]string{}
	diagnostics := []object{}
	report := func(code, path, msg string, related ...string) {
		item := object{"code": code, "pointer": path, "message": msg}
		if len(related) > 0 {
			item["relatedPointers"] = related
		}
		diagnostics = append(diagnostics, item)
	}
	entry, _ := d["entryNodeId"].(string)
	forward, backward, all := workflowGraph{}, workflowGraph{}, workflowGraph{}
	joins := map[string]string{}
	var ends []string
	for i, v := range nodes {
		n := v.(object)
		key := n["nodeId"].(string)
		ptr := fmt.Sprintf("/nodes/%d", i)
		if index[key] != nil {
			report("duplicate_node", ptr+"/nodeId", "節點識別重複", pointers[key]+"/nodeId")
			continue
		}
		index[key] = n
		pointers[key] = ptr
		if n["kind"] == "end" {
			ends = append(ends, key)
		}
	}
	if index[entry]["kind"] != "stage" {
		report("entry", "/entryNodeId", "入口須為一個業務階段")
	}
	if len(ends) == 0 {
		report("terminal", "/nodes", "缺少終點")
	}
	if len(index) != len(nodes) {
		return diagnostics
	}
	outgoing := map[string][]int{}
	budget := 100000
	for i, v := range edges {
		e := v.(object)
		from, to := e["from"].(string), e["to"].(string)
		ptr := fmt.Sprintf("/edges/%d", i)
		if index[from] == nil || index[to] == nil {
			report("unknown_node", ptr, "邊引用不存在的節點")
			continue
		}
		if index[from]["kind"] == "end" {
			report("terminal", ptr+"/from", "終點不能再轉出")
		}
		all[from] = append(all[from], to)
		outgoing[from] = append(outgoing[from], i)
		if e["event"] == "return" {
			escalation := e["escalationNodeId"].(string)
			if index[to]["kind"] != "stage" {
				report("unknown_node", ptr+"/to", "退修目標須為業務階段")
			}
			if workflowProcessor(index[escalation])["type"] != "human" {
				report("missing_manual", ptr+"/escalationNodeId", "退修達限必須轉人工")
			}
			all[from] = append(all[from], escalation)
			continue
		}
		forward[from] = append(forward[from], to)
		backward[to] = append(backward[to], from)
	}
	for _, raw := range nodes {
		n := raw.(object)
		key := n["nodeId"].(string)
		ptr := pointers[key]
		p := workflowProcessor(n)
		if n["kind"] == "fork" {
			join := n["joinNodeId"].(string)
			kind := index[join]["kind"]
			if joins[join] != "" || kind != "join_any" && kind != "join_all" || len(forward[key]) < 2 || len(backward[join]) < 2 {
				report("invalid_join", ptr+"/joinNodeId", "分流須配對專屬匯合點及多個分支")
				joins[join] = key
				continue
			}
			joins[join] = key
			seen := map[string]bool{}
			for _, branch := range forward[key] {
				reach := forward.reach(branch, join)
				if seen[branch] || branch == join || !forward.reach(branch, "")[join] || slices.ContainsFunc(ends, func(k string) bool { return reach[k] }) {
					report("invalid_join", ptr, "各分支都須先回到配對的匯合點")
					break
				}
				seen[branch] = true
			}
		}
		if n["kind"] != "stage" {
			continue
		}
		if l, _ := n["limits"].(object); !workflowLimitsOK(l) {
			report("invalid_limits", ptr+"/limits", "警告、停損與總期限須依序遞增")
		}
		outputs := map[any]bool{}
		for j, v := range n["outputs"].([]any) {
			o := v.(object)
			if outputs[o["key"]] || (o["source"] == "evidenceIds") != (o["format"] == "evidence") || o["format"] == "test_report" && o["source"] != "tests" || o["format"] == "diff" && o["source"] != "changes" {
				report("invalid_output", fmt.Sprintf("%s/outputs/%d", ptr, j), "成果鍵重複或格式與來源不符")
			}
			outputs[o["key"]] = true
		}
		if issue := q.workflowResourceIssue("rule", n["ruleVersionIds"].([]any)); issue != "" {
			report(issue, ptr+"/ruleVersionIds", "無法驗證指定的規範版本")
		} else {
			for _, id := range stringList(n["ruleVersionIds"]) {
				r := q.recordBody("rule", id)
				if r == nil {
					continue
				}
				scope := dispatchMap(r, "scope")
				if scope["layer"] == "work_item" || !ruleApplies(scope, key, stringList(p["roles"]), "") || !q.lineage().allowed(sourceRef("rule", id, 1)) {
					report("revoked_rule", ptr+"/ruleVersionIds", "規範來源或適用範圍無效")
				}
			}
		}
		if p["type"] != "ai" {
			if policy, ok := p["decisionPolicy"].(object); ok {
				q.workflowPolicyDiagnostics(policy, ptr+"/processor/decisionPolicy", report)
			}
			continue
		}
		manual, exception := p["manualNodeId"].(string), p["exceptionNodeId"].(string)
		all[key] = append(all[key], manual, exception)
		if !workflowEquivalent(n, index[manual]) {
			report("missing_manual", ptr+"/processor/manualNodeId", "缺少能交付同等成果的人工階段")
		}
		if workflowProcessor(index[exception])["type"] != "human" {
			report("missing_exception", ptr+"/processor/exceptionNodeId", "缺少可用的人工例外出口")
		}
		if issue := q.workflowResourceIssue("skill", p["skillVersionIds"].([]any)); issue != "" {
			report(issue, ptr+"/processor/skillVersionIds", "無法驗證指定的技能版本")
		}
		if q.hasDispatchStage(key) {
			if !q.dispatchAvailable(key, p) {
				report("missing_agent", ptr+"/processor/roles", "缺少符合綁定及技能的代理")
			}
			continue
		}
		for _, role := range p["roles"].([]any) {
			var eligible bool
			check(q.row(`SELECT EXISTS(SELECT FROM agent_definitions d JOIN providers p ON p.id=d.provider_id
 JOIN agent_instances i ON i.definition_id=d.id WHERE d.role=$1 AND i.state='paired'
 AND p.enabled AND p.binding_state='active' AND p.dispatch_allowed FOR SHARE OF d,p,i)`, role).Scan(&eligible))
			if !eligible {
				report("missing_agent", ptr+"/processor/roles", "缺少可用且獲授權的代理")
				break
			}
		}
	}
	// With AI disabled, replace each AI stage at entry, including later
	// stages reached from another manual fallback. A loop in this reduced
	// graph can strand a ticket even when all normal paths terminate.
	human := workflowGraph{}
	for key, n := range index {
		if p := workflowProcessor(n); p["type"] == "ai" {
			human[key] = []string{p["manualNodeId"].(string)}
		} else {
			human[key] = forward[key]
		}
	}
	reachable := all.reach(entry, "")
	terminating := map[string]bool{}
	for _, end := range ends {
		maps.Copy(terminating, backward.reach(end, ""))
	}
	for _, v := range nodes {
		n := v.(object)
		key := n["nodeId"].(string)
		ptr := pointers[key]
		if !reachable[key] {
			report("unreachable", ptr, "從入口無法到達")
		}
		if !terminating[key] {
			report("terminal", ptr, "找不到通往終點的正常路徑")
		}
		if (n["kind"] == "join_all" || n["kind"] == "join_any") && (joins[key] == "" || forward.reach(entry, joins[key])[key]) {
			report("invalid_join", ptr, "匯合點缺少配對分流或有其他入口")
		}
		ancestors := backward.reach(key, "")
		for _, next := range forward[key] {
			if ancestors[next] {
				report("unbounded", ptr, "循環必須使用有界退修邊")
				break
			}
		}
		artifacts := map[string]bool{}
		for upstream := range ancestors {
			if upstream == key {
				continue
			}
			outputs, _ := index[upstream]["outputs"].([]any)
			for _, o := range outputs {
				artifacts[o.(object)["key"].(string)] = true
			}
		}
		inputs, _ := n["inputs"].([]any)
		for j, input := range inputs {
			if input != "ticket" && !artifacts[input.(string)] {
				report("invalid_output", fmt.Sprintf("%s/inputs/%d", ptr, j), "找不到上游成果")
			}
		}
		outputs, _ := n["outputs"].([]any)
		for _, o := range outputs {
			artifacts[o.(object)["key"].(string)] = true
		}
		if !workflowPossible(&budget, artifacts, n["completion"]) {
			report("condition", ptr+"/completion", "完成條件無法滿足")
		}
		groups := map[string][]int{}
		for _, i := range outgoing[key] {
			e := edges[i].(object)
			path := fmt.Sprintf("/edges/%d", i)
			var completion any
			if e["event"] == "complete" {
				completion = n["completion"]
			}
			if !workflowPossible(&budget, artifacts, completion, e["condition"]) {
				report("condition", path+"/condition", "路徑條件無法滿足")
			}
			if e["event"] == "return" && !ancestors[e["to"].(string)] {
				report("unreachable", path+"/to", "退修只能回到已經過的階段")
			}
			if n["kind"] == "fork" {
				continue
			}
			group := hash(e["event"], e["priority"])
			for _, j := range groups[group] {
				if workflowPossible(&budget, artifacts, completion, e["condition"], edges[j].(object)["condition"]) {
					report("conflict", path, "同事件及優先序可能同時命中", fmt.Sprintf("/edges/%d", j))
					break
				}
				if budget < 0 {
					break
				}
			}
			groups[group] = append(groups[group], i)
		}
		if p := workflowProcessor(n); p["type"] == "ai" {
			manual := p["manualNodeId"].(string)
			viaManual := human.reach(manual, "")
			if !slices.ContainsFunc(ends, func(k string) bool { return viaManual[k] }) || viaManual[key] {
				report("missing_manual", ptr+"/processor/manualNodeId", "人工替代無法到達終點")
			}
			if exception := p["exceptionNodeId"].(string); !terminating[exception] || human.reach(exception, "")[key] {
				report("missing_exception", ptr+"/processor/exceptionNodeId", "例外路徑無法到達終點")
			}
			for _, rRaw := range nodes {
				r := rRaw.(object)
				review := r["nodeId"].(string)
				if workflowProcessor(r)["approvalRequired"] != true {
					continue
				}
				bypass := forward.reach(key, review)
				alternate := human.reach(manual, review)
				for _, end := range ends {
					if alternate[end] && !bypass[end] && forward.reach(key, "")[review] {
						report("missing_manual", ptr+"/processor/manualNodeId", "人工替代不得略過審查", pointers[review])
						break
					}
				}
			}
		}
	}
	if budget < 0 {
		report("condition", "/edges", "條件過於複雜，無法確認是否衝突")
	}
	return diagnostics
}
