// Package sourcesync reconciles live, authorized tracker snapshots.
// No notification body or tracker credential is stored in the journal.
package sourcesync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"airedale/internal/automation"
	"airedale/internal/intake"
	"airedale/internal/platform"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

type settings struct {
	Mode            string
	Native          struct{ Ingress string }
	Trigger         struct{ Kind, Value string }
	AutoTriage      *bool
	IntervalSeconds int64
}

type snapshot struct {
	Fence    int64
	Input    string
	Comments map[string]string
	Updated  time.Time
}

type change struct{ kind, comment string }

func digest(values ...any) string {
	data, err := json.Marshal(values)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func id() string { return platform.NewID().String() }

func summarize(i tracker.Issue, echo map[string]bool) snapshot {
	s := snapshot{Comments: map[string]string{}, Updated: i.UpdatedAt}
	for _, m := range i.Messages {
		if !echo[m.ID] {
			s.Comments[m.ID] = digest(m.AuthorID, m.Body, m.UpdatedAt)
		}
	}
	s.Input = digest(i.Title, i.Description, i.ReporterID, i.Status, i.Closed, i.IssueType, i.Priority, i.Labels, i.Components, i.Attachments, s.Comments)
	return s
}

func differences(prev, next snapshot, closed, wasClosed bool) []change {
	var out []change
	if prev.Input == "" {
		out = append(out, change{"ticket.created", ""})
	}
	switch {
	case closed && !wasClosed:
		out = append(out, change{"ticket.closed", ""})
	case !closed && wasClosed:
		out = append(out, change{"ticket.reopened", ""})
	case prev.Input != "" && prev.Input != next.Input:
		out = append(out, change{"ticket.updated", ""})
	}
	var comments []change
	for k, v := range next.Comments {
		if prev.Comments[k] == "" {
			comments = append(comments, change{"comment.created", k})
		} else if prev.Comments[k] != v {
			comments = append(comments, change{"comment.updated", k})
		}
	}
	for k := range prev.Comments {
		if next.Comments[k] == "" {
			comments = append(comments, change{"comment.deleted", k})
		}
	}
	sort.Slice(comments, func(i, j int) bool { return comments[i].comment < comments[j].comment })
	return append(out, comments...)
}

func (s settings) triggers(i tracker.Issue, changes []change) bool {
	if i.Closed || len(changes) == 0 || s.AutoTriage != nil && !*s.AutoTriage {
		return false
	}
	switch s.Trigger.Kind {
	case "automatic":
		return slices.Contains(changes, change{"ticket.created", ""})
	case "label":
		return s.Trigger.Value != "" && slices.Contains(i.Labels, s.Trigger.Value)
	case "command":
		for _, m := range i.Messages {
			if !m.Formatted && s.Trigger.Value != "" && strings.TrimSpace(m.Body) == s.Trigger.Value && slices.Contains(changes, change{"comment.created", m.ID}) {
				return true
			}
		}
	}
	return false
}

func receipt(ctx context.Context, tx pgx.Tx, org, ws, actor, action, target, key, proof string) (string, error) {
	rid := id()
	_, err := tx.Exec(ctx, `INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state)
 VALUES($1,$2,$3,$4,$1,$5,$6,$7,$8,'recorded')`, rid, org, ws, actor, key, action, target, proof)
	return rid, err
}

// Block fences a revoked ticket even if its remote revision has not changed.
func Block(ctx context.Context, tx pgx.Tx, org, ws, tid string) error {
	_, err := tx.Exec(ctx, `WITH fenced AS (
 UPDATE tickets SET write_blocked=true,control_version=control_version+1,
 control=CASE WHEN control='active' THEN 'paused' ELSE control END
 WHERE organization_id=$1 AND workspace_id=$2 AND id=$3 AND NOT write_blocked
 RETURNING source_ref_id,control_version)
 UPDATE source_refs r SET external_snapshot=jsonb_set(external_snapshot,'{Fence}',to_jsonb(f.control_version))
 FROM fenced f WHERE r.id=f.source_ref_id AND r.kind<>'native' AND
 EXISTS(SELECT FROM tickets t WHERE t.source_ref_id=r.id AND t.control='active')`, org, ws, tid)
	if err != nil {
		return err
	}
	return automation.StopTicket(ctx, tx, org, ws, tid)
}

// Apply requires a locked, authorized binding and a freshly matched issue.
func Apply(ctx context.Context, tx pgx.Tx, org, ws string, b source.Binding, i tracker.Issue) (string, error) {
	return apply(ctx, tx, org, ws, b, i, false)
}

func apply(ctx context.Context, tx pgx.Tx, org, ws string, b source.Binding, i tracker.Issue, history bool) (string, error) {
	var cfg settings
	if i.ID == "" || i.Revision == "" || i.UpdatedAt.IsZero() || json.Unmarshal(b.Config, &cfg) != nil {
		return "", tracker.ErrDenied
	}
	// Allocate journal sequence numbers only after serializing workspace writers.
	if err := lockWorkspace(ctx, tx, org, ws); err != nil {
		return "", err
	}
	var prev snapshot
	var tid, ref, revision string
	var closed, blocked bool
	var controlVersion int64
	err := tx.QueryRow(ctx, `SELECT t.id,r.id,t.source_revision,r.external_closed,r.external_snapshot,t.write_blocked OR t.control<>'active',t.control_version
 FROM source_refs r JOIN tickets t ON t.source_ref_id=r.id WHERE r.organization_id=$1 AND r.workspace_id=$2
 AND r.binding_id=$3 AND r.external_id=$4 FOR UPDATE OF r,t`, org, ws, b.ID, i.ID).Scan(&tid, &ref, &revision, &closed, &prev, &blocked, &controlVersion)
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return "", err
	}
	if i.UpdatedAt.Before(prev.Updated) {
		return tid, nil
	}
	echo, err := echoes(ctx, tx, tid, i)
	if err != nil {
		return "", err
	}
	next := summarize(i, echo)
	if !fresh && revision == i.Revision && prev.Input == next.Input {
		return tid, nil
	}
	if !blocked && i.Closed || blocked && prev.Fence == controlVersion && controlVersion > 0 {
		next.Fence = controlVersion + 1
	}
	changes := differences(prev, next, i.Closed, closed)
	if history {
		changes = []change{{kind: "ticket.imported"}}
	}
	if fresh {
		tid, ref = id(), id()
		rid, err := receipt(ctx, tx, org, ws, b.ID, "syncTicket", tid, digest(i.ID), next.Input)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,external_updated_at,external_closed,external_snapshot)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, org, ws, ref, b.ID, b.Kind, i.ID, i.UpdatedAt, i.Closed, next)
		if err != nil {
			return "", err
		}
		// Keep remote text at the source. A live read still requires authorization.
		err = intake.Create(ctx, tx, org, ws, intake.Ticket{
			ID: tid, SourceRef: ref, Receipt: rid, DisplayKey: b.Kind + "-" + b.ID + "-" + i.ID, Revision: i.Revision,
			External: true, Closed: i.Closed, History: history,
		})
		if err != nil {
			return "", err
		}
	} else {
		_, err = tx.Exec(ctx, `UPDATE source_refs SET external_updated_at=$2,external_closed=$3,external_snapshot=$4 WHERE id=$1`, ref, i.UpdatedAt, i.Closed, next)
		if err != nil {
			return "", err
		}
		// Reopening starts a distinct round, still fenced until human reconciliation.
		_, err = tx.Exec(ctx, `UPDATE tickets SET source_revision=$2,
 input_revision=CASE WHEN $3 THEN 'i'||(substring(input_revision FROM 2)::bigint+1) ELSE input_revision END,
 round=round+CASE WHEN $4 THEN 1 ELSE 0 END,
 control=CASE WHEN $5 AND control='active' THEN 'paused' ELSE control END,
 control_version=control_version+1,write_blocked=write_blocked OR $5,
 progress=CASE WHEN $5 THEN 'completed' WHEN $4 THEN 'manual' ELSE progress END WHERE id=$1`, tid, i.Revision, len(changes) > 0, closed && !i.Closed, i.Closed)
		if err != nil {
			return "", err
		}
		if err = automation.StopTicket(ctx, tx, org, ws, tid); err != nil {
			return "", err
		}
	}
	if !history && !blocked && cfg.triggers(i, changes) {
		var agent bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM tickets t "+intake.FirstAgentItem+" WHERE t.id=$1)", tid).Scan(&agent); err != nil {
			return "", err
		}
		if agent {
			changes = append(changes, change{"analysis.requested", ""})
		}
	}
	for _, c := range changes {
		event := id()
		tag, err := tx.Exec(ctx, `INSERT INTO source_changes(organization_id,workspace_id,binding_id,ticket_id,id,event_key,source_revision,kind,comment_id,occurred_at,is_history)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),$10,$11)
 ON CONFLICT (organization_id,workspace_id,binding_id,event_key) DO NOTHING`, org, ws, b.ID, tid, event,
			digest(i.ID, i.Revision, next.Input, c.kind, c.comment), i.Revision, c.kind, c.comment, i.UpdatedAt, history)
		if err != nil {
			return "", err
		}
		if c.kind == "analysis.requested" && tag.RowsAffected() == 1 {
			if err = enqueue(ctx, tx, org, ws, tid, event, b); err != nil {
				return "", err
			}
		}
	}
	return tid, nil
}

// Reconcile is reserved for an editor's explicit, authorized reconciliation.
// A later manual pause or takeover supersedes the source fence.
func Reconcile(ctx context.Context, tx pgx.Tx, org, ws string, b source.Binding, i tracker.Issue) (string, error) {
	tid, err := Apply(ctx, tx, org, ws, b, i)
	if err != nil || i.Closed {
		return tid, err
	}
	_, err = tx.Exec(ctx, `UPDATE tickets t SET write_blocked=false,control='active',control_version=control_version+1
 FROM source_refs r WHERE t.id=$1 AND r.id=t.source_ref_id AND r.binding_id=$2 AND t.source_revision=$3
 AND NOT r.external_closed AND NOT r.external_deleted AND t.control='paused' AND t.write_blocked
 AND r.external_snapshot->>'Fence'=t.control_version::text
 AND NOT EXISTS (SELECT FROM tasks k JOIN task_attempts a ON a.task_id=k.id WHERE k.ticket_id=t.id
 AND a.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked'))`, tid, b.ID, i.Revision)
	return tid, err
}

func echoes(ctx context.Context, tx pgx.Tx, tid string, i tracker.Issue) (map[string]bool, error) {
	echo := map[string]bool{}
	if tid != "" && len(i.Messages) > 0 {
		rows, err := tx.Query(ctx, `SELECT external_ref FROM operation_receipts WHERE target_ref=$1 AND action='postMessage'
 AND external_ref IS NOT NULL AND state IN ('accepted','recorded')`, tid)
		if err != nil {
			return nil, err
		}
		refs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for _, v := range refs {
			echo[v] = true
		}
	}
	return echo, nil
}
