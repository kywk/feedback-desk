// Package workflow connects verified source bindings to durable intake and delivery.
package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"collie/internal/adapters"
	"collie/internal/intake"
	"collie/internal/platform"
	"collie/internal/queue"
)

var (
	ErrConflict = errors.New("same key with different content")
	ErrChanged  = errors.New("concurrent change, reread source")
)

// Flow is constructed by trusted wiring, never from request parameters.
// The adapter owns provider authentication and overlapping poll windows.
type Flow struct {
	DB     *sql.DB
	Source adapters.Adapter
	Rules  intake.Rules
}

func digest(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Set order and nil vs empty lists are not new effective inputs.
func inputVersion(t adapters.Ticket) string {
	canonical := func(values []string) []string {
		v := append([]string{}, values...)
		slices.Sort(v)
		return slices.Compact(v)
	}
	t.Labels = canonical(t.Labels)
	t.AllowedTransitions = canonical(t.AllowedTransitions)
	return digest(t)
}

// Claim rechecks the current source snapshot before dispatch. On a failed
// read the lease expires naturally. Poll supplies any missed revisions.
func (f Flow) Claim(ctx context.Context, owner string, ttl time.Duration) (queue.Lease, error) {
	if err := f.bind(ctx); err != nil {
		return queue.Lease{}, err
	}
	l, err := queue.Claim(ctx, f.DB, f.Rules.Connection, owner, ttl)
	if err != nil {
		return queue.Lease{}, err
	}
	caps, err := f.Source.GetCapabilities(ctx)
	if err != nil {
		return queue.Lease{}, err
	}
	if !caps.ReadTicket {
		return queue.Lease{}, intake.ErrDenied
	}
	t, err := f.Source.GetTicket(ctx, l.ExternalID)
	if err != nil {
		return queue.Lease{}, err
	}
	if !t.Active || inputVersion(t) != l.InputVersion {
		return queue.Lease{}, intake.ErrDenied
	}
	if err = queue.Guard(ctx, f.DB, l, nil); err != nil {
		return queue.Lease{}, err
	}
	return l, nil
}

func (f Flow) bind(ctx context.Context) error {
	c := f.Rules.Connection
	if err := platform.CheckSchema(ctx, f.DB); err != nil {
		return err
	}
	var ok bool
	err := f.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM public.source_connections
 WHERE organization_id=$1 AND project_id=$2 AND id=$3 AND source_instance=$4)`, c.OrganizationID, c.ProjectID, c.ID, c.SourceInstance).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok || f.Source.Connection() != c {
		slog.WarnContext(ctx, "source binding denied")
		return intake.ErrDenied
	}
	return nil
}

func (f Flow) Ingest(ctx context.Context, e adapters.Event) (string, error) {
	if err := f.bind(ctx); err != nil {
		return "", err
	}
	ids, err := f.accept(ctx, intake.Push, []adapters.Event{e}, 0, "")
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

func (f Flow) Receive(ctx context.Context, envelope []byte) ([]string, error) {
	if err := f.bind(ctx); err != nil {
		return nil, err
	}
	p, err := f.Source.ReceiveEvents(ctx, envelope)
	if err != nil {
		return nil, err
	}
	return f.accept(ctx, intake.Push, p.Items, 0, "")
}

// Poll commits exactly one page. A competing poll must fetch again.
func (f Flow) Poll(ctx context.Context) ([]string, error) {
	if err := f.bind(ctx); err != nil {
		return nil, err
	}
	c := f.Rules.Connection
	var cursor string
	var version int64
	err := f.DB.QueryRowContext(ctx, `SELECT cursor_value,version FROM public.source_cursors
 WHERE organization_id=$1 AND project_id=$2 AND connection_id=$3`, c.OrganizationID, c.ProjectID, c.ID).Scan(&cursor, &version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	page, err := f.Source.ReconcileChanges(ctx, cursor)
	if err != nil {
		return nil, err
	}
	return f.accept(ctx, intake.Poll, page.Items, version, page.NextCursor)
}

type snapshot struct {
	adapters.Reader
	ticket  adapters.Ticket
	version int64
	analyze bool
}

func (s snapshot) GetTicket(context.Context, string) (adapters.Ticket, error) { return s.ticket, nil }

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func existing(ctx context.Context, db queryer, n intake.Normalized) (string, error) {
	c := n.Connection
	var id, d string
	err := db.QueryRowContext(ctx, `SELECT receipt_id,payload_digest FROM public.ticket_events
 WHERE organization_id=$1 AND project_id=$2 AND connection_id=$3 AND event_id=$4`, c.OrganizationID, c.ProjectID, c.ID, n.Event.EventID).Scan(&id, &d)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err == nil && d != n.Digest {
		return "", ErrConflict
	}
	return id, err
}

func (f Flow) conflict(ctx context.Context, n intake.Normalized) error {
	c := n.Connection
	_, err := f.DB.ExecContext(ctx, `INSERT INTO public.event_conflicts
 (organization_id,project_id,connection_id,event_id,incoming_digest) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT DO NOTHING`, c.OrganizationID, c.ProjectID, c.ID, n.Event.EventID, n.Digest)
	if err != nil {
		return err
	}
	return ErrConflict
}

func (f Flow) accept(ctx context.Context, ch intake.Channel, events []adapters.Event, version int64, next string) ([]string, error) {
	c := f.Rules.Connection
	caps, err := f.Source.GetCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	if ch == intake.Poll && !caps.Polling {
		return nil, intake.ErrDenied
	}
	batch := make([]intake.Normalized, len(events))
	receipts := make([]string, len(events))
	snapshots := map[string]*snapshot{}
	seen := map[string]string{}
	for i, e := range events {
		n, err := intake.Normalize(c, caps, ch, e)
		if err != nil {
			return nil, err
		}
		batch[i] = n
		id, err := existing(ctx, f.DB, n)
		if errors.Is(err, ErrConflict) {
			return nil, f.conflict(ctx, n)
		}
		if err != nil {
			return nil, err
		}
		if id != "" {
			receipts[i] = id
			continue
		}
		if d, ok := seen[n.Event.EventID]; ok {
			if d != n.Digest {
				return nil, ErrConflict
			}
			continue
		}
		seen[n.Event.EventID] = n.Digest
		s := snapshots[e.ExternalID]
		if s == nil {
			if !caps.ReadTicket {
				return nil, intake.ErrDenied
			}
			s = &snapshot{Reader: f.Source}
			err = f.DB.QueryRowContext(ctx, `SELECT version FROM public.tickets WHERE organization_id=$1
 AND project_id=$2 AND connection_id=$3 AND external_id=$4`, c.OrganizationID, c.ProjectID, c.ID, e.ExternalID).Scan(&s.version)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			s.ticket, err = f.Source.GetTicket(ctx, e.ExternalID)
			if err != nil {
				return nil, err
			}
			t := s.ticket
			if t.Scope != c.Scope || t.ExternalID != e.ExternalID || !t.Visibility.Known() || strings.TrimSpace(t.Revision) == "" {
				return nil, intake.ErrDenied
			}
			snapshots[e.ExternalID] = s
		}
		decision, err := intake.Evaluate(ctx, s, n, f.Rules)
		if err != nil {
			return nil, err
		}
		s.analyze = s.analyze || decision.Analyze
	}
	tx, err := f.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Serialize only the local commit, never a provider call.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, digest(c.Scope)); err != nil {
		return nil, err
	}
	var epoch int64
	if err = tx.QueryRowContext(ctx, `SELECT writer_epoch FROM public.source_connections
 WHERE organization_id=$1 AND project_id=$2 AND id=$3 AND source_instance=$4`, c.OrganizationID, c.ProjectID, c.ID, c.SourceInstance).Scan(&epoch); err != nil {
		return nil, err
	}
	for i, n := range batch {
		if receipts[i] != "" {
			continue
		}
		id, err := existing(ctx, tx, n)
		if errors.Is(err, ErrConflict) {
			tx.Rollback()
			return nil, f.conflict(ctx, n)
		}
		if err != nil {
			return nil, err
		}
		if id != "" {
			receipts[i] = id
			continue
		}
		e := n.Event
		if s := snapshots[e.ExternalID]; s != nil {
			if err = s.save(ctx, tx, c, epoch); err != nil {
				return nil, err
			}
			delete(snapshots, e.ExternalID)
		}
		at, _ := time.Parse(time.RFC3339Nano, e.OccurredAt)
		err = tx.QueryRowContext(ctx, `INSERT INTO public.ticket_events
 (organization_id,project_id,connection_id,event_id,external_id,event_type,source_revision,
 comment_id,occurred_at,payload_digest,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9,$10,gen_random_uuid()::text) RETURNING receipt_id`,
			c.OrganizationID, c.ProjectID, c.ID, e.EventID, e.ExternalID, e.Type, e.SourceRevision, e.CommentID, at, n.Digest).Scan(&receipts[i])
		if err != nil {
			return nil, err
		}
	}
	if ch == intake.Poll {
		result, err := tx.ExecContext(ctx, `INSERT INTO public.source_cursors AS sc
 (organization_id,project_id,connection_id,cursor_value) VALUES ($1,$2,$3,$4)
 ON CONFLICT (organization_id,project_id,connection_id) DO UPDATE SET
 cursor_value=excluded.cursor_value,version=sc.version+1 WHERE sc.version=$5`, c.OrganizationID, c.ProjectID, c.ID, next, version)
		if err != nil {
			return nil, err
		}
		if count, _ := result.RowsAffected(); count != 1 {
			return nil, ErrChanged
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return receipts, nil
}

func (s snapshot) save(ctx context.Context, tx *sql.Tx, c adapters.Connection, epoch int64) error {
	t := s.ticket
	input := inputVersion(t)
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO public.tickets AS t
 (organization_id,project_id,connection_id,id,external_id,current_input_version)
 VALUES ($1,$2,$3,gen_random_uuid()::text,$4,$5)
 ON CONFLICT (organization_id,project_id,connection_id,external_id) DO UPDATE SET
 current_input_version=$5,version=t.version+(t.current_input_version<>$5)::int
 WHERE t.version=$6 OR t.current_input_version=$5 RETURNING id`,
		c.OrganizationID, c.ProjectID, c.ID, t.ExternalID, input, s.version).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrChanged
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.ticket_versions
 (organization_id,project_id,ticket_id,input_version,source_revision,content_digest)
 VALUES($1,$2,$3,$4,$5,$4) ON CONFLICT DO NOTHING`, c.OrganizationID, c.ProjectID, id, input, t.Revision)
	if err != nil || !s.analyze {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.work_items
 (organization_id,project_id,id,ticket_id,input_version,stage,writer_epoch)
 VALUES($1,$2,gen_random_uuid()::text,$3,$4,'analyze',$5) ON CONFLICT DO NOTHING`, c.OrganizationID, c.ProjectID, id, input, epoch)
	return err
}
