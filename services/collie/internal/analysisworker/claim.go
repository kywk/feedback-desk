package analysisworker

import (
	"context"
	"errors"

	"collie/internal/queue"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

// Store.Claim is workspace-wide. Filter before leasing so another binding or
// stage never spends an attempt on this worker. Keep the shared capacity lock.
func (w *Worker) claim(ctx context.Context) (queue.Job, error) {
	q := w.engine.Queue
	var j queue.Job
	err := q.Within(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select id from workspaces where id=$1 for share", q.Workspace); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", q.Workspace); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update work_items j set state='reconciling',lease_owner=null,lease_until=null,last_error='lease_expired'
 from workflow_runs r join tickets t on t.id=r.ticket_id
 where j.run_id=r.id and t.binding_id=$1 and j.stage in ('analyze','triage','analysis')
 and j.state='leased' and j.lease_until<=clock_timestamp() and j.dedup_key like 'ticket:%'`, w.cfg.Binding); err != nil {
			return err
		}
		var ext, instance string
		err := tx.QueryRow(ctx, `select j.id::text,t.id::text,v.id::text,j.stage,v.source_revision,j.writer_epoch,t.external_id,t.instance_key
 from work_items j join workflow_runs r on r.id=j.run_id join policies p on p.id=r.policy_id
 join tickets t on t.id=r.ticket_id join ticket_versions v on v.id=r.version_id and v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id and b.writer_epoch=j.writer_epoch
 where t.binding_id=$1 and j.stage in ('analyze','triage','analysis') and j.dedup_key='ticket:'||v.id||':'||j.stage
 and j.state='pending' and j.available_at<=clock_timestamp() and r.state in ('pending','running') and p.enabled
 and t.control='active' and t.status not in ('closed','cancelled') and t.deleted_at is null and t.closed_at is null
 and b.enabled_at is not null and not b.filters?'_deleted'
 and (select count(*) from work_items where state='leased' and lease_until>clock_timestamp())<$2
 order by j.priority desc,j.available_at,j.id limit 1 for update of j skip locked for share of r,p,t,b`, w.cfg.Binding, q.Limit).Scan(&j.ID, &j.Ticket, &j.Version, &j.Stage, &j.Revision, &j.Epoch, &ext, &instance)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		b, err := q.Access(ctx, tx, w.cfg.Binding, ext, "read")
		if err != nil {
			return err
		}
		if b.Instance != instance || !canRead(q.Reader, w.cfg.Binding, b) {
			return queue.ErrFenced
		}
		j.Owner = w.owner
		return tx.QueryRow(ctx, `update work_items set state='leased',lease_owner=$2,lease_until=clock_timestamp()+$3::bigint*interval '1 microsecond',
 lease_token=lease_token+1,attempts=attempts+1 where id=$1 returning attempts,lease_token,lease_until`, j.ID, j.Owner, q.TTL.Microseconds()).Scan(&j.Attempts, &j.Token, &j.Until)
	})
	if err != nil {
		return queue.Job{}, err
	}
	if j.ID == "" {
		return queue.Job{}, pgx.ErrNoRows
	}
	if err = q.Validate(ctx, j); err != nil {
		return queue.Job{}, errors.Join(err, q.Fail(ctx, j, false))
	}
	return j, nil
}

func canRead(reader source.Reader, binding string, b source.Binding) bool {
	if b.Kind == "builtin" {
		return true
	}
	if routes, ok := reader.(interface {
		Supports(string, source.Binding) bool
	}); ok {
		return routes.Supports(binding, b)
	}
	writer, ok := reader.(source.Writer)
	return ok && writer.Kind() == b.Kind
}
