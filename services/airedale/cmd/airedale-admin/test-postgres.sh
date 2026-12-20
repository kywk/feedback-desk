#!/bin/sh
# From the repository root. Both services use the same operations contract.
set -eu
set +x
unset GOROOT
bin=$(mktemp -d)
GOOS=linux GOARCH=$(docker version --format '{{.Server.Arch}}') CGO_ENABLED=0 \
  go build -o "$bin/" ./services/airedale/cmd/airedale-admin ./services/collie/cmd/collie-admin ./services/airedale/cmd/airedale
for svc in airedale collie; do
  export POSTGRES_PASSWORD=$(openssl rand -hex 24)
  export R2_APP_PASSWORD=$(openssl rand -hex 24)
  export R2_MIGRATOR_PASSWORD=$(openssl rand -hex 24)
  export R2_VAULT_PASSWORD=$(openssl rand -hex 24)
  cid=$(docker run --pull=never --network none -d -e POSTGRES_DB="$svc" \
    -e POSTGRES_PASSWORD -e R2_APP_PASSWORD -e R2_MIGRATOR_PASSWORD -e R2_VAULT_PASSWORD \
    -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C --auth-host=scram-sha-256" \
    -v "$PWD/deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
  echo "isolated $svc $cid"
  for i in $(seq 1 60); do
    if docker exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d "$svc" >/dev/null; then break; fi
    sleep 1
  done
  FLYWAY_PASSWORD="$R2_MIGRATOR_PASSWORD" docker run --pull=never --rm --network "container:$cid" \
    -e FLYWAY_PASSWORD -e FLYWAY_USER="${svc}_migrator" -e FLYWAY_URL="jdbc:postgresql://127.0.0.1:5432/$svc" \
    -v "$PWD/services/$svc/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 -cleanDisabled=true migrate validate >/dev/null
  docker cp "$bin/$svc-admin" "$cid:/tmp/admin"
  if [ "$svc" = airedale ]; then docker cp "$bin/airedale" "$cid:/tmp/server"; fi
  docker cp "services/$svc/db/manifest.json" "$cid:/tmp/manifest.json"
  docker exec -i "$cid" sh -eu <<'CHECK'
umask 077
cd /tmp
svc=$POSTGRES_DB
sql() { psql -XAtq -v ON_ERROR_STOP=1 -U postgres -d "$svc" -c "$1"; }
random() { head -c 32 /dev/urandom | base64; }
export DB_MANIFEST=/tmp/manifest.json
export DATABASE_URL="postgres://${svc}_app:$R2_APP_PASSWORD@127.0.0.1/$svc?sslmode=disable"
prefix=$(echo "$svc" | tr a-z A-Z)
export "${prefix}_DATABASE_URL=$DATABASE_URL"
export op_pass=$(random)
psql -Xq -v ON_ERROR_STOP=1 -U postgres -d "$svc" -v group="${svc}_account_ops" -v db="$svc" <<'SQL'
\getenv pw op_pass
SET log_min_error_statement='panic';
CREATE ROLE :"group" NOLOGIN;
CREATE ROLE synthetic LOGIN PASSWORD :'pw';
GRANT CONNECT ON DATABASE :"db" TO synthetic;
SQL
export "${prefix}_OPS_USER=synthetic" "${prefix}_OPS_PASSWORD=$op_pass"
random >initial
random >replacement
reject() {
  if "$@" >out 2>err; then exit 1; fi
  test ! -s out
  grep -qx 'account operation refused' err
}
if DB_MANIFEST=/tmp/missing ./admin bootstrap demo <initial >out 2>err; then exit 1; fi
grep -qx 'database verification failed' err
test "$(sql 'select count(*) from system_audit')" = 0
reject ./admin bootstrap demo <initial
if [ "$svc" = airedale ]; then
  if echo '{}' | ./server bootstrap >out 2>err; then exit 1; fi
  grep -q 'bootstrap refused' err
fi
test "$(sql 'select count(*) from users')" = 0
sql "grant ${svc}_account_ops to synthetic"
export "${prefix}_OPS_PASSWORD=$(random)"
reject ./admin bootstrap demo <initial
export "${prefix}_OPS_PASSWORD=$op_pass"
./admin bootstrap demo <initial >one 2>err1 & first=$!
./admin bootstrap demo <initial >two 2>err2 & second=$!
wins=0
wait "$first" && wins=$((wins+1))
wait "$second" && wins=$((wins+1))
test "$wins" = 1
test "$(cat one two | grep -Ec '^[0-9a-f-]{36}$')" = 1
test "$(sql 'select count(*) from users where platform_admin')" = 1
old=$(sql 'select password_hash from users')
sql "insert into credentials(id,user_id,kind,digest,expires_at) select '11111111-1111-7111-8111-111111111111',id,'session','synthetic',now()+interval '1 hour' from users"
sql "update users set disabled_at=now()"
export "${prefix}_RECOVERY_FILE=disabled"
reject ./admin issue-recovery demo
test ! -s disabled
sql "update users set disabled_at=null"
export "${prefix}_RECOVERY_FILE=expired"
./admin issue-recovery demo >out 2>err
test ! -s out
test ! -s err
sql "update credentials set expires_at=now()-interval '1 second' where kind='recovery'"
cat expired replacement | reject ./admin recover demo
export "${prefix}_RECOVERY_FILE=code"
./admin issue-recovery demo >out 2>err
test ! -s out
test ! -s err
test "$(stat -c %a code)" = 600
test -s code
sql "revoke ${svc}_account_ops from synthetic"
cat code replacement | reject ./admin recover demo
test "$(sql 'select password_hash from users')" = "$old"
sql "grant ${svc}_account_ops to synthetic"
cat initial replacement | reject ./admin recover demo
cat code replacement | ./admin recover demo >out 2>err
test ! -s out
test ! -s err
cat code initial | reject ./admin recover demo
test "$(sql 'select password_hash from users')" != "$old"
test "$(sql 'select count(*) from credentials where revoked_at is null')" = 0
test "$(sql "select count(*) from system_audit where actor_ref like 'pg:%' and outcome='recorded'")" = 4
test "$(sql "select count(*) from system_audit where actor_ref like 'pg:%' and outcome='denied'")" -ge 5
sql 'table system_audit' >audit
printf '%s\n' "$op_pass" "$R2_APP_PASSWORD" "$old" >>initial
sql 'select password_hash from users' >>initial
sql "select digest from credentials where kind='recovery'" >>initial
if grep -Fq -f initial -f replacement -f code -f expired audit out err one two err1 err2; then exit 1; fi
echo "$svc passed"
CHECK
  docker rm -fv "$cid" >/dev/null
done
