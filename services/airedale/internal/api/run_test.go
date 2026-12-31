package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type runFixture struct {
	*sdlcFixture
	path, org, human string
	now              time.Time
	reservation      object
}

func monitorFixture(f *sdlcFixture, r object) *runFixture {
	x := &runFixture{sdlcFixture: f, path: f.path + "/runs/" + r["runId"].(string), reservation: r, human: token()}
	if err := f.owner.QueryRow(f.t.Context(), "SELECT organization_id,(monitor#>>'{Clock,startedAt}')::timestamptz FROM dispatch_runs WHERE id=$1", r["runId"]).Scan(&x.org, &x.now); err != nil {
		f.t.Fatal(err)
	}
	f.sql("INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id) SELECT $1,user_id,kind,$2,expires_at,organization_id,workspace_id FROM credentials WHERE digest=$3", id(), digest(x.human), digest(f.dev))
	f.h = handlerWithClock(f.app, nil, func() time.Time { return x.now })
	return x
}
func (x *runFixture) scan(restart bool) {
	x.t.Helper()
	if restart {
		exe, err := os.Executable()
		if err != nil {
			x.t.Fatal(err)
		}
		cmd := exec.CommandContext(x.t.Context(), exe, "-test.run=^TestRunRestartProcess$")
		cmd.Env = append(os.Environ(), "S6_RESTART_AT="+x.now.Format(time.RFC3339Nano), "S6_ORG="+x.org, "S6_WS="+x.ws)
		if out, err := cmd.CombinedOutput(); err != nil {
			x.t.Fatalf("restart: %v %s", err, out)
		}
		x.h = handlerWithClock(x.app, nil, func() time.Time { return x.now })
		return
	}
	if err := ScanRuns(x.t.Context(), x.app, x.org, x.ws, x.now, restart); err != nil {
		x.t.Fatal(err)
	}
}
func (x *runFixture) get() object { x.t.Helper(); return x.call(200, x.dev, x.path, "", "", nil) }
func (x *runFixture) body(d, s object) object {
	return object{"synthetic": true, "expected": dispatchMap(d, "run")["context"], "leaseId": d["leaseId"], "reservation": x.reservation, "sequence": amount(d, "lastSequence") + 1, "signal": s}
}
func (x *runFixture) send(s object) object {
	x.t.Helper()
	d := x.get()
	return dispatchMap(x.call(200, x.dev, x.path+"/events", "", x.tag, x.body(d, s)), "run")
}
func (x *runFixture) attest(s, facts object) {
	key := s["evidenceId"]
	if key == nil {
		key = id()
	}
	x.sql("INSERT INTO dispatch_evidence SELECT organization_id,workspace_id,$2,id,reservation,acceptance,$3,$4 FROM dispatch_runs WHERE id=$1", x.reservation["runId"], key, s, facts)
}
func (x *runFixture) query(kind string) any {
	a := asList(x.get()["events"])
	for _, e := range slices.Backward(a) {
		if e.(object)["kind"] == kind+"_requested" {
			return e.(object)["queryId"]
		}
	}
	x.t.Fatal("no query", kind)
	return nil
}
func TestRunRestartProcess(t *testing.T) {
	if os.Getenv("S6_RESTART_AT") == "" || os.Getenv("AIREDALE_SDLC_EMPTY_DB") != "1" {
		t.Skip("isolated restart helper")
	}
	now, err := time.Parse(time.RFC3339Nano, os.Getenv("S6_RESTART_AT"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.New(t.Context(), "host=/var/run/postgresql dbname=airedale user=airedale_app")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := ScanRuns(t.Context(), p, os.Getenv("S6_ORG"), os.Getenv("S6_WS"), now, true); err != nil {
		t.Fatal(err)
	}
}
func TestSDLCD08Postgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		d := x.get()
		if d["leaseId"] == nil || dispatchMap(d, "run")["state"] != "running" {
			t.Fatal(d)
		}
		beat := object{"kind": "heartbeat"}
		b := x.body(d, beat)
		key, tag := id(), x.tag
		x.call(428, x.dev, x.path+"/events", "", "", b)
		first := x.call(200, x.dev, x.path+"/events", key, tag, b)
		if hash(first) != hash(x.call(200, x.dev, x.path+"/events", key, tag, b)) {
			t.Fatal("replay")
		}
		x.call(409, x.dev, x.path+"/events", "", tag, b)
		x.call(200, x.dev, f.path+"/operations/"+dispatchMap(first, "receipt")["operationId"].(string), "", "", nil)
		var last object
		for i := 1; i <= 24; i++ {
			x.now = x.now.Add(30 * time.Second)
			x.send(beat)
			if i%6 == 0 {
				last = object{"kind": "progress", "source": "test", "evidenceId": id()}
				x.attest(last, object{"content": id()})
				if x.send(last)["state"] != "running" {
					t.Fatal(i)
				}
			}
		}
		for i := 1; i <= 40; i++ {
			x.now = x.now.Add(30 * time.Second)
			if i == 40 {
				break
			}
			v := x.send(beat)
			if i == 20 && v["state"] != "warning" {
				t.Fatal(v)
			}
			if i%6 == 0 {
				x.send(last)
			}
		}
		x.scan(true)
		v := dispatchMap(x.get(), "run")
		if dispatchMap(v, "incident")["reason"] != "no_progress" || v["decision"] == nil {
			t.Fatal(v)
		}
	})
}
func TestSDLCD09Postgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		d := x.get()
		lease := dispatchMap(dispatchMap(d, "run"), "clock")["leaseExpiresAt"]
		if x.call(200, x.human, x.path, "", "", nil)["leaseId"] != nil {
			t.Fatal("leaked lease")
		}
		x.call(403, x.human, x.path+"/events", "", x.tag, x.body(d, object{"kind": "heartbeat"}))
		x.now = x.now.Add(90 * time.Second)
		x.scan(false)
		s := object{"kind": "probe", "queryId": x.query("probe"), "evidenceId": id(), "status": "running"}
		x.attest(s, object{})
		v := x.send(s)
		if v["state"] != "running" || dispatchMap(v, "clock")["leaseExpiresAt"] != lease {
			t.Fatal(v)
		}
		x.now = x.now.Add(30 * time.Second)
		x.scan(true)
		d = x.get()
		if x.call(409, x.dev, x.path+"/events", "", x.tag, x.body(d, object{"kind": "heartbeat"}))["code"] != "lease_lost" {
			t.Fatal("late beat")
		}
		s = object{"kind": "cleanup", "queryId": x.query("cleanup"), "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		if x.send(s)["state"] != "pending" {
			t.Fatal("unverified")
		}
		x.scan(true)
		if dispatchMap(x.get(), "run")["state"] != "pending" {
			t.Fatal("restart released")
		}
		x.attest(s, object{})
		x.scan(true)
		x.scan(true)
		v = dispatchMap(x.get(), "run")
		if v["state"] != "released" || dispatchMap(v, "stop")["state"] != "stopped" || len(asList(v["allowedActions"])) != 0 {
			t.Fatal(v)
		}
		var ok bool
		if err := f.owner.QueryRow(t.Context(), "SELECT reserved=0 AND (SELECT acceptance IS NOT NULL AND released_at IS NOT NULL FROM dispatch_runs) FROM dispatch_budget").Scan(&ok); err != nil || !ok {
			t.Fatal(err, ok)
		}
		card := f.call(200, f.dev, f.path+"/work-items/"+dispatchMap(dispatchMap(v, "context"), "current")["workItemId"].(string), "", "", nil)
		if card["state"] != "needs_help" || len(asList(dispatchMap(card, "detail")["stops"])) != 1 {
			t.Fatal(card)
		}
	})
}

func TestRunControlPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		getHuman := func() object { return dispatchMap(x.call(200, x.human, x.path, "", "", nil), "run") }
		list := x.call(200, x.human, f.path+"/runs", "", "", nil)
		if len(asList(list["runs"])) != 1 || len(asList(list["instances"])) < 1 {
			t.Fatal(list)
		}
		d := x.get()
		beat := x.body(d, object{"kind": "heartbeat"})
		etag := x.tag
		// Two different keys compete for the same sequence and ETag.
		codes := make(chan int, 2)
		for range 2 {
			go func() {
				raw, _ := json.Marshal(beat)
				req := httptest.NewRequest("POST", "/api/v1"+x.path+"/events", bytes.NewReader(raw))
				req.Header.Set("Authorization", "Bearer "+x.dev)
				req.Header.Set("If-Match", etag)
				req.Header.Set("Idempotency-Key", id())
				w := httptest.NewRecorder()
				x.h.ServeHTTP(w, req)
				codes <- w.Code
			}()
		}
		if a, b := <-codes, <-codes; !(a == 200 && b == 409 || a == 409 && b == 200) {
			t.Fatal(a, b)
		}
		act := func(action string) object {
			t.Helper()
			v := getHuman()
			body := object{"synthetic": true, "expected": v["context"], "attemptId": r["attemptId"], "action": action}
			key, tag := id(), x.tag
			first := x.call(200, x.human, x.path+"/actions", key, tag, body)
			if hash(first) != hash(x.call(200, x.human, x.path+"/actions", key, tag, body)) {
				t.Fatal("control replay")
			}
			return dispatchMap(first, "run")
		}
		if act("stop")["state"] != "pending" {
			t.Fatal("stop")
		}
		if act("reconcile")["state"] != "pending" {
			t.Fatal("blind release")
		}
		s := object{"kind": "cleanup", "queryId": x.query("cleanup"), "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		x.attest(s, object{})
		if x.send(s)["state"] != "released" {
			t.Fatal("cleanup")
		}
		if !slices.Equal(stringList(getHuman()["allowedActions"]), []string{"reassign"}) {
			t.Fatal(getHuman())
		}
		if len(asList(act("reassign")["allowedActions"])) != 0 {
			t.Fatal("reassign")
		}
		v := getHuman()
		item := dispatchMap(dispatchMap(v, "context"), "current")["workItemId"].(string)
		path := f.path + "/work-items/" + item + "/claim"
		claim := x.call(200, x.dev, path, "", "", nil)
		out := x.call(200, x.dev, path, "", x.tag, object{"synthetic": true, "expected": claim["context"], "mode": "pull", "instanceId": r["instanceId"], "key": r["key"]})
		next := dispatchMap(dispatchMap(out, "decision"), "reservation")
		if next == nil || next["attemptId"] == r["attemptId"] {
			t.Fatal(out)
		}
	})
}

func TestRunDeadlinePostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		start := x.now
		for i := 1; i < 120; i++ {
			x.now = start.Add(time.Duration(i) * 30 * time.Second)
			v := x.send(object{"kind": "heartbeat"})
			if v["state"] != "running" {
				t.Fatal(i, v)
			}
			if i%10 == 0 {
				s := object{"kind": "progress", "source": "checkpoint", "evidenceId": id()}
				x.attest(s, object{})
				x.send(s)
			}
		}
		d := x.get()
		x.now = start.Add(time.Hour)
		out := x.call(409, x.dev, x.path+"/events", "", x.tag, x.body(d, object{"kind": "heartbeat"}))
		if out["code"] != "lease_lost" {
			t.Fatal(out)
		}
		if dispatchMap(dispatchMap(x.get(), "run"), "incident")["reason"] != "deadline" {
			t.Fatal("hard deadline")
		}
	})
}

func TestRunResultPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		x.scan(true)
		result := object{"kind": "result", "result": "COMPLETED", "receiptId": id(), "evidenceId": id(), "reasonId": id()}
		probe := object{"kind": "probe", "status": "completed", "queryId": x.query("probe"), "evidenceId": id()}
		x.attest(probe, object{"result": result})
		v := x.send(probe)
		if v["state"] != "verifying" {
			t.Fatal(v)
		}
		x.attest(result, object{"summary": "合成成果"})
		x.scan(true)
		v = dispatchMap(x.get(), "run")
		if v["state"] != "pending" {
			t.Fatal(v)
		}
		path := f.path + "/work-items/" + dispatchMap(dispatchMap(v, "context"), "current")["workItemId"].(string)
		card := func() object { return x.call(200, x.human, path, "", "", nil) }
		if card()["state"] != "stopping" {
			t.Fatal("premature acceptance")
		}
		s := object{"kind": "cleanup", "queryId": x.query("cleanup"), "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		x.attest(s, object{})
		if x.send(s)["state"] != "released" {
			t.Fatal("cleanup")
		}
		c := card()
		if c["state"] != "completed" || len(asList(dispatchMap(c, "detail")["results"])) != 1 {
			t.Fatal(c)
		}
		report := f.path + "/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z&includeSdlc=true"
		read := func() object { return dispatchMap(f.call(200, x.human, report, "", "", nil), "sdlc") }
		summary := read()
		rows := asList(summary["metrics"])
		costs := asList(summary["costs"])
		if metricByName(t, rows, "agent_successes")["value"] != float64(1) || metricByName(t, rows, "skill_uses")["value"] != float64(1) || len(costs) != 1 {
			t.Fatal(summary)
		}
		cost := costs[0].(object)
		if cost["totalMicros"] != nil || cost["knownMicros"] != nil || cost["unknown"] != float64(1) || cost["coverage"] != float64(0) {
			t.Fatal(cost)
		}
		if hash(summary) != hash(read()) {
			t.Fatal("unstable history")
		}
		f.sql("UPDATE dispatch_sources SET enabled=false WHERE workspace_id=$1", f.ws)
		if len(asList(read()["costs"])) != 0 {
			t.Fatal("revoked run")
		}
	})
}

func TestRunTakeoverPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		d := x.get()
		beat := x.body(d, object{"kind": "heartbeat"})
		tag := x.tag
		item := dispatchMap(dispatchMap(dispatchMap(d, "run"), "context"), "current")["workItemId"].(string)
		path := f.path + "/work-items/" + item
		v := dispatchMap(f.decisionAct(path, 200, object{"action": "takeover", "reason": "合成接手"}), "item")
		if v["state"] != "stopping" {
			t.Fatal(v)
		}
		ref := pendingRef(v)
		if x.call(409, x.dev, x.path+"/events", "", tag, beat)["code"] != "lease_lost" {
			t.Fatal("old writer")
		}
		d = x.get()
		if hash(dispatchMap(d, "run")["decision"]) != hash(ref) {
			t.Fatal(d)
		}
		cleanup := object{"kind": "cleanup", "queryId": x.query("cleanup"), "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		x.attest(cleanup, object{})
		if x.send(cleanup)["state"] != "released" {
			t.Fatal("release")
		}
		v = dispatchMap(f.decisionAct(path, 200, object{"action": "reconcile", "reason": "核實"}), "item")
		if v["processor"] != "human" || pendingRef(v)["decisionId"] != ref["decisionId"] {
			t.Fatal(v)
		}
	})
}

func TestRunLimits(t *testing.T) {
	now := time.Now()
	p := object{"heartbeatSeconds": 30, "missedHeartbeats": 3, "leaseSeconds": 120, "warnSeconds": 600, "stallSeconds": 1200, "timeoutSeconds": 3600, "maxRetries": 2, "sameErrorLimit": 3, "unchangedFailureLimit": 2, "roundTripLimit": 2, "toolLimit": 2, "maxDepth": 2, "tokenLimit": 20, "costLimitMicros": 500}
	for _, k := range []string{"leaseSeconds", "warnSeconds"} {
		n := p[k]
		if k == "leaseSeconds" {
			p[k] = 90
		} else {
			p[k] = 1200
		}
		if validRunPolicy(p) {
			t.Fatal(k)
		}
		p[k] = n
	}
	for _, tc := range []struct {
		field  string
		n      int
		reason string
	}{
		{"sameErrors", 3, "repeated_error"}, {"roundTrips", 2, "round_trips"}, {"toolCalls", 2, "tools"}, {"depth", 3, "depth"}, {"retries", 3, "retries"}, {"tokens", 20, "tokens"}, {"costMicros", 500, "cost"},
	} {
		m := newMonitor(p, nil, id())
		m.Usage[tc.field] = tc.n
		if _, reason := m.limit(); reason != tc.reason {
			t.Fatal(tc, reason)
		}
	}
	m := newMonitor(p, nil, id())
	m.accept(now, id())
	for i, want := range []string{"", "unchanged_test"} {
		changed := m.account(now, object{"kind": "progress", "source": "test", "evidenceId": id()}, object{"content": "same", "failed": true})
		if changed != (i == 0) {
			t.Fatal("duplicate progress")
		}
		if _, why := m.limit(); why != want {
			t.Fatalf("failure %d: got %q, want %q", i+1, why, want)
		}
	}
}

func TestRunPolicyPostgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		d := x.get()
		resources := f.path + "/agent-resources"
		p := dispatchMap(x.call(200, x.human, resources, "", "", nil), "policy")
		delete(p, "organizationConcurrency")
		delete(p, "organizationCostMicros")
		proposed := dispatchMap(d, "policy")
		p["runPolicy"] = proposed
		proposed["leaseSeconds"] = 90
		request := object{"action": "set_policy", "policy": p}
		tag := x.tag
		x.call(400, x.human, resources+"/preview", "", tag, request)
		proposed["leaseSeconds"] = 180
		proposed["warnSeconds"] = 1200
		x.call(400, x.human, resources+"/preview", "", tag, request)
		proposed["warnSeconds"] = 900
		proposed["timeoutSeconds"] = 7200
		preview := x.call(200, x.human, resources+"/preview", "", tag, request)
		x.call(200, x.human, resources+"/apply", "", tag, object{"confirmed": true, "previewId": preview["previewId"]})
		current := x.get()
		if amount(dispatchMap(current, "policy"), "leaseSeconds") != 120 || hash(dispatchMap(d, "run")["clock"]) != hash(dispatchMap(current, "run")["clock"]) {
			t.Fatal("extended clock")
		}
		signal := object{"kind": "progress", "source": "test", "evidenceId": id()}
		x.attest(signal, object{"content": "proof", "tokens": 5})
		v := x.send(signal)
		if amount(dispatchMap(v, "usage"), "tokens") != 5 {
			t.Fatal(v)
		}
		x.sql("DELETE FROM dispatch_evidence WHERE id=$1", signal["evidenceId"])
		if d := x.get(); d["latestEvidenceId"] != nil || slices.ContainsFunc(asList(d["events"]), func(e any) bool { return dispatchMap(e.(object), "signal")["evidenceId"] == signal["evidenceId"] }) {
			t.Fatal("withdrawn evidence")
		}
		x.sql("UPDATE credentials SET revoked_at=clock_timestamp() WHERE digest=$1", digest(x.dev))
		x.scan(true)
		x.call(401, x.dev, x.path, "", "", nil)
		v = dispatchMap(x.call(200, x.human, x.path, "", "", nil), "run")
		if v["state"] != "pending" || !slices.Equal(stringList(v["allowedActions"]), []string{"reconcile"}) {
			t.Fatal(v)
		}
	})
}
