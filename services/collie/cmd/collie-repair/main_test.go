package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/repair"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReviewRequiresConfig(t *testing.T) {
	t.Setenv("COLLIE_REPAIR_MODE", "review")
	t.Setenv("COLLIE_REPAIR_CONFIG", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(); err != repair.ErrStopped {
		t.Fatal(err)
	}
}

func TestReviewCommand(t *testing.T) {
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config")
	t.Setenv("COLLIE_REPAIR_CONFIG", path)
	t.Setenv("COLLIE_REPAIR_ROOT", root)
	// Abort before dialing. No SQL, project discovery or Git traffic.
	sentinel := errors.New("synthetic database boundary")
	poolConfig, err := pgxpool.ParseConfig("postgres://fixture@127.0.0.1/fixture?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.BeforeConnect = func(context.Context, *pgx.ConnConfig) error { return sentinel }
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	scope := source.Scope{Pool: pool, Org: id(), Workspace: id(), User: id()}
	provider := id()
	key := make([]byte, 32)
	digest := func(parts ...string) string { b, _ := json.Marshal(parts); return fmt.Sprintf("%x", sha256.Sum256(b)) }
	origin := "https://review.invalid"
	project := digest("project", origin, "parent", digest("collie", scope.Org, scope.Workspace))
	binding := "binding-" + digest(project, provider, "1", fmt.Sprintf("%x", sha256.Sum256(key)))
	if err = os.WriteFile(filepath.Join(root, binding), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	hash := "sha256:" + strings.Repeat("a", 64)
	grant := map[string]any{"Instance": "fixture", "Origin": "https://git.invalid", "ProjectID": 1, "ProjectPath": "demo/api", "Token": "synthetic", "Checks": []string{"unit"}, "AuthorPrincipal": "author", "AuthorDefinition": id(), "Egress": true, "IsolatedSession": true, "ConditionalPush": true}
	target := map[string]any{"Branch": "main", "Locator": "https://git.invalid/demo/api", "Approval": id(), "Delivery": grant}
	cfg := map[string]any{
		"Plan": repair.Key{Ticket: id(), Run: id(), Plan: id(), Digest: hash}, "Binding": id(), "Provider": provider, "Definition": id(), "Instruction": id(), "InstructionRevision": "1", "Alias": "reviewer", "Currency": "USD",
		"Origin": origin, "Parent": "parent", "Journal": root, "Key": "synthetic", "PublicKey": key, "Version": 1, "Tokens": 10, "Cost": 1, "Deadline": time.Now().Add(time.Hour),
		"Proofs": map[string]string{id(): hash}, "Targets": map[string]any{id(): target}, "ReviewSummary": "fixture", "ReviewerPrincipal": "independent",
	}
	check := func(want error) {
		t.Helper()
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if err = dispatch(ctx, scope, "review"); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	check(sentinel)
	for k, v := range map[string]any{"AuthorPrincipal": "independent", "AuthorDefinition": cfg["Definition"], "Egress": false, "ConditionalPush": false, "IsolatedSession": false, "ProjectPath": "demo/other"} {
		old := grant[k]
		grant[k] = v
		check(agent.ErrDenied)
		grant[k] = old
	}
}
