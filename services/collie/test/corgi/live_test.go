package corgi_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"collie/internal/agents"
	"collie/internal/corgi"
)

func fingerprint(id string) string {
	return fmt.Sprintf("%.8x", sha256.Sum256([]byte(id)))
}

type pmSetup struct {
	base, key, run string
	other          corgi.Scope
	client         *corgi.Client
	req            corgi.Request
}

func preflightPM(ctx context.Context, getenv func(string) string) (*pmSetup, error) {
	env := make(map[string]string)
	var missing []string
	for _, name := range []string{"URL", "WORKSPACE", "PROJECT", "LINEAGE", "PROJECT_KEY", "USER", "OTHER_USER", "TYPE", "TARGET", "REVISION", "RUN"} {
		full := "COLLIE_C305_" + name
		env[name] = getenv(full)
		if strings.TrimSpace(env[name]) == "" {
			missing = append(missing, full)
		}
	}
	if len(missing) > 0 {
		return nil, errors.New("missing " + strings.Join(missing, ", "))
	}
	revision, err := strconv.ParseInt(env["REVISION"], 10, 64)
	if err != nil || revision <= 0 {
		return nil, errors.New("invalid COLLIE_C305_REVISION")
	}
	scope := corgi.Scope{WorkspaceID: env["WORKSPACE"], ProjectID: env["PROJECT"], UserID: env["USER"], LineageID: env["LINEAGE"]}
	other := scope
	other.UserID = env["OTHER_USER"]
	if other.UserID == scope.UserID {
		return nil, errors.New("two distinct approved users required")
	}
	base, key, run := env["URL"], env["PROJECT_KEY"], env["RUN"]
	// The longer cancellation key must also fit before creating the first task.
	if !strings.HasPrefix(base, "https://") || !taskIDPattern.MatchString("c305:"+run+":cancel") {
		return nil, corgi.ErrInvalid
	}
	client, err := corgi.New(base, scope, key)
	if err != nil {
		return nil, err
	}
	client = client.WithRateLimitRetry()
	peer, err := corgi.New(base, other, key)
	if err != nil {
		return nil, err
	}
	b := corgi.Binding{
		Scope: scope, Mode: corgi.GatewayVerified, Role: "pm", TicketRef: "tk_12", InputRevision: "42",
		Publication: corgi.Publication{Revision: revision, Target: corgi.Target{Type: env["TYPE"], ID: env["TARGET"]}},
	}
	input := []byte(`{"schema_version":"1.0","role":"pm","ticket_ref":"tk_12","input_revision":"42","summary":"儲存後仍在載入","evidence_refs":[]}`)
	if err := agents.ValidateInput(b, input); err != nil {
		return nil, err
	}
	req, err := client.Prepare(ctx, b, input, "c305:"+run+":pm")
	if err != nil {
		return nil, fmt.Errorf("USER Prepare: %w", err)
	}
	b.Scope = other
	if _, err := peer.WithRateLimitRetry().Prepare(ctx, b, input, req.Key); err != nil {
		return nil, fmt.Errorf("OTHER_USER Prepare: %w", err)
	}
	return &pmSetup{base: base, key: key, run: run, other: other, client: client, req: req}, nil
}

func TestLivePMPreflight(t *testing.T) {
	if os.Getenv("COLLIE_C305_PREFLIGHT") != "1" {
		t.Skip("requires COLLIE_C305_PREFLIGHT=1")
	}
	if os.Getenv("COLLIE_C305_LIVE") != "" {
		t.Fatal("unset COLLIE_C305_LIVE for preflight")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if _, err := preflightPM(ctx, os.Getenv); err != nil {
		t.Fatal(err)
	}
	t.Log("USER and OTHER_USER can see the configured PM target and revision")
}

func TestLivePM(t *testing.T) {
	if os.Getenv("COLLIE_C305_LIVE") != "1" {
		t.Skip("requires approved Corgi test project")
	}
	if os.Getenv("COLLIE_C305_PREFLIGHT") != "" || flag.Lookup("test.run").Value.String() != "^TestLivePM$" {
		t.Fatal("unset COLLIE_C305_PREFLIGHT and select only ^TestLivePM$")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	setup, err := preflightPM(ctx, os.Getenv)
	check(err)
	client, req := setup.client, setup.req
	base, key, other := setup.base, setup.key, setup.other
	scope := req.Binding.Scope
	ref, err := client.Send(ctx, req)
	check(err)
	t.Logf("publication=%d task=%s", req.Binding.Publication.Revision, fingerprint(ref.TaskID))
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

	stop, err := client.Prepare(ctx, req.Binding, req.Input, "c305:"+setup.run+":cancel")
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
