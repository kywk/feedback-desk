package ticket

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"slices"
)

func (s *request) reporter() bool {
	actor := s.user
	if s.binding.kind != "builtin" {
		actor = s.binding.actor
	}
	return actor != "" && s.detail["reporterRef"] == actor
}

func (s *request) allowed() []string {
	builtin := s.binding.kind == "builtin"
	if one(str(s.detail, "status"), "closed cancelled") {
		if builtin {
			return []string{"reopen"}
		}
		return []string{}
	}
	c := str(s.detail, "control")
	actions := []string{"assign", "cancel"}
	if builtin {
		actions = append(actions, "close")
	}
	switch c {
	case "active":
		actions = append(actions, "pause", "takeover", "analyze")
	case "paused", "blocked":
		actions = append(actions, "takeover", "return_ai")
	case "manual_takeover":
		actions = append(actions, "return_ai")
	case "reconciling":
		actions = append(actions, "takeover", "reconcile")
	}
	return actions
}

// Revoke the lease even when its holder has not acknowledged cancellation.
// A single task cancellation fences its work item, not unrelated jobs.
func (s *request) stop(reason, task string) error {
	if e := s.exec(`update work_items w set state='cancelled',lease_owner=null,lease_until=null,
 lease_token=lease_token+1,writer_epoch=writer_epoch+1
 from workflow_runs r where r.id=w.run_id and r.ticket_id=$1
 and ($2::text='' or w.id=(select work_id from agent_tasks where id::text=$2))
 and w.state in ('pending','leased','failed','reconciling','quarantined')`, s.tid, task); e != nil {
		return e
	}
	if e := s.exec(`update agent_tasks a set state='cancelling',reason=$3
 from ticket_versions v where v.id=a.input_version_id and v.ticket_id=$1
 and ($2::text='' or a.id::text=$2) and a.state not in ('completed','failed','cancelled','cancelling')`, s.tid, task, reason); e != nil {
		return e
	}
	if task != "" {
		return nil
	}
	return s.exec(`update workflow_runs set state='cancelled',stopped_at=clock_timestamp()
 where ticket_id=$1 and state not in ('cancelled','completed','failed')`, s.tid)
}

func (s *request) control() (obj, error) {
	m := s.in
	reason := str(m, "reason")
	if s.action == "cancelTask" {
		if !fields(m, "reason", "") || reason == "" {
			return nil, bad
		}
		if e := s.check(str(s.task, "version")); e != nil {
			return nil, e
		}
		if one(str(s.task, "state"), "completed failed cancelled cancelling") {
			return nil, conflict
		}
		return s.receipt("accepted"), s.stop(reason, s.id)
	}
	if e := s.check(str(s.detail, "version")); e != nil {
		return nil, e
	}
	state, c, phase := str(s.detail, "status"), str(s.detail, "control"), str(s.detail, "progress")
	action := str(m, "action")
	if s.action == "acceptTicket" {
		outcome := str(m, "outcome")
		if !fields(m, "outcome", "comment") || !one(outcome, "resolved unresolved help") || m["comment"] != nil && str(m, "comment") == "" {
			return nil, bad
		}
		if s.binding.kind != "builtin" || one(state, "closed cancelled") {
			return nil, conflict
		}
		action = outcome
	} else {
		switch action {
		case "assign":
			if !fields(m, "action userId", "") || !valid(str(m, "userId")) {
				return nil, bad
			}
		case "close", "reopen", "cancel", "reconcile":
			if !fields(m, "action reason", "") || reason == "" {
				return nil, bad
			}
		case "pause", "takeover", "analyze", "return_ai":
			if !fields(m, "action", "") {
				return nil, bad
			}
		case "approve", "reject":
			return nil, denied
		default:
			return nil, bad
		}
		if !slices.Contains(s.allowed(), action) {
			return nil, conflict
		}
	}
	switch action {
	case "assign":
		var member string
		e := s.row(`select wm.id::text from workspace_members wm join organization_members om on om.id=wm.member_id
 join users u on u.id=om.user_id join member_roles mr on mr.member_id=wm.id
 where u.id=$1 and u.disabled_at is null and wm.state='active' and om.state='active' and mr.role in ('developer','admin') for share of wm,om,u`, m["userId"]).Scan(&member)
		if e != nil {
			return nil, e
		}
		return s.receipt("recorded"), s.exec("update tickets set assignee_id=$2 where id=$1", s.tid, member)
	case "analyze", "return_ai":
		return s.evaluate(action)
	case "reconcile":
		return s.receipt("reconciling"), nil
	case "pause":
		c = "paused"
	case "takeover":
		c, phase = "manual_takeover", "handoff"
	case "cancel":
		state, c, phase = "cancelled", "cancelled", "completed"
	case "close", "resolved":
		state, c, phase = "closed", "cancelled", "completed"
	case "reopen":
		state, c, phase = "open", "active", "intake"
	case "unresolved", "help":
		state, phase = "open", "handoff"
	}
	if e := s.stop(action, ""); e != nil {
		return nil, e
	}
	if action == "reopen" || action == "unresolved" || action == "help" {
		if e := s.advanceInput(s.op, "inputRef"); e != nil {
			return nil, e
		}
	}
	return s.receipt("recorded"), s.exec(`update tickets set status=$2,control=$3,phase=$4,
 closed_at=case when $2 in ('closed','cancelled') then clock_timestamp() end where id=$1`, s.tid, state, c, phase)
}

// Re-evaluation always starts a fresh run. Never resume a stopped lease.
func (s *request) evaluate(action string) (obj, error) {
	var policy string
	e := s.row(`select id::text from policies where enabled order by version desc limit 1 for share`).Scan(&policy)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, conflict
	}
	if e != nil {
		return nil, e
	}
	wb, e := s.workbench()
	if e != nil {
		return nil, e
	}
	if wb["aiConfigured"] != true {
		return nil, conflict
	}
	var busy bool
	if e = s.row(`select exists(select from workflow_runs where ticket_id=$1 and state in ('pending','running','waiting_input','reconciling'))
 or exists(select from agent_tasks a join ticket_versions v on v.id=a.input_version_id where v.ticket_id=$1 and a.state='cancelling')`, s.tid).Scan(&busy); e != nil {
		return nil, e
	}
	if busy {
		return nil, conflict
	}
	if action == "return_ai" {
		if e = s.advanceInput(s.op, "inputRef"); e != nil {
			return nil, e
		}
	}
	if e = s.exec("update tickets set control='active',phase='triage' where id=$1", s.tid); e != nil {
		return nil, e
	}
	job := newID()
	s.event = obj{"jobId": job}
	return s.receipt("accepted"), s.exec(`with run as (
 insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state)
 select $1,t.organization_id,t.workspace_id,t.id,v.id,$2,
 coalesce((select max(round) from workflow_runs where ticket_id=t.id),0)+1,$3,'pending'
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.id=$4
 returning *)
 insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch)
 select $5,r.organization_id,r.workspace_id,r.id,'analyze',r.version_id::text||':analyze','pending',0,clock_timestamp(),0,0,b.writer_epoch
 from run r join tickets t on t.id=r.ticket_id join source_bindings b on b.id=t.binding_id`, newID(), policy, s.op, s.tid, job)
}
