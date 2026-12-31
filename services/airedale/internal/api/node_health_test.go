package api

import "testing"

func TestNodeHealthPostgres(t *testing.T) {
	dispatchFixture(t, 300, func(f *sdlcFixture, r object) {
		get := func(path string) object { t.Helper(); return f.call(200, f.dev, path, "", "", nil) }
		board := func(auth, query string) object {
			t.Helper()
			var ai object
			for _, raw := range asList(f.call(200, auth, f.path+"/board"+query, "", "", nil)["columns"]) {
				c := raw.(object)
				if c["nodeId"] == "triage" {
					ai = c
				} else if _, ok := c["health"]; ok {
					t.Fatal("human health")
				}
			}
			if ai == nil {
				t.Fatal("missing triage")
			}
			return ai
		}
		health := func(status string) object {
			t.Helper()
			rows := asList(board(f.dev, "?include=health")["health"])
			if len(rows) != 1 || rows[0].(object)["status"] != status {
				t.Fatal(status, rows)
			}
			return rows[0].(object)
		}
		if _, ok := board(f.dev, "")["health"]; ok {
			t.Fatal("implicit health")
		}
		if _, ok := board(f.viewer, "?include=health")["health"]; ok {
			t.Fatal("viewer health")
		}
		if health("unknown")["observedAt"] != nil {
			t.Fatal("fabricated observation")
		}
		f.sql("UPDATE dispatch_sources SET health_observed_at=now(),health_expires_at=now()+interval '5 minutes'")
		if v := health("busy"); amount(v, "reserved") != 1 || amount(v, "total") != 1 || v["available"] != float64(0) {
			t.Fatal(v)
		}
		for range 2 {
			tid := f.call(202, f.dev, f.path+"/tickets", "", "", object{"summary": "Waiting", "description": "synthetic"})["ticketId"]
			var item string
			if err := f.owner.QueryRow(t.Context(), "SELECT id FROM work_items WHERE ticket_id=$1", tid).Scan(&item); err != nil {
				t.Fatal(err)
			}
			claim := f.path + "/work-items/" + item + "/claim"
			expected := get(claim)["context"]
			body := object{"synthetic": true, "expected": expected, "mode": "pull", "instanceId": r["instanceId"], "key": r["key"]}
			if dispatchMap(f.call(200, f.dev, claim, "", f.tag, body), "decision")["state"] != "queued" {
				t.Fatal("queue")
			}
		}
		f.sql(`UPDATE dispatch_sources SET instance=instance||'{"status":"offline"}'`)
		offline := health("offline")
		if amount(offline, "queued") != 2 {
			t.Fatal(offline)
		}
		col := board(f.dev, "?include=health,responsibility&filter=exception&search=no-match")
		if amount(col, "count") != 0 || hash(asList(col["health"])[0]) != hash(offline) {
			t.Fatal(col)
		}
		if amount(board(f.dev, "?include=responsibility,health&filter=exception"), "count") != 5 {
			t.Fatal("exception union")
		}
		if hash(board(f.viewer, "?include=health&filter=exception")) != hash(board(f.viewer, "?filter=exception")) {
			t.Fatal("viewer leak")
		}
		overview := f.hubPath() + "/overview"
		if _, ok := f.call(200, f.viewer, overview+"?include=alerts", "", "", nil)["alerts"]; ok {
			t.Fatal("viewer alerts")
		}
		f.dev = f.renew(f.dev, f.ws)
		alerts := func() []any {
			t.Helper()
			return get(overview + "?include=alerts&kind=review&limit=1")["alerts"].([]any)
		}
		if a := alerts(); len(a) != 1 || amount(a[0].(object), "queued") != 2 || a[0].(object)["workspaceId"] != f.ws {
			t.Fatal(a)
		}
		f.sql(`UPDATE dispatch_sources SET instance=instance||jsonb_build_object('installedSkillVersionIds',$1::jsonb,'status','online') WHERE instance->>'instanceId'<>$2`, r["skillVersionIds"], r["instanceId"])
		if v := health("partial_offline"); amount(v, "total") != 2 || amount(v, "available") != 1 || amount(v, "online") != 1 {
			t.Fatal(v)
		}
		f.sql(`UPDATE dispatch_sources SET instance=instance||'{"status":"online"}'`)
		health("online")
		if len(alerts()) != 0 {
			t.Fatal("recovery")
		}
		f.sql("UPDATE dispatch_sources SET health_observed_at=now()-interval '2 minutes',health_expires_at=now()-interval '1 minute'")
		if v := health("unknown"); v["observedAt"] == nil || v["online"] != nil || v["reserved"] != nil || v["available"] != nil {
			t.Fatal(v)
		}
		// A newly published version has no cards but shares the old pool.
		publish := func() any {
			t.Helper()
			path := f.path + "/workflow/"
			rev := dispatchMap(get(path+"draft"), "draft")["draftRevision"]
			tag := f.tag
			valid := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": rev})
			if valid["valid"] != true {
				t.Fatal(valid)
			}
			return f.call(201, f.dev, path+"versions", "", tag, object{"draftRevision": rev, "validationId": valid["validationId"]})["workflowVersionId"]
		}
		latest := publish()
		f.sql(`UPDATE dispatch_sources SET instance=instance||'{"status":"offline"}',health_observed_at=now(),health_expires_at=now()+interval '5 minutes'`)
		rows := asList(board(f.dev, "?include=health")["health"])
		if len(rows) != 2 || len(alerts()) != 2 {
			t.Fatal(rows)
		}
		for _, raw := range rows {
			v := raw.(object)
			want := float64(2)
			if v["workflowVersionId"] == latest {
				want = 0
			}
			if v["shared"] != true || v["reserved"] != float64(1) || v["queued"] != want {
				t.Fatal(v)
			}
		}
		repo := id()
		f.sql("INSERT INTO repositories(organization_id,workspace_id,id,mode,config) SELECT organization_id,id,$2,'local','{}' FROM workspaces WHERE id=$1", f.ws, repo)
		f.sql("INSERT INTO item_repositories SELECT organization_id,workspace_id,id,$2 FROM work_items WHERE workspace_id=$1 AND title='Waiting'", f.ws, repo)
		for _, raw := range alerts() {
			if raw.(object)["queued"] != float64(0) {
				t.Fatal(raw)
			}
		}
		f.sql("DELETE FROM item_repositories WHERE repository_id=$1", repo)
		f.sql("REVOKE SELECT ON outbox_events FROM airedale_app")
		if v, present := get(overview + "?include=alerts")["alerts"]; !present || v != nil {
			t.Fatal("partial alerts", v)
		}
		f.sql("GRANT SELECT ON outbox_events TO airedale_app")
		// Remove only the newest synthetic snapshot's stage. The old cards
		// must keep the original binding even when the node ID is identical.
		f.sql("UPDATE workflow_versions SET dispatch='{}' WHERE id=$1", latest)
		rows = asList(board(f.dev, "?include=health")["health"])
		if len(rows) != 2 || rows[0].(object)["status"] != "unconfigured" || rows[1].(object)["status"] != "offline" || rows[1].(object)["shared"] != false || len(alerts()) != 1 {
			t.Fatal(rows)
		}
		f.sql("UPDATE dispatch_sources SET enabled=false")
		for _, raw := range asList(board(f.dev, "?include=health")["health"]) {
			if raw.(object)["workflowVersionId"] != latest && raw.(object)["status"] != "no_eligible" {
				t.Fatal(raw)
			}
		}
		f.sql("UPDATE workspaces SET auto_triage=false WHERE id=$1", f.ws)
		for _, raw := range asList(board(f.dev, "?include=health")["health"]) {
			if raw.(object)["status"] != "disabled" {
				t.Fatal(raw)
			}
		}
	})
}
