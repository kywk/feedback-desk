package a2a

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
)

// EvidenceCheck validates local originals for tool operations, result references,
// process exit and resource release. tx is nil at intake. No network I/O.
type EvidenceCheck func(context.Context, pgx.Tx, agent.Task, authority.Receipt, []string) error

type remote struct {
	ID, ContextID string
	Status        struct{ State string }
	Metadata      struct {
		Receipt struct{ Payload, Signature []byte }
	}
	Artifacts []struct{ Parts []map[string]json.RawMessage }
}
type claims struct {
	Binding, AttemptID, OperationKey, TaskID, ContextID, State, Currency, ResultSHA256, StopRef, ReleaseRef string
	Tokens, Cost                                                                                            *int64
	ToolRefs                                                                                                []string
	ExpiresAt                                                                                               time.Time
}

// Store.Apply performs full role validation under the current grant.
func sameInput(t agent.Task, result json.RawMessage) bool {
	var in, out map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(result, &out) != nil {
		return false
	}
	for _, k := range strings.Fields("schema_version role task_ref attempt_ref input_revision policy_revision instruction_revision stage") {
		if k == "stage" && in[k] == nil && out[k] == nil {
			continue
		}
		var a, b string
		if json.Unmarshal(in[k], &a) != nil || json.Unmarshal(out[k], &b) != nil || a == "" || a != b {
			return false
		}
		switch k {
		case "schema_version":
			if a != "1.0" {
				return false
			}
		case "task_ref":
			if a != t.Task {
				return false
			}
		case "attempt_ref":
			if a != t.Attempt {
				return false
			}
		}
	}
	return true
}

var _ authority.Authenticate = (*Client)(nil).Authenticate

func (c *Client) Authenticate(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	var zero authority.Receipt
	if !c.matches(t) || len(ref) != 64 || !segment.MatchString(ref) {
		return zero, agent.ErrDenied
	}
	raw, err := os.ReadFile(filepath.Join(c.cfg.Dir, "proof-"+ref))
	if err != nil || len(raw) > limit || ref != id(c.binding(t), digest(raw)) || !uniqueJSON(raw) {
		return zero, agent.ErrInvalid
	}
	r, err := c.verify(ctx, tx, t, raw, ref)
	if t.State == "cancelling" && r.Status == "running" {
		return zero, ErrUnknown
	}
	return r, err
}

func (c *Client) verify(ctx context.Context, tx pgx.Tx, t agent.Task, raw []byte, ref string) (authority.Receipt, error) {
	var zero authority.Receipt
	var envelope struct {
		Task    *remote
		Message json.RawMessage
		ID      json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Message != nil {
		return zero, agent.ErrInvalid
	}
	task := envelope.Task
	if task == nil {
		task = &remote{}
		if json.Unmarshal(raw, task) != nil {
			return zero, agent.ErrInvalid
		}
	} else if envelope.ID != nil {
		return zero, agent.ErrInvalid
	}
	sig := task.Metadata.Receipt
	var p claims
	if !ed25519.Verify(c.cfg.PublicKey, sig.Payload, sig.Signature) || !uniqueJSON(sig.Payload) || json.Unmarshal(sig.Payload, &p) != nil ||
		p.Binding != c.binding(t) || p.AttemptID != t.Attempt || !segment.MatchString(task.ID) || strings.TrimSpace(task.ContextID) == "" ||
		task.ID != p.TaskID || task.ContextID != p.ContextID || task.Status.State != p.State ||
		t.External != "" && (t.External != p.TaskID || t.Context != p.ContextID) || !time.Now().Before(p.ExpiresAt) ||
		p.Currency != t.Currency || p.Tokens == nil || p.Cost == nil || *p.Tokens < t.Tokens || *p.Cost < t.Cost ||
		len(p.ToolRefs) > 0 && (!validSet(p.ToolRefs, nil) || len(t.Assignment().Tools) == 0) {
		return zero, agent.ErrInvalid
	}
	r := authority.Receipt{Source: t.Route.Source, Protocol: t.Route.Protocol, Provider: t.Route.Provider, Attempt: t.Attempt, OperationKey: t.Attempt, Proof: ref, External: p.TaskID, Context: p.ContextID, Tokens: *p.Tokens, Cost: *p.Cost}
	switch p.State {
	case "TASK_STATE_WORKING", "TASK_STATE_SUBMITTED":
		r.Status = "running"
	case "TASK_STATE_COMPLETED":
		if len(task.Artifacts) != 1 || len(task.Artifacts[0].Parts) != 1 || len(task.Artifacts[0].Parts[0]) != 1 {
			return zero, agent.ErrInvalid
		}
		r.Result = task.Artifacts[0].Parts[0]["data"]
		if digest(r.Result) != p.ResultSHA256 || !sameInput(t, r.Result) {
			return zero, agent.ErrInvalid
		}
		r.Status = "completed"
	case "TASK_STATE_FAILED", "TASK_STATE_CANCELED":
		if strings.TrimSpace(p.StopRef) == "" || strings.TrimSpace(p.ReleaseRef) == "" || p.StopRef == p.ReleaseRef {
			return zero, ErrUnknown
		}
		r.Status, r.Stop, r.Release = "failed", p.StopRef, p.ReleaseRef
		if p.State == "TASK_STATE_CANCELED" {
			r.Status, r.OperationKey = "cancelled", cancelKey(t)
		}
	default:
		return zero, ErrUnknown
	}
	if r.OperationKey != p.OperationKey || r.Status != "completed" && (len(task.Artifacts) != 0 || p.ResultSHA256 != "") || r.Stop != p.StopRef || r.Release != p.ReleaseRef {
		return zero, agent.ErrInvalid
	}
	if t.State == "cancelling" {
		if r.Status != "cancelled" && r.Status != "running" {
			return zero, agent.ErrConflict
		}
	} else if r.Status == "cancelled" || !time.Now().Before(t.Deadline) {
		return zero, agent.ErrConflict
	}
	if c.cfg.VerifyEvidence(ctx, tx, t, r, p.ToolRefs) != nil {
		return zero, agent.ErrDenied
	}
	return r, nil
}
