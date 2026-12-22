package analysisapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"collie-contracts/routing"
	"collie/internal/analysis"
	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
)

func read(r *http.Request, a ticket.AnalysisAccess, reviews ticket.ReviewPort) (any, string, error) {
	ctx := r.Context()
	v, e := current(ctx, a.Tx)
	if e != nil {
		return nil, "", e
	}
	out := analysis.Analysis{TicketID: a.Ticket, InputRevision: a.Input, SourceRevision: a.Source, Mode: v.Policy.Mode, Capabilities: []string{"read"}, Gaps: []string{}, History: []analysis.Approval{}}
	if v.PolicyRevision != "0" {
		out.PolicyRevision = v.PolicyRevision
	}
	if e = availability(ctx, a.Tx, v.Policy, &out); e != nil {
		return nil, "", e
	}
	out.DeliveredRounds, _, _, e = analysis.DeliveryHistory(ctx, a.Tx, a.Ticket)
	if e != nil {
		return nil, "", e
	}
	pm, e := latestPM(ctx, a, &out)
	if e != nil {
		return nil, "", e
	}
	out.Pm = pm
	if pm != nil && pm.NextAction == "technical_analysis" {
		if e = technical(ctx, a, &out); e != nil {
			return nil, "", e
		}
	}
	if service, ok := reviews.(interface {
		ReadHistory(context.Context, ticket.AnalysisAccess) ([]analysis.Approval, error)
	}); ok {
		out.History, e = service.ReadHistory(ctx, a)
	}
	if e != nil {
		return nil, "", e
	}
	return out, "", nil
}

func availability(ctx context.Context, tx pgx.Tx, p analysis.Policy, out *analysis.Analysis) error {
	if !p.Enabled {
		out.Gaps = append(out.Gaps, "policy")
	}
	if p.TokenBudget == 0 || strings.Trim(p.CostLimit, "0.") == "" {
		out.Gaps = append(out.Gaps, "budget")
	}
	var roles []string
	rows, err := tx.Query(ctx, `with routes as (
 select role,workspace_id,definition_id,priority from role_routes r where enabled and not exists(select from agent_rule_sets s where s.role=r.role and s.phase=case r.role when 'pm' then 'triage' else 'analysis' end)
 union all select r.role,r.workspace_id,r.definition_id,r.priority from agent_rules r join agent_rule_sets s using(organization_id,workspace_id,role,phase)
 where r.enabled and r.policy_version=s.active_version and r.phase=case r.role when 'pm' then 'triage' else 'analysis' end)
 select r.role,p.kind,coalesce(p.endpoint_mode,''),c.kind,c.secret_id is not null,exists(select from agent_instances x where x.definition_id=d.id and x.revoked_at is null and x.credential_hash is not null)
 from routes r join agent_definitions d on d.id=r.definition_id and d.role=r.role
 join instructions i on i.id=d.instruction_id and i.role=r.role
 join ai_providers p on p.id=d.provider_id and p.enabled
 join connection_grants g on g.id=p.grant_id and g.revoked_at is null and 'invoke'=any(g.actions)
 join connections c on c.id=g.connection_id and c.enabled and (c.private_workspace_id is null or c.private_workspace_id=r.workspace_id)
 where r.role in ('pm','rd') and not exists(select from routes h where h.role=r.role and h.priority<r.priority)
 and ((p.endpoint_mode<>'a2a_1.0' and g.resource_ref=d.target)
 or (p.endpoint_mode='a2a_1.0' and g.actions @> array['discover','read','cancel']::text[]
 and exists(select from ai_catalogs k cross join lateral jsonb_array_elements(k.targets) x
 where k.provider_id=p.id and k.state='ready' and k.provider_version=p.row_version and k.grant_version=g.row_version and k.connection_version=c.row_version
 and k.scope_ref=d.params->>'scope_ref' and k.scope_ref=case p.kind when 'corgi' then p.subproject_ref else g.resource_ref end
 and x->>'alias'=d.target and x->>'mode'='execution' and x->>'state'='available' and x->>'cardDigest'=d.params->>'card_digest'
 and x->'roles' ? r.role and x->'capabilities' ?& d.capabilities)))`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var role, source, protocol, kind string
		var secret, paired bool
		if err = rows.Scan(&role, &source, &protocol, &kind, &secret, &paired); err != nil {
			return err
		}
		route, ok := routing.Resolve(source, protocol)
		if ok && route.ConnectionKind == kind && (route.Executor == routing.Claim && paired || route.Executor != routing.Claim && secret) {
			roles = append(roles, role)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	ready := len(out.Gaps) == 0
	for _, role := range []string{"pm", "rd"} {
		if !slices.Contains(roles, role) {
			out.Gaps = append(out.Gaps, role)
			ready = false
		}
		if ready {
			out.Capabilities = append(out.Capabilities, role)
		}
	}
	return nil
}

func latestPM(ctx context.Context, a ticket.AnalysisAccess, out *analysis.Analysis) (*analysis.PM, error) {
	var raw []byte
	var revision, mode string
	err := a.Tx.QueryRow(ctx, `select coalesce(x.findings->'pm',x.findings),p.version::text,p.mode
 from ticket_versions v join workflow_runs w on w.version_id=v.id and w.ticket_id=v.ticket_id
 join policies p on p.id=w.policy_id
 join analyses x on x.run_id=w.id
 join agent_tasks t on t.id=x.task_id and t.role='pm' and t.input_version_id=v.id and t.policy_id=p.id and t.state='completed'
 where v.ticket_id=$1 and 'i'||v.revision=$2
 and w.round=(select max(round) from workflow_runs where ticket_id=v.ticket_id) order by w.round desc,x.created_at desc,x.id desc limit 1`, a.Ticket, a.Input).Scan(&raw, &revision, &mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pm analysis.PM
	if json.Unmarshal(raw, &pm) != nil || !validPM(pm) {
		return nil, nil
	}
	// A summary can quote any supporting item. Suppress the whole result
	// if even one reference cannot be resolved under current access.
	var visible bool
	err = a.Tx.QueryRow(ctx, `with visible(ref) as (
 select id::text from ticket_versions where ticket_id=$1 and 'i'||revision=$2
 union select id::text from ticket_comments where ticket_id=$1 and deleted_at is null
 union select a.id::text from ticket_attachments a join objects o on o.id=a.object_id and o.state='available'
 where a.ticket_id=$1 and a.withdrawn_at is null and (a.comment_id is null or exists(select from ticket_comments c where c.id=a.comment_id and c.deleted_at is null))
 union select e.id::text from evidence e where e.ticket_id=$1 and e.revision in ($2,$3)
 and (e.expires_at is null or e.expires_at>clock_timestamp())
 and (e.object_id is null or exists(select from objects o join ticket_attachments a on a.object_id=o.id where o.id=e.object_id and o.state='available' and a.ticket_id=$1 and a.withdrawn_at is null
 and (a.comment_id is null or exists(select from ticket_comments c where c.id=a.comment_id and c.deleted_at is null))))
 ) select not exists(select unnest($4::text[]) except select ref from visible)`, a.Ticket, a.Input, a.Source, pm.EvidenceRefs).Scan(&visible)
	if err != nil || !visible {
		return nil, err
	}
	if pm.Delivery != nil {
		d := pm.Delivery
		err = a.Tx.QueryRow(ctx, `select case when o.state='recorded' and ($3 or nullif(o.external_ref,'') is not null) then 'delivered'
 when o.state in ('failed','reconciling') then o.state else 'pending' end,
 case when o.state='recorded' then coalesce(o.external_ref,o.id::text) else '' end
 from operation_receipts o join ticket_comments c on c.ticket_id=$1 and c.comment_ref=o.id::text and c.visibility='public' and c.deleted_at is null
 where o.target_ref=c.ticket_id::text and o.action='postMessage' and o.id::text=$2`, a.Ticket, d.OperationID, a.Builtin).Scan(&d.State, &d.ReceiptRef)
		if errors.Is(err, pgx.ErrNoRows) {
			pm.Delivery = nil
		} else if err != nil {
			return nil, err
		}
		if d.State != "delivered" {
			d.ReceiptRef = ""
		}
	}
	out.PolicyRevision = revision
	out.Mode = mode
	return &pm, nil
}

func validPM(p analysis.PM) bool {
	if !slices.Contains([]string{"explanation", "needs_information", "bug", "change_request", "environment", "data", "duplicate", "unclassified"}, p.Classification) || strings.TrimSpace(p.Summary) == "" || p.Questions == nil || p.EvidenceRefs == nil {
		return false
	}
	for _, field := range []string{p.Title, p.Actual, p.Expected, p.Impact, p.Urgency} {
		if field != "" && strings.TrimSpace(field) == "" {
			return false
		}
	}
	for _, list := range [][]string{p.Questions, p.EvidenceRefs, p.Steps, p.Missing, p.SuggestedRepositories} {
		seen := map[string]bool{}
		for _, s := range list {
			if strings.TrimSpace(s) == "" || seen[s] {
				return false
			}
			seen[s] = true
		}
	}
	switch p.NextAction {
	case "ask":
		return len(p.Questions) > 0 && p.ReplyDraft == ""
	case "reply":
		return len(p.Questions) == 0 && strings.TrimSpace(p.ReplyDraft) != ""
	case "handoff", "technical_analysis":
		return len(p.Questions) == 0 && p.ReplyDraft == "" && p.Delivery == nil
	}
	return false
}
