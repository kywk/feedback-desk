// Package routing resolves live agent policy within the caller's tenant transaction.
package routing

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"airedale/internal/gateway"
	"airedale/internal/intake"
	"airedale/internal/provider"
	"github.com/jackc/pgx/v5"
)

var ErrUnavailable = errors.New("no authorized agent route")

type Candidate struct {
	DefinitionID  string   `json:"definitionId"`
	Priority      int64    `json:"priority"`
	TicketTypes   []string `json:"ticketTypes"`
	RepositoryIDs []string `json:"repositoryIds"`
	Capabilities  []string `json:"capabilities"`
	DataLevel     string   `json:"dataLevel"`
	Tools         []string `json:"tools"`
	Fallback      bool     `json:"fallback"`
	TokenLimit    int64    `json:"tokenLimit"`
	CostLimit     int64    `json:"costLimit"`
	Currency      string   `json:"currency"`
}

type Selection struct {
	Connection                        gateway.Connection
	Role, DataLevel                   string
	RepositoryIDs, Tools              []string
	AnalysisVersion                   int64
	DefinitionID, Alias, Name, Mode   string
	MaxTokens, MaxCost, PolicyVersion int64
}

// Tool grants are narrower than the catalog. Only the repair stage may
// receive write/test access, even when analysis uses the same RD definition.
func (c Candidate) permits(role string, caps []string, mode string) bool {
	if role == "pm" {
		return c.DataLevel == "basic" && len(c.Tools) == 0 && len(c.RepositoryIDs) == 0
	}
	if (role != "rd" && role != "reviewer" && role != "qa") || c.DataLevel != "development" || mode != "execution" ||
		len(c.RepositoryIDs) == 0 || !slices.Contains(c.Tools, "read") || !slices.Contains(caps, "structured") {
		return false
	}
	for _, tool := range c.Tools {
		if !slices.Contains(caps, tool) || (tool != "read" && !(role == "rd" && (tool == "modify" || tool == "test"))) {
			return false
		}
	}
	return true
}

func (c Candidate) Resolve(ctx context.Context, tx pgx.Tx, role string) (Selection, error) {
	if c.TokenLimit <= 0 || c.CostLimit <= 0 {
		return Selection{}, ErrUnavailable
	}
	p, err := provider.Resolve(ctx, tx, c.DefinitionID)
	if err != nil || p.Role != role || (p.Target.Mode != "execution" && p.Target.Mode != "consultation") || !p.Connection.Approved || !c.permits(role, p.Capabilities, p.Target.Mode) {
		return Selection{}, ErrUnavailable
	}
	for _, capability := range c.Capabilities {
		if !slices.Contains(p.Capabilities, capability) {
			return Selection{}, ErrUnavailable
		}
	}
	return Selection{
		Connection: p.Connection, Role: role, DataLevel: c.DataLevel, RepositoryIDs: c.RepositoryIDs, Tools: c.Tools,
		DefinitionID: c.DefinitionID, Alias: p.Target.Alias, Name: p.Target.Name, Mode: p.Target.Mode,
		MaxTokens: c.TokenLimit, MaxCost: c.CostLimit,
	}, nil
}

type route struct {
	Role, DefinitionID string
	Enabled            bool
}
type policy struct {
	role, stage                string
	conflicts                  []identity
	revision, analysis, budget int64
	candidates                 []Candidate
	routes                     []route
	issue, manual, currency    string
	tokens, cost, parallel     int64
}

func (p policy) allowed(id string) bool {
	for _, r := range p.routes {
		if r.Role == p.role && r.Enabled && r.DefinitionID == id {
			return true
		}
	}
	return false
}

func load(ctx context.Context, tx pgx.Tx, ticket, attempt, role string) (policy, error) {
	p := policy{role: role}
	if attempt != "" {
		if issue, ok := ctx.Value(externalTypeKey{}).(string); ok {
			return loadExternalPM(ctx, tx, ticket, attempt, issue)
		}
		err := tx.QueryRow(ctx, `SELECT k.stage,split_part(k.target,':',2) FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 JOIN tickets t ON t.id=k.ticket_id JOIN reports r ON r.id=t.id
 WHERE a.id=$1 AND k.ticket_id=$2 FOR SHARE OF r,t,k,a`, attempt, ticket).Scan(&p.role, &p.stage)
		if err != nil {
			return p, unavailable(err)
		}
		if !validStage(p.role, p.stage) {
			return p, ErrUnavailable
		}
	}
	var tokenBudget, costBudget int64
	err := tx.QueryRow(ctx, `SELECT ar.active_version,ar.active,ap.revision,ap.policy->'routes',
 (ap.policy->>'maxParallel')::bigint,(ap.policy->>'tokenBudget')::bigint,
 least((ap.policy->>'costLimit')::numeric*100000000,9223372036854775807)::bigint,
 coalesce(r.issue_type,''),coalesce(ch.definition_id::text,'')
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id AND r.id=t.id AND r.deleted_at IS NULL AND NOT r.takeover
 JOIN source_bindings sb ON sb.id=s.binding_id AND sb.enabled AND sb.kind='native'
 JOIN workspaces w ON w.id=t.workspace_id AND w.state='active' AND w.auto_triage
 JOIN organizations o ON o.id=t.organization_id AND o.state='active'
 JOIN agent_rules ar ON ar.role=$3 AND ar.phase=ar.role AND ar.active_version>0
 JOIN analysis_policies ap ON (ap.policy->>'enabled')::boolean
 LEFT JOIN agent_choices ch ON ch.ticket_id=t.id AND ch.role=ar.role AND ch.phase=ar.phase
 AND (ch.input_revision,ch.control_version,ch.source_revision)=(t.input_revision,t.control_version,t.source_revision)
 WHERE NOT EXISTS(SELECT FROM source_bindings other WHERE other.kind='native' AND other.id<>sb.id)
 AND t.id=$1 AND t.control='active' AND NOT t.write_blocked AND t.source_revision=r.revision::text
 AND r.status IN ('open','in_progress','reopened')
 AND ($2='' OR EXISTS(SELECT FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 WHERE k.ticket_id=t.id AND k.stage=ar.role AND `+intake.CurrentTask+` AND NOT k.write_blocked AND a.id=nullif($2,'')::uuid
 AND ((ar.role='pm' AND k.target='pm:'||t.control_version||':'||ap.revision AND a.holder_ref='pm-worker')
 OR (ar.role<>'pm' AND a.holder_ref='engineering-worker' AND a.attempt<=(ap.policy->>'maxAttempts')::bigint
 AND EXISTS(SELECT FROM tasks pm WHERE pm.ticket_id=t.id AND pm.stage='pm'
 AND NOT pm.write_blocked AND pm.target='pm:'||t.control_version||':'||ap.revision
 AND `+intake.SamePMVisit+`
 AND (pm.round,pm.input_revision,pm.source_revision,pm.binding_version)=(t.round,t.input_revision,t.source_revision,sb.row_version)
 AND k.target='eng:'||$4||':'||pm.id||':'||ap.revision
 AND (ar.role='rd' OR EXISTS (
 SELECT FROM tasks rd JOIN task_attempts ra ON ra.task_id=rd.id
 JOIN agent_charges rc ON rc.attempt_id=ra.id AND rc.state='settled'
 WHERE rd.ticket_id=t.id AND rd.stage='rd' AND NOT rd.write_blocked
 AND rd.target='eng:'||CASE WHEN $4='plan' THEN 'analysis' ELSE 'repair' END||':'||pm.id||':'||ap.revision)))
 AND ($4<>'repair' OR (ap.policy->>'mode' IN ('controlled_repair','autonomous_repair') AND (ap.policy->>'maxRisk')::int>0))))
 AND a.phase IN ('claimed','running','sent_unknown') AND a.lease_until>clock_timestamp()
 AND (k.round,k.input_revision,k.control_version,k.source_revision,k.binding_version)=
 (t.round,t.input_revision,t.control_version,t.source_revision,sb.row_version)
 AND (a.control_version,a.source_revision,a.binding_version)=(t.control_version,t.source_revision,sb.row_version)
 AND (ch.policy_version IS NULL OR ch.policy_version=ar.active_version))) FOR SHARE OF ar,ap,sb,w,o,t,r`, ticket, attempt, p.role, p.stage).Scan(&p.revision, &p.candidates, &p.analysis, &p.routes, &p.parallel, &tokenBudget, &costBudget, &p.issue, &p.manual)
	if err != nil {
		return p, unavailable(err)
	}
	if err := p.remaining(ctx, tx, ticket, attempt, tokenBudget, costBudget); err != nil {
		return p, err
	}
	if p.role != "pm" {
		// Definitions are role-specific. Compare the underlying target in both
		// directions so a later repair cannot reuse the plan reviewer's identity.
		rows, err := tx.Query(ctx, `SELECT DISTINCT d.provider_id,c.alias FROM agent_charges c
 JOIN agent_definitions d ON d.id=c.definition_id JOIN task_attempts a ON a.id=c.attempt_id
 JOIN tasks k ON k.id=a.task_id JOIN tickets t ON t.id=k.ticket_id
 WHERE t.id=$1 AND (k.round,k.input_revision)=(t.round,t.input_revision) AND c.state<>'released'
 AND (($2='rd' AND k.stage IN ('reviewer','qa')) OR ($2<>'rd' AND k.stage='rd'))`, ticket, p.role)
		if err != nil {
			return p, err
		}
		p.conflicts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[identity])
		if err != nil {
			return p, err
		}
	}
	slices.SortFunc(p.candidates, func(a, b Candidate) int { return cmp.Compare(a.Priority, b.Priority) })
	return p, nil
}

// The budget row serializes reservations. Read totals in a subsequent
// statement so READ COMMITTED sees the previous lock holder's charges.
func (p *policy) remaining(ctx context.Context, tx pgx.Tx, ticket, attempt string, tokenBudget, costBudget int64) error {
	err := tx.QueryRow(ctx, `SELECT b.revision,b.currency,b.max_tokens,b.max_cost FROM agent_budgets b FOR UPDATE`).Scan(&p.budget, &p.currency, &p.tokens, &p.cost)
	if err != nil {
		return unavailable(err)
	}
	var usedTokens, usedCost, ticketTokens, ticketCost, busy int64
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(coalesce(c.tokens,c.token_limit)),0),
 coalesce(sum(coalesce(c.cost,c.cost_limit)),0),
 coalesce(sum(coalesce(c.tokens,c.token_limit)) FILTER(WHERE k.ticket_id=$1),0),
 coalesce(sum(coalesce(c.cost,c.cost_limit)) FILTER(WHERE k.ticket_id=$1),0),
 count(*) FILTER(WHERE c.state='reserved')
 FROM agent_charges c JOIN task_attempts a ON a.id=c.attempt_id JOIN tasks k ON k.id=a.task_id
 WHERE c.state<>'released' AND c.attempt_id::text<>$2`, ticket, attempt).Scan(&usedTokens, &usedCost, &ticketTokens, &ticketCost, &busy)
	if err != nil {
		return err
	}
	p.tokens = min(p.tokens-usedTokens, tokenBudget-ticketTokens)
	p.cost = min(p.cost-usedCost, costBudget-ticketCost)
	if p.tokens <= 0 || p.cost <= 0 || busy >= p.parallel {
		return ErrUnavailable
	}
	return nil
}

func unavailable(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnavailable
	}
	return err
}

// A retry can advance only from the immediately preceding verified
// non-delivery. Revalidate that candidate's fallback grant and keep its caps.
func (p *policy) retry(ctx context.Context, tx pgx.Tx, attempt string) error {
	var previous string
	var tokens, cost int64
	err := tx.QueryRow(ctx, `SELECT coalesce(c.definition_id::text,''),coalesce(c.token_limit,0),coalesce(c.cost_limit,0)
 FROM task_attempts a LEFT JOIN task_attempts prev ON prev.task_id=a.task_id AND prev.attempt=a.attempt-1
 LEFT JOIN agent_charges c ON c.attempt_id=prev.id AND c.state='released' AND c.policy_version=$2
 AND prev.phase='not_sent' AND prev.reconciliation_id IS NOT NULL
 WHERE a.id=$1 AND (a.attempt=1 OR c.attempt_id IS NOT NULL)`, attempt, p.revision).Scan(&previous, &tokens, &cost)
	if err != nil {
		return unavailable(err)
	}
	if previous == "" {
		return nil
	}
	p.tokens = min(p.tokens, tokens)
	p.cost = min(p.cost, cost)
	if p.manual != "" {
		return nil
	}
	for i, c := range p.candidates {
		if c.DefinitionID == previous {
			if c.Fallback {
				p.candidates = p.candidates[i+1:]
			} else {
				p.candidates = p.candidates[i : i+1]
			}
			return nil
		}
	}
	return ErrUnavailable
}

type identity struct{ ProviderID, Alias string }

func validStage(role, stage string) bool {
	switch role {
	case "pm":
		return true // load checks the entire PM target against ticket control
	case "rd":
		return stage == "analysis" || stage == "repair"
	case "reviewer":
		return stage == "plan" || stage == "diff"
	case "qa":
		return stage == "qa"
	}
	return false
}

func (p policy) eligible(s Selection) bool {
	if slices.Contains(p.conflicts, identity{s.Connection.ProviderID, s.Alias}) {
		return false
	}
	if p.stage == "repair" {
		return slices.Contains(s.Tools, "modify") && slices.Contains(s.Tools, "test")
	}
	return true
}

func (p policy) choices(ctx context.Context, tx pgx.Tx, automatic bool) []Selection {
	var out []Selection
	for _, c := range p.candidates {
		if len(c.TicketTypes) > 0 && !slices.Contains(c.TicketTypes, p.issue) || automatic && p.manual != "" && c.DefinitionID != p.manual {
			continue
		}
		if p.allowed(c.DefinitionID) && c.Currency == p.currency {
			if s, err := c.Resolve(ctx, tx, p.role); err == nil && p.eligible(s) && (s.Mode == "execution" || automatic && p.manual == "") {
				s.MaxTokens = min(s.MaxTokens, p.tokens)
				s.MaxCost = min(s.MaxCost, p.cost)
				s.PolicyVersion = p.revision
				s.AnalysisVersion = p.analysis
				if p.role == "rd" && p.stage == "analysis" {
					s.Tools = []string{"read"}
				}
				out = append(out, s)
			}
		}
		if automatic && (len(out) > 0 || !c.Fallback || p.manual != "") {
			break
		}
	}
	return out
}

func Choices(ctx context.Context, tx pgx.Tx, ticket string) ([]Selection, error) {
	return RoleChoices(ctx, tx, ticket, "pm")
}

func RoleChoices(ctx context.Context, tx pgx.Tx, ticket, role string) ([]Selection, error) {
	p, err := load(ctx, tx, ticket, "", role)
	if errors.Is(err, ErrUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return p.choices(ctx, tx, false), nil
}

type externalTypeKey struct{}

// ReserveExternalPM uses the verified tracker type for candidate filtering
// without storing it in the journal or forwarding it to the gateway.
func ReserveExternalPM(ctx context.Context, tx pgx.Tx, ticket, attempt, issueType string) (Selection, error) {
	return Reserve(context.WithValue(ctx, externalTypeKey{}, issueType), tx, ticket, attempt)
}

func loadExternalPM(ctx context.Context, tx pgx.Tx, ticket, attempt, issue string) (policy, error) {
	p := policy{role: "pm", issue: issue}
	var tokenBudget, costBudget int64
	err := tx.QueryRow(ctx, `SELECT ar.active_version,ar.active,ap.revision,ap.policy->'routes',
 (ap.policy->>'maxParallel')::bigint,(ap.policy->>'tokenBudget')::bigint,
 least((ap.policy->>'costLimit')::numeric*100000000,9223372036854775807)::bigint,
 coalesce(ch.definition_id::text,'')
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN source_bindings sb ON sb.id=s.binding_id AND sb.kind=s.kind AND sb.enabled AND sb.deleted_at IS NULL
 JOIN connection_grants gr ON gr.id=sb.grant_id AND gr.revoked_at IS NULL AND gr.connection_id=sb.connection_id
 JOIN connections cn ON cn.id=gr.connection_id AND cn.enabled
 JOIN tasks k ON k.ticket_id=t.id AND k.stage='pm' AND NOT k.write_blocked
 JOIN source_changes ev ON ev.id=k.id AND ev.ticket_id=t.id AND ev.binding_id=sb.id
 AND ev.kind='analysis.requested' AND ev.source_revision=t.source_revision
 JOIN task_attempts a ON a.task_id=k.id AND a.holder_ref='external-pm-worker'
 JOIN workspaces w ON w.id=t.workspace_id AND w.state='active' AND w.auto_triage
 JOIN organizations o ON o.id=t.organization_id AND o.state='active'
 JOIN agent_rules ar ON ar.role=$3 AND ar.phase=ar.role AND ar.active_version>0
 JOIN analysis_policies ap ON (ap.policy->>'enabled')::boolean
 LEFT JOIN agent_choices ch ON ch.ticket_id=t.id AND ch.role=ar.role AND ch.phase=ar.phase
 AND (ch.input_revision,ch.control_version,ch.source_revision)=(t.input_revision,t.control_version,t.source_revision)
 WHERE t.id=$1 AND a.id=$2 AND t.control='active' AND `+intake.CurrentTask+` AND NOT t.write_blocked
 AND s.kind IN ('jira','gitlab') AND NOT s.external_closed AND NOT s.external_deleted
 AND sb.config#>>'{trigger,kind}' IN ('automatic','label','command') AND sb.config @> '{"autoTriage":true}'
 AND k.target='external:'||t.control_version||':'||ap.revision||':'||cn.row_version||':'||gr.row_version
 AND a.attempt<=(ap.policy->>'maxAttempts')::bigint
 AND extract(epoch FROM clock_timestamp()-k.dispatched_at)<(ap.policy->>'minutes')::numeric*60
 AND a.phase IN ('claimed','running','sent_unknown') AND a.lease_until>clock_timestamp()
 AND (k.round,k.input_revision,k.control_version,k.source_revision,k.binding_version)=
 (t.round,t.input_revision,t.control_version,t.source_revision,sb.row_version)
 AND (a.control_version,a.source_revision,a.binding_version)=(t.control_version,t.source_revision,sb.row_version)
 AND (ch.policy_version IS NULL OR ch.policy_version=ar.active_version)
 FOR SHARE OF ar,ap,sb,w,o,t,s,cn,gr,k,a`, ticket, attempt, p.role).Scan(&p.revision, &p.candidates, &p.analysis, &p.routes, &p.parallel, &tokenBudget, &costBudget, &p.manual)
	if err != nil {
		return p, unavailable(err)
	}
	if err := p.remaining(ctx, tx, ticket, attempt, tokenBudget, costBudget); err != nil {
		return p, err
	}

	slices.SortFunc(p.candidates, func(a, b Candidate) int { return cmp.Compare(a.Priority, b.Priority) })
	return p, nil
}
