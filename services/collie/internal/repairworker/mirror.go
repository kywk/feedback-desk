package repairworker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"collie/internal/agent"
	"collie/internal/inspection"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

func (w *worker) mirrorTarget(id string, t target) bool {
	root := os.Getenv("COLLIE_REPOSITORY_ROOT")
	if !valid(id) || !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || strings.TrimSpace(t.Locator) == "" {
		return false
	}
	if w.review != nil {
		return t.Directory == ""
	}
	return t.Directory == filepath.Join(root, id)
}

// The manifest supplies an expected OID only. Revalidate independently reads
// HEAD, branch, objects and files under the grant lock for every authorization.
func (w *worker) targetBase(ctx context.Context, id string, t target) (string, error) {
	if t.Locator == "" && w.review == nil {
		return base(ctx, t)
	}
	var mirrors []struct{ Repository, Mode, Locator, Authority, Branch, Base string }
	if !w.mirrorTarget(id, t) || json.Unmarshal([]byte(os.Getenv("COLLIE_REPOSITORY_MIRRORS")), &mirrors) != nil {
		return "", agent.ErrDenied
	}
	var expected string
	for _, m := range mirrors {
		if m.Repository != id {
			continue
		}
		if expected != "" || m.Mode != "remote" || m.Locator != t.Locator || m.Branch != t.Branch || !valid(m.Authority) || m.Base == "" {
			return "", agent.ErrDenied
		}
		expected = m.Base
	}
	if expected == "" {
		return "", agent.ErrDenied
	}
	checkout := t
	checkout.Directory = filepath.Join(os.Getenv("COLLIE_REPOSITORY_ROOT"), id)
	observed, err := base(ctx, checkout)
	if err != nil || observed != expected {
		return "", agent.ErrDenied
	}
	if w.review != nil {
		oid, err := w.review.Base(ctx, id, t.Locator, t.Branch)
		if err != nil {
			return "", err
		}
		if oid != expected {
			return "", agent.ErrDenied
		}
	}
	return observed, nil
}

// Pins.Reviews().Inspect has checked the latest analysis input, citation and
// modify rights. Recover that exact input ID, never a newer lookalike receipt.
func (w *worker) revalidate(ctx context.Context, tx pgx.Tx, x repair.Execution) error {
	t := x.Target
	var ids []string
	err := tx.QueryRow(ctx, `select array(
 select e.id::text from agent_tasks q
 cross join lateral jsonb_array_elements_text(q.input->'evidence_refs') ref(id)
 join evidence e on e.id::text=ref.id and e.ticket_id=$2
 where q.id=(select task_id from analyses where run_id=$1 and route='analysis' order by created_at desc,id desc limit 1)
 and case when e.kind='repository_inspection' then e.source_ref::jsonb->>'Repository' end=$3)`,
		x.RunID, x.TicketID, t.RepositoryID).Scan(&ids)
	if err != nil {
		return err
	}
	if len(ids) != 1 || w.cfg.Proofs[ids[0]] == "" {
		return agent.ErrDenied
	}
	q := inspection.Request{Ticket: x.TicketID, Version: x.VersionID, Policy: x.PolicyID, Repository: t.RepositoryID,
		BaseCommit: t.BaseCommit, RuleVersion: t.RuleVersion, Paths: t.AllowedPaths}
	_, err = inspection.Revalidate(ctx, tx, w.store.Queue.Scope, q, x.RunID, x.BaseBranch, ids[0], w.cfg.Proofs[ids[0]])
	return err
}
