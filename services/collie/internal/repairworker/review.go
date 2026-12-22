package repairworker

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"collie/internal/repair"
	"collie/internal/repairobjects"
	"collie/internal/review"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

// ReviewGates are supplied by trusted deployment code. Base reads the current
// OID outside RLS. Authorize runs inside RLS and must verify actual identities,
// session isolation, egress and conditional Git rights for the entire group.
type ReviewGates struct {
	objects   *repairobjects.Store
	Reviewer  review.Reviewer
	Git       repair.Git
	Base      func(ctx context.Context, repository, locator, branch string) (string, error)
	Authorize func(context.Context, pgx.Tx, []repair.Passed, repair.RD) error
}

func (g ReviewGates) Ready() bool {
	return g.Reviewer.Authorize != nil && g.objects != nil && g.Git != nil && g.Base != nil && g.Authorize != nil
}

func RunReview(ctx context.Context, scope source.Scope, path, root string) error {
	return run(ctx, scope, path, "review", nil, nil, root)
}

func (w *worker) processReview(ctx context.Context) error {
	d := repair.Delivery{Store: w.store, Git: w.review.Git, Authorize: w.authorizeReview}
	stop := func(err error) error {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		return errors.Join(err, d.Stop(c, w.cfg.Plan, w.job), d.CleanupReview(c, w.job))
	}
	err := withLookup(ctx, func() error {
		v, err := w.preload(ctx)
		if err != nil {
			return stop(err)
		}
		d.Reviewer = v
		return d.ProcessReview(ctx, w.cfg.Plan, w.job)
	})
	if errors.Is(err, repair.ErrReconciling) {
		return stop(err)
	}
	return err
}

// ProcessReview uses the persisted intent for Lookup on re-entry. Keep the
// same job and lease, reloading evidence before each pass.
func withLookup(ctx context.Context, process func() error) error {
	err := process()
	if errors.Is(err, repair.ErrReconciling) && ctx.Err() == nil {
		return process()
	}
	return err
}

func (w *worker) authorizeReview(ctx context.Context, tx pgx.Tx, items []repair.Passed) (repair.RD, string, error) {
	c := w.cfg
	var route repair.RD
	if len(items) == 0 || len(items) != len(c.Targets) {
		return route, "", agent.ErrDenied
	}
	for _, p := range items {
		var ok bool
		// Definitions are immutable. The app can lock only tasks and attempts.
		err := tx.QueryRow(ctx, `select true from agent_tasks t join agent_attempts a on a.task_id=t.id
 join agent_definitions d on d.id=a.definition_id
 where t.id=$1 and t.role='rd' and t.state='completed' and t.cancelled_at is null
 and t.input_version_id=$2 and t.policy_id=$3 and t.operation_key='repair:'||$4::text
 and a.state='completed' and d.id<>$5 and d.target<>$6 for share of t,a`, p.TaskID, p.VersionID, p.PolicyID, p.RepairID, c.Definition, c.Alias).Scan(&ok)
		if err != nil {
			return route, "", err
		}
	}
	route = repair.RD{Route: agent.Route{Definition: c.Definition, Source: c.Remote.Source, Protocol: "a2a_1.0"}, InstructionRevision: c.InstructionRevision, Summary: c.ReviewSummary, Currency: c.Currency, Tokens: c.Tokens, Cost: c.Cost, Deadline: c.Deadline}
	return route, "", w.review.Authorize(ctx, tx, items, route)
}

func (w *worker) checkReviewer(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
	var deny authority.Decision
	c, j, r := w.cfg, w.job, t.Route
	if s != w.scope || j.Stage != "review" || j.ID == "" || t.Work != j.ID || t.WorkLease != j.Token || t.WriterEpoch != j.Epoch || t.Version != j.Version || t.Phase != "review" || !strings.HasPrefix(t.Key, "review:") ||
		!c.Remote.Matches(r) || r.Provider != c.Provider || r.ProviderVersion != c.Version || r.Definition != c.Definition || r.Target != c.Alias || r.Instruction != c.Instruction || r.Instance != "" || len(r.Tools)+len(r.Commands)+len(r.Knowledge) != 0 {
		return deny, agent.ErrDenied
	}
	switch e.Action {
	case "recover", "cancel", "cancelled":
		return authority.Decision{Caller: true, Recovery: true}, nil
	case "tool":
		return deny, agent.ErrDenied
	}
	// Delivery fetches before planning, dispatch and adoption. R6 callbacks
	// run inside transactions, so never contact Git from here.
	evidence := w.latest.Load()
	if evidence == nil {
		return deny, agent.ErrDenied
	}
	if err := w.destination(ctx, tx); err != nil {
		return deny, err
	}
	items, err := w.store.CheckReview(ctx, tx, c.Plan, *evidence, j)
	if err != nil {
		return deny, err
	}
	refs, err := c.reviewRefs(t, items)
	if err != nil {
		return deny, err
	}
	if _, _, err = w.authorizeReview(ctx, tx, items); err != nil {
		return deny, err
	}
	return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Approval: true, Recovery: true, Revision: w.revision, References: refs}, nil
}

func (c config) reviewRefs(t agent.Task, items []repair.Passed) ([]string, error) {
	if len(items) == 0 || len(items) != len(c.Targets) || !slices.Equal(t.Required, []string{"text"}) || t.AllowFallback || t.Currency != c.Currency || t.MaxTokens != c.Tokens || t.MaxCost != c.Cost || !t.Deadline.Equal(c.Deadline.Truncate(time.Microsecond)) {
		return nil, agent.ErrDenied
	}
	var diffs, reports []string
	seen := map[string]bool{}
	for _, p := range items {
		id := p.Target.RepositoryID
		pin, ok := c.Targets[id]
		if !ok || seen[id] || pin.Approval != p.ApprovalID || p.VersionID != t.Version || p.PolicyID != t.Policy || p.TaskID == t.Task || p.DiffID == "" || p.ReportID == "" {
			return nil, agent.ErrDenied
		}
		seen[id] = true
		if !slices.Contains(diffs, p.DiffID) {
			diffs = append(diffs, p.DiffID)
		}
		if !slices.Contains(reports, p.ReportID) {
			reports = append(reports, p.ReportID)
		}
	}
	var in struct {
		Schema        string `json:"schema_version"`
		Role, Summary string
		Ticket        string   `json:"ticket_ref"`
		Task          string   `json:"task_ref"`
		Attempt       string   `json:"attempt_ref"`
		Instruction   string   `json:"instruction_revision"`
		Revision      string   `json:"input_revision"`
		Policy        string   `json:"policy_revision"`
		Requirement   string   `json:"requirement_ref"`
		Evidence      []string `json:"evidence_refs"`
		Diffs         []string `json:"diff_refs"`
		Reports       []string `json:"verification_refs"`
	}
	// R6 also checks the two revisions against the locked rows.
	var fields map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Input, &fields) != nil || len(fields) != 13 ||
		in.Schema != "1.0" || in.Role != "reviewer" || in.Summary != c.ReviewSummary || in.Ticket != c.Plan.Ticket ||
		in.Task != t.Task || in.Attempt != t.Attempt || in.Instruction != c.InstructionRevision || in.Revision == "" || in.Policy == "" ||
		in.Requirement != t.Version || in.Evidence == nil || len(in.Evidence) != 0 || !slices.Equal(in.Diffs, diffs) || !slices.Equal(in.Reports, reports) {
		return nil, agent.ErrDenied
	}
	return append(append([]string{t.Version}, diffs...), reports...), nil
}
