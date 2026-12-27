package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type confirmationPolicy struct {
	ReminderDays    []int `json:"reminderDays"`
	ExpireAfterDays *int  `json:"expireAfterDays"`
}

type pendingConfirmation struct {
	ID       string
	Started  time.Time
	Reminded []int32
	Control  string
	Blocked  bool
	Risk     []string
}

func (r pendingConfirmation) protected() bool {
	if r.Blocked || r.Control != "active" {
		return true
	}
	for _, value := range r.Risk {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "s1", "s2", "security", "information_security", "information-security", "information security", "data_integrity", "data-integrity", "data integrity", "資訊安全", "資安", "資料完整性":
			return true
		}
	}
	return false
}

// Count full 24-hour periods from the formal answer, never from the last
// reminder. After downtime send only the latest due reminder, never a burst.
func (p confirmationPolicy) due(r pendingConfirmation, now time.Time) (day int, expire bool) {
	if r.Started.IsZero() || now.Before(r.Started) {
		return 0, false
	}
	age := int(now.Sub(r.Started) / (24 * time.Hour))
	if p.ExpireAfterDays != nil && *p.ExpireAfterDays > 0 && age >= *p.ExpireAfterDays {
		return 0, !r.protected()
	}
	for _, d := range p.ReminderDays {
		if d > day && d <= age {
			day = d
		}
	}
	if slices.Contains(r.Reminded, int32(day)) {
		return 0, false
	}
	return day, false
}

// RunScheduled processes one explicitly configured tenant. Notification
// retries remain independent of failures in the confirmation sweep.
func RunScheduled(ctx context.Context, p *pgxpool.Pool, org, ws string, now time.Time) error {
	return errors.Join(runReminders(ctx, p, org, ws, now), dispatchNotifications(ctx, p, org, ws))
}

func runReminders(ctx context.Context, p *pgxpool.Pool, org, ws string, now time.Time) error {
	const batch = 64
	after := "00000000-0000-0000-0000-000000000000"
	for {
		q := &request{ctx: ctx, org: org, ws: ws, actor: "system:confirmation", user: id()}
		var more bool
		err := transaction(q, p, func() {
			// A transient system principal has no member roles. Take the workspace
			// event allocator's lock first, before observing policy or ticket state.
			q.scope(q.user)
			var policy confirmationPolicy
			check(q.row(`SELECT w.confirmation_policy FROM workspaces w JOIN organizations o ON o.id=w.organization_id
 WHERE w.id=$1 AND o.id=$2 AND w.state='active' AND o.state='active'
 FOR SHARE OF o FOR NO KEY UPDATE OF w`, ws, org).Scan(&policy))
			if len(policy.ReminderDays) == 0 && policy.ExpireAfterDays == nil {
				return
			}
			rows, err := q.tx.Query(ctx, `SELECT r.id::text,r.confirmation_started_at,r.reminded_days,t.control,
 (r.auto_close_blocked OR r.takeover OR t.write_blocked),
 array_remove(ARRAY[t.severity,t.classification,r.priority,r.issue_type,r.category] || r.labels,NULL)
 FROM reports r JOIN source_refs s ON s.report_id=r.id AND s.kind='native'
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 JOIN tickets t ON t.id=r.id AND t.source_ref_id=s.id
 WHERE r.id>$1 AND r.status='waiting' AND r.deleted_at IS NULL AND r.completed_at IS NULL
 AND (SELECT count(*) FROM source_bindings WHERE kind='native')=1
 AND r.confirmation_started_at <= $2 AND t.progress='waiting_confirmation' AND t.source_revision=r.revision::text
 ORDER BY r.id LIMIT $3 FOR SHARE OF b FOR UPDATE OF r,t`, after, now.Add(-24*time.Hour), batch)
			check(err)
			pending, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pendingConfirmation])
			check(err)
			for _, r := range pending {
				after = r.ID
				day, expire := policy.due(r, now)
				if expire {
					q.expireConfirmation(r, now)
				} else if day > 0 {
					var rev int64
					check(q.row(`UPDATE reports SET reminded_days=array_append(reminded_days,$2::integer),
 revision=revision+1,latest_activity_at=$3 WHERE id=$1 RETURNING revision`, r.ID, day, now).Scan(&rev))
					q.event(r.ID, rev, "ticket.reminded", nil, object{"day": day})
				}
			}
			more = len(pending) == batch
		})
		if err != nil || !more {
			return err
		}
	}
}

func (q *request) expireConfirmation(r pendingConfirmation, now time.Time) {
	tid := r.ID
	// Dispatch takes a conflicting ticket lock. A fresh READ COMMITTED
	// statement sees any claim that committed while we waited for that lock.
	var busy bool
	check(q.row(`SELECT EXISTS(SELECT FROM tasks t LEFT JOIN task_attempts a ON a.task_id=t.id
 WHERE t.ticket_id=$1 AND ((a.id IS NULL AND NOT t.write_blocked) OR a.phase NOT IN ('completed','released','not_sent')))`, tid).Scan(&busy))
	if busy {
		return
	}
	var rev int64
	check(q.row(`UPDATE reports SET status='expired',completed_at=$2,latest_activity_at=$2,
 confirmation_started_at=NULL,revision=revision+1 WHERE id=$1 RETURNING revision`, tid, now).Scan(&rev))
	q.confirmationControl(tid, "resolved", "completed")
	q.event(tid, rev, "ticket.closed", nil, object{"closureReason": "expired", "previousControl": r.Control})
}
