package delivery

import (
	"context"
	"errors"
	"os"
	"reflect"
	"time"

	"airedale/internal/git"
	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

type record struct {
	ID, Repository, Base string
	Order                int
	Intent               git.Intent
	State, MR            string
}

// Load returns only a complete, currently authorized set for git.Resume.
// The caller must observe every MR against its persisted intent in this tx.
func Load(ctx context.Context, tx pgx.Tx, planID string) ([]git.Input, error) {
	b, err := authorize(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	_, index, err := b.current(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	if index != len(b.inputs) {
		return nil, ErrBlocked
	}
	return b.inputs, nil
}

func (b batch) current(ctx context.Context, tx pgx.Tx, plan string) (record, int, error) {
	rows, err := tx.Query(ctx, `SELECT id,repository_id,base_commit,deploy_order,branch,head_commit,request_digest,state,coalesce(mr_ref,'')
 FROM repair_deliveries WHERE plan_id=$1 AND ticket_id=$2 ORDER BY deploy_order FOR UPDATE`, plan, b.scope.TicketID)
	if err != nil {
		return record{}, 0, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var r record
		if err = rows.Scan(&r.ID, &r.Repository, &r.Base, &r.Order, &r.Intent.Branch, &r.Intent.HeadCommit, &r.Intent.RequestDigest, &r.State, &r.MR); err != nil {
			return record{}, 0, err
		}
		records = append(records, r)
	}
	if err = rows.Err(); err != nil {
		return record{}, 0, err
	}
	return b.bind(records)
}

func (b batch) bind(records []record) (record, int, error) {
	for i, r := range records {
		if i >= len(b.inputs) || r.Order != i+1 || r.Repository != b.inputs[i].Target.RepositoryID || r.Base != b.inputs[i].Target.BaseCommit || r.Intent.Branch != "repair/"+r.ID {
			return record{}, 0, ErrBlocked
		}
		b.inputs[i].OperationID = r.ID
		if r.State != "open" {
			if i != len(records)-1 || r.State == "stopped" {
				return record{}, 0, ErrBlocked
			}
			return r, i, nil
		}
		if r.MR == "" {
			return record{}, 0, ErrBlocked
		}
	}
	return record{}, len(records), nil
}

// Run scans each outstanding plan once so an ambiguous remote result cannot
// starve unrelated work. No configuration means no Git operations.
func Run(ctx context.Context, db platform.Database, scope platform.Scope) error {
	if os.Getenv("AIREDALE_GIT_PROJECTS") == "" {
		return nil
	}
	var plans []string
	err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT p.id FROM repair_plans p
 JOIN engineering_steps e ON e.plan_id=p.id AND e.stage='qa' AND e.state='passed'
 JOIN task_attempts a ON a.id=e.attempt_id AND a.phase='completed'
 JOIN tickets t ON t.id=p.ticket_id AND t.control='active' AND NOT t.write_blocked
 AND (p.round,p.source_revision,p.input_revision,p.control_version)=(t.round,t.source_revision,t.input_revision,t.control_version)
 WHERE NOT EXISTS (SELECT FROM repair_stops WHERE plan_id=p.id)
 AND NOT EXISTS (SELECT FROM repair_deliveries WHERE plan_id=p.id AND state='stopped')
 AND (SELECT count(*) FROM repair_deliveries WHERE plan_id=p.id AND state='open')<jsonb_array_length(p.bases)
 ORDER BY p.created_at,p.id`)
		if err != nil {
			return err
		}
		plans, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return err
	}
	var first error
	for _, plan := range plans {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := runPlan(ctx, db, scope, plan); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// This capability lives only on the stack of the worker that successfully
// committed the corresponding intent. Losing it permanently forces lookup.
type dispatch struct{ id, state string }

func runPlan(ctx context.Context, db platform.Database, scope platform.Scope, plan string) error {
	var grant dispatch
	for {
		var next dispatch
		var done bool
		op, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := platform.WithScope(op, db, scope, func(tx pgx.Tx) error {
			b, err := authorize(op, tx, plan)
			if err != nil {
				return err
			}
			r, index, err := b.current(op, tx, plan)
			if err != nil {
				return err
			}
			if index == len(b.inputs) {
				done = true
				return nil
			}
			next, err = advance(op, tx, b.inputs[index], r, grant)
			return err
		})
		cancel()
		if err != nil || done {
			return err
		}
		grant = next
	}
}

type remote interface {
	Push(context.Context) error
	Pushed(context.Context) error
	CreateMR(context.Context) (string, error)
	Lookup(context.Context) (string, error)
}

func (r record) execute(ctx context.Context, d remote, grant dispatch) (state, mr string, err error) {
	fresh := grant == (dispatch{r.ID, r.State})
	switch r.State {
	case "pushing":
		if fresh {
			err = d.Push(ctx)
		} else {
			err = d.Pushed(ctx)
		}
		return "pushed", "", err
	case "pushed":
		return "creating", "", d.Pushed(ctx)
	case "creating":
		if fresh {
			mr, err = d.CreateMR(ctx)
		} else {
			mr, err = d.Lookup(ctx)
		}
		if err == nil && mr == "" {
			err = ErrBlocked
		}
		return "open", mr, err
	}
	return "", "", ErrBlocked
}

func advance(ctx context.Context, tx pgx.Tx, in git.Input, r record, grant dispatch) (dispatch, error) {
	// Locks span one bounded operation. Re-read mutable authority (including
	// operator files) immediately before a write and before accepting an ACK.
	recheck := func(ctx context.Context) error {
		b, err := authorize(ctx, tx, in.PlanID)
		if err != nil {
			return err
		}
		i := in.Target.DeployOrder - 1
		if i < 0 || i >= len(b.inputs) {
			return ErrBlocked
		}
		b.inputs[i].OperationID = in.OperationID
		if !reflect.DeepEqual(b.inputs[i], in) {
			return ErrBlocked
		}
		return nil
	}
	gate := func(ctx context.Context, action string) error {
		switch action {
		case "read":
			return ctx.Err()
		case "commit":
			if r.ID == "" {
				return recheck(ctx)
			}
		case "push", "mr":
			if grant == (dispatch{r.ID, r.State}) && (action == "push" && r.State == "pushing" || action == "mr" && r.State == "creating") {
				return recheck(ctx)
			}
		}
		return ErrBlocked
	}
	if r.ID == "" {
		in.OperationID = platform.NewID().String()
		_, intent, err := git.Prepare(ctx, in, gate)
		if err != nil {
			return dispatch{}, err
		}
		if err = recheck(ctx); err != nil {
			return dispatch{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO repair_deliveries
 (organization_id,workspace_id,ticket_id,plan_id,repository_id,id,deploy_order,branch,base_commit,head_commit,request_digest)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, in.Scope.OrganizationID, in.Scope.WorkspaceID, in.Scope.TicketID, in.PlanID, in.Target.RepositoryID, in.OperationID, in.Target.DeployOrder, intent.Branch, in.Target.BaseCommit, intent.HeadCommit, intent.RequestDigest)
		return dispatch{in.OperationID, "pushing"}, err
	}
	d, err := git.Resume(ctx, in, r.Intent, gate)
	if err != nil {
		return dispatch{}, err
	}
	state, mr, err := r.execute(ctx, d, grant)
	if err != nil {
		return dispatch{}, err
	}
	if err = recheck(ctx); err != nil {
		return dispatch{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE repair_deliveries SET state=$3,mr_ref=nullif($4,'')
 WHERE id=$1 AND state=$2 AND plan_id=$5 RETURNING id`, r.ID, r.State, state, mr, in.PlanID).Scan(nil)
	if errors.Is(err, pgx.ErrNoRows) {
		return dispatch{}, ErrBlocked
	}
	if state == "creating" {
		return dispatch{r.ID, state}, err
	}
	return dispatch{}, err
}
