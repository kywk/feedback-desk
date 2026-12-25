package agentadmin

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"collie-contracts/routing"
	"collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
)

// The scheduler may enumerate a bounded set of its own site's synthetic
// samples. The original session and lease, not the scheduler, authorize Get.
func (h *Integration) pendingTrials(ctx context.Context, v Site) ([]sampleRun, error) {
	var pending []sampleRun
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		s := request{Context: ctx, Tx: tx, org: v.Organization, ws: v.Workspace, scheduled: true, action: "trial"}
		s.actor.UserID = v.ScheduleUser
		if err := s.scope(); err != nil {
			return err
		}
		if err := s.admin(); err != nil {
			return err
		}
		p, err := s.provider(v.Provider)
		if err != nil {
			return err
		}
		if p.Executor != routing.Corgi || !p.Enabled || !p.Read || !p.Cancel || p.Subproject == "" {
			return nil
		}
		rows, err := tx.Query(ctx, `select a.id::text,a.task_id::text,a.lease_token,a.lease_until,t.deadline,t.work_id::text,t.policy_id::text,
 t.authorization_digest,t.input,a.dispatch_snapshot->'route',a.dispatch_snapshot->>'sample',
 a.dispatch_snapshot->>'sessionRef',o.actor_ref,o.id::text,t.role,w.writer_epoch,d.id::text,d.version,
 x.binding_id::text,coalesce(a.external_ref,''),coalesce(a.context_ref,'')
 from agent_attempts a join agent_tasks t on t.id=a.task_id
 join agent_definitions d on d.id=a.definition_id and d.provider_id=$1 and d.role=t.role
 join operation_receipts o on o.id=a.receipt_id and o.action='agent.trial' and o.state='recorded'
 join work_items w on w.id=t.work_id and w.stage='agent_trial' and w.state='reconciling'
 join ticket_versions tv on tv.id=t.input_version_id
 join tickets x on x.id=tv.ticket_id and x.instance_key='agent-trial' and x.deleted_at is not null
 where a.trial and a.state='reconciling' and t.state=a.state and a.ended_at is null
 and a.lease_until>clock_timestamp() and a.lease_until<=t.deadline
 and a.dispatch_snapshot?'sessionRef' and a.dispatch_snapshot->>'mode'='execution'
 and o.expected_revision='"v'||d.version::text||'"' order by a.lease_until limit 16`, v.Provider)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r sampleRun
			t := &r.task
			var input object
			if err := rows.Scan(&t.Attempt, &t.Task, &t.Lease, &t.Until, &t.Deadline, &t.Work, &t.Policy, &t.Authorization, &input, &t.Route, &r.Sample, &r.credential, &r.Actor, &r.Operation, &r.role, &t.WriterEpoch, &r.Definition, &r.revision, &r.binding, &t.External, &t.Context); err != nil {
				return err
			}
			r.Organization, r.Workspace, r.Provider, r.Mode = v.Organization, v.Workspace, p.DiscoveryRequest, "execution"
			r.policyRevision, _ = input["policy_revision"].(string)
			r.instructionRevision, _ = input["instruction_revision"].(string)
			t.State, t.Required = "reconciling", []string{"text"}
			t.MaxTokens, t.MaxCost, t.Currency = v.Trial.Tokens, v.Trial.Cost, v.Trial.Currency
			t.Input, err = json.Marshal(input)
			pin := t.Route.Pin
			if err != nil || t.Route.Provider != v.Provider || t.Route.ProviderVersion != p.ProviderVersion || pin.Scope != p.Subproject || pin.Connection != p.Connection || pin.ConnectionVersion != p.ConnectionVersion || pin.Grant != p.Grant || pin.GrantVersion != p.GrantVersion || r.authorization() != t.Authorization {
				continue
			}
			pending = append(pending, r)
		}
		return rows.Err()
	})
	return pending, err
}

func (h *Integration) reconcileTrial(ctx context.Context, v Site, r sampleRun) error {
	t := r.task
	ctx, cancel := context.WithDeadline(ctx, t.Until)
	defer cancel()
	check := func(ctx context.Context) error { return h.authorized(ctx, &r, false) }
	if err := check(ctx); err != nil {
		return err
	}
	p := r.Provider
	g, err := corgi.Restore(corgi.Config{Origin: v.Endpoint, Organization: v.Organization, Workspace: v.Workspace, Provider: v.Provider, Version: p.ProviderVersion, Dir: v.Dir, PublicKey: v.PublicKey, Parent: p.Parent, Project: p.Subproject, Key: v.secret})
	if err != nil {
		return err
	}
	x, err := g.Bind(t, r.guard(check))
	if err != nil {
		return err
	}
	e, err := x.Lookup(ctx, t.Handle())
	if err != nil {
		return err
	}
	out := trialResult{event: e, verify: g.Authenticate}
	switch e.Action {
	case "found_completed":
		out.complete = true
		out.output = object{"sampleResult": e.Result, "requiresConfirmation": true}
	case "unaccepted":
	default:
		return nil
	}
	return h.finish(ctx, r, out)
}

func (h *Integration) watchTrials(ctx context.Context, v Site, failed func()) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			job, cancel := context.WithTimeout(ctx, 5*time.Second)
			pending, err := h.pendingTrials(job, v)
			if err == nil {
				for _, r := range pending {
					err = errors.Join(err, h.reconcileTrial(job, v, r))
					if job.Err() != nil {
						break
					}
				}
			}
			cancel()
			if err != nil {
				failed()
			}
		}
	}
}
