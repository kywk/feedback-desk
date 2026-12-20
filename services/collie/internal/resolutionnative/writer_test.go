package resolutionnative

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collie/internal/integration/jira"
	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/source/native"
	"collie/internal/source/worker"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNativeInvitation(t *testing.T) {
	for _, kind := range []string{"jira", "gitlab"} {
		t.Run(kind, func(t *testing.T) {
			var posts atomic.Int32
			var revoked atomic.Bool
			var stored atomic.Value
			const stamp = "2026-01-01T00:00:00Z"
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.TLS == nil || kind == "gitlab" && r.Header.Get("PRIVATE-TOKEN") != "synthetic" || kind == "jira" && r.Header.Get("Authorization") != "synthetic" {
					w.WriteHeader(401)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "POST" {
					posts.Add(1)
					var payload struct{ Body json.RawMessage }
					if json.NewDecoder(r.Body).Decode(&payload) != nil || !strings.HasSuffix(r.URL.Path, "/notes") && !strings.HasSuffix(r.URL.Path, "/comment") {
						t.Error("unexpected write")
					}
					stored.Store(payload.Body)
					w.WriteHeader(503) // source committed, acknowledgment lost
					return
				}
				saved, _ := stored.Load().(json.RawMessage)
				switch r.URL.Path {
				case "/rest/api/3/myself":
					fmt.Fprint(w, `{"accountId":"9","active":true}`)
				case "/rest/api/3/issue/101":
					fmt.Fprint(w, `{"id":"101","fields":{"project":{"key":"7"},"summary":"demo","created":"2025-01-01T00:00:00Z","updated":"2026-01-01T00:00:00Z","reporter":{"accountId":"8"},"status":{"name":"Ready","statusCategory":{"key":"new"}}}}`)
				case "/rest/api/3/issue/101/transitions":
					fmt.Fprint(w, `{"transitions":[]}`)
				case "/rest/api/3/mypermissions":
					fmt.Fprintf(w, `{"permissions":{"BROWSE_PROJECTS":{"havePermission":true},"ADD_COMMENTS":{"havePermission":%t}}}`, !revoked.Load())
				case "/rest/api/3/issue/101/comment":
					if saved == nil {
						fmt.Fprint(w, `{"startAt":0,"total":0,"comments":[]}`)
						return
					}
					fmt.Fprintf(w, `{"startAt":0,"total":1,"comments":[{"id":"103","author":{"accountId":"9"},"created":%q,"updated":%q,"body":%s}]}`, stamp, stamp, saved)
				case "/api/v4/user":
					fmt.Fprint(w, `{"id":9,"state":"active"}`)
				case "/api/v4/projects/7":
					fmt.Fprintf(w, `{"id":7,"issues_access_level":"enabled","archived":%t,"permissions":{"project_access":{"access_level":30}}}`, revoked.Load())
				case "/api/v4/issues/101", "/api/v4/projects/7/issues/1":
					fmt.Fprint(w, `{"id":101,"iid":1,"project_id":7,"title":"demo","state":"opened","author":{"id":8},"confidential":false,"updated_at":"2026-01-01T00:00:00Z"}`)
				case "/api/v4/projects/7/issues/1/notes":
					if saved == nil {
						fmt.Fprint(w, "[]")
						return
					}
					fmt.Fprintf(w, `[{"id":103,"noteable_id":101,"noteable_type":"Issue","internal":false,"system":false,"author":{"id":9},"body":%s,"updated_at":%q}]`, saved, stamp)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			id := func() pgtype.UUID { return pgtype.UUID{Bytes: uuid.Must(uuid.NewV7()), Valid: true} }
			service := platform.Scope{OrganizationID: id(), WorkspaceID: id(), UserID: id()}
			actor := service
			actor.UserID = id()
			path := t.TempDir() + "/delegate"
			if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
				t.Fatal(err)
			}
			c := worker.Config{
				Route:      native.Route{Binding: id().String(), Provider: kind, Endpoint: srv.URL, Project: "7", Deployment: jira.Cloud},
				Connection: id().String(), Instance: "site", Grant: id().String(), SecretRef: id().String(),
				Mode: "poll", Epoch: 1, ServiceActor: "10", Delegates: map[string]worker.Delegate{
					"9":  {User: actor.UserID.String(), CredentialFile: path},
					"10": {User: service.UserID.String(), CredentialFile: path + ".unused"},
				},
			}
			if kind == "gitlab" {
				c.Deployment = "gitlab_self_managed"
			} else {
				c.ProbeIssue = "101"
			}
			b := source.Binding{Reference: source.Reference{Kind: kind, Connection: c.Connection, Endpoint: srv.URL, Project: "7", Actor: "9", ExternalID: "101"}, Instance: "site", Epoch: 1, Enabled: time.Now(), Staff: true}
			configs := []worker.Config{c}
			if _, err := selectRoute(configs, service, actor, b); err != nil {
				t.Fatal(err)
			}
			other := actor
			other.UserID = id()
			if _, err := selectRoute(configs, service, other, b); err == nil {
				t.Fatal("borrowed delegate")
			}
			drift := b
			drift.Epoch++
			if _, err := selectRoute(configs, service, actor, drift); err == nil {
				t.Fatal("stale epoch")
			}
			m := source.Comment{Reference: b.Reference, Operation: id().String(), Version: stamp, Staff: true, Body: "fixed\n版本：v2\n驗收步驟\n1. retry"}
			denied := false
			check := func(_ context.Context, s source.Scope, route worker.Config, live source.Binding, got *source.Comment) error {
				if denied || s.User != actor.UserID.String() || route.Binding != c.Binding || live.Reference != b.Reference || got != nil && *got != m {
					return source.Hidden
				}
				return nil
			}
			data, err := json.Marshal(configs)
			if err != nil {
				t.Fatal(err)
			}
			config := path + ".json"
			if err = os.WriteFile(config, data, 0600); err != nil {
				t.Fatal(err)
			}
			var h invitation.Handler
			if err = attach(&h, &pgxpool.Pool{}, service, config, srv.Client(), check); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			w, err := h.Writer(ctx, actor, b)
			if err != nil {
				t.Fatal(err)
			}
			if snap, err := w.Read(ctx, b.Reference); err != nil || snap.Version != stamp {
				t.Fatalf("read: %v %q", err, snap.Version)
			}
			bad := m
			bad.Body += " extra"
			if _, err = w.Post(ctx, bad); err == nil || posts.Load() != 0 {
				t.Fatal("unapproved body")
			}
			if _, err = w.Post(ctx, m); err == nil || posts.Load() != 1 {
				t.Fatalf("lost acknowledgment: %v posts=%d", err, posts.Load())
			}
			bad = m
			bad.Operation = id().String()
			if _, err = w.Lookup(ctx, bad); err == nil {
				t.Fatal("wrong key")
			}
			if ref, err := w.Lookup(ctx, m); err != nil || ref != "103" {
				t.Fatalf("lookup: %v %q", err, ref)
			}
			revoked.Store(true)
			if _, err = w.Lookup(ctx, m); err == nil {
				t.Fatal("remote revoked")
			}
			revoked.Store(false)
			denied = true
			if _, err = w.Lookup(ctx, m); err == nil || posts.Load() != 1 {
				t.Fatal("revoked or resent")
			}
		})
	}
}
