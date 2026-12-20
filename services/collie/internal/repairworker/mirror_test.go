package repairworker

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/repair"
	"collie/internal/source"
	"collie/internal/workflow"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestMirrorBases(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COLLIE_REPOSITORY_ROOT", root)
	id := uuid.Must(uuid.NewV7()).String()
	dir := filepath.Join(root, id)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL="}
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "--template=", "-b", "main", dir)
	commit := func() string {
		git("-C", dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "fixture")
		return git("-C", dir, "rev-parse", "HEAD")
	}
	oid := commit()
	w := new(worker)
	x := target{Directory: dir, Branch: "main"}
	check := func(x target, ok bool) {
		t.Helper()
		got, err := w.targetBase(t.Context(), id, x)
		if ok && (err != nil || got != oid) || !ok && err == nil {
			t.Fatalf("base %q err %v want success %v", got, err, ok)
		}
	}
	t.Setenv("COLLIE_REPOSITORY_MIRRORS", "[]")
	check(x, true)
	x.Locator = "https://git.invalid/team/demo"
	check(x, false)
	m := map[string]string{"Repository": id, "Mode": "remote", "Locator": x.Locator, "Authority": uuid.Must(uuid.NewV7()).String(), "Branch": "main", "Base": oid}
	set := func(entries ...map[string]string) {
		raw, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COLLIE_REPOSITORY_MIRRORS", string(raw))
	}
	set(m, m)
	check(x, false)
	set(m)
	check(x, true)
	bad := x
	bad.Directory = root
	check(bad, false)
	bad = x
	bad.Locator += "/other"
	check(bad, false)
	upstream := oid
	w.review = &ReviewGates{Base: func(_ context.Context, repo, locator, branch string) (string, error) {
		if repo != id || locator != x.Locator || branch != "main" {
			t.Fatal("wrong upstream")
		}
		return upstream, nil
	}}
	check(x, false)
	review := x
	review.Directory = ""
	check(review, true)
	upstream = strings.Repeat("a", 40)
	check(review, false)
	upstream = oid
	commit()
	check(review, false)
	w.review = nil
	check(x, false)
}

type mirrorTx struct {
	pgx.Tx
	ids   []string
	calls int
}

func (tx *mirrorTx) QueryRow(context.Context, string, ...any) pgx.Row {
	tx.calls++
	return tx
}

func (tx *mirrorTx) Scan(dest ...any) error {
	if tx.calls == 1 {
		*dest[0].(*[]string) = tx.ids
		return nil
	}
	// Stop at Revalidate's first workspace check.
	return pgx.ErrNoRows
}

func TestMirrorProofGate(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	key := id()
	w := new(worker)
	w.store.Queue.Scope = source.Scope{Org: id(), Workspace: id(), User: id()}
	w.cfg.Proofs = workflow.Pins{key: "sha256:" + strings.Repeat("a", 64)}
	x := repair.Execution{TicketID: id(), VersionID: id(), PolicyID: id(), RunID: id(), BaseBranch: "main"}
	x.Target.RepositoryID = id()
	x.Target.BaseCommit = strings.Repeat("b", 40)
	x.Target.RuleVersion = 1
	x.Target.AllowedPaths = []string{"src/example"}
	for _, ids := range [][]string{nil, {id()}, {key, key}} {
		tx := &mirrorTx{ids: ids}
		if err := w.revalidate(t.Context(), tx, x); err != agent.ErrDenied || tx.calls != 1 {
			t.Fatal("accepted missing, unpinned or duplicate evidence")
		}
	}
	tx := &mirrorTx{ids: []string{key}}
	if err := w.revalidate(t.Context(), tx, x); err != pgx.ErrNoRows || tx.calls != 2 {
		t.Fatal("lost inspection denial", err)
	}
}
