package corgi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type Target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Publication struct {
	Revision int64  `json:"publication_revision"`
	Target   Target `json:"target"`
}

type Binding struct {
	Scope                          Scope
	Publication                    Publication
	Mode                           string
	Role, TicketRef, InputRevision string
}

type Ref struct {
	Binding Binding
	TaskID  string
}

// Request is the credential-free snapshot to persist before Send. TaskID is
// empty for creation and fixed for a resume. Reuse the entire snapshot on retry.
type Request struct {
	Ref
	Input json.RawMessage
	Key   string
}

func (c *Client) check(b Binding) error {
	target := b.Publication.Target
	if b.Scope != c.scope {
		return ErrScope
	}
	if b.Publication.Revision <= 0 || !identifier.MatchString(target.ID) ||
		(target.Type != "agent" && target.Type != "group") ||
		(b.Mode != HostReference && b.Mode != GatewayVerified) ||
		!slices.Contains([]string{"pm", "rd", "reviewer", "qa"}, b.Role) ||
		strings.TrimSpace(b.TicketRef) == "" || strings.TrimSpace(b.InputRevision) == "" {
		return ErrInvalid
	}
	return nil
}

// The caller validates the role schema and current policy before preparing.
// Keep the identity fields pinned even when replaying after a restart.
func (c *Client) validate(r Request) error {
	if err := c.check(r.Binding); err != nil {
		return err
	}
	if !identifier.MatchString(r.Key) || (r.TaskID != "" && !identifier.MatchString(r.TaskID)) {
		return ErrInvalid
	}
	var in struct {
		Version  string `json:"schema_version"`
		Role     string `json:"role"`
		Ticket   string `json:"ticket_ref"`
		Revision string `json:"input_revision"`
	}
	if json.Unmarshal(r.Input, &in) != nil || in.Version != "1.0" || in.Role != r.Binding.Role || in.Ticket != r.Binding.TicketRef || in.Revision != r.Binding.InputRevision {
		return ErrInvalid
	}
	return nil
}

// Prepare resolves the configured target, pinning its current publication.
// Set a nonzero Revision to require a specific publication.
func (c *Client) Prepare(ctx context.Context, b Binding, input json.RawMessage, key string) (Request, error) {
	if b.Scope != c.scope {
		return Request{}, ErrScope
	}
	var list struct {
		Revision int64    `json:"publication_revision"`
		Targets  []Target `json:"targets"`
	}
	if err := c.call(ctx, "GET", "/targets", nil, 200, &list); err != nil {
		return Request{}, err
	}
	if !slices.Contains(list.Targets, b.Publication.Target) || (b.Publication.Revision != 0 && b.Publication.Revision != list.Revision) {
		return Request{}, ErrScope
	}
	b.Publication.Revision = list.Revision
	r := Request{Ref{Binding: b}, slices.Clone(input), key}
	if err := c.validate(r); err != nil {
		return Request{}, err
	}
	return r, nil
}

// PrepareResume checks waiting_input only on first preparation. A lost 202
// may already have started another attempt when Send is replayed.
func (c *Client) PrepareResume(ctx context.Context, previous Request, ref Ref, input json.RawMessage, key string) (Request, error) {
	if previous.Binding != ref.Binding || (previous.TaskID != "" && previous.TaskID != ref.TaskID) || key == previous.Key {
		return Request{}, ErrInvalid
	}
	r := Request{ref, slices.Clone(input), key}
	if err := c.validate(r); err != nil {
		return Request{}, err
	}
	task, err := c.Get(ctx, ref)
	if err != nil {
		return Request{}, err
	}
	if task.Status != "waiting_input" || task.PendingReconciliation {
		return Request{}, ErrInvalid
	}
	return r, nil
}

func (c *Client) Send(ctx context.Context, r Request) (Ref, error) {
	if err := c.validate(r); err != nil {
		return Ref{}, err
	}
	path := "/tasks"
	payload := struct {
		Target *Target         `json:"target,omitempty"`
		Input  json.RawMessage `json:"input"`
		Key    string          `json:"idempotency_key"`
	}{nil, r.Input, r.Key}
	if r.TaskID == "" {
		payload.Target = &r.Binding.Publication.Target
	} else {
		path += "/" + r.TaskID + "/resume"
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return Ref{}, ErrInvalid
	}
	var ack struct {
		ID string `json:"task_id"`
	}
	if err := c.call(ctx, "POST", path, data, 202, &ack); err != nil {
		return Ref{}, err
	}
	if !identifier.MatchString(ack.ID) || (r.TaskID != "" && r.TaskID != ack.ID) {
		return Ref{}, ErrScope
	}
	return Ref{r.Binding, ack.ID}, nil
}

type Attempt struct {
	ID           string    `json:"attempt_id"`
	LeaseVersion int64     `json:"lease_version"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type Task struct {
	ID                    string  `json:"task_id"`
	WorkspaceID           string  `json:"workspace_id"`
	ProjectID             string  `json:"project_id"`
	UserID                string  `json:"user_id"`
	Status                string  `json:"status"`
	Reason                string  `json:"reason_code"`
	Attempt               Attempt `json:"attempt"`
	ResultRef             string  `json:"result_ref"`
	PendingReconciliation bool    `json:"-"`
}

func (c *Client) read(ctx context.Context, ref Ref, cancel bool) (Task, error) {
	if err := c.check(ref.Binding); err != nil {
		return Task{}, err
	}
	if !identifier.MatchString(ref.TaskID) {
		return Task{}, ErrInvalid
	}
	path := "/tasks/" + ref.TaskID
	var t Task
	if cancel {
		if err := c.call(ctx, "POST", path+"/cancel", nil, 200, &t); err != nil {
			return Task{}, err
		}
		// Cancel returns no dispatch trace. Require a fresh lookup for reconciliation.
		t.PendingReconciliation = true
	} else {
		var view struct {
			Task     Task `json:"task"`
			Dispatch struct {
				Publication
				Pending *bool `json:"pending_reconciliation"`
			} `json:"dispatch"`
		}
		if err := c.call(ctx, "GET", path, nil, 200, &view); err != nil {
			return Task{}, err
		}
		if view.Dispatch.Publication != ref.Binding.Publication {
			return Task{}, ErrScope
		}
		t = view.Task
		if view.Dispatch.Pending == nil {
			return Task{}, ErrInvalid
		}
		t.PendingReconciliation = *view.Dispatch.Pending
	}
	if t.ID != ref.TaskID || t.WorkspaceID != c.scope.WorkspaceID || t.ProjectID != c.scope.ProjectID || t.UserID != c.scope.UserID {
		return Task{}, ErrScope
	}
	switch t.Status {
	case "queued", "running", "waiting_input", "cancelling", "failed", "cancelled":
		t.ResultRef = ""
	case "succeeded":
		if t.PendingReconciliation {
			t.ResultRef = ""
		}
	default:
		return Task{}, ErrInvalid
	}
	return t, nil
}

func (c *Client) Get(ctx context.Context, ref Ref) (Task, error)    { return c.read(ctx, ref, false) }
func (c *Client) Cancel(ctx context.Context, ref Ref) (Task, error) { return c.read(ctx, ref, true) }

// Poll until a decision point or context deadline. A terminal status alone
// does not establish reclamation of external resources.
func (c *Client) Poll(ctx context.Context, ref Ref) (Task, error) {
	for n := 0; ; n++ {
		t, err := c.Get(ctx, ref)
		delay := RetryDelay(err, n)
		if err == nil && (t.Status == "queued" || t.Status == "running" || t.Status == "cancelling") {
			delay = backoff(n)
		}
		if delay == 0 {
			return t, err
		}
		select {
		case <-ctx.Done():
			return Task{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}
