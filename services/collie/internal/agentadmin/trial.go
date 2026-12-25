package agentadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"collie-contracts/routing"
	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

// No public ticket ID, prompt, repository, tool or instruction body is accepted.
type sampleRun struct {
	Trial
	task                                                        agent.Task
	role, summary, policyRevision, instructionRevision, binding string
}

func (h *Integration) permitSample(p provider, mode string) error {
	site, err := h.site(p.DiscoveryRequest)
	if err != nil || site.Trial == nil {
		return problem(403)
	}
	switch p.Executor {
	case routing.Claim:
		if mode != "execution" || site.Trial.Cost != 0 {
			return problem(422)
		}
	case routing.Managed:
		l := site.Trial
		if l.InputPrice == nil || l.OutputPrice == nil || *l.InputPrice < 0 || *l.OutputPrice < 0 {
			return problem(422)
		}
	case routing.Corgi:
		if p.Subproject == "" || len(site.PublicKey) != 32 {
			return problem(422)
		}
	case routing.ExternalA2A:
		if site.Mode != mode || mode == "execution" && len(site.PublicKey) != 32 {
			return problem(422)
		}
	default:
		return problem(422)
	}
	return nil
}

func (h *Integration) Start(ctx context.Context, t Trial) (string, error) {
	return h.start(ctx, t, Site.execute)
}

type runSample func(Site, context.Context, sampleRun, func(context.Context) error) (trialResult, error)

func (h *Integration) start(ctx context.Context, t Trial, execute runSample) (string, error) {
	site, err := h.site(t.Provider)
	if err != nil || site.Trial == nil || t.Provider.Executor == routing.Claim && (site.Trial.Cost != 0 || t.Mode != "execution") {
		return "", agent.ErrDenied
	}
	run := sampleRun{Trial: t}
	switch t.Sample {
	case "synthetic_basic":
		run.summary = "合成範例。計數器從零開始，加一後仍顯示零。請分析可能原因。"
	case "synthetic_deep":
		run.summary = "合成範例。兩個分頁同時將計數器從零加一，最後只顯示一。請分析並行更新與驗證方法。"
	default:
		return "", agent.ErrInvalid
	}
	if err = h.authorized(ctx, &run, true); err != nil {
		return "", err
	}
	if t.Provider.Executor == routing.Claim {
		return run.task.Task, nil
	}
	check := func(ctx context.Context) error { return h.authorized(ctx, &run, false) }
	job, cancel := context.WithDeadline(ctx, run.task.Deadline)
	defer cancel()
	result, sendErr := execute(site, job, run, check)
	// Never retry a committed send intent. Even a disconnected caller must
	// leave a durable, non-dispatchable attempt for reconciliation.
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if sendErr != nil || check(finish) != nil {
		result.output = nil
		result.complete = false
	}
	err = h.finish(finish, run, result)
	return run.task.Task, err
}

func (h *Integration) authorized(ctx context.Context, r *sampleRun, create bool) error {
	v, err := h.site(r.Provider)
	if err != nil || v.Trial == nil {
		return agent.ErrDenied
	}
	l := v.Trial
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		s := request{Context: ctx, Tx: tx, org: r.Organization, ws: r.Workspace, action: "trial"}
		s.actor.UserID, s.actor.CredentialID = r.Actor, r.credential
		if err := s.scope(); err != nil {
			return err
		}
		if err := s.admin(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", r.Workspace); err != nil {
			return err
		}
		receiptState := "pending"
		if r.task.State == "reconciling" {
			receiptState = "recorded"
		}
		var role, instruction, revision, alias, card string
		err := s.row(`select d.role,i.id::text,i.version::text,d.target,coalesce(d.params->>'card_digest','')
 from agent_definitions d join instructions i on i.id=d.instruction_id and i.role=d.role
 join operation_receipts o on o.id=$3 and o.actor_ref=$4 and o.action='agent.trial' and o.state=$5
 where d.id=$1 and d.version=$2 for share of o`, r.Definition, r.revision, r.Operation, r.Actor, receiptState).Scan(&role, &instruction, &revision, &alias, &card)
		if err != nil {
			return err
		}
		level := "basic"
		if r.Sample == "synthetic_deep" {
			level = "deep"
		}
		p, mode, err := s.check(role, Candidate{Definition: r.Definition, Level: level, Repos: []string{}})
		if err != nil || p.DiscoveryRequest != r.Provider || mode != r.Mode {
			return agent.ErrDenied
		}
		if p.Protocol == "a2a_1.0" && mode == "execution" {
			var ok bool
			if s.row("select actions @> array['read','cancel'] from connection_grants where id=$1", p.Grant).Scan(&ok) != nil || !ok {
				return agent.ErrDenied
			}
		}
		var policy, rev, binding string
		var epoch, minutes int64
		err = s.row(`select p.id::text,p.version::text,b.id::text,b.writer_epoch,p.minutes from policies p cross join source_bindings b
 where p.enabled and b.kind='builtin' and b.enabled_at is not null and 'read'=any(b.allowed_actions) and not b.filters?'_deleted'
 and (p.token_budget is null or p.token_budget>=$1) and (p.cost_limit is null or p.cost_limit>=$2::bigint/100000000::numeric)
 and (not $3 or p.max_parallel>(select count(*) from agent_attempts where ended_at is null))
 order by p.version desc limit 1 for share of p,b`, l.Tokens, l.Cost, create).Scan(&policy, &rev, &binding, &epoch, &minutes)
		if err != nil {
			return err
		}
		t := &r.task
		if !create {
			if t.Policy != policy || r.binding != binding || t.WriterEpoch != epoch || r.policyRevision != rev || r.role != role || t.Route.Instruction != instruction || r.instructionRevision != revision || t.Route.Target != alias || t.Route.Pin.Card != card {
				return agent.ErrDenied
			}
			var ok bool
			return s.row(`select true from agent_attempts a join agent_tasks t on t.id=a.task_id
 where a.id=$1 and a.trial and a.state=$5 and a.lease_until>clock_timestamp() and t.state=a.state and a.lease_token=$6 and a.task_id=$7 and a.ended_at is null
 and t.authorization_digest=$2 and a.receipt_id=$3 and t.input=$4::jsonb for share of a,t`, t.Attempt, t.Authorization, r.Operation, t.Input, t.State, t.Lease, t.Task).Scan(&ok)
		}
		r.role, r.binding, r.policyRevision, r.instructionRevision = role, binding, rev, revision
		t.Task, t.Attempt, t.Version, t.Work, t.Policy, t.Key = id(), id(), id(), id(), policy, "trial/"+r.Operation
		t.Lease, t.Number, t.WorkLease, t.WriterEpoch, t.State, t.ReceiptID = 1, 1, 1, epoch, "dispatched", r.Operation
		t.Deadline = time.Now().UTC().Add(18 * time.Second)
		t.Until = t.Deadline
		t.MaxTokens, t.MaxCost, t.Currency = l.Tokens, l.Cost, l.Currency
		t.Route = agent.Route{Definition: r.Definition, Instruction: instruction, Source: p.Kind, Protocol: p.Protocol, Provider: p.Provider, ProviderVersion: p.ProviderVersion, Target: alias, Pin: agent.Pin{Reason: "confirmed_sample", Level: level, Connection: p.Connection, Grant: p.Grant, ConnectionVersion: p.ConnectionVersion, GrantVersion: p.GrantVersion, Scope: p.Scope, Card: card, Candidates: []string{r.Definition}}}
		if p.Executor == routing.Claim {
			// Keep the immutable instance binding separate from agent.dispatch
			// receipts, which are the only rows the formal Store can recover.
			err = s.row(`select i.id::text from agent_instances i
 where i.definition_id=$1 and i.revoked_at is null and i.credential_hash is not null
 and exists(select from agent_definitions d where d.id=i.definition_id and 'text'=any(d.capabilities))
 and i.max_parallel>(select count(*) from agent_attempts a where a.ended_at is null
 and (a.instance_id=i.id or a.trial and a.dispatch_snapshot#>>'{route,Instance}'=i.id::text))
 order by i.id limit 1 for share of i`, r.Definition).Scan(&t.Route.Instance)
			if err != nil {
				return err
			}
			t.Deadline = time.Now().UTC().Add(time.Duration(min(minutes, 5)) * time.Minute)
			if minutes > 1 {
				t.Until = time.Now().UTC().Add(90 * time.Second)
			} else {
				t.Until = t.Deadline
			}
		}
		t.Required = []string{"text"}
		ticket := id()
		input := object{"schema_version": "1.0", "role": role, "ticket_ref": ticket, "input_revision": "1", "policy_revision": rev, "instruction_revision": revision, "task_ref": t.Task, "attempt_ref": t.Attempt, "summary": r.summary, "evidence_refs": []string{}}
		switch role {
		case "rd":
			input["stage"] = "analysis"
			input["repositories"] = []string{"synthetic-counter"}
			input["acceptance_criteria"] = []string{"increments are retained"}
		case "reviewer":
			input["requirement_ref"] = "synthetic-counter"
			input["diff_refs"] = []string{"synthetic-diff"}
			input["verification_refs"] = []string{}
		case "qa":
			input["acceptance_criteria"] = []string{"increments are retained"}
			input["run_refs"] = []string{}
		}
		t.Input, err = json.Marshal(input)
		if err != nil {
			return err
		}
		t.Authorization = r.authorization()
		return s.persistTrial(r, ticket)
	})
}

func (s *request) persistTrial(r *sampleRun, ticket string) error {
	t := r.task
	// V1 requires ticket_versions and work_items FKs. The synthetic anchor is
	// born deleted and closed. No workflow, outbox or claimable job is created.
	snapshot := object{"route": t.Route, "sample": r.Sample, "mode": r.Mode, "authorizationDigest": t.Authorization, "inputDigest": digest(string(t.Input)), "policyRevision": r.policyRevision, "tokenLimit": t.MaxTokens, "costLimit": t.MaxCost, "currency": t.Currency}
	if t.Route.Claim() || r.Provider.Executor == routing.Corgi {
		snapshot["sessionRef"] = r.credential
	}
	b := &pgx.Batch{}
	b.Queue(`insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision,closed_at,deleted_at)
 values($1,$2,$3,$4,'agent-trial',$5,$5,'synthetic','closed','completed','cancelled',1,now(),now())`, ticket, s.org, s.ws, r.binding, t.Key)
	b.Queue(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot)
 values($1,$2,$3,$4,1,'1',$5,$6,$7,'{}','{}')`, t.Version, s.org, s.ws, ticket, digest(string(t.Input)), r.Sample, r.summary)
	b.Queue(`insert into work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch)
 values($1,$2,$3,'agent_trial',$4,'reconciling',0,now(),1,1,$5)`, t.Work, s.org, s.ws, t.Key, t.WriterEpoch)
	b.Queue(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'dispatched',$11)`, t.Task, s.org, s.ws, t.Work, r.role, t.Version, t.Policy, t.Key, t.Authorization, t.Input, t.Deadline)
	b.Queue(`insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,message_id,trial,dispatch_snapshot,lease_token,lease_until,state,started_at,receipt_id)
 values($1,$2,$3,$4,1,$5,$6,true,$7,1,$8,'dispatched',now(),$9)`, t.Attempt, s.org, s.ws, t.Task, r.Definition, t.Attempt, snapshot, t.Until, r.Operation)
	for _, unit := range []string{"tokens", "cost"} {
		b.Queue(`insert into agent_usage(id,organization_id,workspace_id,attempt_id,meter_key,source,quality,unit) values($1,$2,$3,$4,$5,$6,'unknown',$5)`, id(), s.org, s.ws, t.Attempt, unit, t.Route.Source)
	}
	return s.SendBatch(s.Context, b).Close()
}

func (r sampleRun) authorization() string {
	t := r.task
	snapshot, _ := json.Marshal(t.Route)
	return hashParts(r.Actor, r.Operation, r.Sample, r.Mode, string(snapshot), string(t.Input), t.Policy, fmt.Sprint(t.WriterEpoch), fmt.Sprint(t.MaxTokens), fmt.Sprint(t.MaxCost), t.Currency)
}
