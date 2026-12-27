package automation

import (
	"context"
	"encoding/json"
	"errors"

	"airedale/internal/gateway"
	"airedale/internal/platform"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

const externalHolder = "external-pm-worker"

// ExternalRead must verify the live source, grant and input for this task.
// It receives a transaction scoped to the source worker's workspace.
type ExternalRead func(context.Context, pgx.Tx, string) (ExternalReport, error)

type ExternalReport struct{ Title, Description, IssueType string }

type pmQueue struct {
	pmWorker
	holder string
	read   ExternalRead
}

func RunExternalPM(ctx context.Context, db platform.Database, scope platform.Scope, read ExternalRead) error {
	if read == nil {
		return ErrFenced
	}
	err := (pmQueue{pmWorker{db, scope, gateway.Client{}}, externalHolder, read}).run(ctx)
	// The vault worker also runs independently from the general sweep.
	// A lost ACK can only finalize a committed receipt, never replay it.
	ack := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE task_attempts SET phase='completed'
 WHERE holder_ref=$1 AND phase='committed_unacked' AND receipt_id IS NOT NULL`, externalHolder)
		return e
	})
	return errors.Join(err, ack)
}

// Gateway evidence is an opaque report:<uuid>:<revision> reference.
// Each immutable source event has one task and exactly one input.
func externalEvidence(task string) string { return "report:" + task + ":1" }

func externalInput(title, description, task string) (json.RawMessage, error) {
	return json.Marshal(map[string]string{
		"title": redactPM(title), "description": redactPM(description), "evidence": externalEvidence(task),
	})
}

func (q pmQueue) check(ctx context.Context, tx pgx.Tx, j *pmJob) error {
	if q.holder != externalHolder {
		return j.allowed(ctx, tx)
	}
	report, err := q.read(ctx, tx, j.TaskID)
	if err != nil {
		return err
	}
	j.issueType = report.IssueType
	j.input, err = externalInput(report.Title, report.Description, j.TaskID)
	return err
}

func (j pmJob) reserve(ctx context.Context, tx pgx.Tx) (routing.Selection, error) {
	if j.Holder == externalHolder {
		return routing.ReserveExternalPM(ctx, tx, j.ticket, j.AttemptID, j.issueType)
	}
	return routing.Reserve(ctx, tx, j.ticket, j.AttemptID)
}
