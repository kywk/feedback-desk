package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"collie/internal/adapters"
	"collie/internal/queue"
)

// Recovery is provisioned by the trusted host, never from ticket data.
// It can replay persisted operations, not originate work or publish results.
type Recovery struct {
	Runtime *Runtime
	Source  adapters.Connection
	Owner   string
}

func (b Recovery) Valid(db *sql.DB) bool {
	r, c := b.Runtime, b.Source
	return db != nil && r != nil && r.DB == db && r.Client != nil && r.Authorize != nil &&
		text(b.Owner) && text(c.ID) && text(c.SourceInstance) && text(c.ServiceAccountID) &&
		text(c.OrganizationID) && c.OrganizationID == r.OrganizationID && text(c.ProjectID) && c.ProjectID == r.ProjectID &&
		len(r.Targets) > 0
}

// ReplayPending takes at most one new lease per pass. A lost acknowledgement
// must not turn into a second dispatch or take a live worker's lease.
func (b Recovery) ReplayPending(ctx context.Context) error {
	r := b.Runtime
	if r == nil || !b.Valid(r.DB) {
		return ErrDenied
	}
	// Filter by current source and lease before reading any job. ClaimWork
	// checks the writer epoch, version and availability again under lock.
	rows, err := queue.RecoveryCandidates(ctx, r.DB, b.Source, r.identity())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var w Work
		var raw []byte
		if err := rows.Scan(&w.WorkID, &w.Role, &raw); err != nil {
			return err
		}
		if _, ok := r.Targets[w.Role]; !ok {
			continue
		}
		var x progress
		if json.Unmarshal(raw, &x) != nil {
			return ErrConflict
		}
		if !x.Pending || x.Stopping || x.Conflict || time.Now().Before(x.RetryAt) {
			continue
		}
		if err := rows.Close(); err != nil {
			return err
		}
		l, err := queue.ClaimWork(ctx, r.DB, b.Source, b.Owner, time.Minute, w.WorkID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = r.RecoverWithLease(ctx, l, w.Role)
		return err
	}
	return rows.Err()
}
