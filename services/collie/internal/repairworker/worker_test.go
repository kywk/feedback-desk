package repairworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/repair"
	"collie/internal/source"
)

func TestClosedRDInput(t *testing.T) {
	c := config{Plan: repair.Key{Ticket: "ticket"}, InstructionRevision: "2", Currency: "USD", Tokens: 10, Cost: 5, Deadline: time.Now().Add(time.Minute), Targets: map[string]target{"repo": {Summary: "fixture", Approval: "approved"}}}
	task := agent.Task{Request: agent.Request{Required: []string{"text", "read", "modify"}, Currency: c.Currency, Deadline: c.Deadline, MaxTokens: 10, MaxCost: 5}}
	input := map[string]any{"schema_version": "1.0", "role": "rd", "stage": "repair", "ticket_ref": "ticket", "task_ref": "task", "attempt_ref": "attempt", "approval_ref": "approved", "repositories": []string{"repo"}, "instruction_revision": "2", "input_revision": "1", "policy_revision": "3", "summary": "fixture", "evidence_refs": []string{}, "acceptance_criteria": []string{}}
	check := func(want string) {
		t.Helper()
		task.Input, _ = json.Marshal(input)
		if c.approved(task) != want {
			t.Fatal("unexpected RD scope")
		}
	}
	check("repo")
	for field, value := range map[string]any{"approval_ref": "other", "summary": "raw", "repositories": []string{"repo", "other"}, "evidence_refs": []string{"extra"}, "stage": "analysis", "unknown": true} {
		old, exists := input[field]
		input[field] = value
		check("")
		if exists {
			input[field] = old
		} else {
			delete(input, field)
		}
	}
	task.MaxTokens++
	check("")
}
func TestIsolationRequired(t *testing.T) {
	if err := Run(t.Context(), source.Scope{}, "", "execute", nil, nil); err != repair.ErrStopped {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COLLIE_REPOSITORY_ROOT", root)
	if err = os.Symlink(root, filepath.Join(root, "redirect")); err != nil {
		t.Fatal(err)
	}
	if _, err = base(t.Context(), target{Directory: filepath.Join(root, "redirect"), Branch: "main"}); err != agent.ErrDenied {
		t.Fatal("accepted redirected checkout")
	}
}
