package repair

import (
	"context"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// The adapter owns tree/parent verification. The worker owns the operation
// key and digest, including fields not visible to the Git adapter.
func (r *deliveryRun) intent(i int, l Lookup) (Lookup, error) {
	p := r.items[i]
	if l.RepositoryID != p.Target.RepositoryID || l.Branch != "repair/"+p.RepairID || l.BaseBranch != p.BaseBranch || l.BaseCommit != p.Target.BaseCommit || !oid.MatchString(l.Commit) || len(l.Commit) != len(l.BaseCommit) || l.Commit == l.BaseCommit {
		return Lookup{}, ErrStopped
	}
	l.RequestDigest = ""
	fields := []any{r.Queue.Org, r.Queue.Workspace, r.Queue.User, r.key, r.instances, r.items, i, l}
	if router, ok := r.Git.(GitRouter); ok {
		dest := router.Destination(l.RepositoryID)
		if dest.Instance == "" || dest.Instance != r.instances[i] || dest.ProjectID <= 0 {
			return Lookup{}, ErrStopped
		}
		fields = append(fields, dest)
	}
	l.RequestDigest = fingerprint(fields)
	return l, nil
}

var mrReference = regexp.MustCompile(`^[A-Za-z0-9_#!-][A-Za-z0-9_.#!-]*$`)

func validReceipt(l Lookup, v Receipt) bool {
	if v.Lookup != l {
		return false
	}
	switch v.State {
	case "recorded":
		return mrReference.MatchString(v.MRRef)
	case "accepted", "reconciling", "failed":
		return v.MRRef == ""
	}
	return false
}

func (r *deliveryRun) receipt(ctx context.Context, tx pgx.Tx, i int) (Receipt, error) {
	var v Receipt
	var key, state, digest, ref, taskState, commit, mr string
	p := r.items[i]
	err := tx.QueryRow(ctx, `select coalesce(h.receipt_id::text,''),h.state,coalesce(h.commit_ref,''),coalesce(h.mr_ref,'')
 from repair_tasks h where id=$1 for update`, p.RepairID).Scan(&key, &taskState, &commit, &mr)
	if err != nil {
		return v, err
	}
	if key == "" {
		if taskState != "reviewing" || commit != "" || mr != "" {
			return v, ErrStopped
		}
		return v, nil
	}
	err = tx.QueryRow(ctx, `select o.result,o.state,o.request_digest,coalesce(o.external_ref,'') from operation_receipts o
 join outbox_events b on b.event_key=o.operation_key and b.topic='repair.mr' and b.payload=o.result->'lookup'
 where o.id=$1 and o.operation_key=o.id::text and o.actor_ref=scope_id('app.user_id')::text
 and o.action='repair.mr' and o.target_ref=$2 and o.expected_revision=$3 for update of o,b`, key, p.RepairID, p.VersionID).Scan(&v, &state, &digest, &ref)
	if err != nil {
		return v, err
	}
	l, err := r.intent(i, v.Lookup)
	if err != nil || l != v.Lookup || key != l.OperationID || digest != l.RequestDigest || state != v.State || ref != v.MRRef || state != "pending" && !validReceipt(l, v) || state == "pending" && ref != "" {
		return v, ErrStopped
	}
	if state == "recorded" {
		if taskState != "completed" || mr != ref || commit != l.Commit {
			return v, ErrStopped
		}
	} else if taskState != "reviewing" || mr != "" || commit != "" {
		return v, ErrStopped
	}
	return v, nil
}

func (r *deliveryRun) deliver(ctx context.Context, i int) error {
	p := r.items[i]
	var current Receipt
	read := func(tx pgx.Tx) error {
		var err error
		current, err = r.receipt(ctx, tx, i)
		return err
	}
	if err := r.guardReview(ctx, false, read); err != nil {
		return err
	}
	port := r.Git
	op := current.Lookup.OperationID
	if current.State == "" {
		op = id()
	}
	if router, ok := port.(GitRouter); ok && current.State != "recorded" && current.State != "failed" {
		var err error
		port, err = router.Bind(GitSession{r, i, op, current.State == ""})
		if err != nil || port == nil {
			return ErrStopped
		}
	}
	fresh := false
	if current.State == "" {
		prepared, err := port.Prepare(ctx, p.Execution, p.Output)
		if err != nil {
			return err
		}
		if _, bound := r.Git.(GitRouter); bound {
			expected, err := r.intent(i, prepared)
			if err != nil || prepared.OperationID != op || expected != prepared {
				return ErrStopped
			}
		}
		prepared.OperationID = op
		l, err := r.intent(i, prepared)
		if err != nil {
			return err
		}
		err = r.guardReview(ctx, false, func(tx pgx.Tx) error {
			if err := read(tx); err != nil || current.State != "" {
				return err
			}
			current = Receipt{Lookup: l, State: "pending"}
			if _, err := tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),scope_id('app.user_id')::text,$2,'repair.mr',$3,$4,$5,'pending',$6)`,
				l.OperationID, l.OperationID, p.RepairID, l.RequestDigest, p.VersionID, current); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,'repair.mr',$3,now(),0,0)`, id(), l.OperationID, l); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "update repair_tasks set receipt_id=$1 where id=$2", l.OperationID, p.RepairID); err != nil {
				return err
			}
			fresh = true
			return event(ctx, tx, r.key.Run, "review", "mr.pending/"+l.OperationID)
		})
		if err != nil {
			return err
		}
	}
	original := current
	if err := r.guardReview(ctx, false, read); err != nil {
		return err
	}
	if current.Lookup != original.Lookup || current.Lookup.OperationID != op && fresh {
		return ErrStopped
	}
	if current.State == "recorded" {
		return nil
	}
	if current.State == "failed" {
		return ErrStopped
	}
	l := current.Lookup
	if router, ok := r.Git.(GitRouter); ok && !fresh && op != l.OperationID {
		var err error
		port, err = router.Bind(GitSession{r, i, l.OperationID, false})
		if err != nil || port == nil {
			return ErrStopped
		}
	}
	call := port.Lookup
	if fresh && current.State == "pending" {
		call = port.Create
	}
	result, err := call(ctx, l)
	if err != nil || !validReceipt(l, result) {
		result = Receipt{Lookup: l, State: "reconciling"}
	}
	err = r.guardReview(ctx, false, func(tx pgx.Tx) error {
		if err := read(tx); err != nil {
			return err
		}
		if current.Lookup != l || current.State == "failed" {
			return ErrStopped
		}
		if current.State == "recorded" {
			if result.State == "recorded" && current != result {
				return ErrStopped
			}
			result = current
			return nil
		}
		if _, err := tx.Exec(ctx, `update operation_receipts set result=$2,state=$3,external_ref=nullif($4,''),checked_at=clock_timestamp() where id=$1`, l.OperationID, result, result.State, result.MRRef); err != nil {
			return err
		}
		if result.State == "recorded" || result.State == "failed" {
			if _, err := tx.Exec(ctx, "update outbox_events set delivered_at=clock_timestamp() where event_key=$1", l.OperationID); err != nil {
				return err
			}
		}
		if result.State == "recorded" {
			if _, err := tx.Exec(ctx, "update repair_tasks set state='completed',commit_ref=$2,mr_ref=$3 where id=$1", p.RepairID, l.Commit, result.MRRef); err != nil {
				return err
			}
		}
		return event(ctx, tx, r.key.Run, "review", "mr."+result.State+"/"+l.OperationID)
	})
	if err != nil {
		return err
	}
	switch result.State {
	case "recorded":
		return nil
	case "failed":
		return ErrStopped
	default:
		return ErrReconciling
	}
}

// GitRouter binds an isolated adapter per target, including on lookup-only recovery.
type GitRouter interface {
	Git
	Destination(repository string) GitDestination
	Bind(GitSession) (Git, error)
}

type GitDestination struct {
	Instance, Origin, ProjectPath string
	ProjectID                     int64
}

type GitSession struct {
	run       *deliveryRun
	index     int
	operation string
	fresh     bool
}

func (s GitSession) Target() (org, user, operation string, p Passed, fresh bool) {
	r := s.run
	return r.Queue.Org, r.Queue.User, s.operation, r.items[s.index], s.fresh
}

func (s GitSession) Intent(l Lookup) (Lookup, error) {
	if l.OperationID != s.operation {
		return Lookup{}, ErrStopped
	}
	return s.run.intent(s.index, l)
}

// Check repeats the worker's live group checks. Only the original pending
// writer may spend attempts=0. A failed commit never authorizes network I/O.
func (s GitSession) Check(ctx context.Context, l Lookup, step string) error {
	r, i := s.run, s.index
	return r.guardReview(ctx, false, func(tx pgx.Tx) error {
		seal := fingerprint([]any{r.items, r.instances, r.waiver, r.Queue.User})
		var ok bool
		if r.waiver != "" {
			if err := tx.QueryRow(ctx, `select true from workflow_events where run_id=$1 and stage='review' and reason=$2
   and not exists(select from agent_tasks where work_id=$3)`, r.key.Run, "review.waived/"+r.waiver+"/"+seal, r.job.ID).Scan(&ok); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `select true from reviews v join agent_tasks t on t.id=v.task_id
   join agent_attempts a on a.task_id=t.id join operation_receipts o on o.id=a.receipt_id
   where t.work_id=$1 and t.operation_key=$2 and t.role='reviewer' and t.state='completed' and t.cancelled_at is null
   and a.state='completed' and a.lease_token=$3 and a.definition_id=$4 and o.state='recorded' and o.action='agent.dispatch'
   and v.repair_id=$5 and v.diff_digest=$6 and v.verdict='pass' and v.findings='[]'::jsonb for share of t,a,o`,
				r.job.ID, "review:"+seal, r.job.Token, r.route.Route.Definition, r.items[0].RepairID, r.items[0].Output.DiffDigest).Scan(&ok); err != nil {
				return err
			}
		}
		for n, p := range r.items {
			dest := r.Git.(GitRouter).Destination(p.Target.RepositoryID)
			if dest.Instance == "" || dest.Instance != r.instances[n] || dest.ProjectID <= 0 {
				return ErrStopped
			}
			if err := tx.QueryRow(ctx, `select true from repositories r join connection_grants g on g.id=r.grant_id
   join connections c on c.id=g.connection_id where r.id=$1 and c.instance_key=$2
   and r.locator in ($3,$3||'.git') and
   ((rtrim(c.endpoint,'/')=$4 and g.resource_ref in (r.locator,substring(r.locator from length($4)+2)))
    or (c.endpoint=r.locator and g.resource_ref=r.locator)) for share of r,g,c`,
				p.Target.RepositoryID, dest.Instance, dest.Origin+"/"+dest.ProjectPath, dest.Origin).Scan(&ok); err != nil {
				return err
			}
			v, err := r.receipt(ctx, tx, n)
			if err != nil {
				return err
			}
			if n < i && v.State != "recorded" || n > i && v.State != "" {
				return ErrStopped
			}
			if n != i {
				continue
			}
			if step == "commit" {
				if !s.fresh || l != (Lookup{}) || v.State != "" {
					return ErrStopped
				}
				continue
			}
			if l.OperationID != s.operation || v.Lookup != l || v.State == "failed" || v.State == "recorded" || step != "read" && (!s.fresh || v.State != "pending") {
				return ErrStopped
			}
			if err := tx.QueryRow(ctx, `select true from workflow_events where run_id=$1 and stage='review' and reason=$2`, r.key.Run, "mr.pending/"+s.operation).Scan(&ok); err != nil {
				return err
			}
		}
		switch step {
		case "commit", "read":
			return nil
		case "mr":
			return tx.QueryRow(ctx, `select true from outbox_events where event_key=$1 and attempts=1 and delivered_at is null and lease_token=0 and lease_until is null`, s.operation).Scan(&ok)
		case "push":
			tag, err := tx.Exec(ctx, `update outbox_events set attempts=attempts+1 where event_key=$1 and topic='repair.mr'
    and attempts=0 and delivered_at is null and lease_token=0 and lease_until is null and payload=$2`, s.operation, l)
			if err != nil || tag.RowsAffected() != 1 {
				return ErrStopped
			}
			return nil
		default:
			return ErrStopped
		}
	})
}
