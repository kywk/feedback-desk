// Package review verifies completed R6 tasks against T20's sealed repair.
package review

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

var _ repair.Reviewer = Reviewer{}

// Policy is resolved by the trusted worker from live grants and canonical
// principals, never from model output. SkipReason is empty unless explicitly
// authorized for this exact R1 repair.
type Policy struct {
	Checks           []string
	Author, Reviewer string
	SkipReason       string
}

type Reviewer struct {
	Store    repair.Store
	Key      repair.Key
	Evidence repair.Evidence
	Job      queue.Job
	// Preload immutable object bytes outside the transaction.
	Objects map[string][]byte
	// Recheck identity, access, isolation and policy inside tx. A nil reviewer
	// denotes an explicit request to skip, never a failed review.
	Authorize func(context.Context, pgx.Tx, platform.Scope, repair.Passed, agent.Task, *agent.Task) (Policy, error)
}

// Verify authenticates one member, including negative results. Delivery owns
// the group decision, audit events and the final pass gate.
func (v Reviewer) Verify(ctx context.Context, tx pgx.Tx, s platform.Scope, x repair.Execution, o repair.Output, r repair.Review) error {
	return v.decide(ctx, tx, s, x, o, &r)
}

// Skip checks an explicit R1 waiver inside Delivery.Authorize. Delivery records it.
func (v Reviewer) Skip(ctx context.Context, tx pgx.Tx, s platform.Scope, x repair.Execution, o repair.Output) error {
	return v.decide(ctx, tx, s, x, o, nil)
}

func (v Reviewer) decide(ctx context.Context, tx pgx.Tx, s platform.Scope, x repair.Execution, o repair.Output, r *repair.Review) error {
	q := v.Store.Queue
	if tx == nil || v.Authorize == nil || !s.OrganizationID.Valid || !s.WorkspaceID.Valid || !s.UserID.Valid ||
		s.OrganizationID.String() != q.Org || s.WorkspaceID.String() != q.Workspace || s.UserID.String() != q.User {
		return repair.ErrStopped
	}
	group, err := v.Store.CheckReview(ctx, tx, v.Key, v.Evidence, v.Job)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(group, func(p repair.Passed) bool { return p.RepairID == x.RepairID })
	if i < 0 || !reflect.DeepEqual(group[i].Execution, x) || !reflect.DeepEqual(group[i].Output, o) {
		return repair.ErrStopped
	}
	p := group[i]
	rd, err := receipt(ctx, tx, p, x.TaskID, "rd", "repair")
	if err != nil {
		return err
	}
	var ai *agent.Task
	if r != nil {
		t, err := receipt(ctx, tx, p, r.TaskID, "reviewer", "review")
		if err != nil {
			return err
		}
		ai = &t
	} else {
		var dispatched bool
		if err := tx.QueryRow(ctx, "select exists(select from agent_tasks where work_id=$1)", v.Job.ID).Scan(&dispatched); err != nil {
			return err
		}
		if dispatched {
			return repair.ErrStopped
		}
	}
	policy, err := v.Authorize(ctx, tx, s, p, rd, ai)
	if err != nil {
		return err
	}
	if !v.matchesEvidence(group, p, policy, rd, ai, r) {
		return repair.ErrStopped
	}
	return nil
}

func hash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

var checkID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func (v Reviewer) matchesEvidence(group []repair.Passed, p repair.Passed, policy Policy, rd agent.Task, ai *agent.Task, r *repair.Review) bool {
	a, o := p.Request, p.Output
	diff, report := v.Objects[p.DiffID], v.Objects[p.ReportID]
	// T20 CheckReview locks the current human approval for every target.
	if !slices.Contains([]string{"R1", "R2", "R3"}, p.Risk) || p.ApprovalID == "" ||
		a.Version != "1" || o.Version != a.Version || a.Network != "none" || o.ElapsedMS < 0 ||
		a.AttemptID == "" || a.AttemptID != o.AttemptID || a.BaseCommit != p.Target.BaseCommit || o.BaseCommit != a.BaseCommit ||
		o.Status != "passed" || !o.Reclaimed || len(o.ChangedPaths) == 0 || !slices.Equal(a.AllowedPaths, p.Target.AllowedPaths) ||
		p.DiffID == "" || p.ReportID == "" || p.DiffID == p.ReportID ||
		len(diff) == 0 || len(report) == 0 || hash(diff) != o.DiffDigest || hash(report) != o.ReportDigest ||
		len(policy.Checks) == 0 || !slices.Equal(policy.Checks, a.Checks) || !slices.Equal(a.Checks, o.PassedChecks) {
		return false
	}
	for i, c := range a.Checks {
		if !checkID.MatchString(c) || slices.Contains(a.Checks[:i], c) {
			return false
		}
	}
	for i, path := range o.ChangedPaths {
		if !slices.Contains(a.AllowedPaths, path) || slices.Contains(o.ChangedPaths[:i], path) {
			return false
		}
	}
	var author payload
	if !bound(rd, p, p.TaskID, "rd", "repair", &author) || rd.Key != "repair:"+p.RepairID || author.Stage != "repair" || author.Approval != p.ApprovalID || !slices.Equal(author.Repositories, []string{p.Target.RepositoryID}) {
		return false
	}
	if r == nil {
		return ai == nil && p.Risk == "R1" && strings.TrimSpace(policy.SkipReason) != ""
	}
	if ai == nil || r.RepairID != p.RepairID || r.AttemptID != o.AttemptID || r.DiffDigest != o.DiffDigest || r.ReportDigest != o.ReportDigest ||
		!independent(policy, rd, *ai) || ai.Work != v.Job.ID || ai.WorkLease != v.Job.Token || ai.Lease != v.Job.Token || len(ai.Route.Tools)+len(ai.Route.Commands)+len(ai.Route.Knowledge) > 0 {
		return false
	}
	var in, out payload
	if json.Unmarshal(ai.Result, &out) != nil {
		return false
	}
	diffs, reports := repair.ReviewRefs(group)
	for _, ref := range out.Evidence {
		if ref != p.VersionID && !slices.Contains(diffs, ref) && !slices.Contains(reports, ref) {
			return false
		}
	}
	return bound(*ai, p, r.TaskID, "reviewer", "review", &in) && in.Requirement == p.VersionID &&
		len(in.Evidence) == 0 && slices.Equal(in.Diff, diffs) && slices.Equal(in.Reports, reports) &&
		out.Role == "reviewer" && out.Task == ai.Task && out.Attempt == ai.Attempt &&
		slices.Equal(out.Diff, in.Diff) && out.Verdict == r.Verdict && slices.Contains([]string{"pass", "changes_requested", "blocked"}, r.Verdict) &&
		r.Findings != nil && out.Findings != nil && slices.Equal(out.Findings, r.Findings)
}

type payload struct {
	Role, Stage, Verdict   string
	Repositories, Findings []string
	Ticket                 string   `json:"ticket_ref"`
	Task                   string   `json:"task_ref"`
	Attempt                string   `json:"attempt_ref"`
	Approval               string   `json:"approval_ref"`
	Requirement            string   `json:"requirement_ref"`
	Diff                   []string `json:"diff_refs"`
	Reports                []string `json:"verification_refs"`
	Evidence               []string `json:"evidence_refs"`
}

func bound(t agent.Task, p repair.Passed, id, role, phase string, in *payload) bool {
	return id != "" && t.Task == id && t.State == "completed" && t.Phase == phase && t.Version == p.VersionID && t.Policy == p.PolicyID && t.WriterEpoch == p.WriterEpoch &&
		t.Attempt != "" && t.ReceiptID != "" && strings.TrimSpace(t.Proof) != "" && strings.TrimSpace(t.Context) != "" && strings.TrimSpace(t.External) != "" && t.Route.Definition != "" &&
		json.Unmarshal(t.Input, in) == nil && in.Role == role && in.Ticket == p.TicketID && in.Task == id && in.Attempt == t.Attempt
}

func independent(p Policy, a, b agent.Task) bool {
	author, reviewer := strings.TrimSpace(p.Author), strings.TrimSpace(p.Reviewer)
	return author != "" && reviewer != "" && author != reviewer && a.Task != b.Task && a.Work != b.Work && a.Attempt != b.Attempt &&
		a.ReceiptID != b.ReceiptID && a.Route.Definition != b.Route.Definition && (a.Route.Instance == "" || a.Route.Instance != b.Route.Instance) &&
		a.Context != b.Context && a.External != b.External
}
