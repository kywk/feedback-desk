package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

// Decode the flat tool schema without accepting JSON null or last-key-wins.
func toolArgs(c rt.Call) (map[string]string, error) {
	d := json.NewDecoder(strings.NewReader(c.Arguments))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, agent.ErrInvalid
	}
	args := map[string]string{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok || (k != "repository" && !(k == "command" && c.Name == "command") && !(k == "payload" && c.Name != "command")) {
			return nil, agent.ErrInvalid
		}
		var value *string
		if _, duplicate := args[k]; duplicate || d.Decode(&value) != nil || value == nil {
			return nil, agent.ErrInvalid
		}
		args[k] = *value
	}
	if _, err := d.Token(); err != nil || d.Decode(new(any)) != io.EOF || strings.TrimSpace(args["repository"]) == "" || c.Name == "command" && strings.TrimSpace(args["command"]) == "" {
		return nil, agent.ErrInvalid
	}
	return args, nil
}

func (s *session) Tool(ctx context.Context, c rt.Call) ([]string, error) {
	args, err := toolArgs(c)
	if err != nil {
		return nil, err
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
