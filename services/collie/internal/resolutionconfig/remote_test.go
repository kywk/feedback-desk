package resolutionconfig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collie/internal/platform"
	"collie/internal/verificationagent/remote"
	"github.com/google/uuid"
)

func TestQATransportPin(t *testing.T) {
	var s platform.Scope
	if s.OrganizationID.Scan(uuid.NewString()) != nil || s.WorkspaceID.Scan(uuid.NewString()) != nil {
		t.Fatal("scope")
	}
	p := policy{dir: t.TempDir()}
	if err := os.Chmod(p.dir, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := remote.Config{
		Approval: remote.Approval{Source: "corgi", Scope: "project", Card: "card", Connection: "connection", Grant: "grant", ConnectionVersion: 1, GrantVersion: 1, Publication: "published", SchemaSHA256: strings.Repeat("a", 64)},
		Org:      s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), Provider: "provider", Alias: "alias", Role: "qa", Endpoint: "https://example.invalid", Parent: "parent", Version: 1, Dir: p.dir, PublicKey: make(ed25519.PublicKey, 32), Key: uuid.NewString(),
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := assignment{RemoteDigest: fmt.Sprintf("%x", sha256.Sum256(b)), Provider: cfg.Provider, Target: cfg.Alias, Endpoint: cfg.Endpoint}
	file := filepath.Join(p.dir, a.RemoteDigest+".transport")
	if err = os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.remoteConfig(s, a); err != nil {
		t.Fatal(err)
	}
	other := a
	other.Target = "other"
	if _, err = p.remoteConfig(s, other); err == nil {
		t.Fatal("target changed")
	}
	if err = os.WriteFile(file, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.remoteConfig(s, a); err == nil {
		t.Fatal("digest changed")
	}
	if sameJSON(json.RawMessage("9007199254740992"), json.RawMessage("9007199254740993")) {
		t.Fatal("rounded evidence")
	}
}
