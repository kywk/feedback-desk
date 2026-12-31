package api

import (
	"slices"

	"airedale/internal/flow"
)

func requiresApproval(n flow.Node) bool {
	return n.Human() && (*n.Processor.ApprovalRequired || slices.ContainsFunc(n.Outputs, func(o flow.Output) bool { return o.Required && o.Verification == "human_review" }))
}

func (q *request) eligibleStage(n flow.Node) bool {
	var key string
	if q.board != nil && (len(n.RuleVersionIDs) > 0 || len(n.Processor.SkillVersionIDs) > 0) {
		key = hash(n)
		if ok, known := q.board.eligible[key]; known {
			return ok
		}
	}
	ok, err := flow.Eligible(q.ctx, q.tx, q.org, q.ws, n)
	check(err)
	if key != "" {
		q.board.eligible[key] = ok
	}
	return ok
}

func (q *request) destination(t itemTicket, n flow.Node) flow.Node {
	if n.Kind != "stage" {
		return n
	}
	if n.Processor.Type == "ai" {
		enabled, err := flow.AIEnabled(q.ctx, q.tx, q.org, q.ws, t.ref)
		check(err)
		if !enabled {
			n = t.flow.Node(n.Processor.ManualNodeID)
			if !n.Human() {
				return flow.Node{}
			}
		}
	}
	if !q.eligibleStage(n) {
		return flow.Node{}
	}
	return n
}

// Return the immediate edge target. Pure controls are traversed by the
// server and never become visits or client-selectable branch outcomes.
func (q *request) steps(t itemTicket, item string, v, history object, x flow.Facts) []object {
	from := v["current"].(object)["visit"].(object)["nodeId"].(string)
	steps := []object{}
	for _, event := range []string{"complete", "return", "skip", "help", "resume"} {
		if requiresApproval(t.flow.Node(from)) && !x.Approved && event != "return" {
			continue
		}
		// Only a verified ballot can select an approval edge. The card
		// contract exposes completion, never a client-supplied approval.
		trigger := event
		if event == "complete" && x.Approved && slices.ContainsFunc(t.flow.Edges, func(e flow.Edge) bool { return e.From == from && e.Event == "approve" }) {
			trigger = "approve"
		}
		edges := t.flow.Select(from, trigger, x)
		if len(edges) != 1 {
			continue
		}
		e := edges[0]
		key := e.To
		if event == "return" {
			key = q.returnTarget(t, item, e, history, x, false)
		}
		n := q.destination(t, t.flow.Resolve(key, x))
		switch n.Kind {
		case "stage":
		case "fork":
			branches := t.flow.Select(n.NodeID, "complete", x)
			if len(branches) == 0 || slices.ContainsFunc(branches, func(b flow.Edge) bool { return q.destination(t, t.flow.Resolve(b.To, x)).Kind != "stage" }) {
				continue
			}
		case "join_all", "join_any":
			g := currentGroup(history, n.NodeID, t.version["round"])
			if g == nil || !x.Submitted || !slices.Contains(stringList(g["memberIds"]), item) || slices.Contains(stringList(g["completedIds"]), item) {
				continue
			}
		case "end":
			if !x.Submitted {
				continue
			}
		default:
			continue
		}
		steps = append(steps, object{"event": event, "targetNodeId": key})
	}
	return steps
}
