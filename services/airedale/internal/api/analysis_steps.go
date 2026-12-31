package api

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"airedale/internal/engineering"
	"airedale/internal/intake"
)

// Hash the immutable proposal only. A later decision must not change its digest.
const analysisDigest = `encode(sha256(convert_to(jsonb_build_array(p.id,p.ticket_id,p.plan_revision,
 p.input_revision,p.source_revision,p.control_version,p.binding_version,p.policy_version,p.scope,
 p.bases,p.evidence,p.risk,p.independent_review)::text,'UTF8')),'hex')`

const analysisHistory = `coalesce((SELECT jsonb_agg(jsonb_build_object(
 'review',jsonb_build_object('action',CASE p.state WHEN 'approved' THEN 'approve'
 WHEN 'rejected' THEN 'reject' ELSE 'request_changes' END,'planId',p.id,'planRevision',p.plan_revision,
 'policyRevision',p.policy_version::text,'reason',p.reason),'reviewerId',p.reviewer_id,
 'inputRevision',p.input_revision,'planDigest',` + analysisDigest + `,
 'decidedAt',p.decided_at,'effective',false) ORDER BY p.decided_at DESC,p.id DESC)
 FROM repair_plans p WHERE p.ticket_id=v.id AND p.decided_at IS NOT NULL),'[]'::jsonb)`

// Keep PM selection, live grants, decisions and evidence in one statement snapshot.
// The outer request has already checked developer access and native visibility.
const analysisSteps = `(SELECT jsonb_agg(jsonb_build_object(
 'stage',e.stage,'state',e.state,'task',k.id,'attempt',x.id,'role',d.role,
 'provider',d.provider_id,'alias',c.alias,'snapshot',e.snapshot,'output',e.output,'proofs',e.proofs,
 'mode',ap.policy->>'mode','maxRisk',ap.policy->'maxRisk','autoScore',ap.policy->'autoScore',
 'planID',p.id,'revision',p.plan_revision,'scope',p.scope,'digest',` + analysisDigest + `,
 'preauthorized',p.state='pending' AND p.risk IN ('R1','R2') AND EXISTS (
 SELECT FROM engineering_steps claimed WHERE claimed.stage='repair' AND claimed.plan_id=p.id
 AND claimed.ticket_id=e.ticket_id AND claimed.pm_task_id=e.pm_task_id
 AND claimed.snapshot->'Preauthorization'=e.snapshot->'Preauthorization'),
 'approved',p.state='approved' AND EXISTS (
 SELECT FROM workspace_members m JOIN member_roles mr ON mr.member_id=m.id AND mr.role='reviewer'
 JOIN organization_members om ON om.id=m.member_id JOIN users u ON u.id=om.user_id
 WHERE m.id=p.reviewer_id AND m.state='active' AND om.state='active' AND u.disabled_at IS NULL
 AND m.updated_at<=p.decided_at AND mr.created_at<=p.decided_at))
 ORDER BY array_position(ARRAY['analysis','plan','repair','diff','qa'],e.stage))
 FROM engineering_steps e
 JOIN tasks pm ON pm.id=e.pm_task_id AND pm.ticket_id=e.ticket_id AND pm.stage='pm' AND NOT pm.write_blocked
 JOIN task_attempts px ON px.task_id=pm.id AND px.id=a.attempt_id AND px.phase='completed'
 JOIN tasks k ON k.id=e.task_id AND k.ticket_id=e.ticket_id AND NOT k.write_blocked
 AND ` + intake.SamePMVisit + `
 JOIN task_attempts x ON x.id=e.attempt_id AND x.task_id=k.id AND x.phase='completed' AND x.holder_ref='engineering-worker'
 JOIN agent_charges c ON c.attempt_id=x.id AND c.analysis_version=ap.revision AND c.state='settled'
 JOIN agent_definitions d ON d.id=c.definition_id AND d.id::text=e.snapshot->>'DefinitionID' AND d.role=k.stage
 JOIN agent_rules ar ON ar.role=d.role AND ar.phase=d.role AND ar.active_version=c.policy_version
 JOIN providers pr ON pr.id=d.provider_id AND pr.row_version=c.provider_revision AND pr.enabled AND pr.dispatch_allowed
 JOIN source_refs s ON s.id=v.source_ref_id AND s.report_id=v.id
 JOIN reports r ON r.id=s.report_id AND NOT r.takeover AND r.deleted_at IS NULL AND r.completed_at IS NULL
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 LEFT JOIN repair_plans p ON p.id=e.plan_id AND p.ticket_id=e.ticket_id
 AND p.id::text=e.snapshot#>>'{Plan,ID}' AND p.plan_revision=e.snapshot#>>'{Plan,Revision}'
 AND (e.stage<>'plan' OR p.evidence->>'independentRef'=e.attempt_id::text)
 AND p.independent_review AND p.evidence->>'independentRef'=e.snapshot#>>'{Plan,Evidence,independentRef}'
 AND p.bases=e.snapshot#>'{Plan,Bases}' AND p.risk=e.snapshot#>>'{Plan,Risk}'
 AND p.id=(SELECT id FROM repair_plans WHERE ticket_id=v.id ORDER BY created_at DESC,id DESC LIMIT 1)
 AND (p.round,p.input_revision,p.source_revision,p.control_version,p.binding_version,p.policy_version)=
 (v.round,v.input_revision,v.source_revision,v.control_version,b.row_version,ap.revision)
 WHERE e.ticket_id=v.id AND e.pm_task_id=a.task_id AND a.decision='technical_analysis'
 AND e.state IN ('passed','failed') AND (e.plan_id IS NULL OR p.id IS NOT NULL)
 AND v.control='active' AND NOT v.write_blocked AND w.auto_triage AND ap.policy->>'enabled'='true'
 AND r.status IN ('open','in_progress','reopened') AND r.revision::text=v.source_revision
 AND pm.target='pm:'||v.control_version||':'||ap.revision
 AND k.target='eng:'||e.stage||':'||pm.id||':'||ap.revision
 AND (pm.round,pm.input_revision,pm.source_revision,pm.control_version,pm.binding_version)=
 (v.round,v.input_revision,v.source_revision,v.control_version,b.row_version)
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)=
 (v.round,v.input_revision,v.source_revision,v.control_version,b.row_version)
 AND (px.source_revision,px.control_version,px.binding_version)=(v.source_revision,v.control_version,b.row_version)
 AND (x.source_revision,x.control_version,x.binding_version)=(v.source_revision,v.control_version,b.row_version)
 AND d.target=c.alias AND EXISTS (SELECT FROM jsonb_array_elements(pr.catalog) model
 WHERE model->>'alias'=c.alias AND model->>'mode'='execution' AND model->>'state'='available'
 AND model->'roles' ? d.role AND model->'capabilities' @> to_jsonb(d.capabilities))
 AND pr.binding_state='active' AND pr.sync_state='ready' AND pr.connection_version=c.provider_version
 AND EXISTS (SELECT FROM jsonb_array_elements(ar.active) candidate
 WHERE candidate->>'definitionId'=d.id::text AND candidate->>'dataLevel'='development'
 AND candidate->'tools' @> '["read"]' AND (e.stage<>'repair' OR candidate->'tools' @> '["modify","test"]')
 AND NOT EXISTS (SELECT FROM jsonb_array_elements(e.snapshot->'Targets') AS targets(item)
 WHERE NOT coalesce(candidate->'repositoryIds' ? (targets.item->>'RepositoryID'),false)))
 AND d.capabilities @> ARRAY['text','structured','read']
 AND (e.stage<>'repair' OR d.capabilities @> ARRAY['modify','test'])
 AND EXISTS (SELECT FROM jsonb_array_elements(ap.policy->'routes') route
 WHERE route->>'role'=d.role AND route->>'definitionId'=d.id::text AND route->>'enabled'='true')
 AND NOT EXISTS (SELECT FROM jsonb_array_elements(e.snapshot->'Pins') pin
 WHERE NOT EXISTS (SELECT FROM repositories repo WHERE repo.id::text=pin->>'RepositoryID'
 AND repo.row_version::text=pin->>'RuleVersion')))`

var grantDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type analysisGrant struct {
	Digest     string
	ExpiresAt  time.Time
	Confidence int
}

type analysisStep struct {
	Stage, State, Task, Attempt, Role string
	Provider, Alias                   string
	Mode                              string
	MaxRisk, AutoScore                int
	PlanID, Revision, Scope, Digest   string
	Approved, Preauthorized           bool
	Snapshot                          struct {
		Preauthorization *analysisGrant
		Input            engineering.Input
		RiskFloor        int
		DefinitionID     string
		Targets          []struct {
			RepositoryID, BaseCommit string
			AllowedPaths             []string
			DeployOrder              int
		}
		Pins []struct {
			RepositoryID string
			RuleVersion  int64
			Base         struct{ Revision string }
		}
	}
	Output json.RawMessage
	Proofs []struct {
		RepositoryID string   `json:"repositoryId"`
		AttemptID    string   `json:"attemptId"`
		Status       string   `json:"status"`
		DiffID       string   `json:"diffId,omitempty"`
		ReportID     string   `json:"reportId,omitempty"`
		DiffDigest   string   `json:"diffDigest,omitempty"`
		ReportDigest string   `json:"reportDigest,omitempty"`
		ChangedPaths []string `json:"changedPaths,omitempty"`
		PassedChecks []string `json:"passedChecks,omitempty"`
		Reclaimed    bool     `json:"reclaimed"`
	}
}

func (s analysisStep) targets(repos []string) []object {
	var targets []object
	pins := s.Snapshot.Pins
	if len(s.Snapshot.Targets) != len(repos) {
		return nil
	}
	for i, t := range s.Snapshot.Targets {
		if t.DeployOrder != i+1 || t.BaseCommit == "" || t.RepositoryID != repos[i] || len(t.AllowedPaths) == 0 || len(pins) < len(t.AllowedPaths) {
			return nil
		}
		version := pins[0].RuleVersion
		for range t.AllowedPaths {
			p := pins[0]
			if version < 1 || p.RepositoryID != t.RepositoryID || p.RuleVersion != version || p.Base.Revision != t.BaseCommit {
				return nil
			}
			pins = pins[1:]
		}
		targets = append(targets, object{"repositoryId": t.RepositoryID, "baseCommit": t.BaseCommit, "allowedPaths": t.AllowedPaths, "deployOrder": t.DeployOrder, "ruleVersion": version})
	}
	if len(pins) != 0 {
		return nil
	}
	return targets
}

func (s analysisStep) result(view object) (engineering.Result, object, bool) {
	i := s.Snapshot.Input
	if i.Role != s.Role || i.TaskRef != s.Task || i.AttemptRef != s.Attempt || i.TicketRef != view["ticketId"] ||
		i.InputRevision != view["inputRevision"] || i.PolicyRevision != view["policyRevision"] || (i.Stage != "" && i.Stage != s.Stage) {
		return engineering.Result{}, nil, false
	}
	i.Stage, i.Mode, i.AutoScore, i.MaxRisk, i.RiskFloor = s.Stage, s.Mode, s.AutoScore, s.MaxRisk, s.Snapshot.RiskFloor
	item := object{"stage": s.Stage, "state": s.State, "taskId": s.Task, "attemptId": s.Attempt}
	if s.Stage == "repair" && s.State == "passed" && len(s.Proofs) != len(s.Snapshot.Targets) {
		return engineering.Result{}, nil, false
	}
	if len(s.Proofs) > 0 {
		if s.Stage != "repair" || len(s.Proofs) > len(s.Snapshot.Targets) {
			return engineering.Result{}, nil, false
		}
		for j, p := range s.Proofs {
			target := s.Snapshot.Targets[j]
			for _, file := range p.ChangedPaths {
				if !slices.Contains(target.AllowedPaths, file) {
					return engineering.Result{}, nil, false
				}
			}
			if s.State == "passed" && (p.Status != "passed" || !p.Reclaimed || p.DiffID == "" || p.ReportID == "" ||
				p.DiffID == p.ReportID || p.DiffDigest == "" || p.ReportDigest == "" || len(p.ChangedPaths) == 0 ||
				!slices.Equal(p.PassedChecks, []string{"unit", "regression"})) {
				return engineering.Result{}, nil, false
			}
			if p.RepositoryID != s.Snapshot.Targets[j].RepositoryID || p.AttemptID != s.Attempt || p.Status == "" {
				return engineering.Result{}, nil, false
			}
		}
		item["proofs"] = s.Proofs
	}
	if string(s.Output) == "null" || len(s.Output) == 0 {
		return engineering.Result{}, item, s.State == "failed"
	}
	r, err := engineering.Validate(i, s.Output)
	if err != nil || !r.Pass && s.State == "passed" {
		return engineering.Result{}, nil, false
	}
	var raw object
	check(json.Unmarshal(s.Output, &raw))
	item["summary"], item["evidenceRefs"] = r.Summary, raw["evidence_refs"]
	if r.RootCause != "" {
		item["rootCause"] = r.RootCause
	}
	if len(r.DiffRefs) > 0 {
		item["diffRefs"] = r.DiffRefs
	}
	switch s.Role {
	case "reviewer":
		item["verdict"], item["findings"] = r.Decision, r.Gaps
	case "qa":
		item["outcome"], item["coverage"], item["gaps"] = r.Decision, raw["coverage"], r.Gaps
		if refs := raw["run_refs"]; refs != nil {
			item["runRefs"] = refs
		}
	}
	return r, item, true
}

// Evidence references are scoped to this chain, even when two attempts
// share a ticket, policy and input revision.
func (s analysisStep) follows(prior []analysisStep, rd engineering.Result) bool {
	if len(prior) == 0 {
		return s.Stage == "analysis"
	}
	for _, prev := range prior {
		if (s.Role == "rd") != (prev.Role == "rd") && (s.Snapshot.DefinitionID == prev.Snapshot.DefinitionID ||
			s.Provider == prev.Provider && s.Alias == prev.Alias) {
			return false
		}
	}
	first := prior[0]
	if !reflect.DeepEqual(first.Snapshot.Targets, s.Snapshot.Targets) || !reflect.DeepEqual(first.Snapshot.Pins, s.Snapshot.Pins) {
		return false
	}
	in := s.Snapshot.Input
	switch s.Stage {
	case "plan":
		return in.RequirementRef == in.TicketRef && slices.Equal(in.DiffRefs, []string{first.Attempt}) && (s.State == "failed" || s.Revision == first.Attempt)
	case "repair":
		return in.ApprovalRef == s.PlanID && slices.Equal(in.Repositories, rd.Repositories) && slices.Equal(in.AcceptanceCriteria, rd.AcceptanceCriteria)
	case "diff", "qa":
		var diffs, reports []string
		for _, p := range prior[2].Proofs {
			diffs = append(diffs, p.DiffID)
			reports = append(reports, p.ReportID)
		}
		if s.Stage == "qa" {
			return slices.Equal(in.RunRefs, reports) && slices.Equal(in.AcceptanceCriteria, rd.AcceptanceCriteria)
		}
		return in.RequirementRef == s.PlanID && slices.Equal(in.DiffRefs, diffs) && slices.Equal(in.VerificationRefs, reports)
	}
	return false
}

// Consume only a contiguous chain. Missing or revoked steps cannot be skipped
// to recover a downstream success from another attempt or superseded plan.
func projectAnalysis(view object, steps []analysisStep) {
	var rd engineering.Result
	var targets []object
	var planID string
	var grant *analysisGrant
	var items []object
	capabilities := []string{"pm"}
	for n, s := range steps {
		if n >= 5 || s.Stage != [...]string{"analysis", "plan", "repair", "diff", "qa"}[n] ||
			s.Role != [...]string{"rd", "reviewer", "rd", "reviewer", "qa"}[n] {
			break
		}
		if n >= 2 {
			if planID == "" || s.PlanID != planID || s.Approved != (grant == nil) || s.Preauthorized != (grant != nil) ||
				!reflect.DeepEqual(grant, s.Snapshot.Preauthorization) {
				break
			}
		}
		if !s.follows(steps[:n], rd) {
			break
		}
		result, item, ok := s.result(view)
		if !ok || s.Stage == "repair" && s.State == "passed" && (result.Risk != rd.Risk || grant != nil && result.Decision != "repair_candidate" ||
			!slices.Equal(result.ProposedChanges, rd.ProposedChanges) || !slices.Equal(result.VerificationPlan, rd.VerificationPlan)) {
			break
		}
		if n == 0 && result.Summary != "" {
			rd = result
			targets = s.targets(rd.Repositories)
			if len(targets) == 0 {
				break
			}
			decision := rd.Decision
			if rd.Pass {
				decision = "proposal"
			}
			view["rd"] = object{"summary": rd.Summary, "assessment": rd.Assessment, "total": rd.Confidence, "risk": rd.Risk,
				"repositories": rd.Repositories, "proposedChanges": rd.ProposedChanges, "verificationPlan": rd.VerificationPlan,
				"acceptanceCriteria": append([]string{}, rd.AcceptanceCriteria...), "gaps": rd.Gaps, "decision": decision, "independentReview": rd.IndependentReview}
		}
		if n == 1 && s.State == "passed" {
			if s.PlanID == "" || !rd.Pass {
				break
			}
			if s.Approved {
				planID = s.PlanID
			} else if s.Preauthorized && s.Mode == "autonomous_repair" && rd.Decision == "repair_candidate" && len(targets) == 1 {
				// A historical dispatch basis never proves the grant is still live.
				g := s.Snapshot.Preauthorization
				if g != nil && g.Confidence == rd.Confidence && grantDigest.MatchString(g.Digest) && !g.ExpiresAt.IsZero() {
					planID, grant = s.PlanID, g
				}
			}
			view["plan"] = object{"planId": s.PlanID, "planRevision": s.Revision, "scope": s.Scope, "digest": s.Digest, "targets": targets,
				"strategy": strings.Join(rd.ProposedChanges, "\n"), "verification": strings.Join(rd.VerificationPlan, "\n"), "acceptance": strings.Join(rd.AcceptanceCriteria, "\n")}
			if grant != nil {
				view["plan"].(object)["preauthorization"] = object{"digest": grant.Digest, "expiresAt": grant.ExpiresAt, "confidence": grant.Confidence}
			}
			view["rd"].(object)["decision"] = rd.Decision
			view["rd"].(object)["independentReview"] = true
			if s.Approved {
				for _, entry := range view["history"].([]any) {
					h := entry.(object)
					if h["review"].(object)["planId"] == planID {
						h["effective"] = true
					}
				}
			}
		}
		items = append(items, item)
		if n == 0 || n == 1 || n == 4 {
			capabilities = append(capabilities, s.Role)
		}
		if s.State != "passed" {
			break
		}
	}
	if len(items) > 0 {
		view["engineeringSteps"], view["capabilities"] = items, capabilities
	}
}
