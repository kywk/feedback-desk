package ticket

import (
	"collie/internal/queue"
	"slices"
	"strings"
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
		if builtin && s.staff {
			return []string{"reopen"}
		}
		return []string{}
	}
	c := str(s.detail, "control")
	actions := []string{}
	if c == "active" && str(s.detail, "progress") == "approval" && s.reviewer && s.Reviews != nil && s.Reviews.CanReview(s, s.access()) {
		actions = append(actions, "approve", "reject")
	}
	if !s.staff || !s.canPost {
		return actions
	}
	actions = append(actions, "assign", "cancel")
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
	if task == "" {
		version, e := s.currentVersion()
		if e != nil {
			return e
		}
		return queue.StopVersion(s, s.tx, version, reason)
	}
	if e := s.exec(`update work_items set state='cancelled',lease_owner=null,lease_until=null,lease_token=lease_token+1,writer_epoch=writer_epoch+1
 where id=(select work_id from agent_tasks where id=$1) and state in ('pending','leased','failed','reconciling','quarantined')`, task); e != nil {
		return e
	}
	return s.exec(`update agent_tasks set state='cancelling',reason=$2 where id=$1`, task, reason)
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
		return s.receipt("recorded"), nil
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
			if !fields(m, "action planId planRevision policyRevision reason", "") || !valid(str(m, "planId")) || strings.TrimSpace(reason) == "" || strings.TrimSpace(str(m, "planRevision")) == "" || strings.TrimSpace(str(m, "policyRevision")) == "" {
				return nil, bad
			}
			if !s.reviewer || s.Reviews == nil {
				return nil, denied
			}
			err := s.Reviews.Decide(s, s.access(), ReviewRequest{Action: action, PlanID: str(m, "planId"), PlanRevision: str(m, "planRevision"), PolicyRevision: str(m, "policyRevision"), Reason: reason})
			return s.receipt("recorded"), err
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
	case "close":
		state, c, phase = "closed", "cancelled", "completed"
	case "reopen":
		state, c, phase = "open", "active", "intake"
	}
	if e := s.stop(action, ""); e != nil {
		return nil, e
	}
	if action == "reopen" {
		if e := s.advanceInput(s.op, "inputRef"); e != nil {
			return nil, e
		}
	}
	if err := s.exec(`update tickets set status=$2,control=$3,phase=$4,
 closed_at=case when $2 in ('closed','cancelled') then clock_timestamp() end where id=$1`, s.tid, state, c, phase); err != nil {
		return nil, err
	}
	if action == "reopen" {
		sc, err := s.scope()
		if err != nil {
			return nil, err
		}
		return s.receipt("recorded"), reopen(s, s.tx, sc, s.Lifecycle, s.tid)
	}
	return s.receipt("recorded"), nil
}

// Re-evaluation always starts a fresh run. Never resume a stopped lease.
func (s *request) evaluate(action string) (obj, error) {
	wb, e := s.workbench()
	if e != nil {
		return nil, e
	}
	if wb["aiConfigured"] != true {
		return nil, conflict
	}
	var busy, previous bool
	if e = s.row(`select exists(select from workflow_runs where ticket_id=$1 and state in ('pending','running','waiting_input','reconciling'))
 or exists(select from agent_tasks a join ticket_versions v on v.id=a.input_version_id where v.ticket_id=$1 and a.state='cancelling'),
 exists(select from workflow_runs r join ticket_versions v on v.id=r.version_id join tickets t on t.id=v.ticket_id
 where t.id=$1 and v.revision=t.current_revision)`, s.tid).Scan(&busy, &previous); e != nil {
		return nil, e
	}
	if busy {
		return nil, conflict
	}
	if previous && action == "analyze" {
		if e = s.stop(action, ""); e != nil {
			return nil, e
		}
	}
	if action == "return_ai" || previous {
		if e = s.advanceInput(s.op, "inputRef"); e != nil {
			return nil, e
		}
	}
	if e = s.exec("update tickets set control='active',phase='triage' where id=$1", s.tid); e != nil {
		return nil, e
	}
	version, e := s.currentVersion()
	if e != nil {
		return nil, e
	}
	job, e := queue.ScheduleAnalysis(s, s.tx, version, s.op)
	if e != nil {
		return nil, e
	}
	if job == "" {
		return nil, conflict
	}
	s.event = obj{"jobId": job}
	return s.receipt("accepted"), nil
}

func (s *request) currentVersion() (string, error) {
	var version string
	err := s.row(`select v.id::text from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.id=$1`, s.tid).Scan(&version)
	return version, err
}
