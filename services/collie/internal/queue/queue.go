// Package queue owns the short PostgreSQL transactions used by workers.
package queue

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"collie/internal/adapters"
	"collie/internal/platform"
)

var ErrFenced = errors.New("inactive lease, input or writer")

type Lease struct {
	Connection                                              adapters.Connection
	ID, Owner, TicketID, ExternalID, InputVersion, Revision string
	Token, Epoch                                            int64
	Until                                                   time.Time
}

const source = `
 FROM public.work_items w
 JOIN public.tickets t ON (t.organization_id,t.project_id,t.id,t.current_input_version)=
 (w.organization_id,w.project_id,w.ticket_id,w.input_version)
 JOIN public.source_connections c ON (c.organization_id,c.project_id,c.id,c.writer_epoch)=
 (t.organization_id,t.project_id,t.connection_id,w.writer_epoch)
 JOIN public.ticket_versions v ON (v.organization_id,v.project_id,v.ticket_id,v.input_version)=
 (w.organization_id,w.project_id,w.ticket_id,w.input_version)
 WHERE c.organization_id=$1 AND c.project_id=$2 AND c.id=$3 AND c.source_instance=$4
 AND c.writer_enabled AND w.stage='analyze' `

const available = ` AND ((w.state='pending' AND w.available_at<=clock_timestamp()) OR
 (w.state='leased' AND w.lease_until<=clock_timestamp()))
`

// RecoveryCandidates shares the same eligibility checks as the locked claim.
func RecoveryCandidates(ctx context.Context, db *sql.DB, c adapters.Connection, identity string) (*sql.Rows, error) {
	const q = `SELECT w.id,a.agent_role,a.progress FROM public.agent_tasks a
 JOIN (SELECT w.id,w.organization_id,w.project_id,w.available_at ` + source + available + `) w
 ON (a.organization_id,a.project_id,a.work_id)=(w.organization_id,w.project_id,w.id)
 WHERE a.identity_digest=$5 AND NOT a.reclaimed ORDER BY w.available_at,w.id,a.agent_role`
	return db.QueryContext(ctx, q, c.OrganizationID, c.ProjectID, c.ID, c.SourceInstance, identity)
}

// Claim returns sql.ErrNoRows if no current item is available.
func Claim(ctx context.Context, db *sql.DB, c adapters.Connection, owner string, ttl time.Duration) (Lease, error) {
	return claim(ctx, db, c, owner, ttl, "")
}

// ClaimWork acquires only the specified work after a worker restart.
// Never consume an unrelated queue item when the requested lease is busy.
func ClaimWork(ctx context.Context, db *sql.DB, c adapters.Connection, owner string, ttl time.Duration, id string) (Lease, error) {
	if id == "" {
		return Lease{}, ErrFenced
	}
	return claim(ctx, db, c, owner, ttl, id)
}

func claim(ctx context.Context, db *sql.DB, c adapters.Connection, owner string, ttl time.Duration, id string) (Lease, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(c.ServiceAccountID) == "" || ttl.Microseconds() < 1 {
		return Lease{}, ErrFenced
	}
	if err := platform.CheckSchema(ctx, db); err != nil {
		return Lease{}, err
	}
	const q = `WITH candidate AS (SELECT w.id,t.external_id,v.source_revision ` + source + `
 AND ($7::text='' OR w.id=$7)
 ` + available + `
 ORDER BY w.available_at,w.id LIMIT 1 FOR UPDATE OF w SKIP LOCKED)
 UPDATE public.work_items w SET state='leased',lease_owner=$5,lease_token=lease_token+1,
 lease_until=clock_timestamp()+$6::bigint * interval '1 microsecond'
 FROM candidate x WHERE w.organization_id=$1 AND w.project_id=$2 AND w.id=x.id
 RETURNING w.id,w.ticket_id,x.external_id,w.input_version,x.source_revision,w.lease_token,w.writer_epoch,w.lease_until`
	l := Lease{Connection: c, Owner: owner}
	err := db.QueryRowContext(ctx, q, c.OrganizationID, c.ProjectID, c.ID, c.SourceInstance, owner, ttl.Microseconds(), id).Scan(&l.ID, &l.TicketID, &l.ExternalID, &l.InputVersion, &l.Revision, &l.Token, &l.Epoch, &l.Until)
	if err != nil {
		return Lease{}, err
	}
	return l, nil
}

// Guard serializes mutations on the work item. Never call a provider inside fn.
func Guard(ctx context.Context, db *sql.DB, l Lease, fn func(*sql.Tx) error) error {
	return guarded(ctx, db, l, fn, false)
}

func Finish(ctx context.Context, db *sql.DB, l Lease) error {
	return guarded(ctx, db, l, nil, true)
}

func guarded(ctx context.Context, db *sql.DB, l Lease, fn func(*sql.Tx) error, finish bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c := l.Connection
	const q = `SELECT 1 ` + source + ` AND w.id=$5 AND w.lease_owner=$6 AND w.lease_token=$7
 AND w.state='leased' AND w.lease_until>clock_timestamp() AND w.writer_epoch=$8
 AND w.ticket_id=$9 AND w.input_version=$10 AND t.external_id=$11 AND v.source_revision=$12
 FOR UPDATE OF w FOR SHARE OF t`
	check := func() error {
		var one int
		err := tx.QueryRowContext(ctx, q, c.OrganizationID, c.ProjectID, c.ID, c.SourceInstance, l.ID, l.Owner, l.Token, l.Epoch, l.TicketID, l.InputVersion, l.ExternalID, l.Revision).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFenced
		}
		return err
	}
	if err = check(); err != nil {
		return err
	}
	if fn != nil {
		if err = fn(tx); err != nil {
			return err
		}
		if err = check(); err != nil {
			return err
		}
	}
	if finish {
		result, err := tx.ExecContext(ctx, `UPDATE public.work_items w SET state='done',lease_owner=NULL,lease_until=NULL
 WHERE organization_id=$1 AND project_id=$2 AND id=$3 AND lease_until>clock_timestamp()
 AND EXISTS (SELECT FROM public.source_connections c WHERE c.organization_id=$1
 AND c.project_id=$2 AND c.id=$4 AND c.source_instance=$5 AND c.writer_enabled AND c.writer_epoch=w.writer_epoch)
 AND NOT EXISTS (SELECT FROM public.operation_receipts r WHERE r.organization_id=$1
 AND r.project_id=$2 AND r.work_id=w.id AND r.state<>'succeeded')`, c.OrganizationID, c.ProjectID, l.ID, c.ID, c.SourceInstance)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return ErrFenced
		}
	}
	return tx.Commit()
}
