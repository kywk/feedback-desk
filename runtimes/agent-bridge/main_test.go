package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunner(t *testing.T) {
	for _, mode := range []string{"stop", "disconnect", "renew"} {
		t.Run(mode, func(t *testing.T) {
			var beats, submits, reports atomic.Int32
			deadline := time.Now().Add(3 * time.Second)
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fake" {
					t.Error("credential")
				}
				if r.URL.Path == "/api/v1/agents/cleanup" {
					var report struct {
						AttemptID, StopRef, ReleaseRef string
						ExitCode                       int
					}
					if json.NewDecoder(r.Body).Decode(&report) != nil || report.AttemptID != "a" || report.StopRef == "" || report.ReleaseRef == "" || r.Header.Get("Idempotency-Key") != report.ReleaseRef || report.ExitCode != -1 {
						t.Error("bad cleanup")
					}
					if reports.Add(1) == 1 {
						w.WriteHeader(http.StatusServiceUnavailable)
					} else {
						w.WriteHeader(202)
						json.NewEncoder(w).Encode(object{"state": "reconciling", "receiptId": "01900000-0000-7000-8000-000000000001"})
					}
					return
				}
				if r.URL.Path != "/api/v1/agents/claims" {
					t.Error("claims path")
				}
				var req struct{ Params struct{ Name string } }
				json.NewDecoder(r.Body).Decode(&req)
				var res object
				switch req.Params.Name {
				case "task_heartbeat":
					beats.Add(1)
					if mode == "disconnect" {
						w.WriteHeader(503)
						return
					}
					decision := "continue"
					if mode == "stop" {
						decision = "stop"
					}
					res = object{"decision": decision, "expiresAt": deadline}
				case "task_submit":
					submits.Add(1)
					res = object{"receiptId": "01900000-0000-7000-8000-000000000001", "state": "validating"}
				default:
					t.Error("unexpected operation")
				}
				json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": 1, "result": object{"content": []object{}, "structuredContent": res}})
			}))
			defer h.Close()
			dir := t.TempDir()
			c := client{endpoint: h.URL, runner: dir + "/runner", credential: "fake", journal: dir + "/pending", interval: 30 * time.Millisecond}
			script := "#!/bin/sh\nexec sleep 10\n"
			if mode == "renew" {
				script = "#!/bin/sh\nsleep 0.5\necho '{}'\n"
			}
			if err := os.WriteFile(c.runner, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			err := c.execute(ctx, claim{AttemptID: "a", LeaseToken: 1, Deadline: deadline, ExpiresAt: time.Now().Add(300 * time.Millisecond)})
			if beats.Load() == 0 || time.Now().After(deadline) {
				t.Fatal("missed heartbeat or stop")
			}
			if mode == "renew" {
				if err != nil || submits.Load() != 1 {
					t.Fatal("renew", err)
				}
			} else {
				if err != stopped || submits.Load() != 0 {
					t.Fatal("late result", err)
				}
				if c.flush(ctx) != unavailable {
					t.Fatal("lost pending report")
				}
				child := exec.Command(os.Args[0], "-test.run=^TestRestartFlush$")
				child.Env = append(os.Environ(), "SYNTHETIC_PENDING="+c.journal, "SYNTHETIC_ENDPOINT="+c.endpoint)
				if err := child.Run(); err != nil {
					t.Fatal(err)
				}
				if c.flush(ctx) != nil || reports.Load() != 2 || submits.Load() != 0 {
					t.Fatal("cleanup replay")
				}
			}
		})
	}
}

func TestRestartFlush(t *testing.T) {
	path := os.Getenv("SYNTHETIC_PENDING")
	if path == "" {
		t.Skip("child only")
	}
	c := client{journal: path, endpoint: os.Getenv("SYNTHETIC_ENDPOINT"), credential: "fake"}
	if err := c.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestUnifiedBridge(t *testing.T) {
	const instance = "01900000-0000-7000-8000-000000000001"
	credential := strings.Repeat("a", 64)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if r.Method != "POST" || r.URL.Path != "/api/v1/agent-pairings/exchange" || r.Header.Get("Authorization") != "" || r.Header.Get("Idempotency-Key") == "" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["code"] != "once" || body["instanceRef"] != instance {
			t.Error("exchange")
		}
		json.NewEncoder(w).Encode(object{"credential": credential})
	}))
	defer h.Close()
	for _, p := range []string{"/bridge", "/mcp", "/api/v1/agents/claims?other", "/api/v1/agents/claims/"} {
		if _, err := bridgeOrigin(h.URL + p); err == nil {
			t.Fatal(p)
		}
	}
	origin, err := bridgeOrigin(h.URL + "/api/v1/agents/claims")
	if err != nil || origin != h.URL {
		t.Fatal(err)
	}
	c := client{endpoint: origin, credential: "must-not-leak"}
	if _, err := c.exchange(t.Context(), "", "once"); err != stopped {
		t.Fatal(err)
	}
	if got, err := c.exchange(t.Context(), instance, "once"); err != nil || got != credential {
		t.Fatal("credential exchange")
	}
}

func TestRefuseUnconfirmedCleanup(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(object{"state": "reconciling", "receiptId": "invalid"})
	}))
	defer h.Close()
	c := client{endpoint: h.URL, credential: "fake", journal: t.TempDir() + "/pending"}
	if err := writeNew(c.journal, []byte(`{"releaseRef":"0123456789abcdef0123456789abcdef"}`)); err != nil {
		t.Fatal(err)
	}
	if c.flush(t.Context()) != unavailable {
		t.Fatal("accepted invalid receipt")
	}
	if _, err := os.Stat(c.journal); err != nil {
		t.Fatal("lost pending cleanup")
	}
}

func TestLostSubmitAck(t *testing.T) {
	dir := t.TempDir()
	c := client{runner: dir + "/runner", journal: dir + "/pending", credential: "fake", interval: time.Second}
	if err := os.WriteFile(c.runner, []byte("#!/bin/sh\necho '{}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var submits, cleanups atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == claimsPath {
			var msg struct{ Params struct{ Name string } }
			if json.NewDecoder(r.Body).Decode(&msg) != nil || msg.Params.Name != "task_submit" {
				t.Error("unexpected call")
			}
			if _, err := os.Stat(c.journal); err != nil {
				t.Error("no durable recovery record at submit")
			}
			submits.Add(1)
			w.WriteHeader(503)
			return
		}
		if r.URL.Path != cleanupPath {
			t.Error("wrong endpoint")
		}
		cleanups.Add(1)
		w.WriteHeader(202)
		json.NewEncoder(w).Encode(object{"receiptId": "01900000-0000-7000-8000-000000000002", "state": "reconciling"})
	}))
	defer h.Close()
	c.endpoint = h.URL
	if err := c.execute(t.Context(), claim{AttemptID: "a", LeaseToken: 1, ExpiresAt: time.Now().Add(5 * time.Second)}); err != stopped {
		t.Fatal(err)
	}
	if c.flush(t.Context()) != nil || c.flush(t.Context()) != nil || submits.Load() != 1 || cleanups.Load() != 1 {
		t.Fatal("ambiguous result replayed or cleanup lost")
	}
}

func TestSyntheticClaim(t *testing.T) {
	const task = "01900000-0000-7000-8000-000000000003"
	const attempt = "01900000-0000-7000-8000-000000000004"
	for _, mode := range []string{"ok", "wrong-task", "tool", "formal"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			c := client{runner: dir + "/runner", journal: dir + "/pending", credential: "fake", interval: time.Second}
			if err := os.WriteFile(c.runner, []byte("#!/bin/sh\necho '{}'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			var submits atomic.Int32
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var msg struct {
					Params struct {
						Name      string
						Arguments object
					}
				}
				if r.URL.Path != claimsPath || r.Header.Get("Authorization") != "Bearer fake" || json.NewDecoder(r.Body).Decode(&msg) != nil {
					t.Error("request")
					return
				}
				args := msg.Params.Arguments
				var data object
				switch msg.Params.Name {
				case "task_list":
					data = object{"taskIds": []string{task}, "cursor": ""}
				case "task_claim":
					if args["taskId"] != task || args["operationKey"] == nil {
						t.Error("claim arguments")
					}
					input := object{"role": "pm", "task_ref": task, "attempt_ref": attempt, "instruction_revision": "1", "policy_revision": "synthetic_pm"}
					if mode == "wrong-task" {
						input["task_ref"] = attempt
					}
					if mode == "formal" {
						input["policy_revision"] = "formal"
					}
					data = object{"attemptId": attempt, "leaseToken": 2, "deadline": time.Now().Add(time.Minute), "expiresAt": time.Now().Add(30 * time.Second), "input": input, "tools": []string{}, "instructionId": "1"}
					if mode == "tool" {
						data["tools"] = []string{"read"}
					}
				case "task_submit":
					submits.Add(1)
					if args["attemptId"] != attempt || args["leaseToken"] != float64(2) || args["operationKey"] == nil {
						t.Error("submission binding")
					}
					data = object{"receiptId": "01900000-0000-7000-8000-000000000005", "state": "validating"}
				default:
					t.Error("unexpected call")
				}
				json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": 1, "result": object{"content": []object{}, "structuredContent": data}})
			}))
			defer h.Close()
			c.endpoint = h.URL
			err := c.once(t.Context())
			if mode == "ok" {
				if err != nil || submits.Load() != 1 {
					t.Fatal("missing submission", err)
				}
			} else if err != stopped || submits.Load() != 0 {
				t.Fatal("accepted unauthorized work")
			}
			if _, err := os.Stat(c.journal); !os.IsNotExist(err) {
				t.Fatal("unexpected pending journal")
			}
		})
	}
}
