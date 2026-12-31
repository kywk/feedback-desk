package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ScanRuns only reconciles persisted attempts. It cannot invoke an executor.
// Callers may supply a synthetic instant. In service, read the DB clock after
// acquiring locks so a delayed scan cannot revive a lease.
func ScanRuns(ctx context.Context, p *pgxpool.Pool, org, ws string, now time.Time, restart bool) error {
	var after string
	var failures error
	for {
		q := &request{ctx: ctx, org: org, ws: ws}
		var keys []string
		err := transaction(q, p, func() {
			q.scope(id())
			keys = collect[string](q, "SELECT id FROM dispatch_runs WHERE released_at IS NULL AND id::text>$1 ORDER BY id LIMIT 64", after)
		})
		if err != nil || len(keys) == 0 {
			return errors.Join(failures, err)
		}
		for _, key := range keys {
			after = key
			// A failed source or decision must not roll back unrelated attempts.
			q := &request{ctx: ctx, org: org, ws: ws, op: "scanRuns", kind: "session", r: &http.Request{Method: "POST"}}
			if !now.IsZero() {
				q.now = func() time.Time { return now }
			}
			err = transaction(q, p, func() { q.scanRun(key, restart) })
			if err != nil {
				failures = errors.Join(failures, err)
			}
		}
	}
}

func (q *request) scanRun(key string, restart bool) {
	q.scope(id())
	check(q.row(`SELECT true FROM workspaces w JOIN organizations o ON o.id=w.organization_id
 WHERE w.id=$1 AND o.id=$2 AND w.state='active' AND o.state='active' FOR UPDATE OF o,w`, q.ws, q.org).Scan(nil))
	// The HTTP path may have won between enumeration and this transaction.
	var native bool
	if err := q.row(`SELECT s.kind='native' FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id
 JOIN tickets t ON t.id=i.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 WHERE r.id=$1 AND r.released_at IS NULL`, key).Scan(&native); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return
		}
		check(err)
	}
	x := q.runRow(key)
	q.user = x.Owner
	q.scope(q.user)
	if x.Clock == nil {
		if x.State == "reserved" {
			q.releaseUnsent(x.item)
		}
		return
	}
	// No remote source lookup or service credentials on the synthetic sweep.
	if native && q.membership() && q.editor() {
		q.actor = q.member
		visibleRun(func() { x = q.loadRun(key, q.dispatchCatalogView()) })
	}
	before := x.Revision
	if x.view == nil {
		if x.Stop == nil {
			x.now = q.runTime()
			q.exec("UPDATE work_items SET write_blocked=true,control_version=control_version+1,state='stopping',waiting_reason='授權待查' WHERE id=$1 AND NOT write_blocked AND state='agent_running'", x.item)
			q.fenceDependants(x.item)
			x.fence(q, "external")
		}
	} else {
		x.advance(q, restart)
	}
	if x.Revision != before {
		q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 VALUES($1,$2,$3,'system:monitor','scanRuns',$4,$5,'recorded')`, id(), q.org, q.ws, key, id())
	}
}
