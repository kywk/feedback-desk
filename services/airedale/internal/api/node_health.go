package api

import (
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type healthKey struct{ version, node string }

type boardHealth struct {
	nodes      map[healthKey]manualStage
	waiting    map[string]object
	alerts     []object
	incomplete bool
}

type poolSample struct {
	ID                string
	Observed, Expires *time.Time
}

// Only load observations and queued receipts inside the savepoint. Failure
// to establish access or read published bindings must abort the whole request.
func (h *boardHealth) load(q *request, ids []string) (map[string]poolSample, map[healthKey]int) {
	samples := map[string]poolSample{}
	queued := map[healthKey]int{}
	err := pgx.BeginFunc(q.ctx, q.tx, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, "SELECT id,health_observed_at,health_expires_at FROM dispatch_sources WHERE id=ANY($1::uuid[])", ids)
		if err != nil {
			return err
		}
		var s poolSample
		_, err = pgx.ForEachRow(rows, []any{&s.ID, &s.Observed, &s.Expires}, func() error { samples[s.ID] = s; return nil })
		if err != nil || len(h.waiting) == 0 {
			return err
		}
		rows, err = tx.Query(q.ctx, queuedContextsSQL)
		if err != nil {
			return err
		}
		var ctx object
		_, err = pgx.ForEachRow(rows, []any{&ctx}, func() error {
			item, _ := dispatchMap(ctx, "current")["workItemId"].(string)
			if v := h.waiting[item]; v != nil && hash(ctx) == hash(v) {
				k := healthKey{dispatchMap(v, "ticket")["workflowVersionId"].(string), dispatchMap(dispatchMap(v, "current"), "visit")["nodeId"].(string)}
				queued[k]++
			}
			return nil
		})
		return err
	})
	if err != nil {
		h.incomplete = true
		return nil, nil
	}
	return samples, queued
}

func (h *boardHealth) project(q *request, columns []object, exceptions bool) {
	summaries := map[healthKey]object{}
	if len(h.nodes) > 0 && (q.board.native != "" || len(q.board.external) > 0) {
		summaries = h.summaries(q)
	}
	for _, col := range columns {
		abnormal := map[string]bool{}
		node := col["nodeId"].(string)
		if col["processor"] == "ai" {
			var health []object
			for _, version := range col["versionIds"].([]string) {
				v := summaries[healthKey{version, node}]
				if v == nil {
					continue
				}
				health = append(health, v)
				if v["status"] == "offline" || v["status"] == "partial_offline" {
					abnormal[version] = true
					h.alerts = append(h.alerts, object{"workspaceId": q.ws, "workflowVersionId": version, "nodeId": node, "status": v["status"], "queued": v["queued"]})
				}
			}
			if len(health) > 0 {
				col["health"] = health
			}
		}
		if exceptions {
			cards := slices.DeleteFunc(col["cards"].([]object), func(card object) bool {
				affected := card["state"] != "completed" && abnormal[dispatchMap(card, "ticket")["workflowVersionId"].(string)]
				return !affected && !matchesCard(card, "exception", "", "")
			})
			col["cards"], col["count"] = cards, len(cards)
		}
	}
}

func (h *boardHealth) summaries(q *request) map[healthKey]object {
	out := map[healthKey]object{}
	bindings := []string{q.board.native}
	for _, e := range q.board.external {
		bindings = append(bindings, e.binding.ID)
	}
	var enabled bool
	check(q.row(`SELECT auto_triage AND NOT EXISTS(SELECT FROM analysis_policies WHERE NOT policy @> '{"enabled":true}')
 AND EXISTS(SELECT FROM source_bindings WHERE id::text=ANY($2::text[]) AND enabled AND (kind='native' OR config @> '{"autoTriage":true}'))
 FROM workspaces WHERE id=$1`, q.ws, bindings).Scan(&enabled))
	var versions, rules []string
	for k, n := range h.nodes {
		rules = append(rules, n.RuleVersionIDs...)
		versions = append(versions, k.version)
		out[k] = object{"workflowVersionId": k.version, "status": "disabled", "observedAt": nil, "expiresAt": nil, "online": nil, "total": nil, "reserved": nil, "capacity": nil, "available": nil, "shared": nil, "queued": nil}
	}
	if !enabled {
		return out
	}
	activeRules := map[string]bool{}
	if len(rules) > 0 {
		for _, rule := range collect[string](q, "SELECT id FROM workflow_resource_versions WHERE kind='rule' AND state='active' AND id=ANY($1::uuid[])", rules) {
			activeRules[rule] = true
		}
	}
	stages := q.one("SELECT coalesce(jsonb_object_agg(id,dispatch),'{}') FROM workflow_versions WHERE id=ANY($1::uuid[])", versions)
	c := dispatchCatalog{settings: q.one("SELECT coalesce((SELECT settings FROM dispatch_settings),'{}')"), sources: map[string]object{}, skills: map[string]object{}}
	c.loadBindings(q, true)
	pools := map[healthKey]map[string]object{}
	uses := map[string]int{}
	ids := []string{}
	for k, n := range h.nodes {
		stage := dispatchMap(dispatchMap(stages, k.version), k.node)
		if stage == nil || stage["nodeId"] != k.node || hash(stage["roles"]) != hash(n.Processor.Roles) || hash(stage["skillVersionIds"]) != hash(n.Processor.SkillVersionIDs) {
			out[k]["status"] = "unconfigured"
			continue
		}
		out[k]["status"] = "no_eligible"
		if len(n.Processor.Roles) == 0 || slices.ContainsFunc(n.RuleVersionIDs, func(id string) bool { return !activeRules[id] }) {
			continue
		}
		pool := map[string]object{}
		for id, src := range c.sources {
			if src["bound"] != true {
				continue
			}
			if reasons, _ := c.bindingReasons(stage, src); len(reasons) != 0 {
				continue
			}
			instance := dispatchMap(src, "instance")["instanceId"].(string)
			if pool[instance] != nil {
				continue
			}
			pool[instance] = src
			if uses[instance] == 0 {
				ids = append(ids, id)
			}
			uses[instance]++
		}
		if len(pool) > 0 {
			pools[k] = pool
		}
	}
	samples, queued := h.load(q, ids)
	now := q.runTime()
	for k, v := range out {
		if queued != nil {
			v["queued"] = queued[k]
		}
		if pool := pools[k]; len(pool) > 0 {
			summarizePool(v, pool, uses, samples, now)
		}
	}
	return out
}

func summarizePool(v object, pool map[string]object, uses map[string]int, samples map[string]poolSample, now time.Time) {
	var latest, first *time.Time
	var reserved, capacity, available int64
	online := 0
	shared, unknown := false, false
	for id, src := range pool {
		shared = shared || uses[id] > 1
		i := dispatchMap(src, "instance")
		s := samples[src["id"].(string)]
		if s.Observed != nil && !s.Observed.After(now) && (latest == nil || s.Observed.After(*latest)) {
			latest = s.Observed
		}
		if s.Expires != nil && (first == nil || s.Expires.Before(*first)) {
			first = s.Expires
		}
		slots, held := amount(i, "capacity"), amount(i, "reserved")
		if s.Observed == nil || s.Observed.After(now) || s.Expires == nil || !s.Expires.After(now) || slots <= 0 {
			unknown = true
		}
		reserved += held
		capacity += slots
		switch i["status"] {
		case "online":
			online++
			available += max(0, slots-held)
		case "busy":
			online++
		case "offline":
		default:
			unknown = true
		}
	}
	v["observedAt"], v["expiresAt"], v["shared"] = latest, first, shared
	if unknown {
		v["status"] = "unknown"
		return
	}
	v["total"], v["online"], v["reserved"], v["capacity"], v["available"] = len(pool), online, reserved, capacity, available
	switch {
	case online == 0:
		v["status"] = "offline"
	case online < len(pool):
		v["status"] = "partial_offline"
	case available == 0:
		v["status"] = "busy"
	default:
		v["status"] = "online"
	}
}
