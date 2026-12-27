package api

import (
	"slices"
	"strings"

	"airedale/internal/cases"
)

func registerCases(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/cases", "listCases", listCases)
	add("POST /api/v1/workspaces/{workspaceId}/cases", "createCase", createCase)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/case-links", "changeCaseLink", changeCaseLink)
}

func (q *request) visibleCases(ticket, after string, limit int, allowed func(string) bool) []object {
	groups, err := cases.Visible(q.ctx, q.tx, ticket, after, limit, allowed)
	check(err)
	items := make([]object, 0, len(groups))
	for _, c := range groups {
		require(ticket == "" || slices.Contains(c.Tickets, ticket), 404)
		items = append(items, object{"caseId": c.ID, "ticketIds": c.Tickets})
	}
	return items
}

func listCases(q *request) {
	q.engineer()
	q.controlPage(q.visibleCases("", q.controlCursor(), q.limit+1, q.canReadTicket), "caseId")
	if q.output["nextCursor"] == nil {
		delete(q.output, "nextCursor")
	}
}

func caseTickets(m object) []string {
	fields(m, "ticketIds reason", "")
	ids := m["ticketIds"].([]string)
	require(len(ids) >= 2, 400)
	seen := map[string]bool{}
	for i, s := range ids {
		s = strings.ToLower(s)
		require(uuid.MatchString(s) && !seen[s], 400)
		ids[i], seen[s] = s, true
	}
	ordered := slices.Clone(ids)
	slices.Sort(ordered)
	return ordered
}

func (q *request) lockCaseTicket(tid string) bool {
	e, ok := q.ticketAccess(tid)
	require(ok, 404)
	var active bool
	var revision string
	check(q.row(`SELECT NOT t.write_blocked AND t.control='active' AND
 ((s.kind<>'native' AND NOT s.external_closed AND NOT s.external_deleted) OR (r.id IS NOT NULL AND r.deleted_at IS NULL AND r.completed_at IS NULL
 AND NOT r.takeover AND r.revision::text=t.source_revision AND r.status IN ('open','in_progress','reopened','waiting'))),t.source_revision
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 LEFT JOIN reports r ON r.id=s.report_id WHERE t.id=$1 FOR UPDATE OF t`, tid).Scan(&active, &revision))
	return active && (e == nil || !e.issue.Closed && e.issue.Revision == revision)
}

func createCase(q *request) {
	q.authorize("tickets:write")
	require(q.kind == "session" && q.editor(), 403)
	ids := caseTickets(q.input)
	active := true
	for _, tid := range ids {
		active = q.lockCaseTicket(tid) && active
	}
	q.status = 202
	if q.replay(q.ws) {
		return
	}
	require(active, 409)
	cid := q.newCase(q.input["reason"].(string), ids)
	q.output = object{"operationId": q.receipt, "receiptId": q.receipt, "resourceId": cid}
	q.finish(false)
}

func (q *request) newCase(reason string, tickets []string) string {
	cid := id()
	q.exec("INSERT INTO cases(organization_id,workspace_id,id,actor_id,reason) VALUES($1,$2,$3,$4,$5)", q.org, q.ws, cid, q.member, reason)
	q.exec(`INSERT INTO case_links(organization_id,workspace_id,case_id,ticket_id,actor_id,active)
 SELECT $1,$2,$3,tid,$4,true FROM unnest($5::uuid[]) AS tid`, q.org, q.ws, cid, q.member, tickets)
	return cid
}

func changeCaseLink(q *request) {
	q.authorize("tickets:write")
	require(q.kind == "session" && q.editor(), 403)
	tid := q.r.PathValue("ticketId")
	action, _ := q.input["action"].(string)
	cid, _ := q.input["caseId"].(string)
	switch action {
	case "create":
		fields(q.input, "action title", "")
	case "confirm", "release":
		fields(q.input, "action caseId", "")
		require(uuid7.MatchString(cid) && strings.ToLower(cid) == cid, 400)
	default:
		require(false, 400)
	}
	active := q.lockCaseTicket(tid)
	q.status = 202
	if action == "confirm" {
		members := collect[string](q, "SELECT ticket_id::text FROM case_links WHERE case_id=$1 AND active ORDER BY ticket_id", cid)
		require(len(members) > 0, 404)
		for _, peer := range members {
			if peer != tid {
				active = q.lockCaseTicket(peer) && active
			}
		}
	}
	if q.replay(tid) {
		return
	}
	q.resolutionView(tid)
	q.precondition()
	require(active, 409)
	switch action {
	case "create":
		q.newCase(q.input["title"].(string), []string{tid})
	case "confirm":
		result, err := q.tx.Exec(q.ctx, `INSERT INTO case_links(organization_id,workspace_id,case_id,ticket_id,actor_id,active)
 VALUES($1,$2,$3,$4,$5,true) ON CONFLICT(organization_id,workspace_id,case_id,ticket_id)
 DO UPDATE SET actor_id=excluded.actor_id,active=true WHERE NOT case_links.active`, q.org, q.ws, cid, tid, q.member)
		check(err)
		require(result.RowsAffected() == 1, 409)
	case "release":
		result, err := q.tx.Exec(q.ctx, "UPDATE case_links SET active=false,actor_id=$3 WHERE case_id=$1 AND ticket_id=$2 AND active", cid, tid, q.member)
		check(err)
		require(result.RowsAffected() == 1, 404)
	}
	q.record(tid)
	q.finish(false)
}

func (q *request) caseReceipt(action, target string) {
	require(q.kind == "session" && q.editor(), 404)
	if action == "changeCaseLink" {
		require(target == q.output["resourceId"] && q.canReadTicket(target), 404)
		q.output["ticketId"] = target
		return
	}
	require(target == q.ws, 404)
	ids := collect[string](q, "SELECT ticket_id::text FROM case_links WHERE case_id=$1", q.output["resourceId"])
	require(len(ids) > 0, 404)
	for _, tid := range ids {
		require(q.canReadTicket(tid), 404)
	}
}
