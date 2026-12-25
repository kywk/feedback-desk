package corgi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
)

type remoteTask struct {
	ID, ContextID string
	Status        struct{ State string }
	Metadata      map[string]sdk.Object
	Artifacts     []artifact
}
type artifact struct {
	Parts []map[string]json.RawMessage
}

func (g *Gateway) matches(t agent.Task) bool {
	return t.Route.Source == "corgi" && t.Route.Protocol == "a2a_1.0" && t.Route.Provider == g.cfg.Provider && t.Route.ProviderVersion == g.cfg.Version && segment.MatchString(t.Route.Target) && segment.MatchString(t.Attempt) && t.Route.Instance == ""
}
func (g *Gateway) proof(t agent.Task, raw []byte) string {
	return id(g.binding(), g.project, t.Task, t.Attempt, t.Route.Provider, t.Route.Target, t.Authorization, digest(raw))
}

func (g *Gateway) verifyResponse(t agent.Task, raw []byte) (authority.Receipt, error) {
	var zero authority.Receipt
	var task remoteTask
	if !g.matches(t) || decodeTask(raw, &task) != nil || !segment.MatchString(task.ID) || !segment.MatchString(task.ContextID) ||
		(t.External != "" || t.Context != "") && (t.External != task.ID || t.Context != task.ContextID) {
		return zero, agent.ErrInvalid
	}
	if t.State == "cancelling" {
		return zero, ErrUnknown
	}
	if !time.Now().Before(t.Deadline) {
		return zero, agent.ErrConflict
	}
	// receipt/v1 does not attest metering. Preserve the last trusted counters.
	r := authority.Receipt{Source: "corgi", Provider: t.Route.Provider, Protocol: t.Route.Protocol, Attempt: t.Attempt, OperationKey: t.Attempt, External: task.ID, Context: task.ContextID, Proof: g.proof(t, raw), Tokens: t.Tokens, Cost: t.Cost}
	proof := task.Metadata[sdk.ReceiptURI]
	switch task.Status.State {
	case "TASK_STATE_SUBMITTED", "TASK_STATE_WORKING":
		if len(task.Artifacts) != 0 || proof != nil {
			return zero, agent.ErrInvalid
		}
		r.Status = "running"
	case "TASK_STATE_COMPLETED":
		if len(task.Artifacts) != 1 || len(task.Artifacts[0].Parts) != 1 {
			return zero, agent.ErrInvalid
		}
		part := task.Artifacts[0].Parts[0]
		for k := range part {
			if k != "data" && k != "mediaType" && k != "metadata" {
				return zero, agent.ErrInvalid
			}
		}
		r.Result = part["data"]
		b, err := os.ReadFile(filepath.Join(g.cfg.Dir, "key-"+r.Proof))
		var key sdk.JWK
		if err != nil || json.Unmarshal(b, &key) != nil {
			return zero, agent.ErrInvalid
		}
		keys := sdk.JWKS{Keys: []sdk.JWK{key}}
		token, _ := proof["jws"].(string)
		fields := strings.Split(token, ".")
		issued, _ := proof["issuedAt"].(string)
		at, e := time.Parse(time.RFC3339Nano, issued)
		if _, err = g.pinned(keys); err != nil || e != nil || at.IsZero() || at.After(time.Now().Add(time.Minute)) || len(fields) != 3 ||
			!uniqueJSON(decode(fields[0])) || !uniqueJSON(decode(fields[1])) ||
			!sdk.VerifyReceipt(proof, keys, task.ID, r.Result) || !matchesInput(t, r.Result) {
			return zero, agent.ErrInvalid
		}
		r.Status = "completed"
	default:
		return zero, ErrUnknown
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

func (g *Gateway) Authenticate(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	if len(ref) != 64 || !segment.MatchString(ref) {
		return authority.Receipt{}, agent.ErrInvalid
	}
	x := rudyExecutor{&Executor{gateway: g, task: t}}
	for _, status := range []rudy.Status{rudy.StatusNotSent, rudy.StatusRejected} {
		if ref == x.dispositionRef(status) {
			return x.disposition(status)
		}
	}
	if t.State == "cancelling" {
		return g.authenticateStop(ctx, tx, t, ref)
	}
	raw, err := os.ReadFile(filepath.Join(g.cfg.Dir, "proof-"+ref))
	if err != nil || g.proof(t, raw) != ref {
		return authority.Receipt{}, agent.ErrInvalid
	}
	return g.verifyResponse(t, raw)
}
