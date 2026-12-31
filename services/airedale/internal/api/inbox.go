package api

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Project identifiers only. Run, memory and decision events do not always
// carry a ticket directly. Resolve them through their pinned references.
const eventLinks = `
 FROM outbox_events e
 LEFT JOIN LATERAL (SELECT run_id FROM context_records WHERE id::text=e.payload->>'versionId'
 AND kind IN ('memory','proposal') ORDER BY revision LIMIT 1) c ON true
 LEFT JOIN dispatch_runs r ON r.id::text=coalesce(e.payload->>'runId',c.run_id::text,e.payload#>>'{decision,reservation,runId}')
 LEFT JOIN work_items i ON i.id::text=coalesce(e.payload#>>'{current,workItemId}',e.payload#>>'{context,current,workItemId}',r.work_item_id::text)
`

const linkedTicket = `coalesce(i.ticket_id::text,e.payload#>>'{ticket,ticketId}',e.payload->>'ticketId')`

const inboxSQL = `WITH notices AS (
 SELECT e.payload->>'eventId' eid, ` + linkedTicket + ` tid,
 (e.payload->>'occurredAt')::timestamptz at_time,0::bigint seq,
 coalesce(e.payload#>>'{ticket,round}',r.context#>>'{ticket,round}',e.payload#>>'{context,ticket,round}') round_id,
 coalesce(e.payload#>>'{decision,decisionId}',CASE WHEN e.topic LIKE 'memory.%' THEN e.payload->>'versionId' END,r.id::text,i.id::text,'') todo,
 e.payload#>>'{decision,decisionId}' decision,r.id run_id,i.id item_id,
 CASE WHEN e.payload#>>'{decision,decisionId}' IS NOT NULL OR e.topic LIKE 'decision.%' THEN 'decision'
 WHEN e.topic LIKE 'agent.%' THEN 'run' ELSE split_part(e.topic,'.',1) END topic,
 CASE WHEN e.payload->>'state' IN ('pending','stopping','sent_unknown') OR i.priority IN ('P0','critical') THEN 2
 WHEN e.payload->>'action' IN ('help','takeover','terminate') OR e.topic LIKE 'decision.%' OR e.payload#>>'{decision,decisionId}' IS NOT NULL
 OR i.priority IN ('P1','high') OR e.topic LIKE 'delivery.%' THEN 1 ELSE 0 END priority
 ` + eventLinks + `
 WHERE e.payload?'eventId' AND split_part(e.topic,'.',1) IN ('work_item','decision','agent','run','memory','delivery')
 AND ` + linkedTicket + `=ANY($1::text[]) AND $2
 UNION ALL
 SELECT d.id::text,i.ticket_id::text,d.opened_at,0,d.snapshot->>'round',d.id::text,d.id::text,
 r.id,i.id,'decision',1
 FROM decisions d JOIN work_items i ON i.id=d.work_item_id
 LEFT JOIN dispatch_runs r ON r.id::text=d.snapshot->>'runId'
 WHERE i.ticket_id::text=ANY($1::text[]) AND $2 AND NOT EXISTS(
 SELECT FROM outbox_events e WHERE e.payload#>>'{decision,decisionId}'=d.id::text AND e.payload#>>'{decision,revision}'='1')
 UNION ALL
 SELECT a->>'notificationId',i.ticket_id::text,(a->>'recordedAt')::timestamptz,(a->>'revision')::bigint,
 r.context#>>'{ticket,round}',r.id::text,NULL,r.id,i.id,'run',CASE WHEN a->>'reason'='no_progress' THEN 1 ELSE 2 END
 FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id
 CROSS JOIN LATERAL jsonb_array_elements(r.monitor->'Events') a
 WHERE i.ticket_id::text=ANY($1::text[]) AND $2 AND a->>'kind'='notified'
 UNION ALL
 SELECT id::text,report_id::text,occurred_at,sequence,snapshot->>'round','',NULL,NULL,NULL,
 CASE WHEN payload->>'action'='request_confirmation' THEN 'delivery'
 WHEN kind IN ('ticket.closed','ticket.reopened','ticket.reminded') OR payload->>'action' IN ('resolved','unresolved','help') THEN 'acceptance' ELSE 'work_item' END,
 CASE WHEN payload->>'priority'='P0' THEN 2 WHEN payload->>'action' IN ('request_confirmation','help','takeover') OR kind='ticket.closed' THEN 1 ELSE 0 END
 FROM report_events WHERE report_id::text=ANY($1::text[]) AND kind IN
 ('ticket.created','ticket.updated','ticket.reopened','ticket.closed','ticket.reminded','comment.created','comment.updated','comment.deleted')
 UNION ALL
 SELECT id::text,ticket_id::text,occurred_at,seq,
 count(*) FILTER(WHERE kind='ticket.reopened') OVER(PARTITION BY ticket_id ORDER BY seq)::text,'',NULL,NULL,NULL,
 CASE WHEN kind IN ('ticket.closed','ticket.reopened') THEN 'acceptance' ELSE 'work_item' END,0
 FROM source_changes WHERE ticket_id::text=ANY($1::text[]) AND NOT is_history AND $2
)
SELECT jsonb_build_object('id',eid,'ticket',tid,'time',at_time,'topic',topic,'priority',priority,'todo',todo,
 'round',coalesce(round_id,(SELECT snapshot->>'round' FROM report_events WHERE report_id::text=tid AND occurred_at<=at_time ORDER BY sequence DESC LIMIT 1)),
 'run',run_id,'item',item_id,'decision',decision)
 FROM notices WHERE at_time<=$3 AND at_time>=$4 ORDER BY at_time,seq,eid`

func noticeTime(m object, k string) time.Time {
	t, err := time.Parse(time.RFC3339, sdlcString(m, k))
	check(err)
	return t
}

type noticeGroup struct {
	start, time time.Time
	window      int64
	row         object
	priority    int64
}

// Keep the original ID and fixed window even as a later event raises urgency.
func mergeNotices(events []object, member string) []*noticeGroup {
	latest := map[string]*noticeGroup{}
	groups := []*noticeGroup{}
	ranks := strings.Fields(importance)
	for _, e := range events {
		at := noticeTime(e, "time")
		key := hash(member, e["ticket"], e["round"], e["topic"], e["todo"], e["level"])
		g := latest[key]
		if g == nil || int64(at.Sub(g.start)/time.Second) >= g.window {
			h := hash(key, e["id"])
			nid := h[:8] + "-" + h[8:12] + "-7" + h[13:16] + "-8" + h[17:20] + "-" + h[20:32]
			g = &noticeGroup{start: at, window: amount(e, "window"), row: object{"notificationId": nid, "ticketId": e["ticket"], "topic": e["topic"], "escalated": e["level"] != nil, "sourceEventIds": []string{}}}
			if e["level"] != nil {
				g.row["escalatedAt"] = at
			}
			groups = append(groups, g)
			latest[key] = g
		}
		ids := g.row["sourceEventIds"].([]string)
		g.row["sourceEventIds"] = append(ids, e["id"].(string))
		g.priority = max(g.priority, amount(e, "priority"))
		g.time = at
		g.row["occurredAt"], g.row["importance"] = at, ranks[g.priority]
	}
	slices.SortFunc(groups, func(a, b *noticeGroup) int {
		return cmp.Or(b.time.Compare(a.time), strings.Compare(b.row["notificationId"].(string), a.row["notificationId"].(string)))
	})
	return groups
}

func acceptsNotice(policy, event object) bool {
	list, ok := policy["topics"].([]string)
	if !ok {
		list = stringList(policy["topics"])
	}
	return slices.Contains(list, event["topic"].(string)) && int(amount(event, "priority")) >= slices.Index(strings.Fields(importance), str(policy, "minimumImportance"))
}

func listInbox(q *request) {
	q.notificationMember()
	pos := q.routePosition()
	now := q.runTime()
	var since time.Time
	check(q.row(`SELECT greatest(w.updated_at,o.updated_at) FROM workspace_members w JOIN organization_members o ON w.member_id=o.id WHERE w.id=$1`, q.member).Scan(&since))
	allowed := q.reportTickets()
	history := collect[object](q, `SELECT jsonb_build_object('time',created_at,'personal',member_id IS NOT NULL,'policy',policy)
 FROM notification_preferences ORDER BY created_at,revision`)
	current := q.preferences()["effective"].(object)
	q.etag = ""
	workspace := defaultPolicy()
	var personal object
	events := []object{}
	seen := map[any]bool{}
	l := q.lineage()
	for _, e := range collect[object](q, inboxSQL, allowed, q.team(), now, since) {
		at := noticeTime(e, "time")
		for len(history) > 0 && !noticeTime(history[0], "time").After(at) {
			h := history[0]
			history = history[1:]
			p, _ := h["policy"].(object)
			if h["personal"] == true {
				personal = p
			} else {
				workspace = p
			}
		}
		policy := personal
		if policy == nil {
			policy = workspace
		}
		if !acceptsNotice(policy, e) {
			continue
		}
		if !q.noticeAllowed(l, e) {
			continue
		}
		e["window"] = policy["mergeSeconds"]
		if acceptsNotice(current, e) {
			events = append(events, e)
		}
		if d := e["decision"]; d != nil && !seen[d] && acceptsNotice(current, object{"topic": "decision", "priority": 2}) {
			seen[d] = true
			events = append(events, q.escalations(e, current, now)...)
		}
	}
	rows := []object{}
	for _, g := range mergeNotices(events, q.member) {
		key := g.time.UTC().Format("20060102150405.000000000Z") + g.row["notificationId"].(string)
		key = strings.ReplaceAll(key, ".", "")
		if pos != "" && key >= pos {
			continue
		}
		g.row["position"] = key
		rows = append(rows, g.row)
		if len(rows) > q.limit {
			break
		}
	}
	q.routePage(rows)
	deleteNilCursor(q.output)
}

func deleteNilCursor(out object) {
	if out["nextCursor"] == nil {
		delete(out, "nextCursor")
	}
}

// Evaluate reminders on authenticated inbox reads. The unique key is also
// the restart fence. Never advance the decision or create an approval here.
func (q *request) escalations(e, policy object, now time.Time) []object {
	seconds := amount(policy, "escalateAfterSeconds")
	if seconds == 0 || int64(now.Sub(noticeTime(e, "time"))/time.Second) < seconds {
		return nil
	}
	if muted, _ := time.Parse(time.RFC3339, str(policy, "mutedUntil")); now.Before(muted) {
		return nil
	}
	item := str(e, "item")
	if item == "" {
		return nil
	}
	d := q.activeDecision(item)
	if d == nil || d["id"] != e["decision"] {
		return nil
	}
	var result []object
	visibleRun(func() {
		ticket := str(e, "ticket")
		external, ok := q.ticketAccess(ticket)
		if !ok {
			return
		}
		q.external = external
		if external == nil {
			q.nativeBinding()
		} else {
			q.binding = external.binding.ID
		}
		t := q.loadItemTicket(e["ticket"].(string))
		view := q.decisionView(t, q.projectItem(t, item, false), d)
		if view["summary"].(object)["state"] == "invalidated" {
			return
		}
		p := d["policy"].(object)
		levels := []object{{"type": "group", "id": p["fallbackGroupId"]}}
		for j, v := range asList(p["escalations"]) {
			if j >= int(amount(d, "escalationLevel")) {
				break
			}
			levels = append(levels, v.(object)["target"].(object))
		}
		for j, target := range levels {
			if !slices.Contains(q.decisionCandidates(item, target, true), q.user) {
				continue
			}
			q.exec(`INSERT INTO notification_escalations VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, q.org, q.ws, q.member, d["id"], j+1, now)
			var at time.Time
			check(q.row("SELECT escalated_at FROM notification_escalations WHERE member_id=$1 AND decision_id=$2 AND level=$3", q.member, d["id"], j+1).Scan(&at))
			result = append(result, object{"id": e["id"], "topic": "decision", "ticket": e["ticket"], "priority": 2, "level": j + 1, "todo": d["id"], "time": at.UTC().Format(time.RFC3339Nano)})
		}
	})
	return result
}
