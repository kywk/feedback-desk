package verification

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"collie/internal/platform"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

var oid = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

// Rebuild the exact ordered T21 intent, including the original actor.
// A join dropping a revoked or incomplete target must invalidate the group.
func deliveries(ctx context.Context, tx pgx.Tx, s platform.Scope, u Subject) ([]Target, time.Time, error) {
	rows, err := tx.Query(ctx, `
 select (select count(*) from repair_targets where plan_id=p.id),
 f.ticket_id::text,f.version_id::text,v.source_revision,f.id::text,f.policy_id::text,b.writer_epoch,'R'||p.risk,
 x.id::text,x.repo_id::text,x.base_commit,x.allowed_paths,x.rule_version,x.deploy_order,r.base_branch,
 a.id::text,h.id::text,z.task_id::text,z.diff_id::text,z.test_report_id::text,e.reason,c.instance_key,
 o.actor_ref,o.id::text,o.request_digest,o.result,h.commit_ref,h.mr_ref,o.checked_at
 from repair_plans p join workflow_runs f on f.id=p.run_id join tickets t on t.id=f.ticket_id
 join ticket_versions v on v.id=f.version_id and v.ticket_id=t.id
 join source_bindings b on b.id=t.binding_id and b.enabled_at is not null
 join repair_targets x on x.plan_id=p.id
 join repositories r on r.id=x.repo_id join connection_grants g on g.id=r.grant_id
 join connections c on c.id=g.connection_id
 join repair_approvals a on a.target_id=x.id and a.ticket_version_id=v.id and a.plan_digest=p.digest
 and a.policy_id=f.policy_id and a.decision='approve'
 join repair_tasks h on h.target_id=x.id and h.state='completed' and h.branch='repair/'||h.id
 join repair_attempts z on z.repair_id=h.id and z.result='passed'
 join workflow_events e on e.id=z.id and e.run_id=f.id and e.stage='repair'
 join operation_receipts o on o.id=h.receipt_id and o.action='repair.mr' and o.operation_key=o.id::text
 and o.target_ref=h.id::text and o.expected_revision=v.id::text and o.state='recorded'
 and o.external_ref=h.mr_ref and o.checked_at<=clock_timestamp()
 join outbox_events q on q.event_key=o.operation_key and q.topic=o.action and q.payload=o.result->'lookup' and q.delivered_at is not null
 where p.id=$1 and p.digest=$2 and p.version=(select max(version) from repair_plans where run_id=f.id)
 and exists(select from workflow_events where run_id=f.id and stage='review' and reason='mr.recorded' and actor_ref=o.actor_ref)
 and r.mode='remote' and c.kind in ('git','gitlab') and c.enabled and g.revoked_at is null and 'read'=any(g.actions) and (c.private_workspace_id is null or c.private_workspace_id=t.workspace_id)
 and x.rule_version=(select max(version) from repository_rules where repo_id=r.id)
 and (select count(*) from repair_approvals where target_id=x.id)=1
 and (select count(*) from repair_tasks where target_id=x.id)=1
 and z.number=(select max(number) from repair_attempts where repair_id=h.id)
 order by x.deploy_order,x.id for share of h,r,g,c,b,o,q`, u.PlanID, u.PlanDigest)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	var items []repair.Passed
	var instances, digests []string
	var targets []Target
	var actor string
	var latest time.Time
	var n int
	seen := map[string]bool{}
	for rows.Next() {
		var x repair.Passed
		x.WorkspaceID = s.WorkspaceID.String()
		x.PlanID = u.PlanID
		x.PlanDigest = u.PlanDigest
		var rec struct {
			Request repair.Request
			Output  repair.Output
		}
		var raw, inst, user, d string
		var t Target
		var receipt repair.Receipt
		var checked time.Time
		y := &x.Target
		if err = rows.Scan(&n, &x.TicketID, &x.VersionID, &x.SourceRevision, &x.RunID, &x.PolicyID, &x.WriterEpoch, &x.Risk, &x.TargetID, &y.RepositoryID, &y.BaseCommit, &y.AllowedPaths, &y.RuleVersion, &y.DeployOrder, &x.BaseBranch, &x.ApprovalID, &x.RepairID, &x.TaskID, &x.DiffID, &x.ReportID, &raw, &inst, &user, &t.ReceiptID, &d, &receipt, &t.Commit, &t.MRRef, &checked); err != nil {
			return nil, latest, err
		}
		t.RepositoryID = y.RepositoryID
		t.RepairID = x.RepairID
		if json.Unmarshal([]byte(raw), &rec) != nil || seen[t.RepositoryID] || y.DeployOrder != int64(len(items)) || actor != "" && actor != user || !oid.MatchString(t.Commit) || len(t.Commit) != len(y.BaseCommit) || t.Commit == y.BaseCommit ||
			receipt != (repair.Receipt{Lookup: lookup(t, x, d), State: "recorded", MRRef: t.MRRef}) {
			return nil, latest, ErrBlocked
		}
		seen[t.RepositoryID] = true
		actor = user
		x.Request = rec.Request
		x.Output = rec.Output
		items = append(items, x)
		instances = append(instances, inst)
		targets = append(targets, t)
		digests = append(digests, d)
		if checked.After(latest) {
			latest = checked
		}
	}
	if rows.Err() != nil {
		return nil, latest, rows.Err()
	}
	if n == 0 || len(items) != n {
		return nil, latest, ErrBlocked
	}
	for i, x := range items {
		k := repair.Key{Ticket: x.TicketID, Run: x.RunID, Plan: u.PlanID, Digest: u.PlanDigest}
		if digest([]any{s.OrganizationID.String(), x.WorkspaceID, actor, k, instances, items, i, lookup(targets[i], x, "")}) != digests[i] {
			return nil, latest, ErrBlocked
		}
	}
	return targets, latest, nil
}

func lookup(t Target, x repair.Passed, d string) repair.Lookup {
	return repair.Lookup{OperationID: t.ReceiptID, RequestDigest: d, RepositoryID: t.RepositoryID, BaseBranch: x.BaseBranch, Branch: "repair/" + t.RepairID, BaseCommit: x.Target.BaseCommit, Commit: t.Commit}
}
