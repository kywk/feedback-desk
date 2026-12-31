package api

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every server filter must return exactly the rows a client would pick from
// the unfiltered list. This guards the list query against pruning mistakes.
// Run with: sh internal/api/test.sh TestTicketListPostgres
func TestTicketListPostgres(t *testing.T) {
	if os.Getenv("AIREDALE_TICKET_LIST_EMPTY_DB") != "1" {
		t.Skip("run sh internal/api/test.sh TestTicketListPostgres")
	}
	list, seed, org, ws := ticketFixture(t, Account{Login: "second", DisplayName: "Second", Password: token()})
	seed(fmt.Sprintf(listSeed, org, ws))

	// Four tickets share each activity time, so page breaks fall inside ties.
	read := func(query string) []object {
		t.Helper()
		var rows []object
		for cursor := ""; ; {
			page := list("limit=7" + query + cursor)
			for _, item := range page["items"].([]any) {
				rows = append(rows, item.(object))
			}
			next, more := page["nextCursor"].(string)
			if !more {
				return rows
			}
			cursor = "&cursor=" + next
			if len(rows) > 200 {
				t.Fatal("cursor does not advance")
			}
		}
	}
	ids := func(rows []object) []string {
		out := []string{}
		for _, row := range rows {
			out = append(out, row["ticketId"].(string))
		}
		return out
	}
	all := read("")
	if len(all) != 85 {
		t.Fatalf("got %d tickets", len(all))
	}
	for i := 1; i < len(all); i++ {
		before, after := all[i-1], all[i]
		at, next := before["updatedAt"].(string), after["updatedAt"].(string)
		if at < next || at == next && before["ticketId"].(string) >= after["ticketId"].(string) {
			t.Fatalf("order or duplicate at %d", i)
		}
	}
	expect := func(query string, keep func(object) bool) {
		t.Helper()
		var want []object
		for _, row := range all {
			if keep(row) {
				want = append(want, row)
			}
		}
		if len(want) == 0 || len(want) == len(all) {
			t.Fatalf("%s does not select a proper subset (%d)", query, len(want))
		}
		if got := read("&" + query); !slices.Equal(ids(got), ids(want)) {
			t.Errorf("%s: got %d tickets, want %d", query, len(got), len(want))
		}
	}
	for field, count := range map[string]int{"progress": 7, "control": 4, "sourceState": 3, "assigneeId": 2} {
		values := map[string]bool{}
		for _, row := range all {
			if v, ok := row[field].(string); ok {
				values[v] = true
			}
		}
		if len(values) != count {
			t.Fatalf("%s covers %v", field, values)
		}
		for v := range values {
			expect(field+"="+v, func(row object) bool { return row[field] == v })
		}
	}
	for _, v := range []bool{true, false} {
		expect(fmt.Sprintf("unread=%t", v), func(row object) bool { return row["unread"] == v })
	}
	// An edit replaces the original text for both display and search.
	expect("keyword=RENAMED", func(row object) bool { return strings.HasPrefix(row["summary"].(string), "renamed") })
	expect("keyword=ticket", func(row object) bool { return strings.HasPrefix(row["summary"].(string), "ticket") })
	expect("progress=analysis&keyword=renamed", func(row object) bool {
		return row["progress"] == "analysis" && strings.HasPrefix(row["summary"].(string), "renamed")
	})
}

// 84 tickets across every status, stored progress and control. Running and
// stopping attempts change the effective progress. Triggers are off because
// the rows describe states that normally need the whole workflow to reach.
const listSeed = `BEGIN;
SET LOCAL session_replication_role = replica;
CREATE TEMP TABLE seed ON COMMIT DROP AS
 SELECT n, (floor((n-1)/4)::int) AS slot, overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS id,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS item,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS visit,
 overlay(gen_random_uuid()::text placing '7' from 15)::uuid AS task,
 (SELECT array_agg(id ORDER BY id) FROM workspace_members WHERE workspace_id='%[2]s') AS members
 FROM generate_series(1,84) n;
INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at,created_at,completed_at,assignee_id)
 SELECT id,'%[1]s','%[2]s','L-'||n,'bench','ticket '||n,'synthetic','{}',
 (ARRAY['open','in_progress','waiting','reopened','resolved','closed','expired','open','open','open','open','open'])[n%%12+1],
 false,false,1,now()-slot*interval '1 hour',now()-slot*interval '1 hour',CASE WHEN n%%12 IN (4,5,6) THEN now() END,members[n%%3+1] FROM seed;
INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id)
 SELECT '%[1]s','%[2]s',s.id,b.id,'native',s.id::text,s.id FROM seed s, source_bindings b WHERE b.workspace_id='%[2]s' AND b.kind='native';
INSERT INTO tickets(organization_id,workspace_id,id,workflow_version_id,source_ref_id,receipt_id,display_key,source_revision,input_revision,progress,control,updated_at)
 SELECT '%[1]s','%[2]s',id,(SELECT active_version_id FROM workflows WHERE organization_id='%[1]s' AND workspace_id='%[2]s'),id,id,'L-'||n,'1','i1',
 (ARRAY['received','analysis','waiting_input','waiting_review','manual','repair','completed'])[n%%7+1],
 (ARRAY['active','active','awaiting_human','paused','manual_takeover'])[n%%5+1],now()-slot*interval '1 hour' FROM seed;
` + seedFirstCards + `
INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,payload,sequence)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',id,e.revision,e.kind,'bench',now(),
 jsonb_build_object('summary',e.label||n,'description','synthetic'),100000+n*10+e.revision
 FROM seed, (VALUES (1,'ticket.created','ticket ',1),(2,'ticket.updated','older ',4),(3,'ticket.updated','renamed ',4)) e(revision,kind,label,every)
 WHERE n%%e.every=0;
INSERT INTO messages(id,organization_id,workspace_id,report_id,author_ref,revision,author_kind,visibility,body,created_at)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',id,'bench',1,'team',
 CASE WHEN n%%2=0 THEN 'public' ELSE 'internal' END,'synthetic',now()-slot*interval '1 hour' FROM seed WHERE n%%3=0;
INSERT INTO read_positions(id,organization_id,workspace_id,report_id,viewer_ref,last_read_at)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,'%[1]s','%[2]s',s.id,v.ref,now()
 FROM seed s, (SELECT id::text AS ref FROM workspace_members WHERE workspace_id='%[2]s'
 UNION SELECT member_id::text FROM workspace_members WHERE workspace_id='%[2]s'
 UNION SELECT user_id::text FROM organization_members WHERE organization_id='%[1]s') v WHERE n%%2=0;
UPDATE work_items i SET processor='ai',state='waiting_agent',waiting_reason='worker',control_version=2
 FROM seed s WHERE i.id=s.item AND s.n%%7<2;
INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,work_item_id,visit_id,item_input_revision,item_control_version,subtask_key)
 SELECT '%[1]s','%[2]s',task,s.id,1,'i1','1',1,b.row_version,'pm','pm',s.item,s.visit,'i1',2,'pm' FROM seed s, source_bindings b
 WHERE b.workspace_id='%[2]s' AND b.kind='native' AND n%%7<2;
INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until,execution_ref,started_at,phase)
 SELECT '%[1]s','%[2]s',s.id,task,1,'1',1,b.row_version,'worker',now()+interval '1 hour','run-'||n,now(),
 CASE WHEN n%%4=0 THEN 'running' WHEN n%%4=1 THEN 'stopping' ELSE 'claimed' END FROM seed s, source_bindings b
 WHERE b.workspace_id='%[2]s' AND b.kind='native' AND n%%7<2;
COMMIT`
