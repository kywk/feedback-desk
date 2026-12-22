package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTrialPullConfig(t *testing.T) {
	t.Setenv("COLLIE_AGENT_SERVICES", "")
	t.Setenv("COLLIE_TRIAL_PULL", "")
	mux := managementRoutes(nil, nil)
	if _, pattern := mux.Handler(httptest.NewRequest("POST", "/bridge", nil)); pattern != "" {
		t.Fatal("listener enabled by default")
	}
	path := t.TempDir() + "/pull"
	t.Setenv("COLLIE_TRIAL_PULL", path)
	if managementRoutes(nil, nil) != nil {
		t.Fatal("missing deployment approval")
	}
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	cfg := trialPull{Organization: id(), Workspace: id(), ServiceUser: id(), Binding: id()}
	raw, _ := json.Marshal(cfg)
	for _, body := range []string{"{}", string(raw) + " {}", strings.Replace(string(raw), cfg.Workspace, "bad", 1), strings.Replace(string(raw), "\"Binding\"", "\"Unknown\"", 1)} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadTrialPull(path); err == nil {
			t.Fatal("invalid trial config accepted")
		}
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadTrialPull(path); err != nil || got != cfg {
		t.Fatal("private config", err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTrialPull(path); err == nil {
		t.Fatal("public config accepted")
	}
}
