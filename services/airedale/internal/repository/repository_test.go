package repository

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"airedale/internal/connection"
	"github.com/jackc/pgx/v5"
)

func TestRepositoryRemote(t *testing.T) {
	const base = "https://127.0.0.1:8443/team"
	c := Config{Mode: "remote", Locator: base + "/repo", Rules: []Rule{{Action: "read", Effect: "allow"}}}
	g := connection.Grant{Kind: "git", Mode: "api", Actions: []string{"read"}, ResourceRef: "repo", Endpoint: base}
	if !bound(c, g) {
		t.Fatal("relative grant denied")
	}
	for _, bad := range []string{"https://key@127.0.0.1/repo", "https://127.0.0.1/repo?key", "https://127.0.0.1/%2e%2e/repo", "ssh://127.0.0.1/../repo", "file:///repo"} {
		if remote(bad) {
			t.Fatal("unsafe locator accepted")
		}
	}
	for _, bad := range []string{base + "2/repo", "https://127.0.0.1:8444/team/repo"} {
		c.Locator, g.ResourceRef = bad, bad
		if bound(c, g) {
			t.Fatal("escaped endpoint")
		}
	}
	c.Locator = "ssh://127.0.0.1:8443/team/repo"
	g.ResourceRef = c.Locator
	if !bound(c, g) {
		t.Fatal("explicit ssh grant denied")
	}
	for action, grant := range map[string]string{"commit": "push", "mr": "merge_request"} {
		c.Rules = []Rule{{Action: action, Effect: "allow"}}
		if bound(c, g) {
			t.Fatal("read elevated", action)
		}
		g.Actions = []string{"read", grant}
		if !bound(c, g) {
			t.Fatal("matching grant denied", action)
		}
		g.Actions = []string{"read"}
	}
	old := c
	c.Rules = []Rule{{Action: "read", Effect: "deny"}}
	if !c.Disables(old) {
		t.Fatal("cannot disable")
	}
	c.Locator = base + "/other"
	if c.Disables(old) {
		t.Fatal("changed binding")
	}
}

type repositoryTx struct {
	pgx.Tx
	config  map[string]any
	version int64
	mode    string
}

func (tx *repositoryTx) QueryRow(context.Context, string, ...any) pgx.Row { return tx }
func (tx *repositoryTx) Scan(dst ...any) error {
	*dst[0].(*map[string]any) = tx.config
	*dst[1].(*int64) = tx.version
	*dst[2].(*int) = 2
	*dst[3].(*string) = tx.mode
	*dst[4].(*int64) = 1
	return nil
}

func TestRepositoryCheck(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sample")
	if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_REPOSITORY_ROOT", root)
	if err := os.Symlink(root, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	read := Rule{Action: "read", Effect: "allow", Pattern: "**", Risk: 1, Sources: []string{}, Modules: []string{}, Keywords: []string{}}
	test := read
	test.Action, test.Risk, test.Modules, test.Keywords = "test", 2, []string{"core"}, []string{"bug"}
	deny := read
	deny.Effect, deny.Pattern = "deny", "src/**/private/*"
	c := Config{Name: "sample", Mode: "local", Locator: dir, BaseBranch: "main", Purpose: "test", Stack: []string{}, Dependencies: []string{}, Rules: []Rule{read, test, deny}}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if text, err := Instruction(t.Context(), nil, "", "", "", c, ""); err != nil || text != "synthetic" {
		t.Fatal("missing root instructions", err)
	}
	for _, bad := range []string{"../escape", "link", "src/private"} {
		if _, err := Instruction(t.Context(), nil, "", "", "", c, bad); err == nil {
			t.Fatal("unauthorized instructions", bad)
		}
	}
	tx := &repositoryTx{version: 1, mode: "controlled_repair"}
	b, _ := json.Marshal(c)
	if err := json.Unmarshal(b, &tx.config); err != nil {
		t.Fatal(err)
	}
	s := Scope{Tools: []string{"read", "test"}, RepositoryIDs: []string{"repo"}, Modules: []string{"core"}, Text: "BUG"}
	rev := strings.Repeat("a", 40)
	pin, floor, err := Check(t.Context(), tx, s, "repo", "test", "src/main.go", Base{"main", rev}, nil)
	if err != nil || floor != 2 || pin.RuleVersion != 1 || pin.Base.Branch != "main" {
		t.Fatal(pin, floor, err)
	}
	check := func(file, action, revision string, want bool) {
		t.Helper()
		_, _, err := Check(t.Context(), tx, s, "repo", action, file, Base{"main", revision}, &pin)
		if want && err != nil || !want && !errors.Is(err, ErrDenied) {
			t.Fatalf("%s %s want %v: %v", file, action, want, err)
		}
	}
	check("src/main.go", "test", rev, true)
	for _, file := range []string{"../file", "src/*", ".git/config", "src/private/key", "src/a/private/key", "link/file"} {
		check(file, "test", rev, false)
	}
	check("file", "command", rev, false)
	check("file", "test", "main", false)
	check("file", "test", strings.Repeat("b", 40), false)
	tx.mode = "collaborative"
	check("file", "test", rev, false)
	check("file", "read", rev, true)
	tx.mode = "controlled_repair"
	if _, _, err := Check(t.Context(), tx, s, "repo", "read", "file", Base{"other", rev}, nil); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong branch accepted")
	}
	tx.version++
	check("file", "test", rev, false)
	tx.version--
	s.Modules = nil
	check("file", "test", rev, false)
	s.Tools = []string{"test"}
	check("file", "read", rev, false)
	if _, ok := s.permission(c, "read", "file", 0); ok {
		t.Fatal("risk ceiling ignored")
	}
	t.Setenv("AIREDALE_REPOSITORY_ROOT", "")
	if checkout(dir, "") {
		t.Fatal("unapproved root")
	}
}
