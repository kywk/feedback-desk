package repair

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
)

// Delivery is wired by the trusted review worker. Authorize runs inside RLS,
// checks current reviewer identity, route, read-only tools, egress, conditional
// Git support and per-path permissions for every target. A nonempty waiver
// must identify an explicit R1 policy decision. No external I/O in callbacks.
type Delivery struct {
	Store
	Reviewer  Reviewer
	Git       Git
	Authorize func(context.Context, pgx.Tx, []Passed) (route RD, waiver string, err error)
}

type deliveryRun struct {
	Delivery
	key       Key
	job       queue.Job
	items     []Passed
	instances []string
	waiver    string
	route     RD
}

var ErrReconciling = errors.New("MR unconfirmed: resume with the same live review lease for lookup only")

// ProcessReview accepts a claimed review job. Re-entry never repeats Create.
// On ErrReconciling retain the lease and retry, or Stop for manual handoff.
func (d Delivery) ProcessReview(ctx context.Context, k Key, j queue.Job) (err error) {
	if j.Stage != "review" || j.ID == "" || j.Ticket != k.Ticket || d.Queue.TTL <= 0 {
		return ErrStopped
	}
	r := &deliveryRun{Delivery: d, key: k, job: j}
	defer func() {
		if err != nil && !errors.Is(err, ErrReconciling) {
			c, done := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer done()
			err = errors.Join(err, d.Stop(c, k, j), d.CleanupReview(c, j))
		}
	}()
	if d.Fetch == nil || d.Authorize == nil || d.Git == nil {
		return ErrStopped
	}
	if err = r.guardReview(ctx, false, nil); err != nil {
		return err
	}
	work, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(max(time.Microsecond, min(time.Second, d.Queue.TTL/3)))
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				pulse, end := context.WithTimeout(work, d.Queue.TTL/2)
				failed := d.Queue.Heartbeat(pulse, j) != nil || r.guardReview(pulse, false, nil) != nil
				end()
				if failed {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	if err = r.review(work); err != nil {
		return err
	}
	for i := range r.items {
		if err = r.deliver(work, i); err != nil {
			return err
		}
	}
	if work.Err() != nil {
		return work.Err()
	}
	cancel()
	<-done
	return r.guardReview(ctx, true, func(tx pgx.Tx) error {
		for i := range r.items {
			receipt, e := r.receipt(ctx, tx, i)
			if e != nil || receipt.State != "recorded" {
				return errors.Join(e, ErrStopped)
			}
		}
		if _, e := tx.Exec(ctx, "update tickets set phase='deployment' where id=$1", j.Ticket); e != nil {
			return e
		}
		return event(ctx, tx, k.Run, "review", "mr.recorded")
	})
}

func fingerprint(v any) string { b, _ := json.Marshal(v); return hash(b) }

func (r *deliveryRun) guardReview(ctx context.Context, complete bool, apply func(pgx.Tx) error) error {
	if err := r.Queue.Validate(ctx, r.job); err != nil {
		return err
	}
	e, err := r.Fetch(ctx, r.key)
	if err != nil {
		return err
	}
	fn := func(tx pgx.Tx) error {
		items, err := r.CheckReview(ctx, tx, r.key, e, r.job)
		if err != nil {
			return err
		}
		route, waiver, err := r.Authorize(ctx, tx, items)
		if err != nil {
			return err
		}
		instances := make([]string, len(items))
		for i, x := range items {
			if !paths(x.Output.ChangedPaths) || len(x.Request.Checks) == 0 || !unique(x.Request.Checks) || !slices.Equal(x.Request.Checks, x.Output.PassedChecks) || x.Output.BaseCommit != x.Target.BaseCommit || waiver != "" && (x.Risk != "R1" || !checkID.MatchString(waiver)) {
				return ErrStopped
			}
			for _, p := range x.Output.ChangedPaths {
				if !slices.Contains(x.Target.AllowedPaths, p) {
					return ErrStopped
				}
			}
			var commits, mrs []string
			err = tx.QueryRow(ctx, `select c.instance_key,
 array(select path_pattern from repository_rules where repo_id=r.id and version=$2 and action='commit'),
 array(select path_pattern from repository_rules where repo_id=r.id and version=$2 and action='mr')
 from repositories r join connection_grants g on g.id=r.grant_id
 join connections c on c.id=g.connection_id
 where r.id=$1 and r.mode='remote' and g.revoked_at is null and c.enabled
 and (c.private_workspace_id is null or c.private_workspace_id=r.workspace_id)
 and c.kind in ('git','gitlab') and g.actions @> array['read','push','merge_request']
 and (select count(distinct action)=2 and bool_and(effect='allow' and 'R'||risk_floor<=$3)
 from repository_rules where repo_id=r.id and version=$2 and action in ('commit','mr')) for share of g,c`,
				x.Target.RepositoryID, x.Target.RuleVersion, x.Risk).Scan(&instances[i], &commits, &mrs)
			if err != nil {
				return err
			}
			for _, file := range x.Output.ChangedPaths {
				if !deliveryCovered(commits, file) || !deliveryCovered(mrs, file) {
					return ErrStopped
				}
			}
		}
		if r.items == nil {
			r.items, r.instances, r.waiver, r.route = items, instances, waiver, route
		} else if fingerprint(items) != fingerprint(r.items) || !slices.Equal(instances, r.instances) || waiver != r.waiver || fingerprint(route.Route) != fingerprint(r.route.Route) || route.InstructionRevision != r.route.InstructionRevision {
			return ErrStopped
		}
		if apply != nil {
			return apply(tx)
		}
		return nil
	}
	if complete {
		return r.Queue.Complete(ctx, r.job, fn)
	}
	return r.Queue.Within(ctx, fn)
}

// Match the T18 policy grammar, including ** across directories.

func deliveryCovered(patterns []string, file string) bool {
	if !fs.ValidPath(file) || file == "." || strings.ContainsAny(file, "*?[]\\:\x00") {
		return false
	}
	parts := strings.Split(file, "/")
	for _, pattern := range patterns {
		if !fs.ValidPath(pattern) || strings.ContainsAny(pattern, "?[]\\:") {
			continue
		}
		reachable := make([]bool, len(parts)+1)
		reachable[0] = true
		for segment := range strings.SplitSeq(pattern, "/") {
			if segment == "**" {
				for i := range parts {
					reachable[i+1] = reachable[i+1] || reachable[i]
				}
				continue
			}
			for i := len(parts) - 1; i >= 0; i-- {
				match, _ := path.Match(segment, parts[i])
				reachable[i+1] = reachable[i] && match
			}
			reachable[0] = false
		}
		if reachable[len(parts)] {
			return true
		}
	}
	return false
}
