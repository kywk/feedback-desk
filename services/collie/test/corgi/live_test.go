package corgi_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"collie/internal/agents"
	"collie/internal/corgi"
)

func fingerprint(id string) string {
	return fmt.Sprintf("%.8x", sha256.Sum256([]byte(id)))
}

func TestLivePM(t *testing.T) {
	if os.Getenv("COLLIE_C305_LIVE") != "1" {
		t.Skip("requires approved Corgi test project")
	}
	env := func(name string) string {
		t.Helper()
		v := os.Getenv("COLLIE_C305_" + name)
		if v == "" {
			t.Fatal("missing COLLIE_C305_" + name)
		}
		return v
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	revision, err := strconv.ParseInt(env("REVISION"), 10, 64)
	if err != nil || revision <= 0 {
		t.Fatal("invalid publication revision")
	}
	scope := corgi.Scope{WorkspaceID: env("WORKSPACE"), ProjectID: env("PROJECT"), UserID: env("USER"), LineageID: env("LINEAGE")}
	other := scope
	other.UserID = env("OTHER_USER")
	if other.UserID == scope.UserID {
		t.Fatal("two distinct approved users required")
	}
	base, key, run := env("URL"), env("PROJECT_KEY"), env("RUN")
	client, err := corgi.New(base, scope, key)
	check(err)
	client = client.WithRateLimitRetry()
	peer, err := corgi.New(base, other, key)
	check(err)
	peer = peer.WithRateLimitRetry()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	b := corgi.Binding{
		Scope: scope, Mode: corgi.GatewayVerified, Role: "pm", TicketRef: "tk_12", InputRevision: "42",
		Publication: corgi.Publication{Revision: revision, Target: corgi.Target{Type: env("TYPE"), ID: env("TARGET")}},
	}
	input := []byte(`{"schema_version":"1.0","role":"pm","ticket_ref":"tk_12","input_revision":"42","summary":"儲存後仍在載入","evidence_refs":[]}`)
	check(agents.ValidateInput(b, input))
	req, err := client.Prepare(ctx, b, input, "c305:"+run+":pm")
	check(err)
	// Confirm the second identity can see the publication before testing isolation.
	peerBinding := b
	peerBinding.Scope = other
	_, err = peer.Prepare(ctx, peerBinding, input, req.Key)
	check(err)

	ref, err := client.Send(ctx, req)
	check(err)
	t.Logf("publication=%d task=%s", revision, fingerprint(ref.TaskID))
	replay, err := corgi.New(base, scope, key)
	check(err)
	replay = replay.WithRateLimitRetry()
	again, err := replay.Send(ctx, req)
	check(err)
	if again != ref {
		t.Fatal("replay returned a different task")
	}
	task, err := replay.Poll(ctx, again)
	check(err)
	result, err := replay.Result(ctx, again, task.Attempt)
	check(err)
	if result.Ref != task.ResultRef {
		t.Fatal("released reference changed")
	}
	if _, err := agents.ValidateResult(req, []byte(result.Output), agents.Limits{}); err != nil {
		t.Fatal("invalid PM output")
	}
	t.Logf("replay=same attempt=%s lease=%d result=%s", fingerprint(task.Attempt.ID), task.Attempt.LeaseVersion, fingerprint(result.Ref))
	check(probeDenied(ctx, base, other, key, ref.TaskID, false, nil))
	t.Log("cross-user task GET=404 not_found")
	check(probeDenied(ctx, base, other, key, ref.TaskID, true, nil))
	t.Log("cross-user result GET=404 not_found")

	stop, err := client.Prepare(ctx, b, input, "c305:"+run+":cancel")
	check(err)
	second, err := client.Send(ctx, stop)
	check(err)
	if second == ref {
		t.Fatal("refusing to cancel the completed task")
	}
	t.Logf("cancel task=%s", fingerprint(second.TaskID))
	var active corgi.Task
	for {
		active, err = client.Get(ctx, second)
		check(err)
		if active.Status != "queued" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Second):
		}
	}
	if active.Status != "running" || active.Attempt.ID == "" || active.Attempt.LeaseVersion <= 0 {
		t.Fatal("need a running attempt for cancellation")
	}
	t.Logf("cancel attempt=%s lease=%d", fingerprint(active.Attempt.ID), active.Attempt.LeaseVersion)
	_, err = client.Cancel(ctx, second)
	check(err)
	last, err := replay.Poll(ctx, second)
	check(err)
	if last.Status != "cancelled" || last.PendingReconciliation ||
		last.Attempt.ID != active.Attempt.ID || last.Attempt.LeaseVersion != active.Attempt.LeaseVersion {
		t.Fatal("cancellation not reconciled for original attempt")
	}
	if _, err := replay.Result(ctx, second, active.Attempt); !errors.Is(err, corgi.ErrUnreleased) {
		t.Fatal("expected unreleased cancelled result")
	}
	t.Log("cancelled pending_reconciliation=false client.Result=unreleased (local check)")
	check(probeDenied(ctx, base, scope, key, second.TaskID, true, nil))
	t.Log("cancelled result GET=404 not_found")
}
