package routing

import (
	"context"

	"airedale/internal/provider"
	"github.com/jackc/pgx/v5"
)

// Reserve is also the fence before sending or accepting a response. Never
// overwrite a previous attempt's target or raise its granted limits.
func Reserve(ctx context.Context, tx pgx.Tx, ticketID, attemptID string) (Selection, error) {
	if attemptID == "" {
		return Selection{}, ErrUnavailable
	}
	p, err := load(ctx, tx, ticketID, attemptID, "")
	if err != nil {
		return Selection{}, err
	}
	if err := p.retry(ctx, tx, attemptID); err != nil {
		return Selection{}, err
	}
	options := p.choices(ctx, tx, true)
	if len(options) == 0 {
		return Selection{}, ErrUnavailable
	}
	s := options[0]
	c := s.Connection
	var reserved bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM agent_charges WHERE attempt_id=$1)`, attemptID).Scan(&reserved)
	if err != nil {
		return Selection{}, err
	}
	if !reserved {
		// Only a fresh claim can create a new reservation.
		_, err = tx.Exec(ctx, `INSERT INTO agent_charges(organization_id,workspace_id,attempt_id,definition_id,
 policy_version,provider_version,provider_revision,budget_version,analysis_version,token_limit,cost_limit,
 currency,state,alias,parent_ref,subproject_ref)
 SELECT a.organization_id,a.workspace_id,a.id,$2,$3,$4,p.row_version,$5,$6,$7,$8,$9,'reserved',$10,$11,$12
 FROM task_attempts a JOIN providers p ON p.id=$13 WHERE a.id=$1 AND a.phase='claimed' AND a.lease_until>clock_timestamp()`,
			attemptID, s.DefinitionID, p.revision, c.Version, p.budget, p.analysis, s.MaxTokens, s.MaxCost, p.currency, s.Alias, c.ParentRef, c.SubprojectRef, c.ProviderID)
		if err != nil {
			return Selection{}, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT x.token_limit,x.cost_limit FROM agent_charges x JOIN providers p ON p.id=$13
 JOIN task_attempts a ON a.id=x.attempt_id AND a.lease_until>clock_timestamp()
 WHERE x.attempt_id=$1 AND x.definition_id=$2 AND x.policy_version=$3 AND x.provider_version=$4
 AND x.provider_revision=p.row_version AND x.budget_version=$5 AND x.analysis_version=$6
 AND x.token_limit<=$7 AND x.cost_limit<=$8 AND x.currency=$9 AND x.state='reserved'
 AND x.alias=$10 AND x.parent_ref=$11 AND x.subproject_ref=$12`, attemptID, s.DefinitionID, p.revision, c.Version, p.budget, p.analysis, s.MaxTokens, s.MaxCost, p.currency, s.Alias, c.ParentRef, c.SubprojectRef, c.ProviderID).Scan(&s.MaxTokens, &s.MaxCost)
	if err != nil {
		return Selection{}, unavailable(err)
	}
	return s, nil
}

// Lookup is for remote stop and reconciliation only. The original binding
// may be disabled, but its grant and remote identity must still match.
func Lookup(ctx context.Context, tx pgx.Tx, attemptID string) (Selection, error) {
	var s Selection
	var pid, parent, sub string
	var version int64
	err := tx.QueryRow(ctx, `SELECT d.role,x.analysis_version,x.definition_id,x.alias,x.token_limit,x.cost_limit,x.policy_version,d.provider_id,
 x.provider_version,x.parent_ref,x.subproject_ref FROM agent_charges x
 JOIN agent_definitions d ON d.id=x.definition_id WHERE x.attempt_id=$1 AND x.state<>'released'`, attemptID).Scan(&s.Role, &s.AnalysisVersion, &s.DefinitionID, &s.Alias, &s.MaxTokens, &s.MaxCost, &s.PolicyVersion, &pid, &version, &parent, &sub)
	if err != nil {
		return Selection{}, unavailable(err)
	}
	c, err := provider.Lookup(ctx, tx, pid)
	if err != nil || c.Version != version || c.ParentRef != parent || c.SubprojectRef != sub {
		return Selection{}, ErrUnavailable
	}
	s.Connection = c
	return s, nil
}

// Missing measurements stay NULL and continue to consume their full hold.
func Settle(ctx context.Context, tx pgx.Tx, attemptID string, tokens, cost *int64) error {
	return finish(ctx, tx, attemptID, "settled", tokens, cost)
}

// Release is only for confirmed non-delivery, never for an unknown outcome.
func Release(ctx context.Context, tx pgx.Tx, attemptID string) error {
	return finish(ctx, tx, attemptID, "released", nil, nil)
}

func finish(ctx context.Context, tx pgx.Tx, attemptID, state string, tokens, cost *int64) error {
	var current string
	var same, within bool
	err := tx.QueryRow(ctx, `SELECT state,tokens IS NOT DISTINCT FROM $2 AND cost IS NOT DISTINCT FROM $3,
 coalesce($2 BETWEEN 0 AND token_limit,true) AND coalesce($3 BETWEEN 0 AND cost_limit,true)
 FROM agent_charges WHERE attempt_id=$1 AND ($4::text<>'released' OR EXISTS(
 SELECT FROM task_attempts a WHERE a.id=$1 AND a.phase='not_sent' AND a.reconciliation_id IS NOT NULL))
 FOR UPDATE`, attemptID, tokens, cost, state).Scan(&current, &same, &within)
	if err != nil {
		return unavailable(err)
	}
	if current == state && same {
		return nil
	}
	if current != "reserved" || !within {
		return ErrUnavailable
	}
	_, err = tx.Exec(ctx, `UPDATE agent_charges SET state=$2,tokens=$3,cost=$4 WHERE attempt_id=$1`, attemptID, state, tokens, cost)
	return err
}
