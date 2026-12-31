// Package delivery publishes reviewed repairs, stopping at a merge request.
package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"

	"airedale/internal/automation"
	"airedale/internal/engineering"
	"airedale/internal/git"
	"airedale/internal/intake"
	"airedale/internal/repairobjects"
	"airedale/internal/repository"
	"airedale/internal/review"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

var ErrBlocked = errors.New("repair delivery blocked")

type snapshot struct {
	Input            engineering.Input
	Targets          []repairobjects.Target
	Pins             []repository.Pin
	Plan             review.Plan
	Preauthorization json.RawMessage
}
type proof struct {
	RepositoryID, AttemptID, Status, DiffID, ReportID, DiffDigest, ReportDigest string
	ChangedPaths, PassedChecks                                                  []string
	Reclaimed                                                                   bool
}
type step struct {
	Stage, Role, Task, Attempt string
	Snapshot                   snapshot
	Output                     json.RawMessage
	Proofs                     []proof
	Candidate                  routing.Candidate
}
type batch struct {
	scope                repairobjects.Scope
	pm, binding, summary string
	inputs               []git.Input
}

var stages = []string{"analysis", "plan", "repair", "diff", "qa"}

// Serialize with takeover and stop in report, ticket, plan order. The plan
// lock also covers a stop requested before the first repository exists.
func authorize(ctx context.Context, tx pgx.Tx, plan string) (batch, error) {
	var b batch
	s := &b.scope
	err := tx.QueryRow(ctx, `SELECT organization_id,workspace_id,ticket_id,input_revision FROM repair_plans WHERE id=$1`, plan).Scan(&s.OrganizationID, &s.WorkspaceID, &s.TicketID, &s.InputRevision)
	if err != nil {
		return b, err
	}
	for _, q := range []string{"SELECT id FROM reports WHERE id=$1 FOR UPDATE", "SELECT id FROM tickets WHERE id=$1 FOR UPDATE"} {
		if err = tx.QueryRow(ctx, q, s.TicketID).Scan(nil); err != nil {
			return b, err
		}
	}
	if err = tx.QueryRow(ctx, "SELECT id FROM repair_plans WHERE id=$1 FOR UPDATE", plan).Scan(nil); err != nil {
		return b, err
	}
	err = tx.QueryRow(ctx, `SELECT k.id,b.id,m.result#>>'{pm,summary}'
 FROM tickets t JOIN source_refs sr ON sr.id=t.source_ref_id AND sr.report_id=t.id
 JOIN reports r ON r.id=t.id AND r.status IN ('open','in_progress','reopened')
 JOIN source_bindings b ON b.id=sr.binding_id AND b.enabled AND b.kind='native'
 JOIN workspaces w ON w.id=t.workspace_id AND w.state='active' AND w.auto_triage
 JOIN organizations o ON o.id=t.organization_id AND o.state='active'
 JOIN analysis_policies p ON p.workspace_id=w.id
 JOIN engineering_steps q ON q.ticket_id=t.id AND q.stage='qa' AND q.plan_id=$1
 JOIN tasks k ON k.id=q.pm_task_id AND k.ticket_id=t.id AND NOT k.write_blocked
 JOIN pm_results m ON m.task_id=k.id AND m.decision='technical_analysis'
 JOIN task_attempts a ON a.id=m.attempt_id AND a.task_id=k.id AND a.phase='completed'
 WHERE t.id=$2 AND t.control='active' AND NOT t.write_blocked AND NOT r.takeover
 AND r.completed_at IS NULL AND r.deleted_at IS NULL AND t.source_revision=r.revision::text
 AND NOT EXISTS(SELECT FROM source_bindings other WHERE other.kind='native' AND other.id<>b.id)
 AND $1=(SELECT id FROM repair_plans WHERE ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1)
 AND k.stage='pm' AND k.target='pm:'||t.control_version||':'||p.revision AND `+intake.CurrentTask+`
 AND (k.round,k.source_revision,k.input_revision,k.control_version,k.binding_version)=
 (t.round,t.source_revision,t.input_revision,t.control_version,b.row_version)
 AND p.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'
 AND NOT EXISTS (SELECT FROM repair_stops WHERE plan_id=$1)
 FOR SHARE OF b,w,o,p,k`, plan, s.TicketID).Scan(&b.pm, &b.binding, &b.summary)
	if err != nil {
		return b, err
	}
	rows, err := tx.Query(ctx, `SELECT e.stage,k.stage,k.id,a.id,e.snapshot,e.output,e.proofs,choice.item
 FROM engineering_steps e JOIN tasks k ON k.id=e.task_id AND k.ticket_id=e.ticket_id
 JOIN task_attempts a ON a.id=e.attempt_id AND a.task_id=k.id AND a.phase='completed' AND a.holder_ref='engineering-worker'
 JOIN agent_charges c ON c.attempt_id=a.id AND c.state='settled'
 JOIN agent_definitions d ON d.id=c.definition_id AND d.role=k.stage
 JOIN providers v ON v.id=d.provider_id AND v.row_version=c.provider_revision AND v.connection_version=c.provider_version
 JOIN agent_rules g ON g.role=d.role AND g.phase=d.role AND g.active_version=c.policy_version
 JOIN analysis_policies p ON p.workspace_id=e.workspace_id AND p.revision=c.analysis_version
 JOIN tasks pm ON pm.id=e.pm_task_id
 CROSS JOIN LATERAL jsonb_array_elements(g.active) choice(item)
 WHERE e.pm_task_id=$1 AND e.ticket_id=$2 AND e.state='passed' AND NOT k.write_blocked
 AND `+intake.SamePMVisit+`
 AND (e.stage='analysis' OR e.plan_id=$3)
 AND (k.round,k.source_revision,k.input_revision,k.control_version,k.binding_version)=
 (pm.round,pm.source_revision,pm.input_revision,pm.control_version,pm.binding_version)
 AND k.target='eng:'||e.stage||':'||pm.id||':'||p.revision
 AND c.alias=d.target AND NOT EXISTS (
 SELECT FROM agent_choices ch WHERE ch.ticket_id=k.ticket_id AND ch.role=k.stage AND ch.phase=k.stage
 AND (ch.input_revision,ch.control_version,ch.source_revision)=(k.input_revision,k.control_version,k.source_revision)
 AND (ch.definition_id,ch.policy_version)<>(c.definition_id,c.policy_version))
 AND e.snapshot->>'DefinitionID'=d.id::text AND choice.item->>'definitionId'=d.id::text
 AND EXISTS(SELECT FROM jsonb_array_elements(p.policy->'routes') route WHERE route->>'role'=d.role
 AND route->>'definitionId'=d.id::text AND (route->>'enabled')::boolean)
 ORDER BY array_position($4::text[],e.stage) FOR SHARE OF k,d,g,v`, b.pm, s.TicketID, plan, stages)
	if err != nil {
		return b, err
	}
	h, err := pgx.CollectRows(rows, pgx.RowToStructByPos[step])
	if err != nil {
		return b, err
	}
	if len(h) != len(stages) {
		return b, ErrBlocked
	}
	targets := h[2].Snapshot.Targets
	if err = b.validate(h, plan, targets); err != nil {
		return b, err
	}
	type identity struct{ provider, alias string }
	actors := map[identity]bool{}
	for _, e := range h {
		route, err := e.Candidate.Resolve(ctx, tx, e.Role)
		if err != nil {
			return b, err
		}
		key := identity{route.Connection.ProviderID, route.Alias}
		if rd, ok := actors[key]; ok && rd != (e.Role == "rd") {
			return b, ErrBlocked
		}
		actors[key] = e.Role == "rd"
		for _, t := range targets {
			if !slices.Contains(route.RepositoryIDs, t.RepositoryID) {
				return b, ErrBlocked
			}
		}
	}
	repair := h[2].Snapshot
	floor, err := b.repositories(ctx, tx, h[2])
	if err != nil {
		return b, err
	}
	if len(repair.Preauthorization) > 0 {
		err = automation.RevalidateAutonomousRepair(ctx, tx, *s, b.pm, repair.Plan, repair.Pins, floor)
	} else {
		// Lock the human principal while checking the recorded approval.
		err = tx.QueryRow(ctx, `SELECT w.id FROM repair_plans p JOIN workspace_members w ON w.id=p.reviewer_id
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE p.id=$1 FOR SHARE OF w,o,u`, plan).Scan(nil)
		if err != nil {
			return b, err
		}
		ok, e := review.Approved(ctx, tx, repair.Plan)
		if e != nil {
			return b, e
		}
		if !ok {
			return b, ErrBlocked
		}
		current, e := repairobjects.Targets(ctx, *s)
		if e != nil || !reflect.DeepEqual(current, targets) {
			return b, ErrBlocked
		}
	}
	return b, err
}

// Agent routing only grants modify/test. Commit and MR are Worker actions
// independently gated by the live repository rules and connection grant.
func (b *batch) repositories(ctx context.Context, tx pgx.Tx, repair step) (int, error) {
	s := repair.Snapshot
	if !slices.Contains(repair.Candidate.Tools, "modify") || !slices.Contains(repair.Candidate.Tools, "test") {
		return 0, ErrBlocked
	}
	scope := repository.Scope{
		OrganizationID: b.scope.OrganizationID, WorkspaceID: b.scope.WorkspaceID, BindingID: b.binding,
		PolicyRevision: s.Plan.PolicyVersion, Text: b.summary, RepositoryIDs: repair.Candidate.RepositoryIDs,
		Tools: []string{"read", "modify", "test", "commit", "mr"},
	}
	n, floor := 0, 0
	for i, t := range s.Targets {
		for _, file := range t.AllowedPaths {
			if n >= len(s.Pins) {
				return 0, ErrBlocked
			}
			for _, action := range scope.Tools[1:] {
				_, risk, err := repository.Check(ctx, tx, scope, t.RepositoryID, action, file, repository.Base{Branch: t.Branch, Revision: t.BaseCommit}, &s.Pins[n])
				if err != nil {
					return 0, err
				}
				floor = max(floor, risk)
			}
			n++
		}
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN mode='local' THEN '' ELSE config->>'locator' END FROM repositories WHERE id=$1 AND mode IN ('local','remote')`, t.RepositoryID).Scan(&b.inputs[i].Locator); err != nil {
			return 0, err
		}
	}
	if n != len(s.Pins) || floor > slices.Index([]string{"R0", "R1", "R2", "R3"}, s.Plan.Risk) {
		return 0, ErrBlocked
	}
	return floor, nil
}

func (b *batch) validate(h []step, plan string, targets []repairobjects.Target) error {
	if len(h) != len(stages) || len(targets) == 0 {
		return ErrBlocked
	}
	r := h[2]
	p := r.Snapshot.Plan
	if p.ID != plan || p.TicketID != b.scope.TicketID || p.InputRevision != b.scope.InputRevision || p.Revision != h[0].Attempt || !p.IndependentReview || p.Evidence.IndependentRef != h[1].Attempt ||
		len(p.Bases) != len(targets) || len(r.Proofs) != len(targets) {
		return ErrBlocked
	}
	var results []engineering.Result
	for i, e := range h {
		s := e.Snapshot
		in := s.Input
		if e.Stage != stages[i] || in.Stage != e.Stage || e.Role != []string{"rd", "reviewer", "rd", "reviewer", "qa"}[i] || in.Role != e.Role ||
			in.AttemptRef != e.Attempt || in.TaskRef != e.Task || in.TicketRef != p.TicketID || in.InputRevision != p.InputRevision || in.PolicyRevision != strconv.FormatInt(p.PolicyVersion, 10) ||
			!reflect.DeepEqual(s.Targets, targets) || !slices.Equal(s.Pins, r.Snapshot.Pins) || i > 0 && !reflect.DeepEqual(s.Plan, p) {
			return ErrBlocked
		}
		result, err := engineering.Validate(in, e.Output)
		if err != nil || !result.Pass {
			return ErrBlocked
		}
		results = append(results, result)
	}
	a, fix := results[0], results[2]
	if a.Risk != p.Risk || fix.Risk != p.Risk || !slices.Equal(a.ProposedChanges, fix.ProposedChanges) || !slices.Equal(a.VerificationPlan, fix.VerificationPlan) ||
		!slices.Equal(a.AcceptanceCriteria, fix.AcceptanceCriteria) || !slices.Equal(h[4].Snapshot.Input.AcceptanceCriteria, fix.AcceptanceCriteria) ||
		h[1].Snapshot.Input.RequirementRef != p.TicketID || !slices.Equal(h[1].Snapshot.Input.DiffRefs, []string{h[0].Attempt}) ||
		r.Snapshot.Input.ApprovalRef != plan || h[3].Snapshot.Input.RequirementRef != plan || len(fix.DiffRefs) != len(targets) || !slices.Equal(a.Repositories, fix.Repositories) {
		return ErrBlocked
	}
	var diffs, reports []string
	for i, t := range targets {
		x := r.Proofs[i]
		if len(t.AllowedPaths) == 0 || t.DeployOrder != i+1 || t.RepositoryID != fix.Repositories[i] || p.Bases[i] != (review.Base{RepositoryID: t.RepositoryID, Revision: t.BaseCommit}) ||
			x.RepositoryID != t.RepositoryID || x.AttemptID != r.Attempt || x.Status != "passed" || !x.Reclaimed || len(x.ChangedPaths) == 0 || !slices.Equal(x.PassedChecks, []string{"unit", "regression"}) {
			return ErrBlocked
		}
		for _, file := range x.ChangedPaths {
			if !slices.Contains(t.AllowedPaths, file) {
				return ErrBlocked
			}
		}
		diffs = append(diffs, x.DiffID)
		reports = append(reports, x.ReportID)
		b.inputs = append(b.inputs, git.Input{
			Scope: b.scope, Target: t, PlanID: plan, TaskID: r.Task, AttemptID: r.Attempt,
			PatchID: fix.DiffRefs[i], DiffID: x.DiffID, ReportID: x.ReportID,
			DiffDigest: x.DiffDigest, ReportDigest: x.ReportDigest,
			ChangedPaths: x.ChangedPaths, PassedChecks: x.PassedChecks,
		})
	}
	if !slices.Equal(h[3].Snapshot.Input.DiffRefs, diffs) || !slices.Equal(h[3].Snapshot.Input.VerificationRefs, reports) || !slices.Equal(h[4].Snapshot.Input.RunRefs, reports) {
		return ErrBlocked
	}
	return nil
}
