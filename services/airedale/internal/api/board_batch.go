package api

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// Scoped to one authenticated workspace and one repeatable-read transaction.
// Keep the same domain projection for the board and a single card. Never carry
// a batch into a write or another workspace.
type boardBatch struct {
	tickets          map[string]itemTicket
	external         map[string]*externalTicket
	order            []string
	native           string
	ids              map[string][]string
	items            map[string]*boardRow
	ready            map[string]bool
	duties           map[string]object
	active, approved map[string][]object
	evidence         map[string]map[string]bool
	resources        map[[2]string]object
	candidates       candidateSet
	votes            map[string][]string
	stamps           map[string]object
	grants           map[[2]string]bool
	repoConfigs      map[string]object
	runs             map[string]bool
	eligible         map[string]bool
}

type boardRow struct {
	view                                        object
	detail                                      []byte
	tid, assignee, mode, previous               string
	blocked, submitted, busy, stopping, unknown bool
	deps, repos                                 []string
	since                                       any
}

func (r *boardRow) history() object {
	var h object
	check(json.Unmarshal(r.detail, &h))
	return h
}

func (b *boardBatch) requireRepositories(q *request, id string) {
	r := b.items[id]
	require(r != nil, 404)
	for _, repo := range r.repos {
		key := [2]string{q.binding, repo}
		if allowed, known := b.grants[key]; known {
			require(allowed, 404)
			continue
		}
		b.grants[key] = false
		q.itemRepositories([]string{repo})
		b.grants[key] = true
	}
}

func (q *request) boardRows(sql string, args []any, dest []any, visit func()) {
	rows, err := q.tx.Query(q.ctx, sql, args...)
	check(err)
	_, err = pgx.ForEachRow(rows, dest, func() error { visit(); return nil })
	check(err)
}

func (q *request) loadBoardBatch() *boardBatch {
	b := &boardBatch{
		tickets:   map[string]itemTicket{},
		external:  map[string]*externalTicket{},
		ids:       map[string][]string{},
		items:     map[string]*boardRow{},
		ready:     map[string]bool{},
		duties:    map[string]object{},
		active:    map[string][]object{},
		approved:  map[string][]object{},
		evidence:  map[string]map[string]bool{},
		resources: map[[2]string]object{},
		votes:     map[string][]string{},
		stamps:    map[string]object{},
		grants:    map[[2]string]bool{},
		runs:      map[string]bool{},
		eligible:  map[string]bool{},
	}
	if q.exists("SELECT FROM source_bindings WHERE kind='native' AND enabled") {
		q.nativeBinding()
		b.native = q.binding
	}
	external := q.lookupExternals(collect[object](q, externalRows+" ORDER BY t.id", q.actor))
	var extIDs []string
	for _, e := range external {
		b.external[e.tid] = e
		extIDs = append(extIDs, e.tid)
	}
	versions := map[string]object{}
	var t itemTicket
	var binding string
	q.boardRows("SELECT s.binding_id,"+ticketProjection+
		` WHERE (s.kind='native' AND r.id=t.id AND r.deleted_at IS NULL)
 OR (s.kind<>'native' AND NOT s.external_deleted AND t.id=ANY($1::uuid[]))
 ORDER BY s.kind<>'native',t.id FOR SHARE OF t,b`, []any{extIDs}, []any{&binding, &t.version, &t.flow, &t.ref, &t.key, &t.priority, &t.overdue, &t.help, &t.writable}, func() {
		t.id = t.version["ticketId"].(string)
		if e := b.external[t.id]; e != nil {
			require(e.binding.ID == binding, 404)
			t.writable = t.writable && !e.issue.Closed && e.issue.Revision == t.version["sourceRevision"]
		} else {
			require(binding == b.native, 404)
		}
		b.tickets[t.id] = t
		versions[t.id] = t.version
		b.order = append(b.order, t.id)
		b.evidence[t.id] = map[string]bool{}
		t = itemTicket{}
	})
	var r boardRow
	var since *string
	var ids []string
	// Correlate the same predicates used by projectItem and itemExecution
	// with the authorized ticket set, keeping a single round trip.
	q.boardRows(`SELECT w.ticket_id,p.*,x.*,w.manual_detail,
 ARRAY(SELECT repository_id::text FROM item_repositories WHERE work_item_id=w.id ORDER BY repository_id),
 coalesce((SELECT node_id FROM stage_visits WHERE work_item_id=w.id AND workflow_version_id=w.workflow_version_id AND id<>w.current_visit_id ORDER BY entered_at DESC,id DESC LIMIT 1),''),
 to_jsonb(w.responsibility_since)#>>'{}'
 FROM jsonb_each($1::jsonb) parent(key,version)
 JOIN work_items w ON w.ticket_id=parent.key::uuid AND w.workflow_version_id=(parent.version->>'workflowVersionId')::uuid
 CROSS JOIN LATERAL (`+itemProjection+` WHERE i.id=w.id FOR SHARE OF i) p
 CROSS JOIN LATERAL (`+executionSQL+`) x ORDER BY w.ticket_id,w.created_at,w.id`, []any{versions}, []any{&r.tid, &r.view, &r.blocked, &r.submitted, &r.mode, &r.assignee, &r.deps, &r.busy, &r.stopping, &r.unknown, &r.detail, &r.repos, &r.previous, &since}, func() {
		id := r.view["current"].(object)["workItemId"].(string)
		if since != nil {
			r.since = *since
		}
		row := r
		b.items[id] = &row
		b.ids[r.tid] = append(b.ids[r.tid], id)
		ids = append(ids, id)
		r = boardRow{}
	})
	var repos []string
	for _, r := range b.items {
		repos = append(repos, r.repos...)
	}
	if len(repos) > 0 {
		b.repoConfigs = map[string]object{}
		var rid string
		var config object
		q.boardRows("SELECT id,config FROM repositories WHERE id=ANY($1::uuid[]) ORDER BY id FOR SHARE", []any{repos}, []any{&rid, &config}, func() {
			b.repoConfigs[rid] = config
			config = nil
		})
	}
	for _, r := range b.items {
		var when any
		for _, dep := range r.deps {
			p := b.items[dep]
			if p == nil || p.view["state"] != "completed" || p.blocked {
				continue
			}
			if p.since == nil {
				r.since = nil
				break
			}
			// An any-join opens on the first completion, an all-join on the last.
			c := compareStart(p.since, when)
			if when == nil || r.mode == "any" && c < 0 || r.mode == "all" && c > 0 {
				when = p.since
			}
		}
		if r.since != nil && when != nil && compareStart(when, r.since) > 0 {
			r.since = when
		}
	}
	var tid, key string
	q.boardRows("SELECT a.report_id,a.id "+itemEvidenceSQL+" AND a.report_id=ANY($1::uuid[])", []any{b.order}, []any{&tid, &key}, func() { b.evidence[tid][key] = true })
	// Upstream results can reference a dispatch outside this card set.
	// Resolve its lineage separately, never treating it as a manual result.
	for _, run := range collect[string](q, "SELECT id FROM dispatch_runs") {
		b.runs[run] = true
	}
	b.loadDecisions(q, ids)
	return b
}

func (b *boardBatch) loadDecisions(q *request, ids []string) {
	var keys []string
	targets := map[string]object{}
	for _, d := range collect[object](q, decisionSelect+"work_item_id=ANY($1::uuid[]) AND (state IN ('pending','checking') OR state='approved'"+liveApproval+") ORDER BY id", ids) {
		item := d["item"].(string)
		dst := b.active
		if d["state"] == "approved" {
			dst = b.approved
		}
		dst[item] = append(dst[item], d)
		keys = append(keys, d["id"].(string))
		policy := d["policy"].(object)
		rule, _ := policy["approval"].(object)
		add := func(target object, review bool) {
			key := candidateKey(item, target, rule != nil, review)
			targets[key] = object{"item": item, "target": target, "voter": rule != nil, "review": review}
		}
		add(d["assignee"].(object), false)
		add(object{"type": "group", "id": policy["fallbackGroupId"]}, false)
		for _, raw := range asList(rule["targets"]) {
			add(raw.(object), policy["kind"] == "review")
		}
	}
	if len(keys) == 0 {
		return
	}
	b.candidates = q.resolveCandidates(targets)
	var kind, id, user string
	var data object
	q.boardRows("SELECT kind,id,data FROM decision_resources WHERE kind='base' FOR SHARE", nil, []any{&kind, &id, &data}, func() { b.resources[[2]string{kind, id}] = data })
	q.boardRows(`SELECT d.decision_id,o.user_id FROM decision_votes d JOIN workspace_members w ON w.id=d.voter_id
 JOIN organization_members o ON o.id=w.member_id WHERE decision_id=ANY($1::uuid[]) AND vote='approve' ORDER BY d.revision`, []any{keys}, []any{&id, &user}, func() { b.votes[id] = append(b.votes[id], user) })
	var voters []string
	for _, users := range b.candidates {
		voters = append(voters, users...)
	}
	members := collect[object](q, memberStampSQL+` WHERE u.id=ANY($1::uuid[]) ORDER BY u.id FOR SHARE OF u,o,w`, voters)
	for _, m := range members {
		b.stamps[m["user"].(string)] = m
	}
	var stamp float64
	q.boardRows(`SELECT id,row_version FROM repositories FOR SHARE`, nil, []any{&id, &stamp}, func() { b.resources[[2]string{"stamp", id}] = object{"stamp": stamp} })
}
