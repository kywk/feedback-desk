package api

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func claimReject(t *testing.T, status int, run func()) {
	t.Helper()
	defer func() {
		f, ok := recover().(failure)
		if !ok || statusOf(f.err) != status {
			t.Fatalf("expected rejection %d, got %v", status, f.err)
		}
	}()
	run()
}

func TestClaimTools(t *testing.T) {
	attempt := id()
	calls := map[string]object{
		"task_list":      {"cursor": ""},
		"task_claim":     {"taskId": id(), "operationKey": "claim"},
		"task_heartbeat": {"attemptId": attempt, "leaseToken": int64(1)},
		"task_tool_call": {"attemptId": attempt, "leaseToken": int64(1), "operationKey": "tool", "tool": "read", "arguments": object{}},
		"task_submit":    {"attemptId": attempt, "leaseToken": int64(1), "operationKey": "submit", "result": object{}},
	}
	for _, tool := range claimDiscovery() {
		name := tool["name"].(string)
		args := calls[name]
		claimArgs(name, args)
		args["workspaceId"] = id()
		claimReject(t, 400, func() { claimArgs(name, args) })
		delete(calls, name)
	}
	if len(calls) != 0 {
		t.Fatal("missing discovery")
	}
	claimReject(t, 400, func() { claimArgs("create_ticket", object{}) })
	for _, token := range []any{"1", int64(0), int64(-1), nil} {
		claimReject(t, 400, func() { claimArgs("task_heartbeat", object{"attemptId": attempt, "leaseToken": token}) })
	}
}

func TestClaimSubmissionBinding(t *testing.T) {
	task, attempt := id(), id()
	result := object{"schema_version": "1.0", "role": "pm", "policy_revision": "synthetic_pm", "instruction_revision": "2",
		"input_revision": "i1", "task_ref": task, "attempt_ref": attempt, "summary": "synthetic", "classification": "bug",
		"next_action": "handoff", "questions": []string{}, "evidence_refs": []string{}}
	validatePMResult(result, task, attempt, "i1", "2")
	for k, v := range (object{"role": "qa", "policy_revision": "other", "instruction_revision": "1", "input_revision": "i2",
		"task_ref": id(), "attempt_ref": id(), "next_action": "ask", "stopRef": "fake", "questions": []string{"?"}, "evidence_refs": []string{"a", "a"}}) {
		changed := maps.Clone(result)
		changed[k] = v
		claimReject(t, 422, func() { validatePMResult(changed, task, attempt, "i1", "2") })
	}
}

// Simulate only ownership and receipt storage. No attempt transition is
// permitted, even when the runner reports a successful exit.
type cleanupStore struct {
	pgx.Tx
	holder, attempt, key, proof string
	saved                       object
}

func (s *cleanupStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return loginRow(func(dst ...any) error {
		switch {
		case strings.Contains(sql, "FROM task_attempts"):
			if args[0] != s.attempt || args[1] != s.holder || args[2] != int64(2) {
				return pgx.ErrNoRows
			}
		case strings.Contains(sql, "FROM operation_receipts"):
			if s.saved == nil || args[0] != s.holder || args[1] != s.key {
				return pgx.ErrNoRows
			}
			*dst[0].(*string) = s.proof
			*dst[1].(*object) = s.saved
		default:
			panic(sql)
		}
		return nil
	})
}

func (s *cleanupStore) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "INSERT INTO operation_receipts"):
		if args[5] != "reportCleanup" || args[6] != s.attempt {
			panic("unexpected receipt")
		}
		s.key, s.proof = args[4].(string), args[7].(string)
	case strings.Contains(sql, "INSERT INTO audit_logs"):
	case strings.Contains(sql, "UPDATE operation_receipts SET state='reconciling'"):
		s.saved = args[0].(object)
	default:
		panic(sql)
	}
	return pgconn.CommandTag{}, nil
}

func TestClaimCleanup(t *testing.T) {
	s := &cleanupStore{holder: id(), attempt: id()}
	report := object{"attemptId": s.attempt, "leaseToken": int64(2), "stopRef": "observation", "releaseRef": "release", "exitCode": int64(0)}
	run := func(holder string) *request {
		q := &request{ctx: t.Context(), tx: s, op: "reportCleanup", key: "release", input: maps.Clone(report), actor: holder, receipt: id()}
		q.recordCleanup(holder)
		return q
	}
	claimReject(t, 404, func() { run(id()) })
	first := run(s.holder)
	again := run(s.holder)
	if first.status != 202 || again.status != 202 || len(again.output) != 2 || again.output["state"] != "reconciling" || again.output["receiptId"] != first.receipt || s.saved["report"] == nil {
		t.Fatal("cleanup acknowledgement")
	}
	report["exitCode"] = int64(-1)
	claimReject(t, 409, func() { run(s.holder) })
	report["leaseToken"] = int64(1)
	claimReject(t, 404, func() { run(s.holder) })
	report["stopped"] = true
	claimReject(t, 400, func() { run(s.holder) })
}
