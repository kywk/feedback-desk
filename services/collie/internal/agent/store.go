package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Store struct {
	DB   platform.Beginner
	Auth Authority
}

func (s Store) transaction(ctx context.Context, scope platform.Scope, fn func(pgx.Tx) error) error {
	if s.Auth == nil {
		return ErrDenied
	}
	return platform.WithScope(ctx, s.DB, scope, func(tx pgx.Tx) error {
		// Match queue.Claim before taking the advisory lock. Repair guards
		// lock the workspace FOR UPDATE before tickets and work items, while
		// Apply's authority can lock the work item before checking the ticket.
		var locked bool
		if err := tx.QueryRow(ctx, "select true from workspaces where id=$1 for share", scope.WorkspaceID.String()).Scan(&locked); err != nil {
			return err
		}
		// Serialize admission and concurrency counts for this workspace.
		_, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", scope.WorkspaceID.String())
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func load(ctx context.Context, tx pgx.Tx, id string) (Task, error) {
	var t Task
	err := tx.QueryRow(ctx, `select r.result from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts r on r.id=a.receipt_id where t.id=$1 and r.action='agent.dispatch'
 order by a.number desc limit 1 for update of t,a,r`, id).Scan(&t)
	return t, err
}

// Recover is for the trusted reconciliation worker only. Never expose the
// snapshot directly to an executor. It is not a new dispatch permit.
func (s Store) Recover(ctx context.Context, scope platform.Scope, id string) (Task, error) {
	var t Task
	err := s.transaction(ctx, scope, func(tx pgx.Tx) error {
		var err error
		t, err = load(ctx, tx, id)
		if err != nil {
			return err
		}
		g, err := s.Auth.Authorize(ctx, tx, scope, t, Event{Action: "recover"})
		if err != nil {
			return err
		}
		if !g.Workspace || !g.Recovery {
			return ErrDenied
		}
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	return t, nil
}

// check locks mutable policy, provider and ticket rows until commit.
func check(ctx context.Context, tx pgx.Tx, t *Task, admit bool) error {
	p := parse(t.Input)
	var capabilities []string
	var policy, instruction, revision, ticketVersion int64
	var route Route
	route.Definition, route.Instance, route.Protocol = t.Route.Definition, t.Route.Instance, t.Route.Protocol
	err := tx.QueryRow(ctx, `select ap.kind,ap.id::text,d.target,d.capabilities,i.id::text,i.version,i.allowed_tools,i.allowed_commands,i.knowledge_refs,p.version,v.revision,r.priority,ap.row_version,x.row_version
 from ticket_versions v join tickets x on x.id=v.ticket_id and x.current_revision=v.revision
 join source_bindings b on b.id=x.binding_id and b.enabled_at is not null and b.writer_epoch=$12
 join workspaces w on w.id=x.workspace_id and w.state='active'
 join organizations o on o.id=w.organization_id and o.state='active'
 join policies p on p.workspace_id=w.id and p.enabled
 join role_routes r on r.workspace_id=w.id and r.enabled
 join agent_definitions d on d.id=r.definition_id and d.role=r.role
 join instructions i on i.id=d.instruction_id and i.role=d.role
 join ai_providers ap on ap.id=d.provider_id and ap.enabled
 join connection_grants g on g.id=ap.grant_id and g.revoked_at is null
 join connections c on c.id=g.connection_id and c.enabled
 where v.id=$1 and x.id=$2 and x.control='active' and x.closed_at is null and x.deleted_at is null
 and x.status not in ('closed','cancelled') and x.phase=$3 and p.id=$4 and d.id=$5 and d.role=$6
 and p.max_attempts >= $7 and (p.token_budget is null or p.token_budget >= $8)
 and (p.cost_limit is null or p.cost_limit >= $9::bigint/100000000::numeric)
 and $10::timestamptz <= clock_timestamp()+p.minutes*interval '1 minute'
 and (not $11 or p.max_parallel > (select count(*) from agent_attempts where ended_at is null))
 for share of x,b,w,o,p,r,ap,g,c`, t.Version, p["ticket_ref"], t.Phase, t.Policy, route.Definition, p["role"], t.Number, t.MaxTokens, t.MaxCost, t.Deadline, admit, t.WriterEpoch).Scan(&route.Source, &route.Provider, &route.Target, &capabilities, &route.Instruction, &instruction, &route.Tools, &route.Commands, &route.Knowledge, &policy, &revision, &route.Priority, &route.ProviderVersion, &ticketVersion)
	if err != nil {
		return err
	}
	if route.Source != t.Route.Source || !admit && (ticketVersion != t.TicketVersion || route.ProviderVersion != t.Route.ProviderVersion || route.Provider != t.Route.Provider || route.Instruction != t.Route.Instruction) ||
		p["policy_revision"] != strconv.FormatInt(policy, 10) || p["instruction_revision"] != strconv.FormatInt(instruction, 10) || p["input_revision"] != strconv.FormatInt(revision, 10) {
		return ErrDenied
	}
	for _, v := range t.Required {
		if !slices.Contains(capabilities, v) {
			return ErrDenied
		}
	}
	if route.Instance != "" {
		var ok bool
		err = tx.QueryRow(ctx, `select true from agent_instances where id=$1 and definition_id=$2 and revoked_at is null and credential_hash is not null
 and (not $3 or max_parallel>(select count(*) from agent_attempts where instance_id=$1 and ended_at is null)) for share`, route.Instance, route.Definition, admit).Scan(&ok)
		if err != nil {
			return err
		}
	}
	t.TicketVersion = ticketVersion
	t.Route = route
	return nil
}

// Dispatch creates exactly one permit. Retry requires the last confirmed
// failed attempt ID. Duplicate requests never return a fresh send permit.
func (s Store) Dispatch(ctx context.Context, scope platform.Scope, r Request, route Route, retry string) (Task, error) {
	t := Task{Request: r, Route: route, Number: 1, State: "dispatched"}
	if !text(r.Key) || !text(r.Authorization) || !text(r.Currency) || r.MaxTokens < 0 || r.MaxCost < 0 || r.WorkLease <= 0 || len(r.Required) == 0 {
		return Task{}, ErrInvalid
	}
	attempt, ok := parse(r.Input)["attempt_ref"].(string)
	if !ok || !text(parse(r.Input)["ticket_ref"]) || !text(parse(r.Input)["role"]) {
		return Task{}, ErrInvalid
	}
	t.Attempt = attempt
	receipt, err := uuid.NewV7()
	if err != nil {
		return Task{}, err
	}
	t.ReceiptID = receipt.String()
	err = s.transaction(ctx, scope, func(tx pgx.Tx) error {
		var old Task
		if retry != "" {
			var err error
			old, err = load(ctx, tx, r.Task)
			if err != nil {
				return err
			}
			if old.State != "failed" || old.Attempt != retry || old.Key != r.Key || old.WriterEpoch != r.WriterEpoch || old.Work != r.Work || old.Policy != r.Policy || old.Version != r.Version || old.Phase != r.Phase || old.Deadline.Before(r.Deadline.Truncate(time.Microsecond)) || old.Currency != r.Currency || old.MaxTokens != r.MaxTokens || old.MaxCost != r.MaxCost || !slices.Equal(old.Required, r.Required) || !sameInput(old.Input, r.Input) {
				return ErrConflict
			}
			t.Number, t.Tokens, t.Cost = old.Number+1, old.Tokens, old.Cost
		}
		if err := check(ctx, tx, &t, true); err != nil {
			return err
		}
		if retry != "" && t.TicketVersion != old.TicketVersion {
			return ErrConflict
		}
		g, err := s.Auth.Authorize(ctx, tx, scope, t, Event{Action: "dispatch"})
		if err != nil {
			return err
		}
		if retry != "" && old.Route.Provider == t.Route.Provider && (old.Route.ProviderVersion != t.Route.ProviderVersion || old.Route.Definition != t.Route.Definition || old.Route.Protocol != t.Route.Protocol) {
			return ErrDenied
		}
		if retry != "" && old.Route.Provider != t.Route.Provider && !(old.AllowFallback && r.AllowFallback && g.Fallback && t.Route.Priority > old.Route.Priority) {
			return ErrDenied
		}
		if retry != "" && r.AllowFallback && !old.AllowFallback {
			return ErrDenied
		}
		if !validInput(t, g) || !t.allowed(g, Event{}) || t.Tokens > t.MaxTokens || t.Cost > t.MaxCost {
			return ErrDenied
		}
		var now time.Time
		if err = tx.QueryRow(ctx, "select clock_timestamp()").Scan(&now); err != nil {
			return err
		}
		if !now.Before(t.Deadline) {
			return ErrDenied
		}
		t.renew(now)
		org, ws := scope.OrganizationID, scope.WorkspaceID
		if err = lockDispatch(ctx, tx, &t); err != nil {
			return err
		}
		if retry == "" {
			_, err = tx.Exec(ctx, `insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, t.Task, org, ws, t.Work, parse(t.Input)["role"], t.Version, t.Policy, t.Key, t.Authorization, t.Input, t.State, t.Deadline)
		} else {
			_, err = tx.Exec(ctx, "update agent_tasks set state='dispatched',reason=null where id=$1", t.Task)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 values($1,$2,$3,'agent',$4,'agent.dispatch',$5,$6,'pending',$7)`, t.ReceiptID, org, ws, t.Attempt, t.Task, fmt.Sprintf("%x", sha256.Sum256(t.Input)), t)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,instance_id,lease_token,lease_until,state,started_at,receipt_id,tokens,cost,currency)
 values($1,$2,$3,$4,$5,$6,nullif($7,'')::uuid,$8,$9,$10,clock_timestamp(),$11,$12,$13::bigint/100000000::numeric,$14)`, t.Attempt, org, ws, t.Task, t.Number, t.Route.Definition, t.Route.Instance, t.Lease, t.Until, t.State, t.ReceiptID, t.Tokens, t.Cost, t.Currency)
		return err
	})
	if err != nil {
		return Task{}, err
	}
	return t, nil
}

func lockDispatch(ctx context.Context, tx pgx.Tx, t *Task) error {
	// Read siblings in a separate statement after acquiring the work lock so
	// a concurrent dispatch that committed while we waited is visible.
	if err := tx.QueryRow(ctx, `select lease_token from work_items
 where id=$1 and state='leased' and lease_until>clock_timestamp()
 and lease_token=$2 and writer_epoch=$3 and stage=$4 for update`,
		t.Work, t.WorkLease, t.WriterEpoch, t.Phase).Scan(&t.Lease); err != nil {
		return err
	}
	var ok bool
	if t.Phase != "repair" {
		return tx.QueryRow(ctx, `select true where not exists
 (select from agent_tasks where work_id=$1 and id<>$2)`, t.Work, t.Task).Scan(&ok)
	}

	// Only a pending, approved RD target can extend this work. Its ordered
	// predecessors must match the entire set of other tasks on this lease.
	return tx.QueryRow(ctx, `with current_target as (
 select x.plan_id,x.deploy_order,x.id
 from work_items w join workflow_runs f on f.id=w.run_id
 join repair_plans p on p.run_id=f.id join repair_targets x on x.plan_id=p.id
 join repair_tasks h on h.target_id=x.id join repair_approvals a on a.target_id=x.id
 where w.id=$1 and f.version_id=$3 and f.policy_id=$4 and f.state='running' and f.stopped_at is null
 and p.version=(select max(version) from repair_plans where run_id=f.id)
 and h.state='pending' and 'repair:'||h.id::text=$5
 and $6::jsonb->>'role'='rd' and $6::jsonb->>'stage'='repair'
 and $6::jsonb->'repositories'=jsonb_build_array(x.repo_id)
 and a.id::text=$6::jsonb->>'approval_ref' and a.decision='approve'
 and a.ticket_version_id=$3 and a.policy_id=$4 and a.plan_digest=p.digest
 and (select count(*) from repair_approvals where target_id=x.id)=1
 for share of h
), previous as (
 select x.id from current_target c join repair_targets x on x.plan_id=c.plan_id
 where (x.deploy_order,x.id)<(c.deploy_order,c.id)
), siblings as (
 select id,operation_key,role,state,input_version_id,policy_id from agent_tasks where work_id=$1 and id<>$2
), passed as (
 select x.id from previous x join repair_tasks h on h.target_id=x.id
 join siblings s on s.operation_key='repair:'||h.id::text
 where h.state='reviewing' and s.role='rd' and s.state='completed' and s.input_version_id=$3 and s.policy_id=$4
 and exists(select from repair_attempts where repair_id=h.id and task_id=s.id and result='passed')
 and exists(select from agent_attempts where task_id=s.id and state='completed' and lease_token=$7)
)
 select true from current_target where (select count(*) from previous)=(select count(*) from passed)
 and (select count(*) from siblings)=(select count(*) from passed)`,
		t.Work, t.Task, t.Version, t.Policy, t.Key, t.Input, t.WorkLease).Scan(&ok)
}

func sameInput(a, b json.RawMessage) bool {
	x, y := parse(a), parse(b)
	for _, k := range []string{"attempt_ref", "instruction_revision"} {
		delete(x, k)
		delete(y, k)
	}
	u, _ := json.Marshal(x)
	v, _ := json.Marshal(y)
	return string(u) == string(v)
}

func (s Store) Apply(ctx context.Context, scope platform.Scope, id string, e Event) (Task, error) {
	var t Task
	err := s.transaction(ctx, scope, func(tx pgx.Tx) error {
		var err error
		t, err = load(ctx, tx, id)
		if err != nil {
			return err
		}
		if t.Attempt != e.Attempt || t.Route.Instance != e.Instance || t.Lease != e.Lease {
			return ErrConflict
		}
		g, err := s.Auth.Authorize(ctx, tx, scope, t, e)
		if err != nil {
			return err
		}
		if !g.Workspace || (!g.Source && !(g.Recovery && (e.Action == "cancel" || e.Action == "cancelled"))) {
			return ErrDenied
		}
		if e.Action != "cancel" && e.Action != "cancelled" {
			var live bool
			err = tx.QueryRow(ctx, `select state='leased' and lease_token=$2 and writer_epoch=$3 and lease_until>clock_timestamp() from work_items where id=$1 for share`, t.Work, t.WorkLease, t.WriterEpoch).Scan(&live)
			if err != nil {
				return err
			}
			if !live {
				g.Egress = false
			}
			if (e.Action == "found" || e.Action == "found_completed" || e.Action == "found_failed") && !g.Recovery {
				return ErrDenied
			}
			err = check(ctx, tx, &t, false)
			if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrDenied) {
				g.Egress = false
			} else if err != nil {
				return err
			}
		}
		switch e.Action {
		case "usage", "started", "found", "found_completed", "found_failed", "completed", "failed", "cancelled":
			if err = s.Auth.Verify(ctx, tx, t, e); err != nil {
				return err
			}
		}
		var now time.Time
		if err = tx.QueryRow(ctx, "select clock_timestamp()").Scan(&now); err != nil {
			return err
		}
		if err = t.advance(now, e, g); err != nil {
			return err
		}
		if e.Action == "heartbeat" && t.Route.Source == "external" && t.CanContinue() {
			tag, err := tx.Exec(ctx, `update agent_instances set last_seen_at=$1
 where id=$2 and definition_id=$3 and credential_hash is not null and revoked_at is null`, now, t.Route.Instance, t.Route.Definition)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrDenied
			}
		}
		if e.Action == "tool" && t.State == "running" {
			receipt, err := uuid.NewV7()
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state)
 values($1,$2,$3,$4,$5,$6,$7,$8,'pending') on conflict do nothing`, receipt.String(), scope.OrganizationID, scope.WorkspaceID, t.Attempt, e.OperationKey, "agent.tool."+e.Tool, e.Repository, e.ArgumentsDigest)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrConflict
			}
		}
		return save(ctx, tx, t)
	})
	if err != nil {
		return Task{}, err
	}
	return t, nil
}

func save(ctx context.Context, tx pgx.Tx, t Task) error {
	_, err := tx.Exec(ctx, `update agent_tasks set state=$2,reason=nullif($3,''),cancelled_at=case when $2='cancelled' then clock_timestamp() end where id=$1`, t.Task, t.State, t.Reason)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update agent_attempts set state=$2,external_ref=nullif($3,''),context_ref=nullif($4,''),lease_until=$5,
 tokens=$6,cost=$7::bigint/100000000::numeric,currency=$8,output=$9,ended_at=case when $10 then clock_timestamp() end where id=$1`, t.Attempt, t.State, t.External, t.Context, t.Until, t.Tokens, t.Cost, t.Currency, t.Result, t.terminal())
	if err != nil {
		return err
	}
	state := "accepted"
	switch t.State {
	case "completed", "cancelled":
		state = "recorded"
	case "failed":
		state = "failed"
	case "reconciling", "cancelling":
		state = "reconciling"
	}
	_, err = tx.Exec(ctx, `update operation_receipts set state=$2,external_ref=nullif($3,''),result=$4,checked_at=clock_timestamp() where id=$1`, t.ReceiptID, state, t.External, t)
	return err
}

// RevokeInstance fences the credential and records stop intent atomically.
// Cancellation and reclamation are confirmed separately by the worker.
func (s Store) RevokeInstance(ctx context.Context, scope platform.Scope, instance string) error {
	return s.transaction(ctx, scope, func(tx pgx.Tx) error {
		g, err := s.Auth.Authorize(ctx, tx, scope, Task{Route: Route{Instance: instance}}, Event{Action: "revoke", Instance: instance})
		if err != nil {
			return err
		}
		if !g.Workspace || !g.Revoke {
			return ErrDenied
		}
		tag, err := tx.Exec(ctx, "update agent_instances set revoked_at=coalesce(revoked_at,clock_timestamp()) where id=$1", instance)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrDenied
		}
		rows, err := tx.Query(ctx, "select task_id::text from agent_attempts where instance_id=$1 and ended_at is null", instance)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			t, err := load(ctx, tx, id)
			if err != nil {
				return err
			}
			t.cancel("instance_revoked")
			if err = save(ctx, tx, t); err != nil {
				return err
			}
		}
		return nil
	})
}
