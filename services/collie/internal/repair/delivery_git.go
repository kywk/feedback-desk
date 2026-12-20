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
	l.RequestDigest = fingerprint([]any{r.Queue.Org, r.Queue.Workspace, r.Queue.User, r.key, r.instances, r.items, i, l})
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
	fresh := false
	if current.State == "" {
		prepared, err := r.Git.Prepare(ctx, p.Execution, p.Output)
		if err != nil {
			return err
		}
		prepared.OperationID = id()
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
	if current.Lookup != original.Lookup {
		return ErrStopped
	}
	if current.State == "recorded" {
		return nil
	}
	if current.State == "failed" {
		return ErrStopped
	}
	l := current.Lookup
	call := r.Git.Lookup
	if fresh && current.State == "pending" {
		call = r.Git.Create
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
