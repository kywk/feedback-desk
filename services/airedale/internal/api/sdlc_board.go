package api

import (
	"slices"
	"strings"
)

// The parent has already authorized the source. Use the same snapshot and
// leave the caller's ticket representation and strong validator untouched.
func (q *request) ticketCards(ticketID string) []object {
	if !q.team() || q.rpcID != nil {
		return []object{}
	}
	if q.external != nil {
		require(q.external.tid == ticketID, 404)
	}
	return q.cardsFor(q.loadItemTicket(ticketID))
}

func (q *request) cardsFor(t itemTicket) []object {
	cards := []object{}
	for _, item := range collect[string](q, "SELECT id FROM work_items WHERE ticket_id=$1 ORDER BY created_at,id", t.id) {
		if card := q.visibleCard(t, item); card != nil {
			cards = append(cards, card)
		}
	}
	return cards
}

// A missing repository grant hides this card and its dependants. Never
// downgrade database or programming errors to an empty board.
func (q *request) visibleCard(t itemTicket, item string) object {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); !ok || statusOf(f.err) != 404 {
				panic(v)
			}
		}
	}()
	return q.projectItem(t, item, false)
}

func (n manualStage) processorName() string {
	if n.Processor.Type == "ai" {
		return strings.Join(n.Processor.Roles, "、")
	}
	return n.Processor.Role
}

func matchesCard(card object, filter, search, processorName string) bool {
	switch filter {
	case "mine":
		if len(card["allowedActions"].([]string)) == 0 {
			return false
		}
	case "exception":
		if len(card["warnings"].([]string)) == 0 && card["state"] != "failed" {
			return false
		}
	}
	for _, value := range []any{card["displayKey"], card["title"], card["processor"], card["assignee"], processorName} {
		if s, ok := value.(string); ok && strings.Contains(strings.ToLower(s), search) {
			return true
		}
	}
	return false
}

type boardColumns struct {
	active  string
	columns []object
	index   map[[2]string]object
}

func (b *boardColumns) column(node manualStage, version string) object {
	key := [2]string{node.NodeID, node.Processor.Type}
	c := b.index[key]
	if c == nil {
		c = object{"nodeId": node.NodeID, "name": node.Name, "processor": node.Processor.Type, "processorName": node.processorName(), "legacy": version != b.active, "versionIds": []string{}, "cards": []object{}, "count": 0}
		b.columns = append(b.columns, c)
		b.index[key] = c
	}
	ids := c["versionIds"].([]string)
	if !slices.Contains(ids, version) {
		c["versionIds"] = append(ids, version)
	}
	return c
}

func (q *request) addBoardTicket(b *boardColumns, tid string) {
	t := q.loadItemTicket(tid)
	version := t.version["workflowVersionId"].(string)
	for _, card := range q.cardsFor(t) {
		current := card["current"].(object)
		node := t.flow.node(current["visit"].(object)["nodeId"].(string))
		// End is a control node. Retain completed work in its last business column.
		if node.Kind == "end" {
			var previous string
			check(q.row(`SELECT node_id FROM stage_visits WHERE work_item_id=$1 AND workflow_version_id=$2 AND id<>$3 ORDER BY entered_at DESC,id DESC LIMIT 1`, current["workItemId"], version, current["visit"].(object)["visitId"]).Scan(&previous))
			node = t.flow.node(previous)
		}
		if node.Kind != "stage" {
			continue
		}
		c := b.column(node, version)
		if !matchesCard(card, q.query.Get("filter"), strings.ToLower(strings.TrimSpace(q.query.Get("search"))), node.processorName()) {
			continue
		}
		cards := append(c["cards"].([]object), card)
		c["cards"], c["count"] = cards, len(cards)
	}
}

func readBoard(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	require(q.team(), 403)
	b := boardColumns{columns: []object{}, index: map[[2]string]object{}}
	var flow manualFlow
	check(q.row(`SELECT v.id,v.definition FROM workflows w JOIN workflow_versions v ON v.id=w.active_version_id FOR SHARE OF w`).Scan(&b.active, &flow))
	for _, n := range flow.Nodes {
		if n.Kind == "stage" {
			b.column(n, b.active)
		}
	}
	for _, tid := range collect[string](q, `SELECT t.id FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id WHERE s.kind='native' ORDER BY t.id`) {
		if _, ok := q.ticketAccess(tid); !ok {
			continue
		}
		if q.binding == "" {
			q.nativeBinding()
		}
		q.addBoardTicket(&b, tid)
	}
	for _, e := range q.lookupExternals(collect[object](q, externalRows+" ORDER BY t.id", q.actor)) {
		q.external, q.binding = e, e.binding.ID
		q.addBoardTicket(&b, e.tid)
	}
	q.output = object{"workspaceId": q.ws, "activeVersionId": b.active, "columns": b.columns}
	q.tag(q.actor, q.output)
}
