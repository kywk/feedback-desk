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

		exec("SELECT set_config('app.workspace_id',$1,true)", NewID().String())
		for _, table := range []string{"agent_rules", "agent_choices", "agent_trials", "agent_budgets", "agent_charges", "analysis_policies", "pm_results", "pm_publications", "repair_plans"} {
			empty(table)
		}
		deny("42501", "INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,'{}')", o, w)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
