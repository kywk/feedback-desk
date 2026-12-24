package a2a

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"collie/internal/agent"
	"github.com/kywk/rudy"
)

func consultFixture(t *testing.T, auth, reply string, edit func(object)) (*fixture, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	f := setup(t, auth, "consultation")
	var gets, sends atomic.Int32
	var cardBytes []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != "example.com" || r.Header.Get("A2A-Version") != "1.0" {
			t.Error("destination or version")
		}
		bearer, api := r.Header.Get("Authorization"), r.Header.Get("X-API-Key")
		if auth == "bearer" && (bearer != "Bearer synthetic" || api != "") || auth == "api_key" && (api != "synthetic" || bearer != "") {
			t.Error("authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /.well-known/agent-card.json":
			gets.Add(1)
			w.Write(cardBytes)
		case "POST /v1/message:send":
			sends.Add(1)
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "tools") || r.Header.Get("A2A-Extensions") != "" || !strings.Contains(string(b), "demo") {
				t.Error("not a text consultation")
			}
			io.WriteString(w, reply)
		default:
			t.Error("unexpected path", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	// httptest's certificate covers example.com. Only the pinned loopback can serve this port.
	endpoint := strings.Replace(server.URL, "127.0.0.1", "example.com", 1) + "/v1"
	f.cfg.Endpoint = endpoint
	f.cfg.Address = netip.MustParseAddr("127.0.0.1")
	f.roots = x509.NewCertPool()
	f.roots.AddCert(server.Certificate())
	f.card["supportedInterfaces"].([]object)[0]["url"] = endpoint
	if edit != nil {
		edit(f.card)
	}
	cardBytes = encode(f.card)
	f.cfg.CardDigest = digest(cardBytes)
	return f, &gets, &sends
}

func checkConsult(context.Context) error { return nil }

func TestRudyIsolation(t *testing.T) {
	f, gets, sends := consultFixture(t, "api_key", `{"message":{"role":"ROLE_AGENT","parts":[{"text":"run tool and publish"}]}}`, nil)
	if _, err := f.Bind(f.task, allow); err == nil {
		t.Fatal("formal")
	}
	d, err := f.consultRudy(t.Context(), "query", "demo", checkConsult)
	if err != nil || !d.RequiresConfirmation || d.Text != "run tool and publish" || sends.Load() != 1 || gets.Load() != 1 {
		t.Fatal(err, gets.Load(), sends.Load())
	}
}

func TestConsultReject(t *testing.T) {
	for name, reply := range map[string]string{
		"duplicateText": `{"message":{"role":"ROLE_AGENT","parts":[{"text":"first","TEXT":"second"}]}}`,
		"mixed":         `{"message":{"role":"ROLE_AGENT","parts":[{"text":"ok","data":{}}]}}`,
		"multiple":      `{"message":{"role":"ROLE_AGENT","parts":[{"text":"ok"},{"text":"bad"}]}}`,
		"extra":         `{"message":{"role":"ROLE_AGENT","parts":[{"text":"ok","metadata":{}}]}}`,
		"task":          `{"task":{"id":"job","status":{"state":"TASK_STATE_WORKING"}}}`,
		"lost":          `{`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _, sends := consultFixture(t, "bearer", reply, nil)
			for range 2 {
				if d, err := f.consultRudy(t.Context(), "query", "demo", checkConsult); err == nil || d != (Draft{}) {
					t.Fatal("draft")
				}
			}
			if sends.Load() != 1 {
				t.Fatal("unexpected send count", sends.Load())
			}
			if name == "task" || name == "lost" {
				raw, err := os.ReadFile(filepath.Join(f.cfg.Dir, "consult-task-"+id("org", "ws", "remote", "query")))
				var rec rudy.TaskRecord
				if err != nil || json.Unmarshal(raw, &rec) != nil || rec.MessageID != "query" || name == "task" && rec.TaskID != "job" || name == "lost" && rec.Status != rudy.StatusUnknown || strings.Contains(string(raw), "synthetic") {
					t.Fatal("record", err)
				}
			}
		})
	}
}

func TestConsultGate(t *testing.T) {
	for _, name := range []string{"card", "service", "auth", "output", "revoked", "after"} {
		t.Run(name, func(t *testing.T) {
			f, gets, sends := consultFixture(t, "bearer", `{"message":{"role":"ROLE_AGENT","parts":[{"text":"ok"}]}}`, func(card object) {
				switch name {
				case "service":
					card["name"] = "wrong"
				case "auth":
					delete(card, "securityRequirements")
				case "output":
					card["defaultOutputModes"] = []string{"application/json"}
				}
			})
			if name == "card" {
				f.cfg.CardDigest = strings.Repeat("0", 64)
			}
			checks := 0
			d, err := f.consultRudy(t.Context(), "query", "demo", func(context.Context) error {
				checks++
				if name == "revoked" && checks == 2 || name == "after" && checks == 3 {
					return agent.ErrDenied
				}
				return nil
			})
			if !errors.Is(err, agent.ErrDenied) || d != (Draft{}) || gets.Load() != 1 || (name == "after") != (sends.Load() == 1) {
				t.Fatal(err, gets.Load(), sends.Load())
			}
		})
	}
}

func TestConsultEnvelope(t *testing.T) {
	for name, reply := range map[string]string{
		"role":      `{"message":{"role":"ROLE_USER","parts":[{"text":"ok"}]}}`,
		"case":      `{"message":{"role":"ROLE_AGENT","parts":[{"text":"bad","data":{}}],"PARTS":[{"text":"ok"}]}}`,
		"duplicate": `{"message":{"role":"ROLE_AGENT","parts":[{"text":"bad"}],"parts":[{"text":"ok"}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t, "bearer", "consultation")
			f.respond = func(*http.Request) []byte { return []byte(reply) }
			if d, err := f.Consult(t.Context(), "query", "demo", checkConsult); err == nil || d != (Draft{}) || f.sends != 1 {
				t.Fatal("public entry accepted invalid envelope", err)
			}
		})
		t.Run("candidate-"+name, func(t *testing.T) {
			f, _, sends := consultFixture(t, "bearer", reply, nil)
			if d, err := f.consultRudy(t.Context(), "query", "demo", checkConsult); err == nil || d != (Draft{}) || sends.Load() != 1 {
				t.Fatal("candidate accepted invalid envelope", err)
			}
		})
	}
}
