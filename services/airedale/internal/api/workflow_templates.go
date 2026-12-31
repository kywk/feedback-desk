package api

// No installation-specific version IDs or grants travel with a template.
func workflowTemplates() object {
	type step struct{ key, name, agent string }
	build := func(steps ...step) object {
		nodes, edges := []any{}, []any{}
		stage := func(key, name string) object {
			return object{"kind": "stage", "nodeId": key, "name": name, "processor": object{"type": "human", "role": "developer", "approvalRequired": false},
				"inputs": []any{"ticket"}, "outputs": []any{}, "ruleVersionIds": []any{}}
		}
		connect := func(from, to string) {
			edges = append(edges, object{"from": from, "to": to, "event": "complete", "priority": int64(0)})
		}
		for i, s := range steps {
			next := "end"
			if i+1 < len(steps) {
				next = steps[i+1].key
			}
			n := stage(s.key, s.name)
			if s.key == "review" {
				n["processor"].(object)["approvalRequired"] = true
			}
			nodes = append(nodes, n)
			connect(s.key, next)
			if s.agent != "" {
				alt := s.key + "_manual"
				n["processor"] = object{"type": "ai", "roles": []any{s.agent}, "skillVersionIds": []any{}, "manualNodeId": alt, "exceptionNodeId": alt}
				nodes = append(nodes, stage(alt, "人工"+s.name))
				connect(alt, next)
			}
		}
		nodes = append(nodes, object{"nodeId": "end", "kind": "end"})
		return object{"entryNodeId": steps[0].key, "nodes": nodes, "edges": edges}
	}
	review := step{"review", "獨立審查", ""}
	test := step{"test", "測試驗證", ""}
	deliver := step{"delivery", "交付確認", ""}
	return object{
		"manual":      build(step{"work", "人工處理", ""}),
		"bugfix":      build(step{"triage", "AI 初判", "pm"}, step{"fix", "修復", "rd"}, review, test),
		"feature":     build(step{"requirements", "需求確認", ""}, step{"design", "設計", ""}, step{"implement", "功能開發", ""}, review, test, deliver),
		"ai_sdlc":     build(step{"interview", "訪談", "pm"}, step{"architecture", "架構規劃", "rd"}, step{"implement", "開發", "rd"}, review, step{"qa", "測試", "qa"}, deliver),
		"code_review": build(step{"scope", "確認審查範圍", ""}, step{"inspect", "程式審查", "reviewer"}, step{"feedback", "確認審查意見", ""}),
		"research":    build(step{"question", "確認研究問題", ""}, step{"research", "蒐集與分析", ""}, step{"conclusion", "整理研究結論", ""}),
		"maintenance": build(step{"scope", "確認維護範圍", ""}, step{"maintenance", "執行維護", ""}, test),
		"blank":       object{"nodes": []any{}, "edges": []any{}},
	}
}
