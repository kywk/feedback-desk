package api

import (
	"slices"

	"airedale/internal/flow"
)

func (q *request) eligibleStage(n flow.Node) bool {
	ok, err := flow.Eligible(q.ctx, q.tx, q.org, q.ws, n)
	check(err)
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
		edges := t.flow.Select(from, event, x)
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
