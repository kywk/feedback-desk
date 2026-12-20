package openai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Run returns only scoped, egress-approved evidence after isolation cleanup.
// Lookup must never execute the operation.
type Runner interface {
	Run(context.Context, platform.Scope, agent.Event, string) ([]string, error)
	Lookup(context.Context, platform.Scope, agent.Event) ([]string, error)
}

func (s *session) Tool(ctx context.Context, c rt.Call) ([]string, error) {
	var args map[string]string
	if json.Unmarshal([]byte(c.Arguments), &args) != nil || strings.TrimSpace(args["repository"]) == "" {
		return nil, agent.ErrInvalid
	}
	for k := range args {
		if k != "repository" && !(k == "command" && c.Name == "command") && !(k == "payload" && c.Name != "command") {
			return nil, agent.ErrInvalid
		}
	}
	e := s.event("tool")
	e.Tool = c.Name
	e.Repository = args["repository"]
	e.Command = args["command"]
	e.OperationKey = "tool/" + digest([]byte(c.ID))
	e.ArgumentsDigest = digest([]byte(c.Arguments))
	if err := s.active(ctx, e); err != nil {
		if errors.Is(err, agent.ErrConflict) {
			if lookupErr := s.RecoverTool(ctx, e); lookupErr != nil {
				return nil, errors.Join(rt.ErrUnknown, lookupErr)
			}
			return nil, rt.ErrUnknown
		}
		return nil, err
	}
	refs, err := s.runner.Run(ctx, s.scope, e, args["payload"])
	if err != nil {
		return nil, rt.ErrUnknown
	}
	if err = s.recordTool(ctx, e, refs); err != nil {
		return nil, rt.ErrUnknown
	}
	return refs, nil
}

func (x *Executor) recordTool(ctx context.Context, e agent.Event, refs []string) error {
	if refs == nil {
		return agent.ErrInvalid
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" || seen[ref] {
			return agent.ErrInvalid
		}
		seen[ref] = true
	}
	return platform.WithScope(ctx, x.store.DB, x.scope, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update operation_receipts set state='recorded',result=$6,checked_at=clock_timestamp()
 where actor_ref=$1 and operation_key=$2 and request_digest=$3 and target_ref=$4 and action=$5 and state='pending'`, e.Attempt, e.OperationKey, e.ArgumentsDigest, e.Repository, "agent.tool."+e.Tool, map[string]any{"evidenceRefs": refs})
		if err == nil && tag.RowsAffected() != 1 {
			return agent.ErrConflict
		}
		return err
	})
}

// RecoverTool reconciles a committed permit without running it again.
func (x *Executor) RecoverTool(ctx context.Context, e agent.Event) error {
	if e.Attempt != x.task.Attempt || e.Lease != x.task.Lease || x.runner == nil {
		return agent.ErrDenied
	}
	t, err := x.store.Recover(ctx, x.scope, x.task.Task)
	if err != nil {
		return err
	}
	if t.Attempt != e.Attempt {
		return agent.ErrConflict
	}
	var state string
	err = platform.WithScope(ctx, x.store.DB, x.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select state from operation_receipts where actor_ref=$1 and operation_key=$2 and request_digest=$3 and target_ref=$4 and action=$5`, e.Attempt, e.OperationKey, e.ArgumentsDigest, e.Repository, "agent.tool."+e.Tool).Scan(&state)
	})
	if err != nil || state == "recorded" {
		return err
	}
	if state != "pending" {
		return agent.ErrConflict
	}
	refs, err := x.runner.Lookup(ctx, x.scope, e)
	if err != nil {
		return err
	}
	return x.recordTool(ctx, e, refs)
}
