package authority

import (
	"context"
	"reflect"
	"slices"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

type snapshot struct {
	Capabilities                                   []string
	Run, Mode, Binding, Source, Provider, Instance string
	Risk                                           int
	Repos                                          map[string]string
}

func load(ctx context.Context, tx pgx.Tx, t *agent.Task, in input, plan bool) (snapshot, error) {
	var l snapshot
	r := agent.Route{Definition: t.Route.Definition, Protocol: t.Route.Protocol, Instance: t.Route.Instance}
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
 and x.status not in ('closed','cancelled') and f.state='running' and f.stopped_at is null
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
 where g.id=$1 and g.revoked_at is null and 'read'=any(g.actions) and c.enabled and c.kind=$2 and c.instance_key=$3 for share`, sourceGrant, sourceKind, sourceKey).Scan(&l.Source)
		if err != nil {
			return l, err
		}
	}
	phases := map[string][]string{"pm": {"intake", "triage", "planning"}, "rd": {in.Stage}, "reviewer": {"review"}, "qa": {"verification"}}
	if !slices.Contains(phases[in.Role], t.Phase) || in.Role == "rd" && in.Stage != "analysis" && in.Stage != "repair" {
		return l, agent.ErrDenied
	}
	err = tx.QueryRow(ctx, `select a.kind,a.id::text,a.row_version,d.target,d.capabilities,i.id::text,i.allowed_tools,i.allowed_commands,i.knowledge_refs,r.priority,
 jsonb_build_array(r.id,r.row_version,g.id,g.row_version,c.id,c.row_version)::text
 from role_routes r join agent_definitions d on d.id=r.definition_id and d.role=r.role
 join instructions i on i.id=d.instruction_id and i.role=d.role
 join ai_providers a on a.id=d.provider_id and a.enabled
 join connection_grants g on g.id=a.grant_id and g.revoked_at is null
 join connections c on c.id=g.connection_id and c.enabled
 where r.enabled and r.role=$1 and d.id=$2 and i.version::text=$3
 and 'invoke'=any(g.actions) and (a.endpoint_mode is null or a.endpoint_mode=$4)
 and ((a.kind='managed' and c.kind='llm' and $4 in ('responses','chat_completions'))
 or (a.kind='external' and c.kind=$4 and $4 in ('mcp','bridge'))
 or (a.kind='corgi' and c.kind='corgi' and $4='a2a_1.0'))
 and ($5::bigint>1 or not exists(select from role_routes ahead where ahead.enabled and ahead.role=r.role and ahead.priority<r.priority))
 order by r.priority limit 1 for share of r,a,g,c`, in.Role, r.Definition, in.Instruction, r.Protocol, t.Number).Scan(&r.Source, &r.Provider, &r.ProviderVersion, &r.Target, &l.Capabilities, &r.Instruction, &r.Tools, &r.Commands, &r.Knowledge, &r.Priority, &l.Provider)
	if err != nil {
		return l, err
	}
	if r.Source != t.Route.Source || (r.Source == "external") != (r.Instance != "") || !plan && (ticketVersion != t.TicketVersion || !reflect.DeepEqual(r, t.Route)) {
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
 and t.state=$7 and a.state=t.state and a.id=$8 and a.number=$9 and a.definition_id=$10
 and coalesce(a.instance_id::text,'')=$11 and a.lease_token=$12 and ($15 or a.ended_at is null)
 and a.lease_until=$16 and coalesce(a.external_ref,'')=$17 and coalesce(a.context_ref,'')=$18
 and coalesce(a.tokens,0)=$19 and coalesce(a.cost,0)=$20::bigint/100000000::numeric
 and o.id=$13 and o.operation_key=a.id::text and o.target_ref=t.id::text and o.action='agent.dispatch'
 and (a.number>1 or t.authorization_digest=$14) for share`, t.Task, t.Work, t.Version, t.Policy, in.Role, t.Key, t.State, t.Attempt, t.Number, t.Route.Definition, t.Route.Instance, t.Lease, t.ReceiptID, t.Authorization, cleanup, t.Until, t.External, t.Context, t.Tokens, t.Cost).Scan(&ok)
	return denyMissing(err)
}
