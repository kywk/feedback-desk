package authority

import (
	"context"
	"reflect"
	"slices"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

type snapshot struct {
	Capabilities                         []string
	Run, Mode, Binding, Source, Instance string
	Risk                                 int
	Repos                                map[string]string
}

func load(ctx context.Context, tx pgx.Tx, t *agent.Task, in input, plan bool) (snapshot, error) {
	var l snapshot
	var r agent.Route
	var ticketVersion int64
	var sourceGrant, sourceKind, sourceKey string
	err := tx.QueryRow(ctx, `select x.row_version,f.id::text,p.mode,p.max_risk,
 jsonb_build_array(f.row_version,b.id,b.row_version,x.row_version,v.input_digest,p.row_version,j.lease_owner)::text,
 coalesce(b.grant_id::text,''),b.kind,x.instance_key
 from work_items j join workflow_runs f on f.id=j.run_id
 join tickets x on x.id=f.ticket_id
 join ticket_versions v on v.id=f.version_id and v.ticket_id=x.id and v.revision=x.current_revision
 join policies p on p.id=f.policy_id and p.enabled
 join source_bindings b on b.id=x.binding_id
 where j.id=$1 and j.state='leased' and j.lease_token=$2 and j.lease_until>clock_timestamp()
 and j.writer_epoch=$3 and b.writer_epoch=j.writer_epoch and b.enabled_at is not null
 and 'read'=any(b.allowed_actions) and j.stage=$4 and x.phase=j.stage
 and x.control='active' and x.closed_at is null and x.deleted_at is null
 and x.status not in ('closed','cancelled','resolved') and f.state='running' and f.stopped_at is null
 and x.id=$5 and v.id=$6 and v.revision::text=$7 and p.id=$8 and p.version::text=$9
 and p.max_attempts >= $10 and (p.token_budget is null or p.token_budget >= $11)
 and (p.cost_limit is null or p.cost_limit >= $12::bigint/100000000::numeric)
 and $13::timestamptz>clock_timestamp() and $13<=clock_timestamp()+p.minutes*interval '1 minute'
 for share of j,f,x,p,b`, t.Work, t.WorkLease, t.WriterEpoch, t.Phase, in.Ticket, t.Version, in.Revision, t.Policy, in.Policy, t.Number, t.MaxTokens, t.MaxCost, t.Deadline).Scan(&ticketVersion, &l.Run, &l.Mode, &l.Risk, &l.Binding, &sourceGrant, &sourceKind, &sourceKey)
	if err != nil {
		return l, err
	}
	if sourceKind != "builtin" {
		err = tx.QueryRow(ctx, `select jsonb_build_array(g.id,g.row_version,c.id,c.row_version)::text
 from connection_grants g join connections c on c.id=g.connection_id
 where g.id=$1 and g.revoked_at is null and 'read'=any(g.actions) and c.enabled and c.kind=$2 and c.instance_key=$3 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) for share`, sourceGrant, sourceKind, sourceKey).Scan(&l.Source)
		if err != nil {
			return l, err
		}
	}
	phases := map[string][]string{"pm": {"intake", "triage", "planning"}, "rd": {in.Stage}, "reviewer": {"review"}, "qa": {"verification"}}
	if !slices.Contains(phases[in.Role], t.Phase) || in.Role == "rd" && in.Stage != "analysis" && in.Stage != "repair" {
		return l, agent.ErrDenied
	}
	r, l.Capabilities, err = agent.ResolveRoute(ctx, tx, *t)
	if err != nil {
		return l, err
	}
	if !plan && (ticketVersion != t.TicketVersion || !reflect.DeepEqual(r, t.Route)) {
		return l, agent.ErrDenied
	}
	if r.Instance != "" {
		err = tx.QueryRow(ctx, `select credential_hash from agent_instances where id=$1 and definition_id=$2 and revoked_at is null and credential_hash is not null for share`, r.Instance, r.Definition).Scan(&l.Instance)
		if err != nil {
			return l, err
		}
	}
	t.Route = r
	t.TicketVersion = ticketVersion
	return l, nil
}

func persisted(ctx context.Context, tx pgx.Tx, t agent.Task, in input, cleanup bool) error {
	var ok bool
	err := tx.QueryRow(ctx, `select true from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts o on o.id=a.receipt_id
 where t.id=$1 and t.work_id=$2 and t.input_version_id=$3 and t.policy_id=$4 and t.role=$5 and t.operation_key=$6
 and a.message_id=a.id::text and a.dispatch_snapshot->'route'=$21::jsonb and a.dispatch_snapshot->>'authorizationDigest'=$14
 and t.state=$7 and a.state=t.state and a.id=$8 and a.number=$9 and a.definition_id=$10
 and coalesce(a.instance_id::text,'')=$11 and a.lease_token=$12 and ($15 or a.ended_at is null)
 and a.lease_until=$16 and coalesce(a.external_ref,'')=$17 and coalesce(a.context_ref,'')=$18
 and coalesce(a.tokens,0)=$19 and coalesce(a.cost,0)=$20::bigint/100000000::numeric
 and o.id=$13 and o.operation_key=a.id::text and o.target_ref=t.id::text and o.action='agent.dispatch'
 and (a.number>1 or t.authorization_digest=$14) for share`, t.Task, t.Work, t.Version, t.Policy, in.Role, t.Key, t.State, t.Attempt, t.Number, t.Route.Definition, t.Route.Instance, t.Lease, t.ReceiptID, t.Authorization, cleanup, t.Until, t.External, t.Context, t.Tokens, t.Cost, t.Route).Scan(&ok)
	return denyMissing(err)
}
