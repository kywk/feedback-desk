insert into organizations(id,slug,name,state) values('01940000-0000-7000-8000-000000000001','demo','demo','active');
insert into secrets(id,organization_id,provider,key_version,secret_ref)
select v::uuid,id,'fixture','1',v from organizations cross join
(values ('01940000-0000-7000-8000-000000000002'),('01940000-0000-7000-8000-000000000003')) x(v);
