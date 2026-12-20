begin;
insert into cases(id,organization_id,workspace_id,title,state)
 select id,organization_id,workspace_id,'shared','open' from repair_plans;
update repair_plans set case_id=id;
insert into case_links(id,organization_id,workspace_id,case_id,ticket_id,confirmed_by_id)
 select p.id,p.organization_id,p.workspace_id,p.case_id,w.ticket_id,m.id
 from repair_plans p join workflow_runs w on w.id=p.run_id
 join workspace_members m on m.workspace_id=p.workspace_id;
commit;
