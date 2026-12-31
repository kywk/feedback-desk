package api

import (
	"cmp"
	"slices"
	"time"
)

// Only the current, effective escalation can designate a person. A reminder
// or an escalation to a pool never assigns an individual.
func escalatedTo(d object, user string) bool {
	level := int(amount(d, "escalationLevel"))
	levels := asList(d["policy"].(object)["escalations"])
	if level < 1 || level > len(levels) || d["escalatedAt"] == nil {
		return false
	}
	target, _ := levels[level-1].(object)["target"].(object)
	return target["type"] == "person" && target["id"] == user
}

// Called only after approvalStatus has verified the original electorate,
// membership revisions, existing ballots and sequence. The threshold and
// independent-review constraints are monotone: test the largest legal set
// with and without this voter, without enumerating subsets.
func requiredVote(a, rule object, user string) bool {
	approved := a["approvedBy"].([]string)
	canFinish := func(exclude string) bool {
		need := a["remaining"].(int)
		independent := a["independentReviewPending"] == true
		for _, id := range a["eligibleIds"].([]string) {
			if id == exclude || slices.Contains(approved, id) || id == a["proposerId"] && rule["prohibitSelfApproval"] == true {
				continue
			}
			need--
			if id != a["proposerId"] {
				independent = false
			}
		}
		return need <= 0 && !independent
	}
	return (a["nextVoterId"] == nil || a["nextVoterId"] == user) && canFinish("") && !canFinish(user)
}

func compareStart(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1
	}
	if b == nil {
		return -1
	}
	x, err := time.Parse(time.RFC3339Nano, a.(string))
	check(err)
	y, err := time.Parse(time.RFC3339Nano, b.(string))
	check(err)
	return x.Compare(y)
}

func (b *boardBatch) addDecision(q *request, v, d, view object) {
	item := v["current"].(object)["workItemId"].(string)
	if !b.ready[item] || view["summary"].(object)["state"] != "pending" || d["taken"] == true {
		return
	}
	actions := view["allowedActions"].([]string)
	kind, since := "direct", d["since"]
	if a, ok := view["approval"].(object); ok {
		if !slices.Contains(actions, "approve") || !requiredVote(a, view["policy"].(object)["approval"].(object), q.user) {
			return
		}
		kind = "required_vote"
	} else {
		if !slices.Contains(actions, "answer") {
			return
		}
		t := b.tickets[b.items[item].tid]
		history := q.itemHistory(item)
		q.projectHistory(t, v, history)
		if _, _, inputs := q.itemFacts(t, v, history); !inputs {
			return
		}
		owner := view["assignee"].(object)
		if owner["type"] != "person" || owner["id"] != q.user {
			if !escalatedTo(d, q.user) {
				return
			}
			kind = "escalated"
			if since == nil || compareStart(since, d["escalatedAt"]) < 0 {
				since = d["escalatedAt"]
			}
		}
	}
	old := b.duties[item]
	count := 1
	if old != nil {
		count += old["decisionCount"].(int)
		c := compareStart(since, old["waitingSince"])
		if c > 0 || c == 0 && d["id"].(string) > old["decisionId"].(string) {
			old["decisionCount"] = count
			return
		}
	}
	b.duties[item] = object{"kind": kind, "waitingSince": since, "target": "decision", "decisionId": d["id"], "decisionCount": count}
}

func (b *boardBatch) responsibility(q *request, node manualStage, card object) object {
	item := card["current"].(object)["workItemId"].(string)
	if !b.ready[item] {
		return nil
	}
	if duty := b.duties[item]; duty != nil {
		return duty
	}
	if !node.Human() || card["assignee"] != q.user || card["processor"] != "human" || !slices.Contains(card["allowedActions"].([]string), "submit") {
		return nil
	}
	kind := "execute"
	if node.Processor.Role == "reviewer" {
		if !q.humanReviewer() {
			return nil
		}
		kind = "review"
	} else if card["state"] == "needs_help" {
		kind = "reply"
	}
	return object{"kind": kind, "waitingSince": b.items[item].since, "target": "work_item", "decisionCount": 0}
}

func compareResponsibility(a, b object) int {
	rank := func(card object) int {
		switch urgency(card["priority"]) {
		case "critical":
			return 0
		case "high":
			return 1
		case "low":
			return 3
		}
		return 2
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), compareStart(a["responsibility"].(object)["waitingSince"], b["responsibility"].(object)["waitingSince"]), cmp.Compare(a["workspaceId"].(string), b["workspaceId"].(string)), cmp.Compare(a["current"].(object)["workItemId"].(string), b["current"].(object)["workItemId"].(string)))
}
