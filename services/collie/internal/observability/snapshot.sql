-- RLS scopes workspace tables. Audit and connection rows can also be org-wide.
with operator_member as (
    select wm.id
    from credentials s join users u on u.id=s.user_id
    join organization_members m on m.user_id=u.id
    join organizations o on o.id=m.organization_id
    join workspace_members wm on wm.member_id=m.id and wm.organization_id=o.id
    join workspaces w on w.id=wm.workspace_id and w.organization_id=o.id
    join member_roles r on r.member_id=wm.id and r.workspace_id=w.id
    where o.id=$1 and w.id=$2 and u.id=$3 and s.id=$4
      and s.kind='session' and s.revoked_at is null and s.expires_at>clock_timestamp()
      and u.kind='human' and u.disabled_at is null and r.role='admin'
      and o.state='active' and w.state='active' and m.state='active' and wm.state='active'
), grants as (
    select g.id,g.actions,c.id connection_id,c.kind,c.health,c.checked_at,c.instance_key
    from connection_grants g join connections c on c.id=g.connection_id and c.organization_id=g.organization_id
    where g.organization_id=$1 and g.workspace_id=$2 and g.revoked_at is null
      and c.enabled and (c.private_workspace_id is null or c.private_workspace_id=$2)
      and cardinality(g.actions)>0
), sources as (
    select b.id,b.kind,max(sc.last_success_at) last_success_at,
           count(*) filter(where sc.error_code is not null) errors
    from source_bindings b left join source_cursors sc on sc.binding_id=b.id
    where b.enabled_at is not null and not b.filters?'_deleted' and 'read'=any(b.allowed_actions)
      and (b.kind='builtin' or exists (
          select from grants g join external_accounts a on a.instance_key=g.instance_key
          join operator_member op on op.id=a.member_id
          where g.id=b.grant_id and g.kind=b.kind and b.allowed_actions<@g.actions
            and a.verified_at is not null))
    group by b.id
), requests as (
    select encode(sha256(convert_to(trace_id,'UTF8')),'hex') trace_hash,created_at,
           case when outcome in ('recorded','failed','denied','accepted','success') then outcome else 'other' end outcome
    from audit_logs where organization_id=$1 and workspace_id=$2
    order by created_at desc,id desc limit 50
), queue as (
    select state,count(*) total,min(available_at) filter(where state='pending') earliest,
           count(*) filter(where state='leased' and lease_until<=now()) expired
    from work_items group by state
), instances as (
    select id,last_seen_at,max_parallel,credential_hash is not null paired
    from agent_instances where revoked_at is null
), tasks as (
    select state,count(*) total,count(*) filter(where deadline<=now() and state not in
        ('completed','cancelled','failed')) overdue from agent_tasks group by state
), agent_health as (
    select count(*) filter(where state='reconciling') pending_lookup,
           count(*) filter(where state='cancelling') pending_stop_or_release,
           count(*) filter(where ended_at is null and lease_until<=now()) expired_leases,
           (select count(*) from agent_instances where revoked_at is not null) revoked_instances,
           (select count(*) from audit_logs where organization_id=$1 and workspace_id=$2
              and action like 'agent.%' and outcome in ('denied','rejected')) denied_operations,
           (select count(*) from agent_attempt_events) recorded_events
    from agent_attempts
), receipts as (
    select state,count(*) total,min(updated_at) oldest_update from operation_receipts group by state
), links as (
    select distinct connection_id,health,checked_at from grants
)
select jsonb_build_object(
    'at',statement_timestamp(),
    'requests',coalesce((select jsonb_agg(r order by created_at desc) from requests r),'[]'),
    'receipts',coalesce((select jsonb_agg(r order by state) from receipts r),'[]'),
    'queue',coalesce((select jsonb_agg(q order by state) from queue q),'[]'),
    'agentHealth',(select to_jsonb(h) from agent_health h),
    'agents',coalesce((select jsonb_agg(i order by id) from instances i),'[]'),
    'tasks',coalesce((select jsonb_agg(t order by state) from tasks t),'[]'),
    'sources',coalesce((select jsonb_agg(s order by id) from sources s),'[]'),
    'connections',coalesce((select jsonb_agg(l order by connection_id) from links l),'[]')
) from operator_member
