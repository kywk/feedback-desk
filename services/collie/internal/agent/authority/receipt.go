package authority

import (
	"bytes"
	"context"
	"strings"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

func (a *Authority) Verify(ctx context.Context, tx pgx.Tx, t agent.Task, e agent.Event) error {
	if a == nil || a.authenticate == nil || tx == nil {
		return agent.ErrDenied
	}
	if e.Attempt != t.Attempt || e.Instance != t.Route.Instance || e.Lease != t.Lease || strings.TrimSpace(e.Proof) == "" ||
		e.Tokens < t.Tokens || e.Cost < t.Cost {
		return agent.ErrInvalid
	}
	key := t.Attempt
	if e.Action == "cancelled" {
		key = e.OperationKey
		if strings.TrimSpace(key) == "" || key == t.Attempt {
			return agent.ErrInvalid
		}
	} else if e.OperationKey != "" && e.OperationKey != key {
		return agent.ErrInvalid
	}
	status := strings.TrimPrefix(e.Action, "found_")
	switch e.Action {
	case "started", "found", "usage":
		status = "running"
		if t.Question != "" {
			status = "waiting_input"
		}
	case "completed", "found_completed":
		if len(e.Result) == 0 {
			return agent.ErrInvalid
		}
	case "failed", "found_failed", "cancelled":
		if strings.TrimSpace(e.Stop) == "" || strings.TrimSpace(e.Release) == "" {
			return agent.ErrInvalid
		}
	default:
		return agent.ErrInvalid
	}
	if e.Action == "usage" && e.External == "" && e.Context == "" {
		e.External, e.Context = t.External, t.Context
	}
	if strings.TrimSpace(e.External) == "" || strings.TrimSpace(e.Context) == "" || t.External != "" && (e.External != t.External || e.Context != t.Context) {
		return agent.ErrInvalid
	}
	r, err := a.authenticate(ctx, tx, t, e.Proof)
	if err != nil {
		return err
	}
	if r.Source != t.Route.Source || r.Provider != t.Route.Provider || r.Protocol != t.Route.Protocol ||
		r.OperationKey != key || r.Attempt != t.Attempt || r.External != e.External || r.Context != e.Context ||
		r.Status != status || r.Proof != e.Proof || r.Stop != e.Stop || r.Release != e.Release ||
		r.Tokens != e.Tokens || r.Cost != e.Cost || !bytes.Equal(r.Result, e.Result) || status != "completed" && len(e.Result) != 0 {
		return agent.ErrInvalid
	}
	return nil
}
