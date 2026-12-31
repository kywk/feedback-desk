package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSDLCD12Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	prefs := f.path + "/notification-preferences"
	get := func(path string) object { t.Helper(); return f.call(200, f.dev, path, "", "", nil) }
	initial := get(prefs)
	if initial["externalEnabled"] != false || initial["personal"] != nil || initial["canEditWorkspace"] != true {
		t.Fatal(initial)
	}
	tag := f.tag
	p := defaultPolicy()
	p["mergeSeconds"] = 300
	p["escalateAfterSeconds"] = 1
	body := object{"scope": "workspace", "policy": p}
	f.call(403, f.viewer, prefs, "", tag, body)
	f.call(403, f.other, prefs, "", "", nil)
	f.call(400, f.dev, prefs, "", tag, object{"scope": "workspace", "policy": nil})
	for _, bad := range []object{{"channels": []string{"email"}}, {"channels": []string{"in_app", "in_app"}}, {"topics": []string{}}, {"minimumImportance": "all"}, {"mutedUntil": "never"}, {"mergeSeconds": -1}, {"escalateAfterSeconds": 0}, {"endpointRef": id()}} {
		invalid := defaultPolicy()
		for key, value := range bad {
			invalid[key] = value
		}
		f.call(400, f.dev, prefs, "", tag, object{"scope": "personal", "policy": invalid})
	}
	f.call(428, f.dev, prefs, "", "", body)
	first := f.call(200, f.dev, prefs, "subscription", tag, body)
	if hash(first) != hash(f.call(200, f.dev, prefs, "subscription", tag, body)) {
		t.Fatal("preference replay")
	}
	f.call(412, f.dev, prefs, "", tag, body)
	p["mergeSeconds"] = 0
	f.call(409, f.dev, prefs, "subscription", tag, body)
	p["url"] = "https://invalid.invalid/"
	f.call(400, f.dev, prefs, "", tag, body)
	delete(p, "url")
	f.call(200, f.viewer, prefs, "", "", nil)
	body["scope"] = "personal"
	f.call(200, f.viewer, prefs, "", f.tag, body)
	if amount(dispatchMap(f.call(200, f.viewer, prefs, "", "", nil), "effective"), "mergeSeconds") != 0 {
		t.Fatal("personal")
	}
	body["policy"] = nil
	f.call(200, f.viewer, prefs, "", f.tag, body)
	if amount(dispatchMap(f.call(200, f.viewer, prefs, "", "", nil), "effective"), "mergeSeconds") != 300 {
		t.Fatal("inheritance")
	}
	get(f.path + "/operations/" + dispatchMap(first, "receipt")["operationId"].(string))
	path := f.path + "/tickets/" + f.tid
	manualConfirmation(t, f.path, path, f.dev, &f.tag, func(code int, method, path, auth, key, tag string, m object) object {
		return f.call(code, auth, path, key, tag, m)
	})
	get(path)
	f.call(202, f.dev, path+"/acceptance", "", f.tag, object{"outcome": "resolved"})
	report := f.path + "/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z"
	if get(report)["sdlc"] != nil {
		t.Fatal("unexpected extension")
	}
	report += "&includeSdlc=true"
	f.call(403, f.reporter, report, "", "", nil)
	metrics := func() []any { return asList(dispatchMap(get(report), "sdlc")["metrics"]) }
	history := metrics()
	if hash(history) != hash(metrics()) {
		t.Fatal("unstable replay")
	}
	for _, name := range []string{"completed", "closed", "acceptance_passed", "acceptance_rate", "stage_seconds"} {
		m := metricByName(t, history, name)
		if m["value"] == nil || name != "stage_seconds" && m["value"] != float64(1) {
			t.Fatal(m)
		}
	}
	inbox := f.path + "/inbox"
	notices := get(inbox)
	if len(asList(notices["items"])) < 3 {
		t.Fatal(notices)
	}
	merged := false
	for _, raw := range asList(notices["items"]) {
		n := raw.(object)
		if n["ticketId"] != f.tid {
			t.Fatal("cross workspace")
		}
		if len(asList(n["sourceEventIds"])) > 1 {
			merged = true
		}
	}
	if !merged {
		t.Fatal("missing merge", notices)
	}
	page := get(inbox + "?limit=1")
	next := inbox + "?cursor=" + str(page, "nextCursor")
	if len(asList(get(next)["items"])) != len(asList(notices["items"]))-1 {
		t.Fatal("pagination")
	}
	f.call(400, f.viewer, next, "", "", nil)
	for _, payload := range []string{"payload", "payload || '{\"action\":\"conflict\"}'::jsonb"} {
		f.sql(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 SELECT gen_random_uuid(),organization_id,workspace_id,receipt_id,gen_random_uuid()::text,topic,`+payload+`,now(),0,0 FROM outbox_events WHERE workspace_id=$1 AND topic='work_item.created' LIMIT 1`, f.ws)
	}
	var conflicts int
	if err := f.owner.QueryRow(t.Context(), "SELECT count(*) FROM notification_events WHERE quarantined").Scan(&conflicts); err != nil || conflicts != 1 {
		t.Fatal(conflicts, err)
	}
	f.h = handler(f.app)
	if hash(notices) != hash(get(inbox)) {
		t.Fatal("redelivery")
	}
	found := false
	for _, raw := range asList(get(f.path + "/audit?limit=100")["items"]) {
		refs := dispatchMap(raw.(object), "sdlc")
		if len(str(refs, "workItemRef")) == 64 && len(str(refs, "eventRef")) == 64 {
			found = true
		}
	}
	if !found {
		t.Fatal("audit")
	}
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,w.organization_id,w.workspace_id,w.id,'reviewer'
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.login IN ('viewer','reporter') AND w.workspace_id=$1`, f.ws)
	v := f.submit(f.approvalCard("quorum"))
	f.sql(`UPDATE decisions SET schedule=jsonb_build_array(jsonb_build_object('level',1,'at',now()-interval '1 hour')) WHERE id=$1`, pendingRef(v)["decisionId"])
	f.h = handlerWithClock(f.app, nil, func() time.Time { return time.Now().Add(time.Minute) })
	get(prefs)
	p["mutedUntil"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	f.call(200, f.dev, prefs, "", f.tag, object{"scope": "personal", "policy": p})
	for _, raw := range asList(get(inbox)["items"]) {
		if raw.(object)["escalated"] == true {
			t.Fatal("muted escalation")
		}
	}
	get(prefs)
	f.call(200, f.dev, prefs, "", f.tag, object{"scope": "personal", "policy": nil})
	results := make(chan string, 2)
	for range 2 {
		go func() {
			r := httptest.NewRequest("GET", "/api/v1"+inbox, nil)
			r.Header.Set("Authorization", "Bearer "+f.dev)
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, r)
			if w.Code != 200 {
				results <- ""
				return
			}
			results <- w.Body.String()
		}()
	}
	if a, b := <-results, <-results; a == "" || a != b {
		t.Fatal("concurrent inbox")
	}
	elevated := get(inbox)
	if hash(elevated) != hash(get(inbox)) {
		t.Fatal("duplicate escalation")
	}
	count := 0
	for _, raw := range asList(elevated["items"]) {
		if raw.(object)["escalated"] == true {
			count++
		}
	}
	if count != 1 {
		t.Fatal("escalation", elevated)
	}
	f.sql("UPDATE source_bindings SET enabled=false WHERE workspace_id=$1", f.ws)
	if metricByName(t, metrics(), "completed")["value"] != float64(0) {
		t.Fatal("revoked report")
	}
	if len(asList(get(inbox)["items"])) != 0 {
		t.Fatal("revoked")
	}
	for _, raw := range asList(get(f.path + "/audit?limit=100")["items"]) {
		if strings.TrimSpace(str(dispatchMap(raw.(object), "sdlc"), "workItemRef")) != "" {
			t.Fatal("revoked audit")
		}
	}
}

func metricByName(t *testing.T, rows []any, name string) object {
	t.Helper()
	for _, raw := range rows {
		m := raw.(object)
		if m["name"] == name && m["groupId"] == nil {
			return m
		}
	}
	t.Fatal("missing metric", name)
	return nil
}

func TestNoticeFixedWindow(t *testing.T) {
	at := time.Unix(0, 0)
	event := func(n int, priority int64) object {
		return object{"id": id(), "topic": "work_item", "ticket": "one", "time": at.Add(time.Duration(n) * time.Second).Format(time.RFC3339Nano), "window": int64(10), "priority": priority}
	}
	events := []object{event(0, 0), event(9, 2), event(10, 1)}
	a := mergeNotices(events[:1], "member")
	b := mergeNotices(events, "member")
	if len(b) != 2 || b[1].row["notificationId"] != a[0].row["notificationId"] || b[1].row["importance"] != "critical" || len(b[1].row["sourceEventIds"].([]string)) != 2 {
		t.Fatal("merge window")
	}
}

func TestSDLCD12MeteringPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		result := object{"kind": "result", "result": "COMPLETED", "receiptId": id(), "evidenceId": id(), "reasonId": id()}
		x.attest(result, object{"summary": "合成成果", "tokens": 7, "costMicros": 0, "currency": "TWD"})
		x.send(result)
		cleanup := object{"kind": "cleanup", "queryId": x.query("cleanup"), "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		x.attest(cleanup, object{})
		if x.send(cleanup)["state"] != "released" {
			t.Fatal("release")
		}
		report := f.path + "/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z&includeSdlc=true"
		summary := dispatchMap(f.call(200, x.human, report, "", "", nil), "sdlc")
		costs := asList(summary["costs"])
		if len(costs) != 1 || metricByName(t, asList(summary["metrics"]), "tokens")["value"] != float64(7) {
			t.Fatal(summary)
		}
		c := costs[0].(object)
		if c["currency"] != "TWD" || c["totalMicros"] != float64(0) || c["coverage"] != float64(1) {
			t.Fatal(c)
		}
	})
}
