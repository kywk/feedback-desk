package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	corgi "github.com/kywk/corgi/sdks/go"
	"github.com/whippet/corgi/internal/artifact"
	"github.com/whippet/corgi/internal/billing"
	"github.com/whippet/corgi/internal/catalog"
	"github.com/whippet/corgi/internal/identity"
	"github.com/whippet/corgi/internal/platform/config"
	"github.com/whippet/corgi/internal/platform/crypto"
	"github.com/whippet/corgi/internal/platform/database"
	"github.com/whippet/corgi/internal/platform/httpkit"
	"github.com/whippet/corgi/internal/platform/redis"
	"github.com/whippet/corgi/internal/scheduler"
	"github.com/whippet/corgi/internal/scheduler/dispatch"
	"github.com/whippet/corgi/internal/scheduler/outbound"
)

// Fixture wiring follows the pinned Corgi TestGatewaySeam2And3E2E.
func TestR13(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	dsn := os.Getenv("GATEWAY_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("GATEWAY_TEST_REDIS_ADDR") == "" {
		t.Fatal("isolated stores required")
	}
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rdb := openTestRedis(t)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ids := identity.New(db)
	must(ids.PutWorkspace(ctx, identity.Workspace{ID: "w", Name: "Workspace", Enabled: true}))
	cat := catalog.Store{Pool: db}
	must(cat.CreateProject(ctx, catalog.Project{Scope: catalog.Scope{WorkspaceID: "w", ProjectID: "proj-1"}, Slug: "proj-1", Name: "Proj 1", Enabled: true}))
	must(ids.PutClient(ctx, identity.AccessClient{WorkspaceID: "w", ClientID: "c1", Name: "Consumer", Enabled: true}))
	must(ids.ReplaceGrants(ctx, identity.ClientRef{WorkspaceID: "w", ClientID: "c1"}, []string{"proj-1"}))
	apiKey, err := ids.IssueKey(ctx, identity.APIKey{ClientRef: identity.ClientRef{WorkspaceID: "w", ClientID: "c1"}, KeyID: "k1", Projects: []string{"proj-1"}})
	must(err)

	for _, actor := range []string{"publisher", "reviewer"} {
		must(ids.CreateAdmin(ctx, identity.AdminUser{ID: actor, Login: actor, Enabled: true}))
		must(ids.SetRole(ctx, actor, identity.Assignment{Scope: identity.Scope{WorkspaceID: "w"}, Role: "workspace admin"}))
	}

	_, signKey, err := ed25519.GenerateKey(nil)
	must(err)
	secret := make([]byte, 32)
	_, err = rand.Read(secret)
	must(err)
	kr, err := crypto.NewKeyRing(1, map[int][]byte{1: secret})
	must(err)
	allow, err := httpkit.ParseUpstreamAllowlist("127.0.0.1")
	must(err)
	bills, err := billing.New(db, kr.ActiveKey())
	must(err)
	objs, err := artifact.OpenLocal(t.TempDir())
	must(err)
	defer objs.Close()

	engine := &scheduler.Engine{DB: db, Sessions: redis.Sessions{Client: rdb}, Key: signKey, KeyID: "gw-k1", TaskTimeout: time.Hour}
	hub, err := outbound.NewHub(outbound.HubConfig{
		Redis: rdb, Engine: engine, Catalog: cat, Billing: bills, Objects: objs, DB: db,
		AckTimeout: 2 * time.Second, PollTimeout: 5 * time.Second,
	})
	must(err)
	dStore := dispatch.NewStore(db)
	dSvc, err := dispatch.NewService(dispatch.Config{
		Store: dStore, Engine: engine, Outbound: hub, Billing: bills,
		Direct: newDirectRunner(kr, allow, 0), Redis: rdb, TaskTimeout: time.Hour,
	})
	must(err)
	hub.OnDispatchRoster = dSvc.HandleRoster
	hub.OnManagerRequest = dSvc.HandleManagerRequest

	hubDone := make(chan error, 1)
	go func() { hubDone <- hub.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-hubDone })

	srv := httptest.NewUnstartedServer(nil)
	g := gateway{
		pool: db, redis: rdb, ids: ids, catalog: cat, engine: engine, billing: bills,
		objects: objs, secrets: kr.ActiveKey(), keyRing: kr, allowlist: allow,
		hub: hub, dispatchSvc: dSvc, public: "http://" + srv.Listener.Addr().String(),
	}
	_, statErr := os.Stat("adapter")
	cross := statErr == nil
	if cross {
		g.cfg.SubprojectCreators = []string{"c1"}
	}
	h, err := g.handler(config.All)
	must(err)
	srv.Config.Handler = h
	boundary := &gatewayBoundary{next: h}
	if cross {
		srv.Config.Handler = boundary
	}
	srv.Start()
	defer srv.Close()

	session := func(actor string) (*http.Cookie, string) {
		sess, token, err := ids.StartSession(ctx, actor)
		must(err)
		return &http.Cookie{Name: identity.SessionCookie, Value: token, Path: "/v1/admin"}, sess.CSRF
	}
	pubCookie, pubCSRF := session("publisher")
	revCookie, revCSRF := session("reviewer")
	adminCall := func(ck *http.Cookie, csrf, method, path, body string, want int) map[string]any {
		t.Helper()
		return doAdminJSON(t, srv, g.public, ck, csrf, method, path, body, want)
	}

	const agBase = "/v1/admin/workspaces/w/projects/proj-1/upstream-agents"
	wrkAg := adminCall(pubCookie, pubCSRF, "POST", agBase, `{"alias":"wrk","name":"Worker","connectionMode":"outbound","role":"worker","capacity":1}`, 201)
	if wrkAg["published"] != false || wrkAg["publishableRevision"] == nil {
		t.Fatal("expected an unpublished worker with a review candidate")
	}

	targetID := wrkAg["id"].(string)
	if cross {
		must(cat.CreateTarget(ctx, catalog.PublishedTarget{Scope: catalog.Scope{WorkspaceID: "w", ProjectID: "proj-1"}, AgentID: targetID, Alias: "wrk", Card: []byte(`{"businessContractSchema":{"type":"object"}}`)}))
	}
	cred := adminCall(pubCookie, pubCSRF, "POST", agBase+"/"+targetID+"/credentials", "{}", 201)
	token := cred["token"].(string)
	const reviews = "/v1/admin/workspaces/w/projects/proj-1/reviews"
	detail := func() map[string]any {
		return adminCall(pubCookie, pubCSRF, "GET", agBase+"/"+targetID, "", 200)
	}
	publish := func(agent map[string]any, want int) map[string]any {
		t.Helper()
		revision := agent["publishableRevision"]
		if revision == nil {
			return nil
		}
		body, err := json.Marshal(map[string]any{
			"targetType": "upstreamAgent", "targetId": targetID,
			"revision": revision, "action": "publish", "reason": "go",
		})
		must(err)
		return adminCall(pubCookie, pubCSRF, "POST", reviews, string(body), want)
	}
	if !cross {
		// Change the unreviewed draft so the original candidate becomes stale.
		update, err := json.Marshal(map[string]any{"name": "Revised worker", "expectedRevision": wrkAg["revision"]})
		must(err)
		adminCall(pubCookie, pubCSRF, "PUT", agBase+"/"+targetID, string(update), 200)
		publish(wrkAg, http.StatusConflict)
	}
	draft := detail()
	rev := publish(draft, http.StatusCreated)
	if rev == nil || rev["requestedAt"] == nil || rev["status"] != "pending" {
		t.Fatal("expected a pending review for the current draft")
	}
	adminCall(revCookie, revCSRF, "POST", reviews+"/"+rev["reviewId"].(string)+"/approve", `{"reason":"approved"}`, 200)
	live := detail()
	if live["published"] != true || live["publicationRevision"] != draft["publishableRevision"] {
		t.Fatal("approved revision is not live")
	}
	if publish(live, http.StatusCreated) != nil {
		t.Fatal("already approved content was submitted again")
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/upstream/outbound/connect"
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}})
	must(err)
	defer ws.CloseNow()

	card, err := json.Marshal(map[string]any{
		"name": "wrk", "version": "1.0.0",
		"capabilities": map[string]any{"extensions": []map[string]any{{
			"uri":    outbound.AgentRuntimeExtURI,
			"params": map[string]any{"role": "worker", "modelProfile": "synthetic", "skills": []string{"sql"}, "maxSlots": 1, "availableSlots": 1},
		}}},
	})
	must(err)
	must(wsjson.Write(ctx, ws, outbound.Frame{FrameType: outbound.FrameRegister, CorrelationID: "register", Payload: card}))
	var ack outbound.Frame
	must(wsjson.Read(ctx, ws, &ack))
	if ack.FrameType != outbound.FrameAck {
		t.Fatal("registration refused")
	}
	if cross {
		runCross(t, ctx, ws, boundary, adapterCommand{Origin: srv.URL, Key: apiKey, Public: signKey.Public().(ed25519.PublicKey), Node: targetID, Dir: t.TempDir()}, func(id string) int {
			var children int
			must(db.QueryRow(ctx, "SELECT count(*) FROM scheduler_tasks WHERE parent_task_id=$1", id).Scan(&children))
			return children
		})
		return
	}
	client := corgi.NewClient(srv.URL, apiKey)
	target, err := client.GetAgent(ctx, "proj-1", "wrk")
	must(err)
	f := restartFixture{Agent: target, DSN: dsn, APIKey: apiKey, Key: signKey}
	f.Agent.CardURL = strings.TrimPrefix(target.CardURL, srv.URL)
	accepted := f.loseReply(t)
	task, err := client.GetTaskByMessageID(ctx, target, "mm-1")
	must(err)
	if task["id"] != accepted {
		t.Fatal("recovered wrong task")
	}
	var frame outbound.Frame
	must(wsjson.Read(ctx, ws, &frame))
	var req outbound.A2ARequestPayload
	must(json.Unmarshal(frame.Payload, &req))
	if frame.FrameType != outbound.FrameA2ARequest || req.Operation != "send" || req.TaskID != accepted || req.AttemptID == "" {
		t.Fatal("unexpected assignment")
	}
	report := observeStop(t, client, target, req, targetID, ws, nil)
	// Test-only observation inside the isolated Gateway, never a consumer API.
	var tasks, attempts, finished int
	must(db.QueryRow(ctx, `SELECT (SELECT count(*) FROM scheduler_tasks), count(*),
 count(*) FILTER (WHERE task_id=$1 AND attempt_id=$2 AND agent_id=$3 AND finished_at IS NOT NULL)
 FROM scheduler_task_attempts`, accepted, req.AttemptID, targetID).Scan(&tasks, &attempts, &finished))
	if tasks != 1 || attempts != 1 || finished != 1 {
		t.Fatalf("tasks=%d attempts=%d finished=%d", tasks, attempts, finished)
	}
	report["gatewayTasksBeforeSuccess"] = tasks
	report["gatewayAttemptsBeforeSuccess"] = attempts
	report["gatewayFinishedAttemptsBeforeSuccess"] = finished
	report["success"] = verifySuccess(t, client, target, ws, targetID)
	data, err := json.Marshal(report)
	must(err)
	must(os.WriteFile(os.Getenv("R13_REPORT"), data, 0600))
}
