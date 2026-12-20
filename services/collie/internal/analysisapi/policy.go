// Package analysisapi registers the R7 staff read and policy endpoints.
package analysisapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"collie/internal/analysis"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Register(m *http.ServeMux, p *pgxpool.Pool, c ticket.Config) {
	const root = "/api/v1/workspaces/{workspaceId}"
	h := ticket.AnalysisHandler(p, c, policy)
	m.HandleFunc("GET "+root+"/analysis-policy", h)
	m.HandleFunc("PUT "+root+"/analysis-policy", h)
	m.HandleFunc("GET "+root+"/tickets/{ticketId}/analysis", ticket.AnalysisHandler(p, c, func(r *http.Request, a ticket.AnalysisAccess) (any, string, error) { return read(r, a, c.Reviews) }))
}

func id() string          { return uuid.Must(uuid.NewV7()).String() }
func digest(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }

func current(ctx context.Context, tx pgx.Tx) (analysis.PolicyView, error) {
	v := analysis.PolicyView{PolicyRevision: "0", Policy: analysis.Policy{Mode: "collaborative", Routes: []analysis.RoleRoute{}, MaxRounds: 2, QuestionsPerRound: 3, AutoScore: 8, MaxAttempts: 3, Minutes: 30, MaxParallel: 1, CostLimit: "0"}}
	p := &v.Policy
	// V1 grants UPDATE but no DELETE on role_routes. The receipt records
	// which slots are configured, including deliberately disabled ones.
	err := tx.QueryRow(ctx, `select version::text,enabled,mode,max_rounds,questions_per_round,auto_score,max_risk,max_attempts,minutes,max_parallel,coalesce(token_budget,0),coalesce(cost_limit,0)::text,
 (select coalesce(jsonb_agg(jsonb_build_object('role',r.role,'priority',r.priority,'definitionId',r.definition_id,'enabled',r.enabled) order by r.role,r.priority),'[]')
 from role_routes r where role in ('pm','rd') and (s.result is null or s.result->'routes' @> jsonb_build_array(jsonb_build_object('role',r.role,'priority',r.priority))))
 from policies p left join operation_receipts s on s.target_ref=p.id::text and s.action='replaceAnalysisPolicy'
 order by p.version desc limit 1`).Scan(&v.PolicyRevision, &p.Enabled, &p.Mode, &p.MaxRounds, &p.QuestionsPerRound, &p.AutoScore, &p.MaxRisk, &p.MaxAttempts, &p.Minutes, &p.MaxParallel, &p.TokenBudget, &p.CostLimit, &p.Routes)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	return v, err
}

func policy(r *http.Request, a ticket.AnalysisAccess) (any, string, error) {
	ctx := r.Context()
	v, e := current(ctx, a.Tx)
	if e != nil {
		return nil, "", e
	}
	tag := fmt.Sprintf("%q", digest(v))
	if r.Method != "PUT" {
		return v, tag, nil
	}
	if r.Header.Get("If-Match") != tag {
		return nil, "", ticket.AnalysisError(412)
	}
	p, e := decode(r)
	if e != nil {
		return nil, "", e
	}
	if e = publish(ctx, a, p, v.PolicyRevision, tag); e != nil {
		return nil, "", e
	}
	v, e = current(ctx, a.Tx)
	return v, fmt.Sprintf("%q", digest(v)), e
}

func publish(ctx context.Context, a ticket.AnalysisAccess, p analysis.Policy, prev, tag string) error {
	tx := a.Tx
	rows, e := tx.Query(ctx, `select distinct version_id::text from workflow_runs where state not in ('cancelled','completed','failed') order by 1`)
	if e != nil {
		return e
	}
	versions, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	for _, v := range versions {
		if e = ticket.StopAnalysis(ctx, tx, v, "policy_changed"); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "update policies set enabled=false where enabled"); e != nil {
		return e
	}
	pid, op := id(), id()
	_, e = tx.Exec(ctx, `insert into policies(id,organization_id,workspace_id,version,enabled,mode,max_rounds,questions_per_round,auto_score,max_risk,max_attempts,minutes,max_parallel,token_budget,cost_limit)
 values($1,$2,$3,$4::text::int+1,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::text::numeric)`, pid, a.Org, a.Workspace, prev, p.Enabled, p.Mode, p.MaxRounds, p.QuestionsPerRound, p.AutoScore, p.MaxRisk, p.MaxAttempts, p.Minutes, p.MaxParallel, p.TokenBudget, p.CostLimit)
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "update role_routes set enabled=false where enabled and role in ('pm','rd')"); e != nil {
		return e
	}
	for _, r := range p.Routes {
		result, e := tx.Exec(ctx, `insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled)
 select $1,organization_id,workspace_id,role,$2,id,$3 from agent_definitions where id=$4 and role=$5
 on conflict(organization_id,workspace_id,role,priority) do update set enabled=excluded.enabled,definition_id=excluded.definition_id`, id(), r.Priority, r.Enabled, r.DefinitionID, r.Role)
		if e != nil {
			return e
		}
		if result.RowsAffected() != 1 {
			return ticket.AnalysisError(422)
		}
	}
	_, e = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,$2,$3,$4,$5,'replaceAnalysisPolicy',$6,$7,$8,'recorded',$9)`, op, a.Org, a.Workspace, a.User, op, pid, digest(p), tag, map[string]any{"routes": p.Routes})
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,$4,'replaceAnalysisPolicy',$5,$6,'success')`, id(), a.Org, a.Workspace, a.User, pid, op)
	return e
}
