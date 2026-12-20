package receiver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

type hookSecret struct{ gitlab.Access }

func (hookSecret) Secret(context.Context, native.Route) (string, error) { return "synthetic", nil }

func TestRelayAdapterHints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samples.json")
	cmd := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-run", "^TestNativeHints$", "./internal/relay")
	cmd.Dir = "../../../../webhook-receiver"
	cmd.Env = append(os.Environ(), "R5_HINT_OUTPUT="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Provider, Body string
		Headers        http.Header
		Batch          json.RawMessage
	}
	if err := json.Unmarshal(raw, &samples); err != nil || len(samples) != 4 {
		t.Fatalf("samples: %d %v", len(samples), err)
	}
	for _, deployment := range []string{jira.Cloud, jira.DataCenter, "gitlab_com", "gitlab_self_managed"} {
		t.Run(deployment, func(t *testing.T) {
			r := native.Route{Binding: uuid.NewString(), VerifySecretRef: uuid.NewString(), Endpoint: "https://site.invalid", Project: "7", Deployment: deployment}
			var a native.Adapter
			var err error
			client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network"); return nil, source.Hidden })}
			if deployment == jira.Cloud || deployment == jira.DataCenter {
				r.Provider = "jira"
				a, err = jira.New(client, r, jira.Policy{
					Secret: func(context.Context, native.Route) ([]byte, error) { return []byte("synthetic"), nil },
					Access: func(context.Context, string, source.Reference, string) (jira.Grant, error) {
						return jira.Grant{}, source.Hidden
					},
				})
			} else {
				r.Provider = "gitlab"
				if deployment == "gitlab_com" {
					r.Endpoint = "https://gitlab.com"
				}
				a, err = gitlab.New(client, r, hookSecret{})
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range samples {
				if s.Provider != r.Provider {
					continue
				}
				items, err := batch(s.Batch, r.Provider)
				if err != nil || len(items) != 1 {
					t.Fatalf("batch: %v", err)
				}
				got := items[0].Payload
				_, want, err := a.Verify(t.Context(), r, s.Headers, []byte(s.Body))
				if err != nil || got != want {
					t.Errorf("relay %+v, adapter %+v (%v)", got, want, err)
				}
			}
		})
	}
}
