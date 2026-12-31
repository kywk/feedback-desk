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
	health  *boardHealth
}

func (b *boardColumns) column(node manualStage, version string) object {
	if b.health != nil && node.Processor.Type == "ai" {
		b.health.nodes[healthKey{version, node.NodeID}] = node
	}
	key := [2]string{node.NodeID, node.Processor.Type}
	c := b.index[key]
	if c == nil {
		c = object{"nodeId": node.NodeID, "name": node.Name, "processor": node.Processor.Type, "processorName": node.ProcessorName(), "legacy": version != b.active, "versionIds": []string{}, "cards": []object{}, "count": 0}
		b.columns = append(b.columns, c)
		b.index[key] = c
	}
	ids := c["versionIds"].([]string)
	if !slices.Contains(ids, version) {
		c["versionIds"] = append(ids, version)
	}
	return c
}

func (q *request) addBoardTicket(b *boardColumns, tid, filter, search string, include bool) {
	t := q.board.tickets[tid]
	version := t.version["workflowVersionId"].(string)
	for _, item := range q.board.ids[tid] {
		card := q.visibleCard(t, item)
		if card == nil {
			continue
		}
		current := card["current"].(object)
		node := t.flow.Node(current["visit"].(object)["nodeId"].(string))
		// End is a control node. Retain completed work in its last business column.
		if node.Kind == "end" {
			previous := q.board.items[item].previous
			node = t.flow.Node(previous)
		}
		if node.Kind != "stage" {
			continue
		}
		c := b.column(node, version)
		if b.health != nil && node.Processor.Type == "ai" && t.writable && card["state"] == "waiting_agent" {
			b.health.waiting[item] = object{"ticket": t.version, "current": current}
		}
		if !matchesCard(card, filter, search, node.ProcessorName()) {
			continue
		}
		if duty := q.board.responsibility(q, node, card); duty != nil {
			if include || filter == "requires_me" {
				card["responsibility"] = duty
			}
		} else if filter == "requires_me" {
			continue
		}
		cards := append(c["cards"].([]object), card)
		c["cards"], c["count"] = cards, len(cards)
	}
}

func (q *request) includes(name string) bool {
	return slices.Contains(strings.Split(q.query.Get("include"), ","), name)
}

func (q *request) strictBoardAccess() bool {
	return q.op == "readOverview" || q.op == "readBoard" && q.canMonitor() && q.includes("health")
}

func readBoard(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	b := q.workspaceBoard(q.query.Get("filter"), q.query.Get("search"), q.includes("responsibility"))
	q.output = object{"workspaceId": q.ws, "activeVersionId": b.active, "columns": b.columns}
	q.tag(q.user, q.actor, q.roles, q.voterStamp([]string{q.user}), q.query, q.output)
}

// The caller must enter and authorize this workspace first. Keep source
// bindings, membership-dependent decisions and board data local to this copy.
// W3 can use workspaceBoard("requires_me", "", true) after establishing
// the tenant scope, then merge the column cards with compareResponsibility.
func (q request) workspaceBoard(filter, search string, include bool) boardColumns {
	require(q.team() && q.kind == "session" && q.member != "" && q.actor == q.member, 403)
	search = strings.ToLower(strings.TrimSpace(search))
	q.external, q.binding = nil, ""
	q.board = q.loadBoardBatch()
	b := boardColumns{columns: []object{}, index: map[[2]string]object{}}
	if q.canMonitor() && (q.includes("alerts") || q.includes("health")) {
		b.health = &boardHealth{nodes: map[healthKey]manualStage{}, waiting: map[string]object{}}
	}
	var flow manualFlow
	check(q.row(`SELECT v.id,v.definition FROM workflows w JOIN workflow_versions v ON v.id=w.active_version_id FOR SHARE OF w`).Scan(&b.active, &flow))
	for _, n := range flow.Nodes {
		if n.Kind == "stage" {
			b.column(n, b.active)
		}
	}
	exceptions := filter == "exception" && b.health != nil
	if exceptions {
		filter = "all"
	}
	for _, tid := range q.board.order {
		q.external, q.binding = q.board.external[tid], q.board.native
		if q.external != nil {
			q.binding = q.external.binding.ID
		}
		q.addBoardTicket(&b, tid, filter, search, include)
	}
	if b.health != nil {
		b.health.project(&q, b.columns, exceptions)
	}
	if filter == "requires_me" {
		for _, column := range b.columns {
			cards := column["cards"].([]object)
			slices.SortFunc(cards, compareResponsibility)
			if !include {
				for _, card := range cards {
					delete(card, "responsibility")
				}
			}
		}
	}
	return b
}
