package agentadmin

import (
	"context"
	"encoding/json"

	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// AuthorizePullTrial checks the initiating admin and the original deployment
// approval inside the same transaction as the authenticated instance action.
func (h *Integration) AuthorizePullTrial(ctx context.Context, tx pgx.Tx, scope platform.Scope, instance, protocol, credentialHash, attempt string) (agent.Task, error) {
	s := request{Context: ctx, Tx: tx, org: scope.OrganizationID.String(), ws: scope.WorkspaceID.String(), action: "trial"}
	// Match admission and revocation lock order before locking the attempt.
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", s.ws); err != nil {
		return agent.Task{}, err
	}
	var r sampleRun
	t := &r.task
	var input object
	var revision string
	err := s.row(`select a.task_id::text,a.id::text,a.state,a.lease_token,a.lease_until,t.deadline,t.work_id::text,t.policy_id::text,
 t.authorization_digest,t.input,a.dispatch_snapshot->'route',a.dispatch_snapshot->>'sample',a.dispatch_snapshot->>'mode',
 a.dispatch_snapshot->>'sessionRef',o.actor_ref,o.id::text,t.role,b.writer_epoch,d.id::text,i.version::text
 from agent_attempts a join agent_tasks t on t.id=a.task_id
 join operation_receipts o on o.id=a.receipt_id and o.action='agent.trial' and o.state='recorded'
 join agent_instances n on n.id=$2 and n.definition_id=a.definition_id
 join agent_definitions d on d.id=n.definition_id and d.role=t.role
 join instructions i on i.id=d.instruction_id and i.role=d.role
 join policies p on p.id=t.policy_id and p.enabled
 join work_items w on w.id=t.work_id and w.stage='agent_trial' and w.state='reconciling'
 join ticket_versions v on v.id=t.input_version_id
 join tickets x on x.id=v.ticket_id and x.instance_key='agent-trial' and x.deleted_at is not null and x.status='closed'
 join source_bindings b on b.id=x.binding_id and b.kind='builtin' and b.enabled_at is not null and 'read'=any(b.allowed_actions)
 where a.id=$1 and a.trial and a.ended_at is null and a.state=t.state and a.state in ('dispatched','running')
 and a.lease_until>clock_timestamp() and t.deadline>=a.lease_until
 and n.credential_hash=$3 and n.revoked_at is null and n.id::text=a.dispatch_snapshot#>>'{route,Instance}'
 and n.max_parallel >= (select count(*) from agent_attempts z where z.ended_at is null and
 (z.instance_id=n.id or z.trial and z.dispatch_snapshot#>>'{route,Instance}'=n.id::text))
 and not b.filters?'_deleted' and b.writer_epoch=w.writer_epoch and t.authorization_digest=a.dispatch_snapshot->>'authorizationDigest'
 and p.version::text=a.dispatch_snapshot->>'policyRevision' and (p.token_budget is null or p.token_budget>=(a.dispatch_snapshot->>'tokenLimit')::bigint)
 and p.max_parallel>=(select count(*) from agent_attempts where ended_at is null)
 and d.instruction_id::text=a.dispatch_snapshot#>>'{route,Instruction}'
 and exists(select from users u join organization_members m on m.user_id=u.id and m.state='active'
 join workspace_members wm on wm.member_id=m.id and wm.state='active'
 join member_roles mr on mr.member_id=wm.id and mr.role in ('admin','developer','reviewer')
 where u.id=scope_id('app.user_id') and u.kind='service' and u.disabled_at is null and wm.workspace_id=t.workspace_id
 for share of u,m,wm)
 and o.expected_revision='"v'||d.version::text||'"' and 'text'=any(d.capabilities)
 for update of a,t for share of o,n,p,w,x,b`, attempt, instance, credentialHash).Scan(
		&t.Task, &t.Attempt, &t.State, &t.Lease, &t.Until, &t.Deadline, &t.Work, &t.Policy, &t.Authorization,
		&input, &t.Route, &r.Sample, &r.Mode, &r.credential, &r.Actor, &r.Operation,
		&r.role, &t.WriterEpoch, &r.Definition, &revision)
	if err != nil {
		return agent.Task{}, err
	}
	s.actor.UserID, s.actor.CredentialID = r.Actor, r.credential
	if err = s.admin(); err != nil {
		return agent.Task{}, agent.ErrDenied
	}
	route := t.Route
	p, mode, err := s.check(r.role, Candidate{Definition: r.Definition, Level: route.Pin.Level, Repos: []string{}})
	if err != nil || !route.Claim() || route.Protocol != protocol || route.Definition != r.Definition ||
		p.Protocol != protocol || p.Provider != route.Provider || p.ProviderVersion != route.ProviderVersion || mode != r.Mode ||
		route.Pin.Reason != "confirmed_sample" || input["instruction_revision"] != revision || input["attempt_ref"] != t.Attempt || input["task_ref"] != t.Task {
		return agent.Task{}, agent.ErrDenied
	}
	site, err := h.site(p.DiscoveryRequest)
	if err != nil || site.Trial == nil || site.Trial.Cost != 0 ||
		route.Pin.Connection != p.Connection || route.Pin.ConnectionVersion != p.ConnectionVersion ||
		route.Pin.Grant != p.Grant || route.Pin.GrantVersion != p.GrantVersion {
		return agent.Task{}, agent.ErrDenied
	}
	t.MaxTokens, t.Currency = site.Trial.Tokens, site.Trial.Currency
	t.Required = []string{"text"}
	t.Input, err = json.Marshal(input)
	if err != nil || r.authorization() != t.Authorization {
		return agent.Task{}, agent.ErrDenied
	}
	return *t, nil
}
