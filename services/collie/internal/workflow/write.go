package workflow

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"collie/internal/adapters"
	"collie/internal/queue"
)

var ErrUnconfirmed = errors.New("operation requires reconciliation")

// Operation has exactly one approved action. Key is stable across lease changes.
type Operation struct {
	Key                 string
	Visibility          adapters.Visibility
	Comment, Transition string
	Fields              map[string]string
}

// Lookup must verify the exact source, ticket, operation key and request digest.
// An empty result is not proof that no side effect occurred.
type Lookup func(context.Context, adapters.Target, string) (adapters.Receipt, error)

func (o Operation) action(a adapters.WriteAccess) string {
	switch {
	case o.Fields != nil && len(o.Fields) > 0 && o.Comment == "" && o.Visibility == "" && o.Transition == "":
		for k := range o.Fields {
			if !slices.Contains(a.Fields, k) {
				return ""
			}
		}
		return "fields"
	case o.Fields == nil && o.Comment == "" && o.Visibility == "" && strings.TrimSpace(o.Transition) != "" && slices.Contains(a.Transitions, o.Transition):
		return "transition"
	case o.Fields == nil && o.Transition == "" && strings.TrimSpace(o.Comment) != "":
		if o.Visibility == adapters.Public && a.PublicComment || o.Visibility == adapters.Internal && a.InternalComment {
			return "comment." + string(o.Visibility)
		}
	}
	return ""
}

type intent struct {
	lease        queue.Lease
	target       adapters.Target
	action, hash string
}

func (i intent) existing(ctx context.Context, db *sql.DB) (string, adapters.Receipt, error) {
	c := i.lease.Connection
	var state string
	var receipt adapters.Receipt
	err := queue.Guard(ctx, db, i.lease, func(tx *sql.Tx) error {
		var matches bool
		err := tx.QueryRowContext(ctx, `SELECT state,COALESCE(external_result_id,''),
 work_id=$4 AND action=$5 AND expected_revision=$6 AND request_digest=$7
 FROM public.operation_receipts WHERE organization_id=$1 AND project_id=$2 AND operation_key=$3`,
			c.OrganizationID, c.ProjectID, i.target.OperationKey, i.lease.ID, i.action, i.lease.Revision, i.hash).Scan(&state, &receipt.ExternalID, &matches)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err == nil && !matches {
			return ErrConflict
		}
		return err
	})
	return state, receipt, err
}

func (i intent) move(ctx context.Context, db *sql.DB, from, to, id string) error {
	c := i.lease.Connection
	return queue.Guard(ctx, db, i.lease, func(tx *sql.Tx) error {
		// Persist a new intent only after source checks. The same transaction
		// claims it for sending or rolls back if another operation blocks it.
		if from == "pending" {
			_, err := tx.ExecContext(ctx, `INSERT INTO public.operation_receipts
 (organization_id,project_id,operation_key,work_id,action,expected_revision,request_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, c.OrganizationID, c.ProjectID, i.target.OperationKey, i.lease.ID, i.action, i.lease.Revision, i.hash)
			if err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE public.operation_receipts SET state=$6,
 external_result_id=NULLIF($7,''),updated_at=clock_timestamp()
 WHERE organization_id=$1 AND project_id=$2 AND work_id=$3 AND operation_key=$4 AND state=$5
 AND request_digest=$8 AND ($5<>'pending' OR (action=$9 AND expected_revision=$10 AND NOT EXISTS (
 SELECT FROM public.operation_receipts other WHERE other.organization_id=$1
 AND other.project_id=$2 AND other.work_id=$3 AND other.operation_key<>$4
 AND other.state IN ('manual','reconciling'))))`, c.OrganizationID, c.ProjectID, i.lease.ID, i.target.OperationKey, from, to, id, i.hash, i.action, i.lease.Revision)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return ErrUnconfirmed
		}
		return nil
	})
}

// Write accepts only a trusted, current policy grant. The source cannot grant
// permissions through ticket fields or an event. No DB lock spans network I/O.
func (f Flow) Write(ctx context.Context, l queue.Lease, a adapters.WriteAccess, o Operation, lookup Lookup) (adapters.Receipt, error) {
	var zero adapters.Receipt
	if err := f.bind(ctx); err != nil {
		return zero, err
	}
	o.Fields = maps.Clone(o.Fields)
	action := o.action(a)
	if action == "" || strings.TrimSpace(o.Key) == "" || a.Connection != l.Connection || l.Connection != f.Rules.Connection {
		slog.WarnContext(ctx, "operation denied")
		return zero, adapters.ErrDenied
	}
	i := intent{l, adapters.Target{Scope: l.Connection.Scope, ExternalID: l.ExternalID, ExpectedRevision: l.Revision, OperationKey: o.Key}, action, digest(o)}
	state, r, err := i.existing(ctx, f.DB)
	if err != nil {
		return zero, err
	}
	switch state {
	case "succeeded":
		return r, nil
	case "reconciling", "manual":
		return i.reconcile(ctx, f.DB, state, lookup)
	case "", "pending": // New request or an older intent that never crossed the send barrier.
	default:
		return zero, adapters.ErrDenied
	}
	w := &sender{Writer: f.Source, db: f.DB, intent: i}
	switch action {
	case "fields":
		r, err = a.UpdateFields(ctx, w, i.target, o.Fields)
	case "transition":
		r, err = a.TransitionStatus(ctx, w, i.target, o.Transition)
	default:
		r, err = a.PostComment(ctx, w, i.target, o.Visibility, o.Comment)
	}
	if !w.started {
		if errors.Is(err, adapters.ErrDenied) {
			slog.WarnContext(ctx, "source write denied")
		}
		return zero, err
	}
	if err != nil || strings.TrimSpace(r.ExternalID) == "" || !w.conditional {
		return i.reconcile(ctx, f.DB, "reconciling", lookup)
	}
	if err = i.move(ctx, f.DB, "reconciling", "succeeded", r.ExternalID); err != nil {
		return zero, err
	}
	return r, nil
}

func (i intent) reconcile(ctx context.Context, db *sql.DB, state string, lookup Lookup) (adapters.Receipt, error) {
	var r adapters.Receipt
	if lookup != nil {
		var err error
		r, err = lookup(ctx, i.target, i.hash)
		if err != nil {
			return adapters.Receipt{}, errors.Join(ErrUnconfirmed, err)
		}
	}
	if strings.TrimSpace(r.ExternalID) == "" {
		if state != "manual" {
			if err := i.move(ctx, db, state, "manual", ""); err != nil {
				return adapters.Receipt{}, err
			}
		}
		return adapters.Receipt{}, ErrUnconfirmed
	}
	if err := i.move(ctx, db, state, "succeeded", r.ExternalID); err != nil {
		return adapters.Receipt{}, err
	}
	return r, nil
}

// Reconcile is lookup-only recovery for a trusted worker. It needs no
// plaintext request. Pending indicates that the send barrier was never crossed.
func (f Flow) Reconcile(ctx context.Context, l queue.Lease, key string, lookup Lookup) (adapters.Receipt, error) {
	var zero adapters.Receipt
	if err := f.bind(ctx); err != nil {
		return zero, err
	}
	c := l.Connection
	if c != f.Rules.Connection {
		return zero, adapters.ErrDenied
	}
	i := intent{lease: l, target: adapters.Target{Scope: c.Scope, ExternalID: l.ExternalID, ExpectedRevision: l.Revision, OperationKey: key}}
	var state string
	var r adapters.Receipt
	err := queue.Guard(ctx, f.DB, l, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT request_digest,state,COALESCE(external_result_id,'')
 FROM public.operation_receipts WHERE organization_id=$1 AND project_id=$2 AND work_id=$3
 AND operation_key=$4 AND expected_revision=$5`, c.OrganizationID, c.ProjectID, l.ID, key, l.Revision).Scan(&i.hash, &state, &r.ExternalID)
	})
	if err != nil {
		return zero, err
	}
	switch state {
	case "succeeded":
		return r, nil
	case "manual", "reconciling":
		return i.reconcile(ctx, f.DB, state, lookup)
	default:
		return zero, ErrUnconfirmed
	}
}

// sender intercepts only the final call after WriteAccess rechecks the source.
// The committed CAS makes crashes on either side of the call lookup-only.
type sender struct {
	adapters.Writer
	db                   *sql.DB
	intent               intent
	started, conditional bool
}

func (w *sender) GetCapabilities(ctx context.Context) (adapters.Capabilities, error) {
	caps, err := w.Writer.GetCapabilities(ctx)
	w.conditional = caps.ConditionalWrite
	return caps, err
}

func (w *sender) GetTicket(ctx context.Context, id string) (adapters.Ticket, error) {
	t, err := w.Writer.GetTicket(ctx, id)
	if err == nil && inputVersion(t) != w.intent.lease.InputVersion {
		return adapters.Ticket{}, adapters.ErrDenied
	}
	return t, err
}

func (w *sender) start(ctx context.Context) error {
	if !w.conditional {
		slog.WarnContext(ctx, "source lacks conditional writes, verifying receipt")
	}
	if err := w.intent.move(ctx, w.db, "pending", "reconciling", ""); err != nil {
		return err
	}
	w.started = true
	return nil
}

func (w *sender) PostComment(ctx context.Context, t adapters.Target, v adapters.Visibility, body string) (adapters.Receipt, error) {
	if err := w.start(ctx); err != nil {
		return adapters.Receipt{}, err
	}
	return w.Writer.PostComment(ctx, t, v, body)
}
func (w *sender) TransitionStatus(ctx context.Context, t adapters.Target, id string) (adapters.Receipt, error) {
	if err := w.start(ctx); err != nil {
		return adapters.Receipt{}, err
	}
	return w.Writer.TransitionStatus(ctx, t, id)
}
func (w *sender) UpdateFields(ctx context.Context, t adapters.Target, fields map[string]string) (adapters.Receipt, error) {
	if err := w.start(ctx); err != nil {
		return adapters.Receipt{}, err
	}
	return w.Writer.UpdateFields(ctx, t, fields)
}
