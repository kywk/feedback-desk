package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"collie/internal/corgi"
	"collie/internal/evidence"
	"collie/internal/queue"
)

var (
	errLeaseLost = fmt.Errorf("agent dispatch lease lost: %w", queue.ErrFenced)
	ErrDenied    = errors.New("agent operation denied")
	ErrPending   = errors.New("agent reconciliation pending")
	ErrConflict  = errors.New("agent operation conflict")
)

type Target struct {
	Publication corgi.Publication
	Mode        string
}
type Actors struct{ TriggeredBy, ApprovedBy string }
type Job struct {
	WorkID   string
	Actors   Actors
	Original corgi.Request
}

// Runtime is provisioned per trusted project and original Gateway identity.
// Authorize must check live caller, trigger/approval, source, manifest and
// reference permissions (including deployment and Run coverage on release).
// Return ErrDenied for revoked access, other errors for temporary outages.
// Reclaimed confirms external receipts for the exact terminal attempt.
type Runtime struct {
	DB                        *sql.DB
	OrganizationID, ProjectID string
	Scope                     corgi.Scope
	Client                    *corgi.Client
	Targets                   map[string]Target
	Authorize                 func(context.Context, Job, json.RawMessage, json.RawMessage) (Limits, error)
	Reclaimed                 func(context.Context, Job, corgi.Task) error
	Store                     *evidence.Store
}

type progress struct {
	Resumes                     []corgi.Request
	Pending, Stopping, Conflict bool
	Attempt                     corgi.Attempt
	Previous                    []string
	ResultRef                   string
	RetryAt                     time.Time
	Retries                     int
}
type record struct {
	Job
	progress
	taskID     string
	generation int64
	reclaimed  bool
}

func (x record) request() corgi.Request {
	if n := len(x.Resumes); n > 0 {
		return x.Resumes[n-1]
	}
	return x.Original
}
func (x record) ref() corgi.Ref { return corgi.Ref{Binding: x.Original.Binding, TaskID: x.taskID} }
func deny(ctx context.Context) error {
	slog.WarnContext(ctx, "agent scope or policy denied")
	return ErrDenied
}
func (r *Runtime) load(ctx context.Context, where string, args ...any) (record, error) {
	var x record
	var job, state []byte
	err := r.DB.QueryRowContext(ctx, `SELECT original,progress,coalesce(task_id,''),generation,reclaimed FROM public.agent_tasks
 WHERE organization_id=$1 AND project_id=$2 AND `+where, append([]any{r.OrganizationID, r.ProjectID}, args...)...).Scan(&job, &state, &x.taskID, &x.generation, &x.reclaimed)
	if err != nil {
		return record{}, err
	}
	if json.Unmarshal(job, &x.Job) != nil || json.Unmarshal(state, &x.progress) != nil || x.Original.Binding.Scope != r.Scope || r.Client == nil {
		return record{}, deny(ctx)
	}
	return x, nil
}
func (r *Runtime) work(ctx context.Context, id, role string) (record, error) {
	return r.load(ctx, "work_id=$3 AND agent_role=$4", id, role)
}
func (r *Runtime) save(ctx context.Context, x *record) error {
	state, err := json.Marshal(x.progress)
	if err != nil {
		return err
	}
	err = r.DB.QueryRowContext(ctx, `UPDATE public.agent_tasks SET progress=$1,task_id=nullif($2,''),reclaimed=$3,generation=generation+1
 WHERE operation_key=$4 AND generation=$5 AND organization_id=$6 AND project_id=$7 RETURNING generation`, state, x.taskID, x.reclaimed, x.Original.Key, x.generation, r.OrganizationID, r.ProjectID).Scan(&x.generation)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPending
	}
	return err
}
func (r *Runtime) check(ctx context.Context, x record, input, output json.RawMessage) (Limits, error) {
	b := x.Original.Binding
	t := r.Targets[b.Role]
	if x.Stopping || x.Conflict || r.Authorize == nil || b.Scope != r.Scope || t.Mode != b.Mode || t.Publication.Target != b.Publication.Target || t.Publication.Revision != 0 && t.Publication.Revision != b.Publication.Revision {
		return Limits{}, deny(ctx)
	}
	limits, err := r.Authorize(ctx, x.Job, input, output)
	if err != nil {
		if errors.Is(err, ErrDenied) {
			return Limits{}, deny(ctx)
		}
		return Limits{}, err
	}
	var one int
	err = r.DB.QueryRowContext(ctx, `SELECT 1 FROM public.work_items w
 JOIN public.tickets t ON (t.organization_id,t.project_id,t.id,t.current_input_version)=(w.organization_id,w.project_id,w.ticket_id,w.input_version)
 JOIN public.source_connections c ON (c.organization_id,c.project_id,c.id,c.writer_epoch)=(t.organization_id,t.project_id,t.connection_id,w.writer_epoch)
 WHERE w.organization_id=$1 AND w.project_id=$2 AND w.id=$3 AND w.ticket_id=$4 AND w.input_version=$5
 AND c.writer_enabled AND w.state IN ('pending','leased')
 AND ($6::bigint=0 OR EXISTS (SELECT FROM public.agent_tasks WHERE operation_key=$7 AND generation=$6))`,
		r.OrganizationID, r.ProjectID, x.WorkID, b.TicketRef, b.InputRevision, x.generation, x.Original.Key).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return Limits{}, queue.ErrFenced
	}
	return limits, err
}
func (r *Runtime) owns(l queue.Lease) bool {
	return r.OrganizationID == l.Connection.OrganizationID && r.ProjectID == l.Connection.ProjectID
}
func key(parts ...string) string {
	raw, _ := json.Marshal(parts)
	return fmt.Sprintf("collie:%x", sha256.Sum256(raw))
}

// Start commits the request before any POST. A duplicate must match the
// original input and actors, even if the task has since been resumed.
func (r *Runtime) Start(ctx context.Context, l queue.Lease, role string, actors Actors, input json.RawMessage) (corgi.Ref, error) {
	t, ok := r.Targets[role]
	if !ok || !r.owns(l) || r.Client == nil || !text(actors.TriggeredBy) || !text(actors.ApprovedBy) {
		return corgi.Ref{}, deny(ctx)
	}
	b := corgi.Binding{Scope: r.Scope, Publication: t.Publication, Mode: t.Mode, Role: role, TicketRef: l.TicketID, InputRevision: l.InputVersion}
	if err := ValidateInput(b, input); err != nil {
		return corgi.Ref{}, err
	}
	if err := queue.Guard(ctx, r.DB, l, nil); err != nil {
		return corgi.Ref{}, err
	}
	x, err := r.work(ctx, l.ID, role)
	var prepared corgi.Publication
	if errors.Is(err, sql.ErrNoRows) {
		x = record{Job: Job{WorkID: l.ID, Actors: actors, Original: corgi.Request{Ref: corgi.Ref{Binding: b}, Input: input, Key: key(r.OrganizationID, r.ProjectID, l.ID, role)}}, progress: progress{Pending: true}}
		if _, err = r.check(ctx, x, input, nil); err != nil {
			return corgi.Ref{}, err
		}
		x.Original, err = r.Client.Prepare(ctx, b, input, x.Original.Key)
		if err != nil {
			return corgi.Ref{}, err
		}
		prepared = x.Original.Binding.Publication
		job, _ := json.Marshal(x.Job)
		state, _ := json.Marshal(x.progress)
		err = queue.Guard(ctx, r.DB, l, func(tx *sql.Tx) error {
			_, e := tx.ExecContext(ctx, `INSERT INTO public.agent_tasks(organization_id,project_id,work_id,ticket_id,agent_role,operation_key,original,progress,identity_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, r.OrganizationID, r.ProjectID, l.ID, l.TicketID, role, x.Original.Key, job, state, r.identity())
			return e
		})
		if err != nil {
			return corgi.Ref{}, err
		}
		x, err = r.work(ctx, l.ID, role)
		if errors.Is(err, sql.ErrNoRows) {
			return corgi.Ref{}, ErrPending
		}
	}
	if err != nil {
		return corgi.Ref{}, err
	}
	if x.Actors != actors || !sameInput(x.Original.Input, input) {
		return corgi.Ref{}, ErrConflict
	}
	return r.send(ctx, &x, &l, prepared == x.Original.Binding.Publication)
}
func sameInput(a, b json.RawMessage) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}
func (r *Runtime) send(ctx context.Context, x *record, l *queue.Lease, prepared bool) (corgi.Ref, error) {
	if x.Conflict {
		return corgi.Ref{}, ErrConflict
	}
	if _, err := r.check(ctx, *x, x.request().Input, nil); err != nil {
		return corgi.Ref{}, err
	}
	if !x.Pending {
		return x.ref(), nil
	}
	if l == nil || !r.owns(*l) || l.ID != x.WorkID {
		return corgi.Ref{}, errLeaseLost
	}
	if time.Now().Before(x.RetryAt) {
		return corgi.Ref{}, ErrPending
	}
	req := x.request()
	// Creation has no publication revision on the wire. Before replaying a
	// persisted create, recheck its pinned target. Resume uses the task ID.
	var publicationErr error
	if !prepared && req.TaskID == "" {
		_, publicationErr = r.Client.Prepare(ctx, req.Binding, req.Input, req.Key)
	}
	// A cancellation during authorization or publication lookup increments
	// generation without revoking the work lease. Check both fences together.
	if err := queue.Guard(ctx, r.DB, *l, func(tx *sql.Tx) error {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM public.agent_tasks
 WHERE operation_key=$1 AND generation=$2 AND NOT reclaimed FOR SHARE`, x.Original.Key, x.generation).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPending
		}
		return err
	}); err != nil {
		if errors.Is(err, queue.ErrFenced) {
			return corgi.Ref{}, errLeaseLost
		}
		return corgi.Ref{}, err
	}
	// A stale worker must not fence the current worker after a slow lookup.
	if publicationErr != nil {
		return corgi.Ref{}, r.sendFailure(ctx, x, publicationErr)
	}
	ref, err := r.Client.Send(ctx, req)
	if err != nil {
		return corgi.Ref{}, r.sendFailure(ctx, x, err)
	}
	x.taskID = ref.TaskID
	x.Pending = false
	x.RetryAt = time.Time{}
	x.Retries = 0
	if err = r.save(ctx, x); err != nil {
		// A concurrent cancellation must retain a late ACK without reopening
		// writes or overwriting any newer progress.
		if errors.Is(err, ErrPending) && x.request().TaskID == "" {
			_, e := r.DB.ExecContext(ctx, `UPDATE public.agent_tasks SET task_id=$1,generation=generation+1
 WHERE operation_key=$2 AND task_id IS NULL AND identity_digest=$3`, ref.TaskID, x.Original.Key, r.identity())
			if e != nil {
				return corgi.Ref{}, e
			}
		}
		return corgi.Ref{}, err
	}
	return ref, nil
}

func (r *Runtime) sendFailure(ctx context.Context, x *record, err error) error {
	if delay := corgi.RetryDelay(err, x.Retries); delay > 0 {
		x.RetryAt = time.Now().Add(delay)
		x.Retries++
	} else if ctx.Err() == nil {
		// Permanent failures require reconciliation, never unattended replay.
		x.Conflict = true
	}
	if saveErr := r.save(ctx, x); saveErr != nil {
		return saveErr
	}
	return err
}

// Resume uses a stable supplement ID supplied by the caller, never a new
// idempotency key on retry. A replacement worker must hold a fresh C2 lease.
func (r *Runtime) Resume(ctx context.Context, l queue.Lease, role, id string, input json.RawMessage) (corgi.Ref, error) {
	if !r.owns(l) || !text(id) {
		return corgi.Ref{}, deny(ctx)
	}
	if err := queue.Guard(ctx, r.DB, l, nil); err != nil {
		return corgi.Ref{}, err
	}
	x, err := r.work(ctx, l.ID, role)
	if err != nil {
		return corgi.Ref{}, err
	}
	if err = ValidateInput(x.Original.Binding, input); err != nil {
		return corgi.Ref{}, err
	}
	if _, err = r.check(ctx, x, input, nil); err != nil {
		return corgi.Ref{}, err
	}
	k := key(x.Original.Key, id)
	for _, v := range x.Resumes {
		if v.Key == k {
			if !sameInput(v.Input, input) || x.request().Key != k {
				return corgi.Ref{}, ErrConflict
			}
			return r.send(ctx, &x, &l, false)
		}
	}
	if x.Pending || x.reclaimed {
		return corgi.Ref{}, ErrPending
	}
	task, err := r.observe(ctx, &x)
	if err != nil {
		return corgi.Ref{}, err
	}
	if task.Status != "waiting_input" || task.PendingReconciliation || task.Attempt.ID == "" {
		return corgi.Ref{}, ErrPending
	}
	req, err := r.Client.PrepareResume(ctx, x.request(), x.ref(), input, k)
	if err != nil {
		return corgi.Ref{}, err
	}
	x.Resumes = append(x.Resumes, req)
	x.Previous = append(x.Previous, x.Attempt.ID)
	x.Attempt = corgi.Attempt{}
	x.Pending = true
	if err = queue.Guard(ctx, r.DB, l, nil); err != nil {
		return corgi.Ref{}, err
	}
	if err = r.save(ctx, &x); err != nil {
		return corgi.Ref{}, err
	}
	return r.send(ctx, &x, &l, false)
}
