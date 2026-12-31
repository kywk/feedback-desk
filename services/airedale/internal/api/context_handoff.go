package api

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const handoffLists = "done remaining decisions files branches commits verification blockers openQuestions nextSteps"

func validateHandoff(c object) {
	workflowFields(c, "goal environment artifacts sources "+handoffLists, "")
	contextText(c, "goal")
	contextText(c, "environment")
	for _, k := range strings.Fields(handoffLists) {
		for _, v := range workflowList(c[k]) {
			contextText(object{"value": v}, "value")
		}
	}
	sourceList(c["sources"])
	if len(workflowList(c["artifacts"])) > 0 {
		for _, v := range sourceList(c["artifacts"]) {
			require(v.(object)["kind"] == "artifact", 400)
		}
	}
}
func handoffText(h object) string {
	c := dispatchMap(h, "content")
	var b strings.Builder
	b.WriteString("# " + c["goal"].(string) + "\n\n" + c["environment"].(string))
	for _, k := range strings.Fields(handoffLists + " artifacts sources") {
		for i, v := range asList(c[k]) {
			if i == 0 {
				b.WriteString("\n\n## " + k)
			}
			text, ok := v.(string)
			if !ok {
				raw, err := json.Marshal(v)
				check(err)
				text = string(raw)
			}
			b.WriteString("\n- " + text)
		}
	}
	return b.String()
}
func (q *request) lastHandoff(run string) object {
	return q.one("SELECT (SELECT body FROM context_records WHERE run_id=$1 AND kind='handoff' ORDER BY (body->>'revision')::bigint DESC LIMIT 1)", run)
}
func (x *runRecord) trustedEvidence(q *request) (string, string) {
	latest, checkpoint := "", ""
	for _, e := range slices.Backward(x.Events) {
		s := dispatchMap(e, "signal")
		if s == nil || s["kind"] != "result" && e["effectiveProgress"] != true {
			continue
		}
		if x.proof(q, s) == nil {
			continue
		}
		if s["evidenceId"] == x.Latest {
			latest = x.Latest
		}
		if s["source"] == "checkpoint" {
			checkpoint = s["evidenceId"].(string)
			break
		}
	}
	return latest, checkpoint
}
func (x *runRecord) makeHandoff(q *request, trigger string, c object) object {
	latest, checkpoint := x.trustedEvidence(q)
	old := q.lastHandoff(x.id)
	if c == nil {
		c = object{"goal": "完成目前工作項目", "environment": "synthetic", "artifacts": []any{}, "sources": []any{}}
		for _, k := range strings.Fields(handoffLists) {
			c[k] = []any{}
		}
		if title, ok := x.view["title"].(string); ok && !unsafeText.MatchString(title) && utf8.RuneCountInString(title) <= 2048 {
			c["goal"] = title
		}
		if old != nil && q.lineage().handoff(old) {
			c = dispatchMap(old, "content")
		}
		if latest != "" {
			c["done"] = append(asList(c["done"]), "已核對最近執行證據")
		}
		if x.Stop != nil && x.Stop["state"] != "stopped" {
			c["blockers"] = append(asList(c["blockers"]), "停止、容量與副作用仍待查核")
		}
		c["nextSteps"] = append(asList(c["nextSteps"]), "核對最新授權與輸入，依允許的操作接續")
	}
	h := object{"versionId": id(), "revision": amount(old, "revision") + 1, "createdAt": x.now, "contextVersionId": x.reservation["contextVersionId"], "runRevision": x.Revision, "trigger": trigger, "content": c}
	refs := []any{sourceRef("run", x.id, 1)}
	if latest != "" {
		h["latestEvidenceId"] = latest
		refs = append(refs, sourceRef("evidence", latest, 1))
	}
	if checkpoint != "" {
		h["checkpointId"] = checkpoint
		refs = append(refs, sourceRef("evidence", checkpoint, 1))
	}
	c["sources"] = unionSources(asList(c["sources"]), refs)
	return h
}
func (x *runRecord) autoHandoff(q *request) {
	if x.reservation["contextVersionId"] == nil {
		return
	}
	trigger := "pause"
	if x.Intent == "complete" {
		trigger = "finish"
	} else if x.Intent == "stop" {
		trigger = "reassign"
	}
	h := x.makeHandoff(q, trigger, nil)
	q.appendRecord("handoff", h["versionId"], x.id, h)
}
func runHandoff(q *request) {
	x := q.checkedRun()
	old := q.lastHandoff(x.id)
	out := object{"runId": x.id, "attemptId": x.reservation["attemptId"], "expected": x.context, "status": "empty"}
	if x.Stop != nil {
		out["stop"] = x.Stop
	}
	if old != nil {
		out["status"] = "restricted"
		if q.lineage().handoff(old) {
			out["status"], out["handoff"] = "available", old
		}
	}
	q.output = out
	latest, checkpoint := x.trustedEvidence(q)
	q.tag(q.actor, q.roles, x.source, x.Revision, out, latest, checkpoint)
	if q.r.Method == "GET" {
		return
	}
	m := q.input
	action := workflowEnum(m, "action", "save rebuild")
	keys := "action expected attemptId contextVersionId"
	trigger := "interruption"
	var content object
	if action == "save" {
		workflowFields(m, keys+" trigger content", "")
		trigger = workflowEnum(m, "trigger", "finish pause reassign session_switch")
		content = workflowObject(m["content"])
		validateHandoff(content)
		require(x.adapter(q) && x.valid && x.Stop == nil && x.Clock != nil && x.now.Before(x.Clock.Lease) && (x.State == "running" || x.State == "warning"), 409)
		require(q.lineage().all(unionSources(asList(content["sources"]), asList(content["artifacts"]))), 404)
	} else {
		workflowFields(m, keys+" runRevision", "")
		sdlcPositive(m, "runRevision")
		require(x.controller && q.humanContext(), 403)
		require(x.Revision == amount(m, "runRevision"), 412)
		require(latest != "" && x.latest && x.sameInput() && x.State != "released" && (x.Stop != nil || x.State == "probing" || x.State == "verifying"), 409)
	}
	require(sdlcID(m, "contextVersionId") == x.reservation["contextVersionId"] && sdlcID(m, "attemptId") == x.reservation["attemptId"] && hash(m["expected"]) == hash(x.context), 412)
	require(q.lineage().run(x.id), 404)
	if !q.contextWrite(x.id) {
		require(q.lineage().handoff(q.recordBody("handoff", q.output["versionId"])), 404)
		return
	}
	h := x.makeHandoff(q, trigger, content)
	require(q.lineage().handoff(h), 404)
	q.appendRecord("handoff", h["versionId"], x.id, h)
	q.outcome("handoff.recorded", h["versionId"], h["revision"], x)
}
func markdownExchange(q *request) {
	q.contextAccess()
	require(q.humanContext(), 403)
	l := q.lineage()
	targets := []object{}
	texts := map[string]string{}
	for _, kind := range []string{"rule", "memory", "handoff"} {
		for _, m := range q.contextVersions(kind) {
			k := m["versionId"].(string)
			var text string
			if kind == "handoff" {
				if !q.editor() || !l.handoff(m) {
					continue
				}
				text = handoffText(m)
			} else {
				if !l.allowed(sourceRef(kind, k, 1)) {
					continue
				}
				if scope := dispatchMap(m, "scope"); scope["layer"] == "work_item" && !l.item(scope["workItemId"]) {
					continue
				}
				text = m["markdown"].(string)
			}
			if utf8.RuneCountInString(text) > 65536 || unsafeText.MatchString(text) {
				continue
			}
			target := object{"kind": kind, "versionId": k}
			targets = append(targets, target)
			texts[hash(target)] = text
		}
	}
	q.output = object{"targets": targets}
	q.tag(q.actor, q.roles, targets, texts)
	if q.r.Method == "GET" {
		return
	}
	workflowFields(q.input, "target format", "")
	require(q.input["format"] == "markdown", 400)
	t := workflowObject(q.input["target"])
	workflowFields(t, "kind versionId", "")
	workflowEnum(t, "kind", "rule memory handoff")
	key := sdlcID(t, "versionId")
	text := texts[hash(t)]
	require(text != "", 404)
	if q.contextWrite(key) {
		q.output = object{"target": t}
		q.recordWorkflow("markdown.exported", object{"versionId": key}, "")
	}
	q.output["markdown"] = text
}
