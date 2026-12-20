package resolutionconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"time"

	"collie/internal/cases"
	"collie/internal/platform"
	auto "collie/internal/resolutionauto"
	"collie/internal/source"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
)

type permit struct {
	Repositories []repository

	Observation                                                        auto.Observation
	Sources                                                            map[string]string
	Deployments                                                        []v.Deployment
	Lease                                                              lease
	PolicyVersion, EnvironmentVersion, GrantVersion, ConnectionVersion int64
}

type repository struct {
	ID, Grant                                       string
	Version, GrantVersion, ConnectionVersion, Rules int64
	Paths                                           []string
}

type lease struct {
	ID, Owner    string
	Token, Epoch int64
}

func (j lease) valid() bool { return j.ID != "" && j.Owner != "" && j.Token > 0 && j.Epoch > 0 }

func sourcePin(ctx context.Context, tx pgx.Tx, s platform.Scope, ticket string) string {
	var binding, external, instance, input, revision string
	var row int64
	if tx.QueryRow(ctx, `select b.id::text,t.external_id,t.instance_key,i.input_digest,i.source_revision,b.row_version
 from tickets t join source_bindings b on b.id=t.binding_id
 join ticket_versions i on i.ticket_id=t.id and i.revision=t.current_revision
 where t.id=$1 and t.workspace_id=$2 and t.organization_id=$3 and t.deleted_at is null for share of t,b`, ticket, s.WorkspaceID, s.OrganizationID).Scan(&binding, &external, &instance, &input, &revision, &row) != nil {
		return ""
	}
	actor := source.Scope{Org: s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), User: s.UserID.String()}
	b, err := actor.Access(ctx, tx, binding, external, "read")
	if err != nil || !b.Staff || b.Instance != instance {
		return ""
	}
	return digest([]any{binding, row, external, instance, input, revision, b.Epoch, b.Actor})
}

func (p policy) check(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, q auto.Request) (auto.Observation, error) {
	return p.authorize(ctx, tx, s, u, q, nil)
}

func (p policy) authorize(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, q auto.Request, expected *lease) (auto.Observation, error) {
	var deny auto.Observation
	var now time.Time
	if tx.QueryRow(ctx, "select clock_timestamp()").Scan(&now) != nil {
		return deny, v.ErrDenied
	}
	a, err := read[permit](p, now, "whippet", s, u, q)
	o := a.Observation
	if err != nil || o.Scope != s || o.Subject != u || o.ObservedAt.After(now) || now.Sub(o.ObservedAt) > time.Minute || !now.Before(o.ExpiresAt) || o.ExpiresAt.Sub(o.ObservedAt) > time.Minute {
		return deny, v.ErrDenied
	}
	if expected != nil && *expected != a.Lease {
		return deny, v.ErrDenied
	}
	if q.Reclaim {
		if !p.service(ctx, tx, s) {
			return deny, v.ErrDenied
		}
		return o, nil
	}
	store := cases.Store{Access: func(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
		pin := sourcePin(ctx, tx, s, i.TicketID)
		if pin == "" || a.Sources[i.TicketID] != pin {
			return cases.Access{}
		}
		return cases.Access{Read: true, Operate: true, Revision: pin}
	}, Observe: func(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject) ([]v.Deployment, bool) {
		return a.Deployments, p.live(ctx, tx, u, a, q.Action == "published", now)
	}}
	if store.CheckShare(ctx, tx, s, u) != nil || !time.Now().Before(o.ExpiresAt) {
		return deny, v.ErrDenied
	}
	return o, nil
}

func (p policy) live(ctx context.Context, tx pgx.Tx, u v.Subject, a permit, published bool, now time.Time) bool {
	o := a.Observation
	var name string
	var count int
	err := tx.QueryRow(ctx, `select e.deployment_source,(select count(*) from repair_targets where plan_id=x.id)
 from environments e join connection_grants g on g.id=e.whippet_grant_id join connections c on c.id=g.connection_id
 join workflow_runs f on f.id=$1 join policies l on l.id=f.policy_id and l.enabled
 join repair_plans x on x.id=$2 and x.risk<=l.max_risk
 where e.id=$3 and e.row_version=$4 and l.row_version=$5 and g.row_version=$6 and c.row_version=$7
 and g.id=$8 and e.project_ref=$9 and e.test_plan_ref=$10 and c.endpoint=$11 and c.enabled and c.kind='whippet'
 and g.resource_ref=e.project_ref and g.revoked_at is null and g.actions @> array['read','run']::text[]
 and (c.private_workspace_id is null or c.private_workspace_id=e.workspace_id)
 and l.mode in ('controlled_repair','autonomous_repair') and not exists(select from policies where version>l.version)
 and (x.run_id=f.id or exists(select from evidence where ticket_id=f.ticket_id and revision=f.version_id::text
 and kind='verification.coverage' and visibility='internal' and source_ref=x.id::text and digest=$12 and expires_at>clock_timestamp()))
 for share of e,g,c,l`, u.RunID, u.PlanID, u.EnvironmentID, a.EnvironmentVersion, a.PolicyVersion, a.GrantVersion, a.ConnectionVersion, o.GrantID, o.ProjectRef, o.TestPlanRef, o.Session.Endpoint, digest([]any{u})).Scan(&name, &count)
	if err != nil || count == 0 {
		return false
	}
	// Path-level approval is part of the signed decision. Invalidate on rule or grant withdrawal.
	rows, err := tx.Query(ctx, `select r.id::text,g.id::text,r.row_version,g.row_version,c.row_version,x.rule_version,x.allowed_paths from repair_targets x join repositories r on r.id=x.repo_id
 join connection_grants g on g.id=r.grant_id join connections c on c.id=g.connection_id
 where x.plan_id=$1 and r.mode='remote' and c.kind in ('git','gitlab') and c.enabled and g.revoked_at is null
 and 'read'=any(g.actions) and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and x.rule_version=(select max(version) from repository_rules where repo_id=r.id)
 and not exists(select from repository_rules where repo_id=r.id and version=x.rule_version and action='read' and effect='deny')
 and exists(select from repair_approvals a join repair_plans p on p.id=x.plan_id join workflow_runs w on w.id=p.run_id
 where a.target_id=x.id and a.ticket_version_id=w.version_id and a.policy_id=w.policy_id and a.plan_digest=p.digest and a.decision='approve')
 order by x.deploy_order,x.id for share of r,g,c`, u.PlanID)
	if err != nil {
		return false
	}
	repos, err := pgx.CollectRows(rows, pgx.RowToStructByPos[repository])
	if err != nil || len(repos) != count || !reflect.DeepEqual(repos, a.Repositories) {
		return false
	}
	if published {
		return true
	}
	j := a.Lease
	if !j.valid() {
		return false
	}
	var ok bool
	if tx.QueryRow(ctx, `select true from work_items j join tickets t on t.id=$1 join source_bindings b on b.id=t.binding_id
 where j.id=$2 and j.run_id=$3 and j.stage='verification' and j.lease_owner=$4 and j.lease_token=$5
 and j.writer_epoch=$6 and b.writer_epoch=j.writer_epoch and j.state='leased' and j.lease_until>clock_timestamp()
 for share of j,b,t`, u.TicketID, j.ID, u.RunID, j.Owner, j.Token, j.Epoch).Scan(&ok) != nil || !ok {
		return false
	}
	if len(a.Deployments) != count || digest([]any{u.PlanID, u.PlanDigest, u.EnvironmentID, a.EnvironmentVersion, name, a.Deployments}) != o.DeploymentDigest || p.sources[name] == nil {
		return false
	}
	f, err := p.sources[name].Open(u.EnvironmentID + ".json")
	if err != nil {
		return false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	var r proof.Release
	if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, &r) != nil || r.Kind != "deployed" || r.EnvironmentID != u.EnvironmentID || r.EnvironmentVersion != a.EnvironmentVersion || r.Source != name || r.ObservedAt.After(now) || now.Sub(r.ObservedAt) > time.Minute || len(r.Components) != count {
		return false
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(bytes.TrimSpace(raw), canonical) {
		return false
	}
	observed := r.ObservedAt
	r.ObservedAt = time.Time{}
	for i, d := range a.Deployments {
		if d.RepositoryID != repos[i].ID || d.ReleaseRef != r.ReleaseRef || d.Commit != d.CommitRef || d.DeployedAt.After(observed) || r.Components[i] != (proof.Component{RepositoryID: d.RepositoryID, CommitRef: d.Commit, DeployedAt: d.DeployedAt}) {
			return false
		}
		if tx.QueryRow(ctx, `select true from evidence e join deployments d on d.repair_id=$1 and d.environment_id=$2
 join repair_tasks h on h.id=d.repair_id and h.state='completed' and h.commit_ref=d.commit_ref
 where e.id=$3 and e.ticket_id=$4 and e.revision=$5 and e.visibility='internal' and e.kind='deployment'
 and e.source_ref=$10 and e.id=(select id from evidence where ticket_id=e.ticket_id and revision=e.revision and kind='deployment'
 and source_ref=e.source_ref order by created_at desc,id desc limit 1)
 and exists(select from repair_targets x where x.id=h.target_id and x.repo_id=$11 and x.plan_id=$12)
 and h.receipt_id=$13 and h.mr_ref=$14
 and e.expires_at>clock_timestamp() and e.digest=$6 and d.release_ref=$7 and d.deployed_at=$8 and d.commit_ref=$9
 and not exists(select from deployments where repair_id=d.repair_id and environment_id=d.environment_id and deployed_at>=d.deployed_at and release_ref<>d.release_ref)`, d.RepairID, u.EnvironmentID, d.ProofID, u.TicketID, u.VersionID, digest([]any{u, d.Target, r}), r.ReleaseRef, d.DeployedAt, d.Commit, digest([]any{u, name, a.EnvironmentVersion, d.RepositoryID, d.ReleaseRef}), d.RepositoryID, u.PlanID, d.ReceiptID, d.MRRef).Scan(&ok) != nil || !ok {
			return false
		}
	}
	return true
}
