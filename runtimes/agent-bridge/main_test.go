package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
				if r.URL.Path == "/bridge/report" {
					var report struct {
						AttemptID, StopRef, ReleaseRef string
						ExitCode                       int
					}
					if json.NewDecoder(r.Body).Decode(&report) != nil || report.AttemptID != "a" || report.StopRef == "" || report.ReleaseRef == "" || report.ExitCode != -1 {
						t.Error("bad cleanup")
					}
					if reports.Add(1) == 1 {
						w.WriteHeader(http.StatusServiceUnavailable)
					}
					return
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
					res = object{"receiptId": "receipt", "state": "validating"}
				default:
					t.Error("unexpected operation")
				}
				json.NewEncoder(w).Encode(object{"result": object{"structuredContent": res}})
			}))
			defer h.Close()
			dir := t.TempDir()
			c := client{endpoint: h.URL + "/bridge", runner: dir + "/runner", credential: "fake", journal: dir + "/pending", interval: 30 * time.Millisecond}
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
