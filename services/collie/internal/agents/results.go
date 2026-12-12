package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"collie/internal/corgi"
	"collie/internal/evidence"
	"collie/internal/queue"
)

func (r *Runtime) binding(x record) evidence.Binding {
	b := x.Original.Binding
	return evidence.Binding{
		OrganizationID: r.OrganizationID, ProjectID: r.ProjectID,
		WorkspaceID: b.Scope.WorkspaceID, GatewayProjectID: b.Scope.ProjectID, UserID: b.Scope.UserID, KeyLineage: b.Scope.LineageID,
		TaskID: x.taskID, AttemptID: x.Attempt.ID, LeaseVersion: x.Attempt.LeaseVersion,
		TicketRef: b.TicketRef, InputRevision: b.InputRevision, Role: b.Role,
	}
}

func (r *Runtime) byTask(ctx context.Context, id string) (record, error) {
	x, err := r.load(ctx, "task_id=$3", id)
	if errors.Is(err, sql.ErrNoRows) {
		return record{}, ErrPending
	}
	if err != nil {
		return record{}, err
	}
	if x.Pending {
		return record{}, ErrPending
	}
	if _, err = r.check(ctx, x, x.request().Input, nil); err != nil {
		return record{}, err
	}
	return x, nil
}

// Check is the evidence.Check passed to NewLocal or NewS3.
func (r *Runtime) Check(ctx context.Context, b evidence.Binding) (evidence.Task, error) {
	x, err := r.byTask(ctx, b.TaskID)
	if err != nil {
		return evidence.Task{}, err
	}
	if b != r.binding(x) {
		return evidence.Task{}, deny(ctx)
	}
	t, err := r.observe(ctx, &x)
	if err != nil {
		return evidence.Task{}, err
	}
	if t.PendingReconciliation {
		return evidence.Task{}, ErrPending
	}
	if _, err = r.check(ctx, x, x.request().Input, nil); err != nil {
		return evidence.Task{}, err
	}
	return evidence.Task{Binding: b, Mode: x.Original.Binding.Mode, Status: t.Status, ExpiresAt: t.Attempt.ExpiresAt, ResultRef: t.ResultRef}, nil
}

var identifier = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")

// Callback receives only a project-authenticated body. A lost creation ACK
// needs Recover with the original key before the adapter retries.
func (r *Runtime) Callback(ctx context.Context, raw []byte) (evidence.Receipt, bool, error) {
	o := parse(raw)
	if !o.fields("workspace_id project_id user_id task_id attempt_id output", "") {
		return evidence.Receipt{}, false, ErrInvalid
	}
	for _, k := range []string{"workspace_id", "project_id", "user_id", "task_id", "attempt_id"} {
		if !identifier.MatchString(o.str(k)) {
			return evidence.Receipt{}, false, ErrInvalid
		}
	}
	var output string
	if json.Unmarshal(o["output"], &output) != nil {
		return evidence.Receipt{}, false, ErrInvalid
	}
	if o.str("workspace_id") != r.Scope.WorkspaceID || o.str("project_id") != r.Scope.ProjectID || o.str("user_id") != r.Scope.UserID {
		return evidence.Receipt{}, false, deny(ctx)
	}
	x, err := r.byTask(ctx, o.str("task_id"))
	if err != nil {
		return evidence.Receipt{}, false, err
	}
	if x.Original.Binding.Mode != corgi.HostReference || r.Store == nil {
		return evidence.Receipt{}, false, deny(ctx)
	}
	t, err := r.observe(ctx, &x)
	if err != nil {
		return evidence.Receipt{}, false, err
	}
	if t.Attempt.ID != o.str("attempt_id") {
		return evidence.Receipt{}, false, deny(ctx)
	}
	return r.Store.Stage(ctx, r.binding(x), output)
}

type Result struct {
	Decision
	TaskID, ResultRef string
	Attempt           corgi.Attempt
	Output            json.RawMessage
}

// Result rechecks release on every read. No cached result or alternate mode.
func (r *Runtime) Result(ctx context.Context, l queue.Lease, role string) (Result, error) {
	if !r.owns(l) || r.Store == nil {
		return Result{}, deny(ctx)
	}
	if err := queue.Guard(ctx, r.DB, l, nil); err != nil {
		return Result{}, err
	}
	x, err := r.work(ctx, l.ID, role)
	if err != nil {
		return Result{}, err
	}
	if x.Pending {
		return Result{}, ErrPending
	}
	if _, err = r.check(ctx, x, x.request().Input, nil); err != nil {
		return Result{}, err
	}
	t, err := r.observe(ctx, &x)
	if err != nil {
		return Result{}, err
	}
	if t.Status != "succeeded" || t.PendingReconciliation || t.ResultRef == "" {
		return Result{}, corgi.ErrUnreleased
	}
	b := r.binding(x)
	var out string
	switch x.Original.Binding.Mode {
	case corgi.HostReference:
		out, err = r.Store.ReadReleased(ctx, b)
	case corgi.GatewayVerified:
		out, err = r.Store.ReadVerified(ctx, b, func(ctx context.Context, _ evidence.Binding) (evidence.Verified, error) {
			v, e := r.Client.Result(ctx, x.ref(), x.Attempt)
			return evidence.Verified{ResultRef: v.Ref, Output: v.Output, OutputSHA256: v.SHA256}, e
		})
	default:
		return Result{}, deny(ctx)
	}
	if err != nil {
		return Result{}, err
	}
	raw := json.RawMessage(out)
	// Policy hooks only see structurally valid documents.
	if _, err = ValidateResult(x.request(), raw, Limits{}); err != nil {
		return Result{}, err
	}
	if !x.reclaimed {
		if r.Reclaimed == nil {
			return Result{}, ErrPending
		}
		if err = r.Reclaimed(ctx, x.Job, t); err != nil {
			return Result{}, err
		}
	}
	limits, err := r.check(ctx, x, x.request().Input, raw)
	if err != nil {
		return Result{}, err
	}
	decision, err := ValidateResult(x.request(), raw, limits)
	if err != nil {
		return Result{}, err
	}
	if err = queue.Guard(ctx, r.DB, l, nil); err != nil {
		return Result{}, err
	}
	if !x.reclaimed {
		x.reclaimed = true
		if err = r.save(ctx, &x); err != nil {
			return Result{}, err
		}
	}
	return Result{decision, t.ID, t.ResultRef, t.Attempt, raw}, nil
}
