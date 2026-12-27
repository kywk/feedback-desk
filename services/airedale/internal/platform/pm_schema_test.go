package platform

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Exercise the scoped application role inside TestWorkflow. Roll back all
// fixtures so pairing and recovery see only their own providers and tasks.
func checkPMStorage(t *testing.T, db *pgx.Conn, s Scope, ticket, report pgtype.UUID) {
	t.Helper()
	ctx := t.Context()
	rollback := errors.New("discard PM fixtures")
	err := WithScope(ctx, db, s, func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		deny := func(code, sql string, args ...any) {
			t.Helper()
			exec("SAVEPOINT rejected")
			_, err := tx.Exec(ctx, sql, args...)
			var e *pgconn.PgError
			if !errors.As(err, &e) || e.Code != code {
				t.Fatalf("%s: want %s, got %v", sql, code, err)
			}
			exec("ROLLBACK TO rejected")
			exec("RELEASE rejected")
		}
		empty := func(table string) {
			t.Helper()
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+table+")").Scan(&exists); err != nil || exists {
				t.Fatalf("unexpected access to %s: %v", table, err)
			}
		}
		o, w := s.OrganizationID, s.WorkspaceID
		provider, def := NewID(), NewID()
		exec("INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,'{}')", o, w)
		deny("23514", "UPDATE analysis_policies SET revision=3")
		exec("UPDATE analysis_policies SET revision=2")
		exec("INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol) VALUES($1,$2,$3,$4,'managed','responses')", o, w, provider, NewID())
		exec("UPDATE providers SET enabled=true,binding_state='active',sync_state='ready',connection_version=1 WHERE id=$1", provider)
		deny("42501", "UPDATE providers SET grant_id=id")
		exec("INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,instruction_revision,capabilities) VALUES($1,$2,$3,$4,'pm',1,ARRAY['text'])", o, w, def, provider)
		exec("INSERT INTO agent_rules(organization_id,workspace_id,role,phase,revision,draft) VALUES($1,$2,'pm','pm',1,'[]')", o, w)
		exec("INSERT INTO agent_choices(organization_id,workspace_id,ticket_id,role,phase,definition_id,policy_version,input_revision,control_version,source_revision) VALUES($1,$2,$3,'pm','pm',$4,1,'i1',1,'r1')", o, w, ticket, def)
		exec("INSERT INTO agent_budgets(organization_id,workspace_id,currency,max_tokens,max_cost,revision) VALUES($1,$2,'USD',10,20,1)", o, w)
		exec("INSERT INTO agent_trials(organization_id,workspace_id,attempt_id,definition_id,sample_id,status) VALUES($1,$2,$3,$4,'sample','unknown')", o, w, NewID(), def)
		var pmTask pgtype.UUID
		for _, decision := range []string{"ask", "draft"} {
			task, attempt, receipt := NewID(), NewID(), NewID()
			exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
			 VALUES($1,$2,$3,$4,1,'i1','r1',1,1,'pm',$5)`, o, w, task, ticket, decision)
			exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
			 VALUES($1,$2,$3,$4,1,'r1',1,1,'pm-worker',now()+interval '1 hour')`, o, w, attempt, task)
			exec(`INSERT INTO agent_charges(organization_id,workspace_id,attempt_id,definition_id,alias,parent_ref,subproject_ref,
			 policy_version,provider_version,provider_revision,budget_version,analysis_version,token_limit,cost_limit,currency)
			 VALUES($1,$2,$3,$4,'test','','',1,1,2,1,2,5,10,'USD')`, o, w, attempt, def)
			deny("23514", "UPDATE agent_charges SET state='settled',tokens=6 WHERE attempt_id=$1", attempt)
			exec("UPDATE agent_charges SET state='settled',tokens=3 WHERE attempt_id=$1", attempt)
			deny("23514", "UPDATE agent_charges SET state='released',tokens=NULL WHERE attempt_id=$1", attempt)
			const result = `INSERT INTO pm_results(organization_id,workspace_id,ticket_id,task_id,attempt_id,decision,result) VALUES($1,$2,$3,$4,$5,$6,'{}')`
			deny("23514", result, o, w, ticket, task, attempt, decision)
			exec("UPDATE task_attempts SET phase='running',execution_ref='pm',started_at=now() WHERE id=$1", attempt)
			exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
			 VALUES($1,$2,$3,$4,'pm','key','result',$5,'digest','recorded','{}')`, o, w, receipt, NewID(), attempt.String())
			exec("UPDATE task_attempts SET phase='committed_unacked',receipt_id=$2 WHERE id=$1", attempt, receipt)
			exec(result, o, w, ticket, task, attempt, decision)
			deny("23505", result, o, w, ticket, task, attempt, decision)
			const publish = "INSERT INTO pm_publications(organization_id,workspace_id,ticket_id,task_id,kind,receipt_id) VALUES($1,$2,$3,$4,'ask',$5)"
			const draft = "INSERT INTO message_drafts(organization_id,workspace_id,report_id,id,origin,state,body) VALUES($1,$2,$3,$4,'ai_generated','draft','sample')"
			if decision == "ask" {
				deny("42501", draft, o, w, report, task)
				deny("23514", publish, o, w, ticket, task, NewID())
				exec(publish, o, w, ticket, task, receipt)
				deny("23505", publish, o, w, ticket, task, receipt)
			} else {
				deny("23514", publish, o, w, ticket, task, receipt)
				deny("42501", draft, o, w, report, NewID())
				pmTask = task
				exec(draft, o, w, report, task)
				empty("message_drafts")
			}
		}
		deny("42501", "DELETE FROM pm_publications")
		deny("42501", "UPDATE pm_results SET result='{}'")
		// Reuse the ticket and rollback boundary after the worker-only assertions.
		member, reviewer, receipt := NewID(), NewID(), NewID()
		exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','reviewer',false)", s.UserID)
		exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", member, o, s.UserID)
		exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", reviewer, o, w, member)
		exec("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,'reviewer')", NewID(), o, w, reviewer)
		exec("UPDATE reports SET assignee_id=$1 WHERE id=$2", reviewer, report)
		deny("23514", "UPDATE reports SET assignee_id=NULL,takeover=true WHERE id=$1", report)
		exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state)
		 VALUES($1,$2,$3,$3,'reviewer','key','controlTicket',$4,'digest','pending')`, o, w, receipt, ticket.String())
		const plan = `INSERT INTO repair_plans(organization_id,workspace_id,id,ticket_id,round,source_revision,input_revision,
		 control_version,binding_version,policy_version,plan_revision,scope,bases,evidence,risk,independent_review)
		 VALUES($1,$2,$3,$4,1,'r1','i1',1,1,2,'v1','test',$5,'{"independentRef":"review"}',$6,$7)`
		const approve = `UPDATE repair_plans SET state='approved', reviewer_id=$2,receipt_id=$3,reason='checked',decided_at=now() WHERE id=$1`
		bases := `[{"repositoryId":"` + NewID().String() + `","revision":"base"}]`
		deny("23514", plan, o, w, NewID(), ticket, "[]", "R1", false)
		for _, risk := range []string{"R0", "R3", "R4"} {
			id := NewID()
			exec(plan, o, w, id, ticket, bases, risk, risk != "R3")
			deny("23514", approve, id, reviewer, receipt)
		}
		id := NewID()
		exec(plan, o, w, id, ticket, bases, "R3", true)
		deny("42501", "UPDATE repair_plans SET plan_revision='v2'")
		deny("23514", "UPDATE repair_plans SET state='approved' WHERE id=$1", id)
		exec(approve, id, reviewer, receipt)
		deny("23514", "UPDATE repair_plans SET state='rejected' WHERE id=$1", id)

		checkEngineeringStorage(t, o, w, ticket, pmTask, id, exec, deny)
		checkVerificationStorage(t, o, w, ticket, id, reviewer, exec, deny)
		checkDeliveryStorage(t, tx, o, w, ticket, id, exec, deny)

		exec("SELECT set_config('app.workspace_id',$1,true)", NewID().String())
		for _, table := range []string{"agent_rules", "agent_choices", "agent_trials", "agent_budgets", "agent_charges", "analysis_policies", "pm_results", "pm_publications", "repair_plans", "engineering_steps",
			"repair_deliveries", "repair_stops", "repair_verifications", "repair_invitations"} {
			empty(table)
		}
		deny("42501", "INSERT INTO repair_stops(organization_id,workspace_id,ticket_id,plan_id) VALUES($1,$2,$3,$4)", o, w, ticket, id)
		deny("42501", "INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,'{}')", o, w)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func checkEngineeringStorage(t *testing.T, org, workspace, ticket, pmTask, plan pgtype.UUID,
	exec func(string, ...any), deny func(string, string, ...any)) {
	t.Helper()
	const insert = `INSERT INTO engineering_steps(organization_id,workspace_id,ticket_id,pm_task_id,task_id,attempt_id,stage,snapshot,plan_id,state)
        VALUES($1,$2,$3,$4,$5,$6,$7,'{}',$8,$9)`
	const sandbox = `UPDATE engineering_steps SET state='sandbox',output='{"pass":true}' WHERE attempt_id=$1`
	const fail = "UPDATE engineering_steps SET state='failed' WHERE attempt_id=$1"
	var analysis pgtype.UUID
	for _, step := range []struct{ stage, role string }{
		{"analysis", "rd"}, {"plan", "reviewer"}, {"repair", "rd"}, {"diff", "reviewer"}, {"qa", "qa"},
	} {
		task, attempt := NewID(), NewID()
		exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
            VALUES($1,$2,$3,$4,1,'i1','r1',1,1,$5,$6)`, org, workspace, task, ticket, step.role, "eng:"+step.stage+":"+pmTask.String()+":2")
		exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
            VALUES($1,$2,$3,$4,1,'r1',1,1,'engineering-worker',now()+interval '1 hour')`, org, workspace, attempt, task)
		var pinned pgtype.UUID
		if step.stage == "repair" || step.stage == "diff" || step.stage == "qa" {
			pinned = plan
		}
		if step.stage == "analysis" {
			analysis = attempt
			deny("23514", insert, org, workspace, ticket, pmTask, task, attempt, "plan", nil, "pending")
			deny("23514", insert, org, workspace, ticket, pmTask, task, attempt, step.stage, nil, "passed")
		}
		if step.stage == "repair" {
			deny("23514", insert, org, workspace, ticket, pmTask, task, analysis, step.stage, plan, "pending")
			deny("23505", insert, org, workspace, ticket, pmTask, task, attempt, "analysis", nil, "pending")
		}
		exec(insert, org, workspace, ticket, pmTask, task, attempt, step.stage, pinned, "pending")
		if step.stage != "repair" {
			deny("23514", sandbox, attempt)
		}
		switch step.stage {
		case "analysis":
			deny("23505", insert, org, workspace, ticket, pmTask, task, attempt, "repair", plan, "pending")
			exec("UPDATE engineering_steps SET state='passed',output='{}' WHERE attempt_id=$1", attempt)
		case "plan":
			deny("23514", "UPDATE engineering_steps SET state='passed' WHERE attempt_id=$1", attempt)
			exec("UPDATE engineering_steps SET state='passed',output='{}',plan_id=$2 WHERE attempt_id=$1", attempt, plan)
		case "repair":
			exec(sandbox, attempt)
			deny("23514", "UPDATE engineering_steps SET state='passed',output='{}' WHERE attempt_id=$1", attempt)
			exec("UPDATE engineering_steps SET state='passed',proofs='[{}]' WHERE attempt_id=$1", attempt)
		case "diff", "qa":
			exec(fail, attempt)
		}
		deny("23514", "UPDATE engineering_steps SET output='{}' WHERE attempt_id=$1", attempt)
		deny("23514", `UPDATE engineering_steps SET state=CASE WHEN state='passed' THEN 'failed' ELSE 'passed' END WHERE attempt_id=$1`, attempt)
	}
	deny("42501", "UPDATE engineering_steps SET snapshot='{}'")
	deny("42501", "DELETE FROM engineering_steps")
}

func checkVerificationStorage(t *testing.T, org, workspace, ticket, plan, actor pgtype.UUID,
	exec func(string, ...any), deny func(string, string, ...any)) {
	t.Helper()
	const record = `INSERT INTO repair_verifications
		(organization_id,workspace_id,ticket_id,plan_id,environment_id,id,actor_id,mode,state,
		 deployment_digest,proof_id,evidence_digest,snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'sha256:'||repeat('a',64),$10,$11,$12)`
	environment, proof := NewID(), NewID()
	const digest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	exec(record, org, workspace, ticket, plan, environment, NewID(), actor, "inspect", "deployed", nil, nil, "{}")
	deny("23503", record, org, workspace, NewID(), plan, environment, NewID(), actor, "inspect", "deployed", nil, nil, "{}")
	deny("23514", record, org, workspace, ticket, plan, environment, NewID(), actor, "inspect", "passed", nil, nil, "{}")
	deny("23514", record, org, workspace, ticket, plan, environment, NewID(), actor, "manual", "passed", nil, digest, "{}")
	deny("23514", record, org, workspace, ticket, plan, environment, NewID(), actor, "whippet", "failed", proof, nil, "{}")
	deny("23514", record, org, workspace, ticket, plan, environment, NewID(), actor, "whippet", "failed", proof, digest, "{}")
	run := `{"proof":{"runId":"` + NewID().String() + `"}}`
	exec(record, org, workspace, ticket, plan, environment, NewID(), actor, "whippet", "failed", proof, digest, run)
	deny("23505", record, org, workspace, ticket, plan, environment, NewID(), actor, "whippet", "failed", NewID(), digest, run)
	deny("23505", record, org, workspace, ticket, plan, environment, NewID(), actor, "manual", "passed", proof, digest, "{}")
	exec(record, org, workspace, ticket, plan, environment, NewID(), actor, "manual", "passed", NewID(), digest, "{}")
	deny("42501", "UPDATE repair_verifications SET state='passed'")
	deny("42501", "DELETE FROM repair_verifications")
}

func checkDeliveryStorage(t *testing.T, tx pgx.Tx, org, workspace, ticket, plan pgtype.UUID,
	exec func(string, ...any), deny func(string, string, ...any)) {
	t.Helper()
	const repository = "INSERT INTO repositories(organization_id,workspace_id,id,mode,config) VALUES($1,$2,$3,'local','{}')"
	const intent = `INSERT INTO repair_deliveries
		(organization_id,workspace_id,ticket_id,plan_id,repository_id,id,deploy_order,branch,base_commit,head_commit,request_digest,state)
		VALUES($1,$2,$3,$4,$5,$6,$7,'repair/test',repeat('a',40),repeat('b',40),'sha256:'||repeat('c',64),$8)`
	const advance = "UPDATE repair_deliveries SET state=$2,mr_ref=$3 WHERE id=$1"
	first, second, id := NewID(), NewID(), NewID()
	exec(repository, org, workspace, first)
	exec(repository, org, workspace, second)
	deny("23503", intent, org, workspace, ticket, plan, NewID(), id, 1, "pushing")
	deny("23514", intent, org, workspace, ticket, plan, first, id, 1, "creating")
	exec(intent, org, workspace, ticket, plan, first, id, 1, "pushing")
	deny("23505", intent, org, workspace, ticket, plan, first, NewID(), 2, "pushing")
	deny("23505", intent, org, workspace, ticket, plan, second, NewID(), 1, "pushing")
	deny("42501", "UPDATE repair_deliveries SET branch='changed'")
	deny("23514", advance, id, "creating", nil)
	exec(advance, id, "pushed", nil)
	exec(advance, id, "creating", nil)
	deny("23514", advance, id, "pushed", nil)
	deny("23514", advance, id, "open", nil)
	exec(advance, id, "open", "mr-1")

	const receipt = `INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state)
		VALUES($1,$2,$3,$3,'developer',$4,'invite',$5,'digest','pending')`
	const invite = `INSERT INTO repair_invitations(organization_id,workspace_id,ticket_id,plan_id,environment_id,receipt_id,evidence_digest)
		VALUES($1,$2,$3,$4,$5,$6,'sha256:'||repeat('b',64))`
	env, original, retry := NewID(), NewID(), NewID()
	exec(receipt, org, workspace, original, "one", ticket.String())
	exec(receipt, org, workspace, retry, "two", ticket.String())
	exec(invite, org, workspace, ticket, plan, env, original)
	deny("23505", invite, org, workspace, ticket, plan, env, retry)
	deny("23505", invite, org, workspace, ticket, plan, NewID(), original)
	deny("42501", "DELETE FROM repair_invitations")

	const stop = "INSERT INTO repair_stops(organization_id,workspace_id,ticket_id,plan_id) VALUES($1,$2,$3,$4)"
	exec(stop, org, workspace, ticket, plan)
	deny("23505", stop, org, workspace, ticket, plan)
	deny("42501", "DELETE FROM repair_stops")
	deny("23514", intent, org, workspace, ticket, plan, second, NewID(), 2, "pushing")
	deny("23514", advance, id, "stopped", nil)
	exec(advance, id, "stopped", "mr-1")
	deny("23514", advance, id, "open", "mr-1")
	deny("42501", "DELETE FROM repair_deliveries")
	var version int64
	if err := tx.QueryRow(t.Context(), "SELECT row_version FROM repair_deliveries WHERE id=$1 AND state='stopped' AND mr_ref='mr-1'", id).Scan(&version); err != nil || version != 5 {
		t.Fatalf("stopped delivery version = %d, want 5: %v", version, err)
	}
}
