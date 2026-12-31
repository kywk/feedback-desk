package api

import (
	"slices"
	"time"

	"airedale/internal/flow"
)

// Only the current visit can satisfy completion. Older visits, declared
// dependencies and fork ancestors may supply versioned inputs.
func (q *request) itemFacts(t itemTicket, v, detail object) (flow.Facts, []object, bool) {
	current := v["current"].(object)
	visit := current["visit"].(object)
	stage := t.flow.Node(visit["nodeId"].(string))
	x := flow.Facts{Priority: v["priority"].(string), SourceKind: "builtin", CanSkip: q.admin(), Artifacts: map[string]bool{}}
	if q.external != nil {
		x.SourceKind = q.external.binding.Kind
	}
	decisions := detail["decisions"].([]any)
	if len(decisions) > 0 {
		x.Reason, _ = decisions[len(decisions)-1].(object)["reason"].(string)
	}
	inputs := map[string]object{}
	read := func(history object, same bool) {
		for _, raw := range history["results"].([]any) {
			r := raw.(object)
			if r["valid"] != true || hash(r["ticket"]) != hash(t.version) {
				continue
			}
			origin := r["current"].(object)["visit"].(object)
			here := same && origin["visitId"] == visit["visitId"]
			approved := q.released(t, r)
			if !here && requiresApproval(t.flow.Node(origin["nodeId"].(string))) && !approved {
				continue
			}
			result := r["result"].(object)
			if here {
				x.Submitted = true
				x.Approved = approved
				x.Result, _ = result["summary"].(string)
				for _, o := range stage.Outputs {
					delete(x.Artifacts, o.Key)
				}
			}
			producer := t.flow.Node(origin["nodeId"].(string))
			if !here && !q.eligibleStage(producer) {
				continue
			}
			for _, o := range producer.Outputs {
				if o.Present(result, approved) {
					x.Artifacts[o.Key] = true
					if !here {
						inputs[o.Key] = r["version"].(object)
					}
				}
			}
		}
	}
	deps := slices.Clone(v["dependencies"].(object)["itemIds"].([]string))
	for _, raw := range asList(detail["_ancestors"]) {
		deps = append(deps, raw.(string))
	}
	if q.board != nil {
		slices.Sort(deps)
		for _, id := range slices.Compact(deps) {
			q.board.requireRepositories(q, id)
			row := q.board.items[id]
			require(row.tid == t.id, 404)
			if row.blocked {
				continue
			}
			history := row.history()
			q.projectHistory(t, row.view, history)
			read(history, false)
		}
	} else if len(deps) > 0 {
		q.itemRepositories(collect[string](q, "SELECT DISTINCT repository_id FROM item_repositories WHERE work_item_id=ANY($1::uuid[]) ORDER BY repository_id", deps))
		for _, other := range collect[object](q, `SELECT jsonb_build_object('current',jsonb_build_object('inputRevision',input_revision),'detail',manual_detail)
 FROM work_items WHERE ticket_id=$1 AND id=ANY($2::uuid[]) AND NOT write_blocked ORDER BY id`, t.id, deps) {
			history := other["detail"].(object)
			q.projectHistory(t, other, history)
			read(history, false)
		}
	}
	read(detail, true)
	if !x.Submitted {
		for _, o := range stage.Outputs {
			delete(x.Artifacts, o.Key)
		}
	}
	refs := []object{}
	seen := map[string]bool{}
	for _, key := range stage.Inputs {
		if key == "ticket" {
			continue
		}
		ref := inputs[key]
		if ref == nil {
			return x, nil, false
		}
		if k := hash(ref); !seen[k] {
			refs = append(refs, ref)
			seen[k] = true
		}
	}
	return x, refs, true
}

func asList(v any) []any { xs, _ := v.([]any); return xs }

const invalidVersions = `WITH RECURSIVE invalid(version) AS (
 SELECT value FROM jsonb_array_elements($2::jsonb)
 UNION
 SELECT r->'version' FROM invalid x JOIN work_items i ON i.ticket_id=$1
 CROSS JOIN LATERAL jsonb_array_elements(i.manual_detail->'results') r
 WHERE r->'valid'='true' AND r->'upstreamResults' @> jsonb_build_array(x.version))
`

// Propagate by exact result revision, never by card proximity. Approval
// records remain historical and cannot match a fresh visit or revision.
func (q *request) invalidateReferences(t itemTicket, item string, seeds []object) {
	if len(seeds) == 0 {
		return
	}
	affected := collect[object](q, invalidVersions+` SELECT jsonb_build_object('id',i.id,'versions',jsonb_agg(r->'version')) FROM work_items i
 CROSS JOIN LATERAL jsonb_array_elements(i.manual_detail->'results') r
 JOIN invalid x ON x.version=r->'version'
 WHERE i.ticket_id=$1 AND i.id<>$3 AND r->'valid'='true' GROUP BY i.id ORDER BY i.id`, t.id, seeds, item)
	for _, a := range affected {
		key := a["id"].(string)
		q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", key))
		history := q.itemHistory(key)
		node := ""
		for _, raw := range history["results"].([]any) {
			r := raw.(object)
			if slices.ContainsFunc(a["versions"].([]any), func(v any) bool { return hash(v) == hash(r["version"]) }) {
				r["valid"] = false
				if node == "" {
					node = r["current"].(object)["visit"].(object)["nodeId"].(string)
				}
			}
		}
		q.saveDetail(key, history)
		q.retireDecision(key)
		q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", key)
		if q.controlItemTasks(key, false) {
			q.exec("UPDATE work_items SET state='stopping',waiting_reason='等待停止與釋放證據',write_blocked=true,control_version=control_version+1 WHERE id=$1", key)
		} else {
			q.moveStage(t, key, t.flow.Node(node))
		}
		q.fenceDependants(key)
	}
}

func returnSeeds(detail object, node string) []object {
	seeds := []object{}
	invalid := map[string]bool{}
	for _, raw := range detail["results"].([]any) {
		r := raw.(object)
		if r["valid"] != true {
			continue
		}
		if node == "" || r["current"].(object)["visit"].(object)["nodeId"] == node || slices.ContainsFunc(asList(r["upstreamResults"]), func(v any) bool { return invalid[hash(v)] }) {
			r["valid"] = false
			invalid[hash(r["version"])] = true
			seeds = append(seeds, r["version"].(object))
		}
	}
	return seeds
}

// Use the stored round and charge ledger. A missing settlement consumes
// its reservation. Neither elapsed time nor cost comes from the client.
func (q *request) returnTarget(t itemTicket, item string, e flow.Edge, detail object, x flow.Facts, record bool) string {
	var elapsed, cost int64
	var visited bool
	check(q.row(`SELECT EXISTS(SELECT FROM stage_visits WHERE work_item_id=$1 AND node_id=$2 AND workflow_version_id=$3),
 floor(extract(epoch FROM clock_timestamp()-coalesce($5::text::timestamptz,min(v.entered_at))))::bigint,
 (SELECT coalesce(sum(coalesce(c.cost,c.cost_limit)),0) FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 JOIN agent_charges c ON c.attempt_id=a.id WHERE k.work_item_id=$1 AND k.round=$4 AND c.state<>'released')
 FROM stage_visits v WHERE v.work_item_id=$1 AND v.workflow_version_id=$3`, item, e.To, t.version["workflowVersionId"], t.version["round"], detail["_roundStart"]).Scan(&visited, &elapsed, &cost))
	if !visited || e.MaxVisits <= 0 || e.MaxSeconds <= 0 || !t.flow.Node(e.EscalationNodeID).Human() {
		return ""
	}
	count, repeated := int64(0), 0
	var last string
	for _, raw := range slices.Backward(asList(detail["_returns"])) {
		r := raw.(object)
		if r["round"] != t.version["round"] {
			continue
		}
		count++
		if last == "" {
			last = r["progress"].(string)
		}
		if count == int64(repeated+1) && last == r["progress"] {
			repeated++
		}
	}
	progress := hash(x.Result)
	for _, raw := range slices.Backward(detail["results"].([]any)) {
		r := raw.(object)
		if r["valid"] == true && x.Submitted {
			progress = hash(r["result"])
			break
		}
	}
	limit := t.flow.Node(e.From).Limits.MaxRepeatedErrors
	if limit == 0 {
		limit = 3
	}
	if count >= e.MaxVisits || elapsed >= e.MaxSeconds || cost >= e.MaxCostMicros || repeated+1 >= limit && progress == last || count > 0 && !x.Submitted && progress == last {
		return e.EscalationNodeID
	}
	if record {
		detail["_returns"] = append(asList(detail["_returns"]), object{"round": t.version["round"], "progress": progress, "at": time.Now().UTC()})
	}
	return e.To
}
