package whippet

import (
	"context"
	"net/url"

	"collie/internal/platform"
	"collie/internal/verification"
)

type remoteRun struct {
	binding
	Run     string `json:"runId"`
	Attempt string `json:"attemptId"`
	State   string `json:"state"`
}

type artifact struct {
	Run        string `json:"runId"`
	Attempt    string `json:"attemptId"`
	Ref        string `json:"ref"`
	Authorized bool   `json:"authorized"`
}

func (c *Client) Start(ctx context.Context, s platform.Scope, sub verification.Subject, t verification.Test) (verification.Run, error) {
	q := call{Client: c, ctx: ctx, scope: s, subject: sub, run: verification.Run{Test: t}}
	var result remoteRun
	if err := q.request(Start, "tests/"+t.TestRef+"/runs", &result); err != nil {
		return verification.Run{}, err
	}
	return q.adopt(result)
}

func (c *Client) Lookup(ctx context.Context, s platform.Scope, sub verification.Subject, t verification.Test) (verification.Run, error) {
	q := call{Client: c, ctx: ctx, scope: s, subject: sub, run: verification.Run{Test: t}}
	var results []remoteRun
	if err := q.request(Lookup, "runs?operationId="+url.QueryEscape(t.OperationID), &results); err != nil {
		return verification.Run{}, err
	}
	if len(results) != 1 {
		return verification.Run{}, ErrUnconfirmed
	}
	return q.adopt(results[0])
}

func (q *call) adopt(result remoteRun) (verification.Run, error) {
	if result.binding != q.bound || !id.MatchString(result.Run) || !id.MatchString(result.Attempt) || (q.run.RunRef != "" && result.Run != q.run.RunRef) {
		return verification.Run{}, ErrUnconfirmed
	}
	switch result.State {
	case "queued", "running", "canceling", "passed", "failed", "canceled", "inconclusive", "plan", "error":
	default:
		return verification.Run{}, ErrUnconfirmed
	}
	q.run = verification.Run{Test: q.run.Test, RunRef: result.Run, AttemptRef: result.Attempt, State: result.State}
	if _, err := q.check(Accept); err != nil {
		return verification.Run{}, err
	}
	return q.run, nil
}

func (c *Client) Read(ctx context.Context, s platform.Scope, sub verification.Subject, r verification.Run) (verification.Run, error) {
	q := call{Client: c, ctx: ctx, scope: s, subject: sub, run: verification.Run{Test: r.Test, RunRef: r.RunRef}}
	path := "runs/" + r.RunRef
	var result remoteRun
	if err := q.request(Read, path, &result); err != nil {
		return verification.Run{}, err
	}
	current, err := q.adopt(result)
	if err != nil || (current.State != "passed" && current.State != "failed") {
		return current, err
	}
	var items []artifact
	if err = q.request(Artifacts, path+"/artifacts", &items); err != nil {
		return verification.Run{}, err
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Run != current.RunRef || item.Attempt != current.AttemptRef || !item.Authorized || !id.MatchString(item.Ref) || seen[item.Ref] {
			return verification.Run{}, ErrUnconfirmed
		}
		seen[item.Ref] = true
		q.run.ArtifactRefs = append(q.run.ArtifactRefs, item.Ref)
	}
	if len(items) == 0 {
		return verification.Run{}, ErrUnconfirmed
	}
	// Fence an attempt change during the artifact read.
	var latest remoteRun
	if err = q.request(Read, path, &latest); err != nil {
		return verification.Run{}, err
	}
	if latest != result {
		return verification.Run{}, ErrUnconfirmed
	}
	if _, err = q.check(Accept); err != nil {
		return verification.Run{}, err
	}
	return q.run, nil
}

func (c *Client) Cancel(ctx context.Context, s platform.Scope, sub verification.Subject, r verification.Run) (verification.Run, error) {
	q := call{Client: c, ctx: ctx, scope: s, subject: sub, run: verification.Run{Test: r.Test, RunRef: r.RunRef}}
	path := "runs/" + r.RunRef
	if err := q.request(Cancel, path+"/cancel", nil); err != nil {
		return verification.Run{}, err
	}
	return q.confirmCancel()
}

// ConfirmCancel resumes a pending cancellation without another POST.
func (c *Client) ConfirmCancel(ctx context.Context, s platform.Scope, sub verification.Subject, r verification.Run) (verification.Run, error) {
	q := call{Client: c, ctx: ctx, scope: s, subject: sub, run: verification.Run{Test: r.Test, RunRef: r.RunRef}}
	return q.confirmCancel()
}

func (q *call) confirmCancel() (verification.Run, error) {
	var result remoteRun
	if err := q.request(ConfirmCancel, "runs/"+q.run.RunRef, &result); err != nil {
		return verification.Run{}, err
	}
	if result.binding != q.bound || result.Run != q.run.RunRef || !id.MatchString(result.Attempt) || result.State != "canceled" {
		return verification.Run{}, ErrUnconfirmed
	}
	q.run.AttemptRef = result.Attempt
	q.run.State = result.State
	if _, err := q.check(ConfirmCancel); err != nil {
		return verification.Run{}, err
	}
	return q.run, nil
}
