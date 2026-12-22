package agentadmin

import (
	"collie-contracts/routing"
	"collie/internal/source"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

type Trial struct {
	credential                                                          string
	revision                                                            int64
	Organization, Workspace, Actor, Operation, Sample, Definition, Mode string
	Provider                                                            DiscoveryRequest
}

// TrialRunner must reauthorize the immutable sample before dispatch and may
// only return a task persisted with a trial attempt. No ticket input is accepted.
type TrialRunner interface {
	Start(context.Context, Trial) (string, error)
}

func (s *request) trial(r *http.Request, op string) error {
	var def, sample, role string
	var confirmed bool
	var version int64
	if err := decode(r, object{"definitionId": &def, "sampleId": &sample, "confirmed": &confirmed}); err != nil {
		return err
	}
	if !valid(def) || !confirmed || sample != "synthetic_basic" && sample != "synthetic_deep" {
		return problem(422)
	}
	if err := s.row("select role,version from agent_definitions where id=$1", def).Scan(&role, &version); err != nil {
		return err
	}
	if err := s.matchVersion(version); err != nil {
		return err
	}
	c := Candidate{Definition: def, Level: "basic", Repos: []string{}}
	if sample == "synthetic_deep" {
		c.Level = "deep"
	}
	p, mode, err := s.check(role, c)
	if err != nil {
		return err
	}
	if s.Trials == nil {
		return problem(503)
	}
	if integration, ok := s.Trials.(*Integration); ok {
		if err = integration.permitSample(p, mode); err != nil {
			return err
		}
	}
	var task string
	var runErr error
	err = s.outside(func() {
		task, runErr = s.Trials.Start(s.Context, Trial{credential: s.actor.CredentialID, revision: version, Organization: s.org, Workspace: s.ws, Actor: s.actor.UserID, Operation: op, Sample: sample, Definition: def, Mode: mode, Provider: p.DiscoveryRequest})
	})
	if err != nil {
		return err
	}
	if runErr != nil || !valid(task) {
		return problem(503)
	}
	var ok bool
	if err = s.row("select exists(select from agent_attempts where task_id=$1 and definition_id=$2 and trial and receipt_id=$3)", task, def, op).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return problem(503)
	}
	s.result = object{"mode": mode, "reason": "confirmed_sample", "taskId": task}
	return nil
}

type ticketInput struct {
	Ticket, Instance, Binding, External, Revision, Reporter, Phase, Type, Control, Input string
	Version                                                                              int64
}

func (s *request) ticket() (ticketInput, source.Binding, error) {
	var t ticketInput
	where := "t.id=$1"
	if s.action == "events" {
		where = `exists(select from agent_tasks a join work_items j on j.id=a.work_id join workflow_runs f on f.id=j.run_id where a.id=$1 and f.ticket_id=t.id)`
	}
	err := s.row(`select t.id::text,t.instance_key,t.binding_id::text,t.external_id,v.source_revision,t.reporter_ref,t.phase,coalesce(v.issue_type,''),t.control,v.id::text,t.row_version
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.deleted_at is null and `+where+" for update of t", s.target).Scan(&t.Ticket, &t.Instance, &t.Binding, &t.External, &t.Revision, &t.Reporter, &t.Phase, &t.Type, &t.Control, &t.Input, &t.Version)
	if err != nil {
		return t, source.Binding{}, err
	}
	// Workspace reviewers may read ticket evidence too. Match the ticket
	// binding and verified account, without borrowing a service identity.
	var b source.Binding
	b.ExternalID = t.External
	err = s.row(`select kind,writer_epoch from source_bindings where id=$1 and enabled_at is not null
 and not filters?'_deleted' and 'read'=any(allowed_actions) for share`, t.Binding).Scan(&b.Kind, &b.Epoch)
	if err != nil {
		return t, b, err
	}
	b.Instance = "builtin"
	if b.Kind != "builtin" {
		err = s.row(`select c.id::text,c.endpoint,c.instance_key,g.resource_ref,a.external_user_id
 from source_bindings b join connection_grants g on g.id=b.grant_id join connections c on c.id=g.connection_id
 join external_accounts a on a.instance_key=c.instance_key join workspace_members w on w.id=a.member_id
 join organization_members m on m.id=w.member_id
 where b.id=$1 and c.enabled and c.kind=b.kind and g.revoked_at is null and b.allowed_actions<@g.actions
 and (c.private_workspace_id is null or c.private_workspace_id=b.workspace_id)
 and m.user_id=$2 and m.state='active' and w.state='active' and a.verified_at is not null for share of g,c,a`, t.Binding, s.actor.UserID).Scan(&b.Connection, &b.Endpoint, &b.Instance, &b.Project, &b.Actor)
		if err != nil {
			return t, b, err
		}
	}
	if b.Instance != t.Instance {
		return t, b, problem(404)
	}
	return t, b, nil
}
func (s *request) access() error {
	// Trials have no live ticket. Only the initiating workspace administrator
	// can read the local summaries, and the draft is never an event payload.
	if s.action == "events" {
		var own bool
		err := s.row(`select exists(select from agent_attempts a join operation_receipts r on r.id=a.receipt_id where a.task_id=$1 and a.trial and r.action='agent.trial' and r.actor_ref=$2)`, s.target, s.actor.UserID).Scan(&own)
		if err != nil {
			return err
		}
		if own {
			s.action = "trial"
			defer func() { s.action = "events" }()
			return s.admin()
		}
	}

	t, b, err := s.ticket()
	if err != nil {
		return err
	}
	if b.Kind == "builtin" {
		s.input = t
		return nil
	}
	if s.Reader == nil {
		return problem(403)
	}
	var snap source.Snapshot
	var readErr error
	if err = s.outside(func() { snap, readErr = s.Reader.Read(s.Context, b.Reference) }); err != nil {
		return err
	}
	if readErr != nil || snap.Version != t.Revision || snap.ReporterRef != t.Reporter || snap.TicketID != t.External {
		return problem(404)
	}
	current, live, err := s.ticket()
	if err != nil {
		return err
	}
	if current != t || live.Reference != b.Reference || live.Epoch != b.Epoch {
		return problem(412)
	}
	s.input = t
	return nil
}

type choice struct {
	Definition, Role, Phase, Input string
	Policy, Version                int64
	Provider                       DiscoveryRequest
}

// Keep the role/phase pairs aligned with agent/authority.live.
func selectionRole(phase string) string {
	switch phase {
	case "intake", "triage", "planning":
		return "pm"
	case "analysis", "repair":
		return "rd"
	case "review":
		return "reviewer"
	case "verification":
		return "qa"
	}
	return ""
}

func (s *request) selectionRules(policy int64) (rules, []Candidate, error) {
	t := s.input
	role := selectionRole(t.Phase)
	if t.Control != "active" || role == "" {
		return rules{}, nil, problem(409)
	}
	var safe bool
	err := s.row(`select closed_at is null and status not in ('closed','resolved','cancelled') and not exists(
 select from workflow_runs f join work_items j on j.run_id=f.id join agent_tasks a on a.work_id=j.id
 where f.ticket_id=t.id and (a.state not in ('completed','cancelled','failed') or
 (a.state in ('failed','cancelled') and exists(select from agent_attempts where task_id=a.id))))
 from tickets t where t.id=$1`, t.Ticket).Scan(&safe)
	if err != nil {
		return rules{}, nil, err
	}
	if !safe {
		return rules{}, nil, problem(409)
	}

	a, err := s.collection(role, t.Phase, true)
	if err != nil {
		return a, nil, err
	}
	if policy != 0 && policy != a.active {
		return a, nil, problem(412)
	}
	if a.active == 0 {
		return a, nil, nil
	}
	items, err := s.candidates(a, a.active)
	if err != nil {
		return a, nil, err
	}
	// POST identifies a definition, not a priority. Use the first matching rule only.
	seen := map[string]bool{}
	items = slices.DeleteFunc(items, func(c Candidate) bool {
		if seen[c.Definition] || len(c.Types) > 0 && !slices.Contains(c.Types, t.Type) {
			return true
		}
		seen[c.Definition] = true
		return false
	})
	return a, items, nil
}

func (s *request) checkSelection(role string, c Candidate) (provider, error) {
	p, mode, err := s.check(role, c)
	if err != nil {
		return p, err
	}
	if mode != "execution" {
		return p, problem(422)
	}
	if p.Executor == routing.Claim {
		var paired bool
		if err = s.row("select exists(select from agent_instances where definition_id=$1 and revoked_at is null and credential_hash is not null)", c.Definition).Scan(&paired); err != nil {
			return p, err
		}
		if !paired {
			return p, problem(422)
		}
	}

	return p, nil
}

func (s *request) listTicketAgents() error {
	a, items, err := s.selectionRules(0)
	if err != nil {
		return err
	}
	choices := make([]object, 0, len(items))
	for _, c := range items {
		_, err := s.checkSelection(a.role, c)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, problem(422)) {
			continue
		}
		if err != nil {
			return err
		}
		var name string
		if err = s.row("select name from agent_definitions where id=$1 and role=$2", c.Definition, a.role).Scan(&name); err != nil {
			return err
		}
		choices = append(choices, object{"definitionId": c.Definition, "name": name, "role": a.role, "phase": a.phase, "policyVersion": a.active, "dataLevel": c.Level, "mode": "execution"})
	}
	s.etag = tag(s.input.Version)
	s.result = object{"items": choices}
	return nil
}

func (s *request) selectAgent(r *http.Request) error {
	var v choice
	if err := decode(r, object{"role": &v.Role, "phase": &v.Phase, "definitionId": &v.Definition, "policyVersion": &v.Policy}); err != nil {
		return err
	}
	t := s.input
	if err := s.matchVersion(t.Version); err != nil {
		return err
	}
	if t.Control != "active" || t.Phase != v.Phase {
		return problem(409)
	}
	if v.Role != selectionRole(t.Phase) || !valid(v.Definition) || v.Policy < 1 {
		return problem(422)
	}

	_, items, err := s.selectionRules(v.Policy)
	if err != nil {
		return err
	}
	for _, c := range items {
		if c.Definition != v.Definition {
			continue
		}
		p, err := s.checkSelection(v.Role, c)
		if err != nil {
			return err
		}
		v.Input = t.Input
		// Fence concurrent choices made against the same ticket revision.
		if err = s.row("update tickets set phase=phase where id=$1 returning row_version", t.Ticket).Scan(&v.Version); err != nil {
			return err
		}
		s.etag = tag(v.Version)
		v.Provider = p.DiscoveryRequest
		s.selection = &v
		s.result = object{"mode": "execution", "reason": "manual_selection"}
		return nil
	}
	return problem(422)
}
