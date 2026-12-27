package automation

import (
	"context"
	"errors"
	"time"

	"airedale/internal/gateway"
	"airedale/internal/platform"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

type pmGateway interface {
	Dispatch(context.Context, gateway.Request) (gateway.Receipt, error)
	Reconcile(context.Context, gateway.Request) (gateway.Receipt, error)
	Cancel(context.Context, gateway.Request) (gateway.Receipt, error)
}

type pmWorker struct {
	db     platform.Database
	scope  platform.Scope
	client pmGateway
}

// RunPM polls persisted attempts before admitting another ticket. Gateway
// calls are outside database transactions so takeover can always interrupt.
func RunPM(ctx context.Context, db platform.Database, scope platform.Scope) error {
	return (pmWorker{db, scope, gateway.Client{}}).run(ctx)
}

func (w pmWorker) run(ctx context.Context) error {
	return (pmQueue{w, "pm-worker", nil}).run(ctx)
}

func (w pmQueue) run(ctx context.Context) error {
	var pending []string
	err := platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT id::text FROM task_attempts WHERE holder_ref=$1
 AND (phase IN ('running','stopping') OR (phase='sent_unknown' AND (created_at<clock_timestamp()-interval '30 seconds'
 OR EXISTS (SELECT FROM operation_receipts o WHERE o.action='pm_lookup' AND o.target_ref=task_attempts.id::text AND o.actor_ref='worker'))))
 ORDER BY lease_until,id`, w.holder)
		if e != nil {
			return e
		}
		pending, e = pgx.CollectRows(rows, pgx.RowTo[string])
		return e
	})
	if err != nil {
		return err
	}
	var first error
	for _, id := range pending {
		if e := w.process(ctx, id, false); e != nil && first == nil {
			first = e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	var j pmJob
	err = platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
		var e error
		j, e = w.claim(ctx, tx)
		return e
	})
	if err == nil && j.AttemptID != "" {
		err = w.process(ctx, j.AttemptID, true)
	}
	return errors.Join(first, err)
}

// Re-read phase under lock, including after every remote operation. Only
// the caller which committed the original send intent can dispatch.
func (w pmQueue) withJob(ctx context.Context, id string, beforeSend bool, fn func(pgx.Tx, pmJob, routing.Selection) error) error {
	return platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
		j := pmJob{Lease: Lease{AttemptID: id, Holder: w.holder}}
		err := tx.QueryRow(ctx, `SELECT k.id,k.ticket_id,a.lease_token FROM task_attempts a JOIN tasks k ON k.id=a.task_id
 WHERE a.id=$1 AND a.holder_ref=$2`, id, j.Holder).Scan(&j.TaskID, &j.ticket, &j.Token)
		if err != nil {
			return err
		}
		if err = j.lock(ctx, tx); err != nil {
			return err
		}
		var valid bool
		err = tx.QueryRow(ctx, `SELECT a.phase,coalesce(a.execution_ref,(SELECT external_ref FROM operation_receipts WHERE actor_ref='worker'
 AND action='pm_lookup' AND target_ref=a.id::text AND operation_key='remote'),''),a.lease_until>clock_timestamp()
 AND (a.source_revision,a.control_version,a.binding_version)=(k.source_revision,k.control_version,k.binding_version)
 FROM task_attempts a JOIN tasks k ON k.id=a.task_id WHERE a.id=$1 AND a.lease_token=$2
 AND a.phase IN ('sent_unknown','running','stopping') FOR UPDATE OF a`, id, j.Token).Scan(&j.phase, &j.execution, &valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var s routing.Selection
		if j.phase != "stopping" {
			err = w.check(ctx, tx, &j)
			if err == nil && valid {
				s, err = j.reserve(ctx, tx)
			}
			if err != nil && !errors.Is(err, ErrFenced) && !errors.Is(err, routing.ErrUnavailable) {
				return err
			}
			if err != nil || !valid {
				// Only the original dispatcher knows it has not called the
				// gateway. A restart or an ambiguous response cannot release.
				if beforeSend && j.Holder == externalHolder && j.phase == "sent_unknown" && j.execution == "" {
					if err = j.block(ctx, tx); err != nil {
						return err
					}
					proof := Verification{Status: "not_sent", ProofRef: "before-dispatch:" + id}
					if err = RecordVerification(ctx, tx, w.scope.OrganizationID.String(), w.scope.WorkspaceID.String(), j.Lease, proof); err != nil {
						return err
					}
					return routing.Release(ctx, tx, id)
				}
				if err = j.stop(ctx, tx); err != nil {
					return err
				}
			}
		}
		return fn(tx, j, s)
	})
}

func (j *pmJob) stop(ctx context.Context, tx pgx.Tx) error {
	if err := j.manual(ctx, tx); err != nil {
		return err
	}
	return checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='stopping' WHERE id=$1 AND phase IN ('sent_unknown','running') RETURNING phase`, j.AttemptID).Scan(&j.phase))
}

func (w pmQueue) process(ctx context.Context, id string, send bool) error {
	var req gateway.Request
	var call func(context.Context, gateway.Request) (gateway.Receipt, error)
	err := w.withJob(ctx, id, send, func(tx pgx.Tx, j pmJob, s routing.Selection) error {
		var e error
		switch {
		case j.phase == "stopping":
			s, e = routing.Lookup(ctx, tx, id)
			if errors.Is(e, routing.ErrUnavailable) {
				return nil
			}
			if e != nil {
				return e
			}
			call = w.client.Cancel
		case send && j.phase == "sent_unknown":
			if j.Holder == externalHolder {
				req.Input = j.input
			} else {
				req.Input, e = pmInput(ctx, tx, j.ticket)
			}
			if e != nil {
				return e
			}
			call = w.client.Dispatch
		default:
			call = w.client.Reconcile
		}
		req.Connection, req.Alias, req.DefinitionID, req.MaxTokens = s.Connection, s.Alias, s.DefinitionID, s.MaxTokens
		req.Role, req.AttemptID, req.ExecutionRef = "pm", id, j.execution
		return nil
	})
	if err != nil || call == nil {
		return err
	}
	remote, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, err := call(remote, req)
	if err != nil && result.Status != "unsent" {
		result.Status = "unknown"
	}
	return w.withJob(ctx, id, false, func(tx pgx.Tx, j pmJob, s routing.Selection) error {
		return j.observe(ctx, tx, w.scope, s, result)
	})
}
