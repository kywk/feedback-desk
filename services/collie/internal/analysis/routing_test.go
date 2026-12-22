package analysis

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Install a published chain, a newer draft and an unrelated projection.
// The first applicable definition can fail before or after dispatch.
func installRules(t *testing.T, db *pgx.Conn, mode, org, ws, ticket, version, provider, grant, conn, def, guide string) string {
	t.Helper()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	alt, secret := id(), id()
	run("insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'fixture','1','fixture')", secret, org)
	run("update connections set secret_id=$1", secret)
	if mode == "retry" {
		conn, grant, provider = id(), id(), id()
		run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,'llm','second','synthetic','other',true,'healthy',$3)", conn, org, secret)
		run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'test','{invoke}')", grant, org, ws, conn)
		run("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,endpoint_mode,config) values($1,$2,$3,$4,'managed',true,'responses','{}')", provider, org, ws, grant)
	}
	run(`insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'pm','other',1,'test','{text}','{}',$5)`, alt, org, ws, provider, guide)
	run(`insert into agent_rule_sets(organization_id,workspace_id,role,phase,active_version,draft_version) values($1,$2,'pm','triage',1,2)`, org, ws)
	rule := func(priority int, d, conditions string, fallback bool) {
		run(`insert into agent_rules(id,organization_id,workspace_id,role,phase,policy_version,enabled,priority,definition_id,conditions,budget,fallback)
 values($1,$2,$3,'pm','triage',1,true,$4,$5,$6,'{"tokenLimit":8,"costLimit":1000000,"currency":"USD"}',$7)`, id(), org, ws, priority, d, conditions, fallback)
	}
	rule(0, def, `{"ticketTypes":["other"]}`, false)
	conditions := `{"capabilities":["text"]}`
	if mode == "preflight" || mode == "blocked" {
		conditions = `{"capabilities":["missing"]}`
	}
	rule(1, def, conditions, mode != "blocked" && mode != "manual" && mode != "consultation")
	rule(2, alt, `{"capabilities":["text"]}`, false)
	if mode == "a2a" || mode == "consultation" || mode == "rotation" || mode == "loss" || mode == "oldCatalog" {
		run("update connections set kind='a2a',auth_scheme='bearer'")
		run("update connection_grants set actions='{invoke,discover,read,cancel}'")
		run("update ai_providers set kind='external',endpoint_mode='a2a_1.0'")
		run(`update agent_definitions set params='{"scope_ref":"test","card_digest":"card"}' where id=$1`, def)
		targetMode := "execution"
		if mode == "consultation" {
			targetMode = mode
		}
		run(`insert into ai_catalogs(id,organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref,targets,last_success_at,state)
 values($1,$2,$3,$4,2,2,3,'test',$5,now(),'ready')`, id(), org, ws, provider, []map[string]any{{"alias": "test", "mode": targetMode, "state": "available", "roles": []string{"pm"}, "capabilities": []string{"text", "read"}, "cardDigest": "card"}})
		if mode == "oldCatalog" {
			run("update secrets set key_version='2'")
		}
		return def
	}
	return alt
}

func choose(t *testing.T, db *pgx.Conn, mode, org, ws, ticket, version, provider, grant, conn, selected string) {
	t.Helper()
	var row int64
	ctx := context.Background()
	if err := db.QueryRow(ctx, "update tickets set phase=phase where id=$1 returning row_version", ticket).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if mode == "stale" {
		row--
	}
	_, err := db.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 values($1,$2,$3,'fixture','select','agent.selection',$4,'fixture','recorded',$5,now())`, id(), org, ws, ticket, map[string]any{"Choice": map[string]any{"Role": "pm", "Phase": "triage", "Input": version, "Policy": 1, "Version": row, "Definition": selected, "Provider": map[string]any{"Organization": org, "Workspace": ws, "Resource": "test", "Gateway": "test", "Executor": "managed", "Provider": provider, "Connection": conn, "Grant": grant, "ProviderVersion": 1, "ConnectionVersion": 2, "GrantVersion": 1}}})
	if err != nil {
		t.Fatal(err)
	}
}
