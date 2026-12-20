package corgi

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

type envelope struct{ Task remoteTask }
type remoteTask struct {
	ID, ContextID string
	Status        struct{ State string }
	Metadata      struct {
		Receipt struct{ Payload, Signature []byte }
	}
	Artifacts []struct {
		Parts []struct{ Data json.RawMessage }
	}
}
type claims struct {
	ProjectID, Alias, AttemptID, OperationKey, TaskID, ContextID, State, Currency, ResultSHA256, StopRef, ReleaseRef string
	Tokens, Cost                                                                                                     *int64
	ExpiresAt                                                                                                        time.Time
}

func (g *Gateway) matches(t agent.Task) bool {
	return t.Route.Source == "corgi" && t.Route.Protocol == "a2a_1.0" && t.Route.Provider == g.cfg.Provider && t.Route.ProviderVersion == g.cfg.Version && segment.MatchString(t.Route.Target) && segment.MatchString(t.Attempt) && t.Route.Instance == ""
}
func (g *Gateway) proof(t agent.Task, raw []byte) string {
	return id(g.binding(), g.project, t.Task, t.Attempt, t.Route.Provider, t.Route.Target, t.Authorization, digest(raw))
}

func (g *Gateway) verifyResponse(t agent.Task, raw []byte) (authority.Receipt, error) {
	var zero authority.Receipt
	var env envelope
	if !g.matches(t) || json.Unmarshal(raw, &env) != nil {
		return zero, agent.ErrInvalid
	}
	task := env.Task
	if task.ID == "" && json.Unmarshal(raw, &task) != nil {
		return zero, agent.ErrInvalid
	}
	proof := task.Metadata.Receipt
	var c claims
	if !ed25519.Verify(g.cfg.PublicKey, proof.Payload, proof.Signature) || json.Unmarshal(proof.Payload, &c) != nil ||
		c.ProjectID != g.project || c.Alias != t.Route.Target || c.AttemptID != t.Attempt ||
		!segment.MatchString(task.ID) || strings.TrimSpace(task.ContextID) == "" || task.ID != c.TaskID || task.ContextID != c.ContextID ||
		task.Status.State != c.State || c.Currency != t.Currency || c.Tokens == nil || c.Cost == nil || *c.Tokens < t.Tokens || *c.Cost < t.Cost ||
		!time.Now().Before(c.ExpiresAt) || t.External != "" && (task.ID != t.External || task.ContextID != t.Context) {
		return zero, agent.ErrInvalid
	}
	r := authority.Receipt{Source: "corgi", Provider: t.Route.Provider, Protocol: t.Route.Protocol, Attempt: t.Attempt, OperationKey: t.Attempt, External: c.TaskID, Context: c.ContextID, Proof: g.proof(t, raw), Tokens: *c.Tokens, Cost: *c.Cost}
	switch c.State {
	case "TASK_STATE_SUBMITTED", "TASK_STATE_WORKING":
		r.Status = "running"
	case "TASK_STATE_COMPLETED":
		if len(task.Artifacts) != 1 || len(task.Artifacts[0].Parts) != 1 {
			return zero, agent.ErrInvalid
		}
		r.Result = task.Artifacts[0].Parts[0].Data
		if digest(r.Result) != c.ResultSHA256 || !matchesInput(t, r.Result) {
			return zero, agent.ErrInvalid
		}
		r.Status = "completed"
	case "TASK_STATE_FAILED", "TASK_STATE_CANCELED":
		if strings.TrimSpace(c.StopRef) == "" || strings.TrimSpace(c.ReleaseRef) == "" || c.StopRef == c.ReleaseRef {
			return zero, agent.ErrInvalid
		}
		r.Stop, r.Release = c.StopRef, c.ReleaseRef
		r.Status = "failed"
		if c.State == "TASK_STATE_CANCELED" {
			r.Status = "cancelled"
			r.OperationKey = cancelKey(t)
		}
	default:
		return zero, agent.ErrInvalid
	}
	if c.OperationKey != r.OperationKey || r.Status != "completed" && (len(task.Artifacts) != 0 || c.ResultSHA256 != "") || r.Stop != c.StopRef || r.Release != c.ReleaseRef {
		return zero, agent.ErrInvalid
	}
	if t.State == "cancelling" && r.Status == "running" {
		return r, nil
	}
	if r.Status == "cancelled" {
		if t.State != "cancelling" {
			return zero, agent.ErrConflict
		}
	} else if t.State == "cancelling" || !time.Now().Before(t.Deadline) {
		return zero, agent.ErrConflict
	}
	return r, nil
}

// Store.Apply performs the full role schema and reference checks with the live grant.
func matchesInput(t agent.Task, result json.RawMessage) bool {
	var in, out map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(result, &out) != nil {
		return false
	}
	for _, k := range strings.Fields("schema_version role task_ref attempt_ref input_revision policy_revision instruction_revision stage") {
		var a, b string
		if k == "stage" && in[k] == nil && out[k] == nil {
			continue
		}
		if json.Unmarshal(in[k], &a) != nil || json.Unmarshal(out[k], &b) != nil || a == "" || a != b {
			return false
		}
	}
	return true
}

var _ authority.Authenticate = (*Gateway)(nil).Authenticate

func (g *Gateway) Authenticate(_ context.Context, _ pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	if len(ref) != 64 || !segment.MatchString(ref) {
		return authority.Receipt{}, agent.ErrInvalid
	}
	raw, err := os.ReadFile(filepath.Join(g.cfg.Dir, "proof-"+ref))
	if err != nil || g.proof(t, raw) != ref {
		return authority.Receipt{}, agent.ErrInvalid
	}
	r, err := g.verifyResponse(t, raw)
	if t.State == "cancelling" && r.Status == "running" {
		return authority.Receipt{}, ErrUnknown
	}
	return r, err
}
