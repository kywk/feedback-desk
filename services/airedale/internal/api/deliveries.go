package api

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"airedale/internal/repository"
)

func registerDeliveries(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries", "readDeliveries", deliveries)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/plans", "planDelivery", deliveries)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/actions", "actOnDelivery", deliveries)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/decisions", "decideDelivery", deliveries)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/evidence", "reportDeliveryEvidence", deliveries)
}

// Only durable facts are stored. Rebuild permissions, gaps and readiness on every read.
type engineeringPlan struct {
	ID            string            `json:"planId"`
	Ticket        object            `json:"ticket"`
	Requirement   string            `json:"requirementVersionId"`
	Rows          []*engineeringRow `json:"rows"`
	Requests      []object          `json:"requests"`
	Decisions     []object          `json:"decisions"`
	Checks        []object          `json:"checks"`
	Invitation    string            `json:"invitation"`
	Acceptance    string            `json:"acceptance"`
	Proof         string            `json:"proof"`
	revision      int64
	ticket        itemTicket
	stale, closed bool
	sourceProof   string
	now           time.Time
}
type engineeringRow struct {
	Target         object   `json:"target"`
	History        []object `json:"history"`
	Copy           object   `json:"copy"`
	Git            object   `json:"git"`
	CI             object   `json:"ci"`
	Envs           []object `json:"environments"`
	Pin            string   `json:"pin"`
	Failed         bool     `json:"failed"`
	Unknown        string   `json:"unknown"`
	Pending        string   `json:"pending"`
	Pushed         bool     `json:"pushed"`
	config         repository.Config
	binding        object
	session        string
	actor          object
	stale, overlap bool
	tools          []string
	holder         string
	allowed        []object
}

func (r *engineeringRow) repo() string { return r.Target["repositoryId"].(string) }
func (r *engineeringRow) item() string {
	return r.Target["expected"].(object)["current"].(object)["workItemId"].(string)
}
func (r *engineeringRow) matches(m object) bool {
	return m["repositoryId"] == r.repo() && m["workItemId"] == r.item()
}
func (p *engineeringPlan) row(m object) *engineeringRow {
	for _, r := range p.Rows {
		if r.repo() == m["repositoryId"] && hash(m["expected"]) == hash(r.Target["expected"]) {
			return r
		}
	}
	require(false, 409)
	return nil
}
func (p *engineeringPlan) save(q *request) {
	p.revision++
	q.exec(`INSERT INTO delivery_plans VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(organization_id,workspace_id,id) DO UPDATE SET revision=excluded.revision,body=excluded.body`, q.org, q.ws, p.ticket.id, p.ID, p.revision, p)
}

func (q *request) engineeringPlan(tid string) *engineeringPlan {
	p := &engineeringPlan{}
	var revision int64
	check(q.row(`SELECT coalesce((SELECT revision FROM delivery_plans WHERE ticket_id=$1 ORDER BY revision DESC LIMIT 1),1),
 coalesce((SELECT body FROM delivery_plans WHERE ticket_id=$1 ORDER BY revision DESC LIMIT 1),'{}')`, tid).Scan(&revision, p))
	p.revision = revision
	if p.ID == "" {
		p.Rows = []*engineeringRow{}
		p.Requests = []object{}
		p.Decisions = []object{}
		p.Checks = []object{}
	}
	return p
}

var engineeringCommit = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

func validCommit(m object, k string) {
	v := sdlcString(m, k)
	require(engineeringCommit.MatchString(v) && strings.Trim(v, "0") != "", 400)
}

func (q *request) planEngineering(old *engineeringPlan, key string) *engineeringPlan {
	m := q.input
	workflowFields(m, "synthetic ticket requirementVersionId targets", "")
	validateTicketVersion(m)
	require(hash(m["ticket"]) == hash(old.ticket.version), 412)
	p := &engineeringPlan{ID: key, Ticket: old.ticket.version, Requirement: sdlcID(m, "requirementVersionId"), revision: old.revision, ticket: old.ticket, now: old.now, Requests: []object{}, Decisions: []object{}, Checks: []object{}}
	last := map[string]int{}
	for i, v := range workflowList(m["targets"]) {
		t := workflowObject(v)
		workflowFields(t, "expected repositoryId ruleVersion baseCommit isolation executor locationId scopeIds overlap environmentIds dependsOn", "")
		e := workflowObject(t["expected"])
		workflowFields(e, "ticket current", "")
		validateTicketVersion(e)
		validateExpected(object{"expected": e["current"]})
		sdlcPositive(t, "ruleVersion")
		sdlcID(t, "locationId")
		validCommit(t, "baseCommit")
		workflowEnum(t, "isolation", "worktree clone remote_copy")
		workflowEnum(t, "executor", "local remote container corgi external_agent")
		workflowEnum(t, "overlap", "warn queue exclusive")
		require(len(workflowStrings(t["scopeIds"], true)) > 0 && len(workflowStrings(t["environmentIds"], true)) > 0, 400)
		workflowStrings(t["dependsOn"], true)
		last[sdlcID(t, "repositoryId")] = i
		p.Rows = append(p.Rows, &engineeringRow{Target: t, History: []object{}, Envs: []object{}})
	}
	require(len(p.Rows) > 0, 400)
	for i, r := range p.Rows {
		for _, d := range stringList(r.Target["dependsOn"]) {
			j, ok := last[d]
			require(ok && j < i, 422)
		}
	}
	p.authorize(q, true)
	require(!p.stale, 412)
	return p
}

func (p *engineeringPlan) authorize(q *request, create bool) {
	pairs := collect[object](q, `SELECT jsonb_build_object('repositoryId',a.repository_id,'workItemId',i.id,'blocked',i.write_blocked OR i.state IN ('stopping','paused','reconciliation_required','needs_help','failed','waiting_approval','completed')
 OR (i.processor='ai' AND i.state<>'agent_running')
 OR (i.state='waiting_dependency' AND EXISTS(SELECT FROM item_dependencies d JOIN work_items j ON j.id=d.depends_on_id WHERE d.work_item_id=i.id AND (j.state<>'completed' OR j.write_blocked))),
 'holder',(SELECT o.user_id FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE w.id=i.assignee_id),
 'current',jsonb_build_object('workItemId',i.id,'inputRevision',i.input_revision,'controlVersion',i.control_version,
 'visit',jsonb_build_object('visitId',v.id,'nodeId',v.node_id,'sequence',v.sequence,'enteredAt',v.entered_at)))
 FROM work_items i JOIN item_repositories a ON a.work_item_id=i.id JOIN stage_visits v ON v.id=i.current_visit_id
 WHERE i.ticket_id=$1 ORDER BY i.id,a.repository_id FOR SHARE OF i`, p.ticket.id)
	seen := map[string]bool{}
	p.stale = len(pairs) != len(p.Rows) || hash(p.Ticket) != hash(p.ticket.version) || !p.ticket.writable
	if !create {
		p.checkPrincipals(q)
	}
	for i, r := range p.Rows {
		key := r.item() + r.repo()
		require(!seen[key], 422)
		seen[key] = true
		j := slices.IndexFunc(pairs, r.matches)
		require(j >= 0, 409)
		r.stale = pairs[j]["blocked"] == true || hash(r.Target["expected"]) != hash(object{"ticket": p.Ticket, "current": pairs[j]["current"]})
		r.holder = str(pairs[j], "holder")
		r.authorize(q, p, create)
		p.stale = p.stale || r.stale
		for _, prev := range p.Rows[:i] {
			if prev.repo() == r.repo() && deliveryIntersects(stringList(prev.Target["scopeIds"]), stringList(r.Target["scopeIds"])) {
				require(prev.Target["overlap"] != "exclusive" && r.Target["overlap"] != "exclusive", 409)
				r.overlap = r.overlap || prev.Git["mergeCommit"] == nil
			}
		}
	}
}

// Workspace writes serialize selection and acquisition. Only the earlier
// active plan can hold an overlapping scope. Do not expose another ticket.
func (r *engineeringRow) checkOverlap(q *request, p *engineeringPlan, create bool) {
	var conflict, exclusive bool
	check(q.row(`WITH latest AS (
 SELECT DISTINCT ON (ticket_id) id,body FROM delivery_plans WHERE ticket_id<>$1 ORDER BY ticket_id,revision DESC
 ), scope_conflicts AS (
 SELECT x->'target'->>'overlap' AS mode FROM latest CROSS JOIN LATERAL jsonb_array_elements(body->'rows') x
 WHERE ($2 OR id<$3) AND x#>>'{target,repositoryId}'=$4 AND x#>>'{git,mergeCommit}' IS NULL
 AND (x#>'{target,scopeIds}') ?| $5 AND body->>'invitation'=''
 AND NOT (coalesce(body#>>'{decisions,-1,request,gate,kind}','')='plan'
 AND body#>>'{decisions,-1,request,decision}'='reject'))
 SELECT EXISTS(SELECT FROM scope_conflicts),EXISTS(SELECT FROM scope_conflicts WHERE mode='exclusive')`, p.ticket.id, create, p.ID, r.repo(), stringList(r.Target["scopeIds"])).Scan(&conflict, &exclusive))
	if create {
		require(!exclusive && (!conflict || r.Target["overlap"] != "exclusive"), 409)
	}
	r.overlap = conflict
}

func deliveryIntersects(a, b []string) bool {
	return slices.ContainsFunc(a, func(v string) bool { return slices.Contains(b, v) })
}

func (r *engineeringRow) authorize(q *request, p *engineeringPlan, create bool) {
	var config object
	var version, rule int64
	var requirement, input string
	check(q.row(`SELECT r.config,r.row_version,b.requirement_id,b.input_revision,b.rule_version,b.adapter_session,b.settings
 FROM repositories r JOIN delivery_bindings b ON b.repository_id=r.id
 WHERE r.id=$1 AND b.ticket_id=$2 FOR SHARE OF r,b`, r.repo(), p.ticket.id).Scan(&config, &version, &requirement, &input, &rule, &r.session, &r.binding))
	c, ok := repository.Decode(config)
	a := c.Engineering
	require(ok && a != nil && a.Allows(q.user, "read"), 403)
	r.config = c
	t, b := r.Target, r.binding
	require(rule == version && version == amount(t, "ruleVersion") && requirement == p.Requirement && input == p.Ticket["inputRevision"], 412)
	require(b["baseCommit"] == t["baseCommit"] && b["baseBranch"] == c.BaseBranch && b["locationId"] == t["locationId"] && b["executor"] == t["executor"] && b["isolation"] == t["isolation"] && b["buildProfileId"] == a.Build && b["testProfileId"] == a.Test, 403)
	require(slices.Equal(c.Dependencies, stringList(t["dependsOn"])), 422)
	envs := stringList(t["environmentIds"])
	require(len(envs) == len(a.Environments), 422)
	for i, e := range a.Environments {
		require(envs[i] == e.ID, 422)
		if create {
			r.Envs = append(r.Envs, object{"environmentId": e.ID, "tier": e.Tier, "gate": e.Gate, "fingerprintRequired": e.Fingerprint, "deployment": "pending", "versionCheck": "pending", "verification": "pending"})
		}
	}
	var pin repository.Version
	for _, scope := range stringList(t["scopeIds"]) {
		file, _ := dispatchMap(b, "paths")[scope].(string)
		require(c.AllowsPath(q.binding, "read", file), 403)
		var err error
		pin, err = repository.LockSource(q.ctx, q.tx, q.org, q.ws, c, file)
		require(err == nil, 403)
	}
	var bindingVersion int64
	check(q.row("SELECT row_version FROM source_bindings WHERE id=$1 AND enabled FOR SHARE", q.binding).Scan(&bindingVersion))
	stamp := hash(pin, b, config, q.binding, bindingVersion, r.session)
	if create {
		r.Pin = stamp
	}
	require(stamp == r.Pin, 403)
	r.actor = humanActor(q.user)
	if p.Invitation == "" {
		r.checkOverlap(q, p, create)
		r.resolveRun(q)
		if r.actor["kind"] == "agent" {
			instance := str(dispatchMap(r.actor, "reservation"), "instanceId")
			require(slices.Contains(a.Agents, instance) && a.Allows(instance, "read"), 403)
		}
	}
}

func (r *engineeringRow) resolveRun(q *request) {
	var run string
	check(q.row(`SELECT coalesce((SELECT id::text FROM dispatch_runs WHERE work_item_id=$1 AND released_at IS NULL),'')`, r.item()).Scan(&run))
	if run == "" {
		if q.engineeringAdapter() {
			r.actor = nil
		}
		return
	}
	x := q.loadRun(run, q.dispatchCatalogView())
	r.stale = r.stale || !x.latest || !x.valid || x.Stop != nil || x.Clock == nil || x.State != "running" && x.State != "warning" || !x.now.Before(x.Clock.Lease) || !x.now.Before(x.Clock.Deadline) || !x.now.Before(x.Clock.Stall)
	permissions := dispatchMap(x.source, "permissions")
	for _, tool := range stringList(permissions["tools"]) {
		if slices.Contains(stringList(dispatchMap(x.source, "instance")["tools"]), tool) {
			r.tools = append(r.tools, tool)
		}
	}
	if r.stale || !x.adapter(q) && q.session != r.session {
		r.actor = nil
		return
	}
	var receipt string
	check(q.row(`SELECT id FROM operation_receipts WHERE action='confirmAgentAcceptance' AND result->'acceptance'=$1::jsonb AND target_ref=$2`, x.acceptance, x.item).Scan(&receipt))
	ids := []string{}
	for _, v := range asList(q.recordBody("context", x.reservation["contextVersionId"])["entries"]) {
		src := dispatchMap(v.(object), "source")
		if src["kind"] == "memory" {
			ids = append(ids, src["sourceId"].(string))
		}
	}
	r.actor = object{"kind": "agent", "reservation": x.reservation, "acceptanceReceiptId": receipt, "leaseId": x.Lease, "runRevision": x.Revision, "memoryVersionIds": ids}
}

// Releasing the S6 lease alone does not settle an outstanding platform
// operation. This fence applies to both direct claim and reassignment.
func (q *request) deliveryHold(item string) bool {
	var held bool
	check(q.row(`SELECT EXISTS(SELECT FROM work_items i JOIN LATERAL
 (SELECT body FROM delivery_plans WHERE ticket_id=i.ticket_id ORDER BY revision DESC LIMIT 1) p ON true
 CROSS JOIN LATERAL jsonb_array_elements(p.body->'rows') x
 WHERE i.id=$1 AND x#>>'{target,expected,current,workItemId}'=i.id::text
 AND (x->>'pending'<>'' OR x->>'unknown'<>'' OR x#>>'{copy,capacity}'='held'))`, item).Scan(&held))
	return held
}

// Revalidate the earliest grant used by each principal. A replacement role
// cannot attest an older request. Check each Run once per projection.
func (p *engineeringPlan) checkPrincipals(q *request) {
	lineage := q.lineage()
	checked := map[string]bool{}
	checkOnce := func(id, role string, at any) {
		if !checked[id] {
			require(q.activeEngineer(id, role, at), 403)
			checked[id] = true
		}
	}
	for _, x := range p.Requests {
		actor := dispatchMap(x, "actor")
		if actor["kind"] == "agent" {
			run := str(dispatchMap(actor, "reservation"), "runId")
			if !checked[run] {
				require(lineage.run(run), 403)
				checked[run] = true
			}
		} else {
			checkOnce(str(actor, "principalId"), "developer", x["requestedAt"])
		}
	}
	clear(checked)
	for _, d := range p.Decisions {
		if dispatchMap(d, "request")["decision"] == "approve" {
			checkOnce(str(d, "reviewerId"), "reviewer", d["decidedAt"])
		}
	}
}
