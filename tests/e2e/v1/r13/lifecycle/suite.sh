#!/bin/sh
set -eu
export TMPDIR=/var/lib/postgresql/data/tmp
mkdir "$TMPDIR"
export PGHOST=127.0.0.1 PGUSER=postgres
until pg_isready -q; do sleep 1; done
psql -Xq -v ON_ERROR_STOP=1 -c 'create role collie_app login; create role collie_vault'
fresh() {
    createdb "$1"
    psql -Xq -v ON_ERROR_STOP=1 -1 -d "$1" -c 'create table flyway_schema_history(id int)' -f /qa/init.sql
    export LOCAL_DB="host=127.0.0.1 user=postgres dbname=$1 sslmode=disable"
}
check() {
    log="$TMPDIR/$1-${3##*/}"
    "/qa/$1" -test.run="$2" -test.v -test.timeout=60s >"$log" 2>&1 &&
        grep -Fq -- "--- PASS: $3 (" "$log" && ! grep -q -- '--- SKIP:' "$log" ||
        { echo "FAIL $3"; exit 1; }
    echo "PASS $3"
}
fresh lifecycle
export T09_FRESH=1 T21_FRESH=1 R9_COMPOSE=1
export T21_URL='host=127.0.0.1 user=collie_app dbname=lifecycle sslmode=disable'
export T09_URL="$T21_URL"
check ticket '^TestReport$' TestReport
check analysis '^TestRD$' TestRD
T23_SCOPE=$(psql -XAt -v ON_ERROR_STOP=1 -d lifecycle -c "select concat_ws('|',r.organization_id,r.workspace_id,m.user_id) from member_roles r join workspace_members w on w.id=r.member_id join organization_members m on m.id=w.member_id where r.role='admin'")
export T23_SCOPE
check review '^TestReview$/^disconnect$' TestReview/disconnect
check resolution '^TestWriteback$' TestWriteback
grep 'ticket .* i2 ' "$TMPDIR"/review-*
result=$(psql -XAt -v ON_ERROR_STOP=1 -d lifecycle <<'SQL'
select count(*) from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
join workflow_runs r on r.version_id=v.id and r.ticket_id=t.id
join acceptances a on a.run_id=r.id and a.reporter_ref=t.reporter_ref
join repair_plans p on p.run_id=r.id
where t.status='closed' and v.revision=2 and a.decision='resolved'
and (select count(*) from tickets)=1 and (select count(*) from acceptances)=1
and (select count(*) from ticket_comments where ticket_id=t.id and body='more')=1
and (select count(*) from reviews where verdict='pass')=1
and (select count(*) from repair_targets x join repair_tasks h on h.target_id=x.id
     where x.plan_id=p.id and h.mr_ref is not null and h.state='completed')=2
and (select count(*) from verifications where result='passed')=2;
SQL
)
[ "$result" = 1 ] || { echo "FAIL adoption"; exit 1; }
echo 'PASS i2 review=1 simulated_MR=2 verification=2 acceptance=1'
echo 'Independent controls'
for mode in chat_completions responses; do
    fresh "$mode"
    check openai "^TestHosted$/^$mode$" "TestHosted/$mode"
done
for mode in complete bridge_complete; do
    fresh "$mode"
    check mcp "^TestPostgres$/^$mode$" "TestPostgres/$mode"
done
for mode in bearer api_key; do
    check a2a "^TestFormal$/^$mode$" "TestFormal/$mode"
done
