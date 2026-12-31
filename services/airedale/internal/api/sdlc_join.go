package api

import (
	"slices"
	"strings"

	"airedale/internal/flow"
	"airedale/internal/intake"
)

// The ticket row is locked before any member. Membership is fixed at fork
// time. Progress is replicated in each member's history in that transaction.
func (q *request) moveStage(t itemTicket, item string, node flow.Node) {
	state, reason, processor := "waiting_human", "等待人工處理", node.Processor.Type
	switch {
	case node.Kind == "end":
		state, reason, processor = "completed", "", ""
	case node.Kind == "stage" && processor == "ai":
		state, reason = "waiting_agent", "等待代理處理"
	default:
		require(node.Human(), 409)
	}
	visit := id()
	q.exec(`UPDATE work_items SET current_visit_id=$2,control_version=control_version+1,state=$3,waiting_reason=nullif($4,''),
 processor=coalesce(nullif($5,''),processor) WHERE id=$1`, item, visit, state, reason, processor)
	q.enterItem(t, item, visit, node.NodeID)
}

func (q *request) forkItems(t itemTicket, item string, fork flow.Node, x flow.Facts) {
	join := t.flow.Node(fork.JoinNodeID)
	require(join.Kind == "join_all" || join.Kind == "join_any", 409)
	edges := t.flow.Select(fork.NodeID, "complete", x)
	require(len(edges) > 0, 409)
	members := []string{item}
	nodes := make([]flow.Node, len(edges))
	for i, e := range edges {
		nodes[i] = q.destination(t, t.flow.Resolve(e.To, x))
		require(nodes[i].Kind == "stage", 409)
		if i > 0 {
			members = append(members, id())
		}
	}
	group := object{"groupId": id(), "round": t.version["round"], "joinNodeId": join.NodeID, "mode": strings.TrimPrefix(join.Kind, "join_"), "memberIds": members, "completedIds": []string{}, "joined": false}
	parent := q.itemHistory(item)
	for i, member := range members {
		n := nodes[i]
		if i == 0 {
			q.moveStage(t, item, n)
			parent["joins"] = append(asList(parent["joins"]), group)
			q.saveDetail(item, parent)
			continue
		}
		visit := id()
		ancestors := append(asList(parent["_ancestors"]), item)
		q.exec(`INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,
 display_key,title,priority,processor,state,waiting_reason,manual_detail)
 SELECT organization_id,workspace_id,$2,ticket_id,workflow_version_id,$3,$4,left($5,300),priority,$6,
 CASE WHEN $6='ai' THEN 'waiting_agent' ELSE 'waiting_human' END,
 CASE WHEN $6='ai' THEN '等待代理處理' ELSE '等待人工處理' END,
 jsonb_build_object('results','[]'::jsonb,'runs','[]'::jsonb,'decisions','[]'::jsonb,'joins',jsonb_build_array($7::jsonb),'_ancestors',$8::jsonb)
 FROM work_items WHERE id=$1`, item, member, visit, t.key+"-"+member, n.Name, n.Processor.Type, group, ancestors)
		entered := q.enterItem(t, member, visit, n.NodeID)
		check(intake.RecordItem(q.ctx, q.tx, q.org, q.ws, q.receipt, member, t.version, visit, n.NodeID, entered))
		q.exec(`INSERT INTO item_repositories SELECT organization_id,workspace_id,$2,repository_id FROM item_repositories WHERE work_item_id=$1`, item, member)
	}
	// A sibling providing an explicitly named input is a prerequisite.
	for i, n := range nodes {
		for j, other := range nodes {
			if i == j || !slices.ContainsFunc(other.Outputs, func(o flow.Output) bool { return slices.Contains(n.Inputs, o.Key) && !x.Artifacts[o.Key] }) {
				continue
			}
			q.exec(`INSERT INTO item_dependencies(organization_id,workspace_id,ticket_id,work_item_id,depends_on_id) VALUES($1,$2,$3,$4,$5)`, q.org, q.ws, t.id, members[i], members[j])
			q.exec("UPDATE work_items SET state='waiting_dependency',waiting_reason='等待前置項目完成' WHERE id=$1", members[i])
		}
	}
}

func currentGroup(history object, join string, round any) object {
	for _, raw := range slices.Backward(asList(history["joins"])) {
		g := raw.(object)
		if g["joinNodeId"] == join && g["round"] == round {
			return g
		}
	}
	return nil
}
func stringList(v any) []string {
	ids := []string{}
	for _, raw := range asList(v) {
		ids = append(ids, raw.(string))
	}
	return ids
}

func (q *request) joinItems(t itemTicket, item string, join flow.Node, x flow.Facts) {
	history := q.itemHistory(item)
	g := currentGroup(history, join.NodeID, t.version["round"])
	require(g != nil, 409)
	members, done := stringList(g["memberIds"]), stringList(g["completedIds"])
	require(slices.Contains(members, item) && !slices.Contains(done, item), 409)
	done = append(done, item)
	advance := g["joined"] != true && (join.Kind == "join_any" || len(done) == len(members))
	g["completedIds"], g["joined"] = done, advance || g["joined"] == true
	for _, member := range members {
		var peer, visit object
		var complete bool
		check(q.row(`SELECT i.manual_detail,jsonb_build_object('inputRevision',i.input_revision,'visit',jsonb_build_object('visitId',v.id,'nodeId',v.node_id)),
 i.state='completed' AND NOT i.write_blocked FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id
 WHERE i.ticket_id=$1 AND i.id=$2 AND i.workflow_version_id=$3 FOR UPDATE OF i`, t.id, member, t.version["workflowVersionId"]).Scan(&peer, &visit, &complete))
		if advance && member != item && slices.Contains(done, member) {
			// Recheck every prior arrival. Retained evidence or a pinned
			// resource can be withdrawn while other members are working.
			stage := t.flow.Node(visit["visit"].(object)["nodeId"].(string))
			require(complete && q.eligibleStage(stage), 409)
			view := object{"current": visit}
			projected := q.itemHistory(member)
			q.projectHistory(t, view, projected)
			valid := false
			for _, raw := range projected["results"].([]any) {
				r := raw.(object)
				if r["valid"] != true || hash(r["ticket"]) != hash(t.version) || r["current"].(object)["visit"].(object)["visitId"] != visit["visit"].(object)["visitId"] {
					continue
				}
				valid = true
				approved := q.released(t, r)
				for _, o := range stage.Outputs {
					if o.Present(r["result"].(object), approved) {
						x.Artifacts[o.Key] = true
					} else if o.Required {
						valid = false
					}
				}
				if stage.Human() && *stage.Processor.ApprovalRequired && !approved {
					valid = false
				}
			}
			require(valid, 409)
		}
		q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", member))
		var other object
		for _, raw := range asList(peer["joins"]) {
			if raw.(object)["groupId"] == g["groupId"] {
				other = raw.(object)
				break
			}
		}
		require(other != nil && other["round"] == t.version["round"] && hash(other["memberIds"]) == hash(members), 409)
		other["completedIds"], other["joined"] = done, g["joined"]
		if advance && !slices.Contains(done, member) {
			peer["_optional"] = true
			if join.Remaining == "stop" {
				peer["_stopAfterJoin"] = true
				q.retireDecision(member)
				q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", member)
				busy := q.controlItemTasks(member, false)
				q.exec(`UPDATE work_items SET control_version=control_version+1,write_blocked=true,
 state=CASE WHEN $2 THEN 'stopping' ELSE 'failed' END,
 waiting_reason=CASE WHEN $2 THEN '等待停止與釋放證據' ELSE '其他分支已匯合' END WHERE id=$1`, member, busy)
				q.fenceDependants(member)
			}
		}
		if advance && member == item {
			ancestors := stringList(peer["_ancestors"])
			for _, key := range done {
				if key != item && !slices.Contains(ancestors, key) {
					ancestors = append(ancestors, key)
				}
			}
			peer["_ancestors"] = ancestors
		}
		q.saveDetail(member, peer)
	}
	if !advance {
		q.exec("UPDATE work_items SET state='completed',waiting_reason=NULL,control_version=control_version+1 WHERE id=$1", item)
		return
	}
	edges := t.flow.Select(join.NodeID, "complete", x)
	require(len(edges) == 1, 409)
	q.advance(t, item, t.flow.Resolve(edges[0].To, x), x)
}

func (q *request) advance(t itemTicket, item string, node flow.Node, x flow.Facts) {
	switch node.Kind {
	case "fork":
		q.forkItems(t, item, node, x)
	case "join_any", "join_all":
		q.joinItems(t, item, node, x)
	default:
		q.moveStage(t, item, q.destination(t, node))
	}
}
