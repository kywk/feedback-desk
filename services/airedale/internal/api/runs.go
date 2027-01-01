package api

import (
	"maps"
	"slices"
	"time"

	"airedale/internal/flow"
)

func runOperation(op string) bool {
	if dispatchRunV2(op) || dispatchClaimV2(op) {
		return true
	}
	switch op {
	case "readRunContext", "supplementRunContext", "readRunHandoff", "recordRunHandoff", "proposeMemory", "reviewMemory", "listRuns", "readRun", "reportRunEvent", "controlRun", "scanRuns":
		return true
	}
	return false
}

type runRecord struct {
	*runMonitor
	id, item                                                           string
	reservation, acceptance, original, source, context, view, decision object
	ticket                                                             itemTicket
	valid, controller, latest                                          bool
	now                                                                time.Time
}

func (q *request) runTime() time.Time {
	if q.now != nil {
		return q.now().UTC()
	}
	var t time.Time
	check(q.row("SELECT clock_timestamp()").Scan(&t))
	return t.UTC()
}
func (q *request) canMonitor() bool {
	return q.kind == "session" && q.editor()
}

func (q *request) runAccess() {
	q.authenticate()
	q.enter()
	q.actor = q.member
	require(q.canMonitor(), 403)
}

func (q *request) runRow(key string) *runRecord {
	x := &runRecord{id: key, runMonitor: &runMonitor{}}
	check(q.row(`SELECT work_item_id,reservation,acceptance,context,monitor,
 NOT EXISTS(SELECT FROM dispatch_runs n WHERE n.work_item_id=r.work_item_id AND n.id>r.id)
 FROM dispatch_runs r WHERE id=$1 AND (released_at IS NULL OR acceptance IS NOT NULL) FOR UPDATE`, key).Scan(&x.item, &x.reservation, &x.acceptance, &x.original, x.runMonitor, &x.latest))
	return x
}

func (q *request) loadRun(key string, c *dispatchCatalog) *runRecord {
	x := q.runRow(key)
	x.source = c.byInstance(x.reservation["instanceId"])
	require(x.source != nil && dispatchMap(x.source, "permissions")["data"] == true, 403)
	if q.session != "" && q.session == x.Adapter {
		require(x.adapter(q), 403)
		if x.Stop != nil {
			require(dispatchMap(x.source, "permissions")["verifySession"] == q.session, 403)
		}
	}
	x.ticket = q.scopedItemTicket(x.item)
	x.refresh(q)
	if dispatchRunV2(q.op) {
		require(x.Dispatch != nil, 409)
		require(x.source["bound"] == true && hash(x.source["key"]) == hash(x.reservation["key"]) && dispatchMap(x.source, "permissions")["egress"] == true, 403)
		require(x.controller || x.adapter(q), 403)
	}
	x.valid = x.eligible(q, c)
	x.now = q.runTime()
	return x
}

func (x *runRecord) refresh(q *request) {
	x.view = q.projectItem(x.ticket, x.item, false)
	x.context = object{"ticket": x.ticket.version, "current": x.view["current"]}
	x.controller = q.editor() && !x.adapter(q) && dispatchMap(x.source, "permissions")["acceptSession"] != q.session && (x.view["assignee"] == nil || x.view["assignee"] == q.user)
	x.decision = nil
	if d := q.findDecision(x.item, "runId", x.id); d != nil && d["runId"] == x.id {
		x.decision = decisionRef(d)
	}
}
func (x *runRecord) adapter(q *request) bool {
	g := dispatchMap(x.source, "permissions")
	session := x.Adapter
	if x.Dispatch != nil && x.Clock == nil && dispatchRunV2(q.op) {
		session = x.Dispatch.Session
	}
	return session != "" && session == q.session && g["acceptSession"] == q.session && hash(x.source["key"]) == hash(x.reservation["key"]) && g["data"] == true
}
func (x *runRecord) sameInput() bool {
	if x.Stop == nil {
		return hash(x.original) == hash(x.context)
	}
	expected := maps.Clone(dispatchMap(x.original, "current"))
	expected["controlVersion"] = amount(expected, "controlVersion") + 1
	return hash(x.original["ticket"], expected) == hash(x.context["ticket"], x.context["current"])
}
func (x *runRecord) eligible(q *request, c *dispatchCatalog) bool {
	if x.Dispatch != nil {
		if x.Stop == nil && (!x.Dispatch.current(q, x.item) || dispatchMap(x.source, "permissions")["acceptSession"] != x.Dispatch.Session) {
			return false
		}
		if x.Clock != nil && !acceptanceProof(q, x.reservation, x.acceptance, x.Lease) {
			return false
		}
	}
	if x.Clock != nil && x.State != "released" {
		if dispatchMap(x.source, "permissions")["acceptSession"] != x.Adapter {
			return false
		}
		if x.AdapterUser != q.user {
			q.scope(x.AdapterUser)
		}
		var authorized bool
		check(q.row(`SELECT EXISTS(SELECT FROM credentials c JOIN users u ON u.id=c.user_id
 JOIN organization_members o ON o.user_id=u.id JOIN workspace_members w ON w.member_id=o.id
 JOIN member_roles r ON r.member_id=w.id
 WHERE c.id=$1 AND c.workspace_id=$2 AND c.user_id=$3 AND c.kind='session' AND c.revoked_at IS NULL
 AND c.expires_at>clock_timestamp() AND u.disabled_at IS NULL AND o.state='active' AND w.state='active'
 AND r.role='developer' AND c.created_at>=w.updated_at FOR SHARE OF c,u,o,w)`, x.Adapter, q.ws, x.AdapterUser).Scan(&authorized))
		if x.AdapterUser != q.user {
			q.scope(q.user)
		}
		if !authorized {
			return false
		}
	}
	if !x.ticket.writable || x.source["bound"] != true || hash(x.source["key"]) != hash(x.reservation["key"]) || !x.sameInput() || x.view["processor"] != "ai" || (x.Stop == nil && slices.Contains(x.view["warnings"].([]string), "blocked")) {
		return false
	}
	enabled, err := flow.AIEnabled(q.ctx, q.tx, q.org, q.ws, x.ticket.ref)
	check(err)
	if !enabled {
		return false
	}
	node := dispatchMap(dispatchMap(x.context, "current"), "visit")["nodeId"]
	stage := q.one("SELECT dispatch->$2::text FROM workflow_versions WHERE id=$1", x.ticket.version["workflowVersionId"], node)
	if stage == nil || !q.eligibleStage(x.ticket.flow.Node(node.(string))) || hash(stage["skillVersionIds"]) != hash(x.reservation["skillVersionIds"]) {
		return false
	}
	detail := q.itemHistory(x.item)
	q.projectHistory(x.ticket, x.view, detail)
	_, refs, ok := q.itemFacts(x.ticket, x.view, detail)
	if !ok || !x.currentInputs(q, c, stage, refs) {
		return false
	}
	for _, r := range c.evaluate(stage, x.source, object{})["reasons"].([]string) {
		switch r {
		case "offline", "timeout", "stale", "capacity", "budget":
		default:
			return false
		}
	}
	return true
}

func (x *runRecord) actions() []string {
	empty := []string{}
	if !x.controller {
		return empty
	}
	switch x.State {
	case "running", "warning":
		if x.valid {
			return []string{"pause", "stop"}
		}
	case "released":
		if x.latest && x.valid && x.Intent == "stop" && x.view["state"] == "paused" && x.ticket.writable && x.decision == nil {
			return []string{"reassign"}
		}
	case "reserved":
	default:
		return []string{"reconcile"}
	}
	return empty
}
func (x *runRecord) visibleReservation(q *request) object {
	r := x.reservation
	if !q.lineage().snapshot(q.recordBody("context", r["contextVersionId"])) {
		r = maps.Clone(r)
		delete(r, "contextVersionId")
		delete(r, "ruleVersionIds")
	}
	return r
}
func (x *runRecord) summary(q *request) object {
	u := maps.Clone(x.Usage)
	if x.Clock != nil {
		end := x.End
		if end.IsZero() {
			end = x.now
		}
		u["elapsedSeconds"] = max(0, int64(end.Sub(x.Clock.Start)/time.Second))
		if !x.Wait.IsZero() {
			u["humanWaitSeconds"] = max(0, int64(x.now.Sub(x.Wait)/time.Second))
		}
	}
	for k, name := range map[string]string{"tokens": "remainingTokens", "costMicros": "remainingCostMicros"} {
		if u[k] != nil {
			limit := "tokenLimit"
			if k == "costMicros" {
				limit = "costLimitMicros"
			}
			u[name] = max(0, amount(x.Policy, limit)-amount(u, k))
		}
	}
	v := object{"synthetic": true, "context": x.context, "reservation": x.visibleReservation(q), "revision": x.Revision, "state": x.State, "health": dispatchMap(x.source, "instance")["status"], "usage": u, "allowedActions": x.actions()}
	if dispatchRunV2(q.op) {
		v["dispatchInput"] = x.Dispatch.Input
	}
	if x.Clock != nil {
		v["clock"] = x.Clock
	}
	if x.Stop != nil {
		v["stop"] = x.Stop
	}
	if x.Incident != nil {
		v["incident"] = x.Incident
	}
	if x.decision != nil {
		v["decision"] = x.decision
	}
	return v
}
func (x *runRecord) detail(q *request) {
	v := x.summary(q)
	// A deleted or withdrawn evidence reference must disappear from both
	// projections. Keep the persistent sequence watermark even when redacting.
	allowed := map[any]bool{}
	for _, key := range collect[string](q, "SELECT id FROM dispatch_evidence WHERE run_id=$1 AND reservation=$2 AND acceptance=$3 FOR SHARE", x.id, x.reservation, x.acceptance) {
		allowed[key] = true
	}
	timeline := make([]object, 0, len(x.Events))
	for _, event := range x.Events {
		if evidence := dispatchMap(event, "signal")["evidenceId"]; evidence == nil || allowed[evidence] {
			if x.Dispatch != nil && !dispatchRunV2(q.op) && dispatchMap(event, "signal")["kind"] == "result" {
				event = maps.Clone(event)
				signal := maps.Clone(dispatchMap(event, "signal"))
				delete(signal, "acceptanceReceiptId")
				delete(signal, "resultVersion")
				event["signal"] = signal
			}
			timeline = append(timeline, event)
		}
	}
	q.output = object{"run": v, "policy": x.Policy, "lastSequence": x.Sequence, "events": timeline}
	if (x.Dispatch == nil || dispatchRunV2(q.op)) && x.adapter(q) && (x.Stop == nil || dispatchMap(x.source, "permissions")["verifySession"] == q.session) {
		q.output["leaseId"] = x.Lease
	}
	if allowed[x.Latest] {
		q.output["latestEvidenceId"] = x.Latest
	}
	// Wall-clock elapsed time changes without an operation. Version the frozen
	// state, permissions and control context, never the ticking presentation.
	q.tag(q.actor, q.roles, x.context, x.Revision, x.source, x.decision, x.actions(), x.adapter(q), timeline, q.output["latestEvidenceId"])
	if dispatchRunV2(q.op) {
		q.tag(q.etag, x.Dispatch.Input, x.acceptance, x.Lease)
	}
}
func readRun(q *request) {
	q.runAccess()
	x := q.loadRun(q.r.PathValue("id"), q.dispatchCatalogView())
	x.advance(q, false)
	x.detail(q)
}

// A hidden ticket or repository must not make the rest of the list visible
// through an error. Propagate database failures and unexpected panics.
func visibleRun(fn func()) {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); ok && (f.err == problem(403) || f.err == problem(404)) {
				return
			}
			panic(v)
		}
	}()
	fn()
}

const queuedContextsSQL = `SELECT DISTINCT ON(i.id) e.payload->'context' FROM work_items i JOIN operation_receipts o ON o.target_ref=i.id::text
 JOIN outbox_events e ON e.receipt_id=o.id WHERE o.action='claimWorkItem' AND o.result#>>'{decision,state}'='queued'
 AND i.processor='ai' AND i.state IN ('waiting_agent','waiting_dependency') AND NOT EXISTS(SELECT FROM dispatch_runs r WHERE r.work_item_id=i.id AND released_at IS NULL)
 ORDER BY i.id,o.created_at DESC`

func listRuns(q *request) {
	q.runAccess()
	c := q.dispatchCatalogView()
	instances, runs, queued := []object{}, []object{}, []object{}
	for _, s := range dispatchValuesOf(c.sources) {
		if s["bound"] != true || dispatchMap(s, "permissions")["data"] != true {
			continue
		}
		i := dispatchMap(s, "instance")
		instances = append(instances, object{"instanceId": i["instanceId"], "health": i["status"], "capacity": i["capacity"], "reserved": i["reserved"]})
	}
	for _, key := range collect[string](q, "SELECT id FROM dispatch_runs WHERE released_at IS NULL OR acceptance IS NOT NULL ORDER BY id DESC") {
		var x *runRecord
		visibleRun(func() { x = q.loadRun(key, c) })
		if x != nil {
			x.advance(q, false)
			runs = append(runs, x.summary(q))
		}
	}
	for _, ctx := range collect[object](q, queuedContextsSQL) {
		visibleRun(func() {
			item := dispatchMap(ctx, "current")["workItemId"].(string)
			t := q.scopedItemTicket(item)
			v := q.projectItem(t, item, false)
			if t.writable && v["state"] == "waiting_agent" && hash(ctx) == hash(object{"ticket": t.version, "current": v["current"]}) {
				queued = append(queued, ctx)
			}
		})
	}
	q.output = object{"instances": instances, "runs": runs, "queued": queued}
	q.tag(q.actor, q.output)
}
