// Package routing resolves live PM policy within the caller's tenant transaction.
package routing

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"airedale/internal/gateway"
	"airedale/internal/provider"
	"github.com/jackc/pgx/v5"
)

var ErrUnavailable = errors.New("no authorized PM route")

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
	DefinitionID, Alias, Name, Mode   string
	MaxTokens, MaxCost, PolicyVersion int64
}

// PM receives only approved basic input. No repository or tool context is
// available at this stage, so never drop those constraints to get a match.
func (c Candidate) Resolve(ctx context.Context, tx pgx.Tx, role string) (Selection, error) {
	if c.DataLevel != "basic" || len(c.Tools) != 0 || len(c.RepositoryIDs) != 0 || c.TokenLimit <= 0 || c.CostLimit <= 0 {
		return Selection{}, ErrUnavailable
	}
	p, err := provider.Resolve(ctx, tx, c.DefinitionID)
	if err != nil || p.Role != role || (p.Target.Mode != "execution" && p.Target.Mode != "consultation") || !p.Connection.Approved {
		return Selection{}, ErrUnavailable
	}
	for _, capability := range c.Capabilities {
		if !slices.Contains(p.Capabilities, capability) {
			return Selection{}, ErrUnavailable
		}
	}
	return Selection{Connection: p.Connection, DefinitionID: c.DefinitionID, Alias: p.Target.Alias, Name: p.Target.Name, Mode: p.Target.Mode, MaxTokens: c.TokenLimit, MaxCost: c.CostLimit}, nil
}

type route struct {
	Role, DefinitionID string
	Enabled            bool
}
type policy struct {
	revision, analysis, budget int64
	candidates                 []Candidate
	routes                     []route
	issue, manual, currency    string
	tokens, cost, parallel     int64
}

func (p policy) allowed(id string) bool {
	for _, r := range p.routes {
		if r.Role == "pm" && r.Enabled && r.DefinitionID == id {
			return true
		}
	}
	return false
}

// The budget row serializes reservations. Read totals in a subsequent
// statement so READ COMMITTED sees the previous lock holder's charges.
func load(ctx context.Context, tx pgx.Tx, ticket, attempt string) (policy, error) {
	var p policy
	err := tx.QueryRow(ctx, `SELECT b.revision,b.currency,b.max_tokens,b.max_cost FROM agent_budgets b FOR UPDATE`).Scan(&p.budget, &p.currency, &p.tokens, &p.cost)
	if err != nil {
		return p, unavailable(err)
	}
	var tokenBudget, costBudget int64
	err = tx.QueryRow(ctx, `SELECT ar.active_version,ar.active,ap.revision,ap.policy->'routes',
 (ap.policy->>'maxParallel')::bigint,(ap.policy->>'tokenBudget')::bigint,
 least((ap.policy->>'costLimit')::numeric*100000000,9223372036854775807)::bigint,
 coalesce(r.issue_type,''),coalesce(ch.definition_id::text,'')
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id AND r.id=t.id AND r.deleted_at IS NULL AND NOT r.takeover
 JOIN source_bindings sb ON sb.id=s.binding_id AND sb.enabled AND sb.kind='native'
 JOIN workspaces w ON w.id=t.workspace_id AND w.state='active' AND w.auto_triage
 JOIN organizations o ON o.id=t.organization_id AND o.state='active'
 JOIN agent_rules ar ON ar.role='pm' AND ar.phase='pm' AND ar.active_version>0
 JOIN analysis_policies ap ON (ap.policy->>'enabled')::boolean
 LEFT JOIN agent_choices ch ON ch.ticket_id=t.id AND ch.role=ar.role AND ch.phase=ar.phase
 AND (ch.input_revision,ch.control_version,ch.source_revision)=(t.input_revision,t.control_version,t.source_revision)
 WHERE NOT EXISTS(SELECT FROM source_bindings other WHERE other.kind='native' AND other.id<>sb.id)
 AND t.id=$1 AND t.control='active' AND NOT t.write_blocked AND t.source_revision=r.revision::text
 AND r.status IN ('open','in_progress','reopened')
 AND ($2='' OR EXISTS(SELECT FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 WHERE k.ticket_id=t.id AND k.stage='pm' AND NOT k.write_blocked AND a.id=nullif($2,'')::uuid
 AND k.target='pm:'||t.control_version||':'||ap.revision
 AND a.holder_ref='pm-worker' AND a.phase IN ('claimed','running','sent_unknown') AND a.lease_until>clock_timestamp()
 AND (k.round,k.input_revision,k.control_version,k.source_revision,k.binding_version)=
 (t.round,t.input_revision,t.control_version,t.source_revision,sb.row_version)
 AND (a.control_version,a.source_revision,a.binding_version)=(t.control_version,t.source_revision,sb.row_version)
 AND (ch.policy_version IS NULL OR ch.policy_version=ar.active_version))) FOR SHARE OF ar,ap`, ticket, attempt).Scan(&p.revision, &p.candidates, &p.analysis, &p.routes, &p.parallel, &tokenBudget, &costBudget, &p.issue, &p.manual)
	if err != nil {
		return p, unavailable(err)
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
		return p, err
	}
	p.tokens = min(p.tokens-usedTokens, tokenBudget-ticketTokens)
	p.cost = min(p.cost-usedCost, costBudget-ticketCost)
	if p.tokens <= 0 || p.cost <= 0 || busy >= p.parallel {
		return p, ErrUnavailable
	}
	slices.SortFunc(p.candidates, func(a, b Candidate) int { return cmp.Compare(a.Priority, b.Priority) })
	return p, nil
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

func (p policy) choices(ctx context.Context, tx pgx.Tx, automatic bool) []Selection {
	var out []Selection
	for _, c := range p.candidates {
		if len(c.TicketTypes) > 0 && !slices.Contains(c.TicketTypes, p.issue) || automatic && p.manual != "" && c.DefinitionID != p.manual {
			continue
		}
		if p.allowed(c.DefinitionID) && c.Currency == p.currency {
			if s, err := c.Resolve(ctx, tx, "pm"); err == nil && (s.Mode == "execution" || automatic && p.manual == "") {
				s.MaxTokens = min(s.MaxTokens, p.tokens)
				s.MaxCost = min(s.MaxCost, p.cost)
				s.PolicyVersion = p.revision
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
	p, err := load(ctx, tx, ticket, "")
	if errors.Is(err, ErrUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return p.choices(ctx, tx, false), nil
}
