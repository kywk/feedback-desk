package analysisworker

import (
	"context"
	"os"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/cases"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

func TestComparison(t *testing.T) {
	file := os.Getenv("T22_JOB_FILE")
	if file == "" || len(os.Getenv("T09_FRESH")) != 64 || !strings.Contains(os.Getenv("T09_URL"), "@127.0.0.1:") {
		t.Skip("ticket/test-postgres.sh lifecycle")
	}
	b, err := os.ReadFile(file)
	ids := strings.Fields(string(b))
	w := &Worker{}
	s := &w.engine.Scope
	if err != nil || len(ids) != 5 || s.OrganizationID.Scan(ids[0]) != nil || s.WorkspaceID.Scan(ids[1]) != nil || s.UserID.Scan(ids[2]) != nil {
		t.Fatal("fixture")
	}
	ctx := context.Background()
	db, err := pgx.Connect(ctx, os.Getenv("T09_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	err = platform.WithScope(ctx, db, *s, func(tx pgx.Tx) error {
		task := agent.Task{Request: agent.Request{Work: ids[3], Version: ids[4]}}
		if _, e := w.comparison(ctx, tx, task); e != agent.ErrDenied {
			t.Fatal("missing authority", e)
		}
		allow := true
		w.AuthorizeComparison = func(_ context.Context, _ pgx.Tx, _ platform.Scope, c cases.Comparison) bool {
			return allow && c.EvidenceDigest == "proof"
		}
		d, e := w.comparison(ctx, tx, task)
		if e != nil {
			return e
		}
		p := analysis.PM{NextAction: "reply", ReplyDraft: "draft", Summary: "current"}
		pm, msg := d.apply(p, &analysis.PublicMessage{Body: "draft"})
		if msg != nil || pm.NextAction != "technical_analysis" || pm.ReplyDraft != "" || pm.Summary != "current" {
			t.Fatal("recurrence")
		}
		allow = false
		if _, e = w.comparison(ctx, tx, task); e != agent.ErrDenied {
			t.Fatal("revoked", e)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComparisonRouting(t *testing.T) {
	reply := analysis.PM{NextAction: "reply", ReplyDraft: "draft"}
	msg := &analysis.PublicMessage{Body: "draft"}
	for _, tc := range []struct {
		d    delta
		want string
	}{
		{delta{}, "reply"},
		{delta{revision: "bound", verified: true, decision: "resolved"}, "technical_analysis"},
		{delta{revision: "bound", verified: true, decision: "resolved", changed: true}, "handoff"},
		{delta{revision: "bound", decision: "unresolved"}, "handoff"},
	} {
		p, m := tc.d.apply(reply, msg)
		if p.NextAction != tc.want || (m != nil) != (tc.want == "reply") {
			t.Fatalf("expected %s", tc.want)
		}
	}
}
