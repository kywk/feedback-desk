#!/usr/bin/env bash
set +x
set -euo pipefail
unset GOROOT
umask 077
root=${AIREDALE_E2E_ROOT:-"$HOME/workspace/tests/airedale/r3"}
root=$(python3 -B -c 'import os,sys;print(os.path.realpath(sys.argv[1]))' "$root")
[[ "$root" == "$HOME/workspace/tests/airedale/"* && ! -L "$root/docker" ]] || exit 1
mkdir -p "$root/docker"
host=${DOCKER_HOST:-}
if [[ -n ${DOCKER_CONTEXT:-} || -z "$host" ]]; then
  host=$(docker context inspect "$(docker context show)" --format '{{.Endpoints.docker.Host}}')
fi
case "$host" in
  unix:///*) ;;
  *) echo "R3 requires local Docker" >&2; exit 1 ;;
esac
run=$(mktemp -d "$root/r3.XXXXXXXX")
export TMPDIR="$run"
data="$root/docker/${run##*/}"
mkdir "$data"
echo "R3 artifacts: $run"
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" GOPROXY=off GOTOOLCHAIN=local \
  "${GO:-go}" -C services/airedale build -o "$run/api" ./cmd/airedale
cp apps/airedale-cli/dist/index.js "$run/airedale.mjs"

password() { node -p "require('node:crypto').randomBytes(32).toString('hex')"; }
postgres_password=$(password)
migrator_password=$(password)
app_password=$(password)
ops_password=$(password)
acceptance="$PWD/deploy/acceptance/airedale"

# Each run owns a fresh bind directory. Never reuse an existing cluster.
pg=$(POSTGRES_PASSWORD="$postgres_password" R2_MIGRATOR_PASSWORD="$migrator_password" R2_APP_PASSWORD="$app_password" R2_VAULT_PASSWORD="$(password)" \
  docker run -d --mount "type=bind,source=$data,target=/var/lib/postgresql/data" --pull=never --network none -e POSTGRES_DB=airedale -e POSTGRES_PASSWORD \
  -e 'POSTGRES_INITDB_ARGS=--encoding=UTF8 --locale=C --auth-host=scram-sha-256' \
  -e POSTGRES_HOST_AUTH_METHOD=scram-sha-256 -e R2_MIGRATOR_PASSWORD -e R2_APP_PASSWORD -e R2_VAULT_PASSWORD \
  --mount "type=bind,source=$PWD/deploy/r2/init-roles.sh,target=/docker-entrypoint-initdb.d/01-roles.sh,readonly" \
  postgres:16.11-alpine)
trap 'docker stop "$pg" >/dev/null' EXIT
mount=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Type}}:{{.Source}}{{end}}{{end}}' "$pg")
[[ "$mount" == "bind:$data" ]] || exit 1
echo "R3 PostgreSQL: $pg"
for ((i=0; i<60; i++)); do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d airedale >/dev/null; then break; fi
  sleep 1
done
docker exec "$pg" pg_isready -q -h 127.0.0.1 -U postgres -d airedale
pg_sql() { docker exec -i "$pg" psql -X --no-password -qAt -v ON_ERROR_STOP=1 -U postgres -d airedale "$@"; }
[[ $(pg_sql < deploy/r2/preflight.sql) == empty ]] || { echo 'Expected an empty PostgreSQL 16.11 database' >&2; exit 1; }
AIREDALE_OPS_PASSWORD="$ops_password" docker exec -i -e AIREDALE_OPS_PASSWORD "$pg" \
  psql -X --no-password -q -v ON_ERROR_STOP=1 -v VERBOSITY=terse -U postgres -d airedale \
  < "$acceptance/account-ops.sql" > "$run/account-ops.log" 2>&1
FLYWAY_PASSWORD="$migrator_password" docker run --rm --pull=never --network "container:$pg" -e FLYWAY_PASSWORD \
  --mount "type=bind,source=$PWD/services/airedale/db/migrations,target=/flyway/sql,readonly" \
  flyway/flyway:13.13.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale \
  -user=airedale_migrator -cleanDisabled=true -target=1 migrate
history=$(pg_sql -c "SELECT version,success FROM flyway_schema_history")
[[ "$history" == '1|t' ]] || { echo 'Expected only successful V1' >&2; exit 1; }

docker cp "$run/api" "$pg:/tmp/api"
docker cp services/airedale/db/manifest.json "$pg:/tmp/manifest.json"
docker exec "$pg" chmod 755 /tmp/api
docker exec "$pg" chmod 644 /tmp/manifest.json
db_url="postgres://airedale_app:$app_password@127.0.0.1:5432/airedale?sslmode=disable"
api=(-u postgres -e DATABASE_URL -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_ADDR=127.0.0.1:8080)
seed=$(node --input-type=module <<'JS'
import { randomBytes } from 'node:crypto'
const account = login => ({ login, displayName: login, password: randomBytes(32).toString('hex') })
console.log(JSON.stringify({
  organization: 'R3', project: 'R3 test', slug: 'r3-test', keyPrefix: 'RQA', publicReporting: true,
  admin: account('r3-admin'), members: [account('r3-reporter'), account('r3-developer')],
}))
JS
)
bootstrap() {
  printf '%s' "$seed" | DATABASE_URL="$db_url" AIREDALE_OPS_PASSWORD="$ops_password" \
    docker exec -i "${api[@]}" -e AIREDALE_OPS_USER=airedale_qa_ops -e AIREDALE_OPS_PASSWORD "$pg" /tmp/api bootstrap
}
denial=0
bootstrap > "$run/denied.out" 2> "$run/denied.err" || denial=$?
if [[ "$denial" != 1 || -s "$run/denied.out" ]] || ! grep -q 'bootstrap refused$' "$run/denied.err"; then
  echo 'Expected bootstrap without account_ops membership to be refused' >&2
  exit 1
fi
pg_sql -c 'GRANT airedale_account_ops TO airedale_qa_ops'
boot=$(bootstrap)
[[ $(pg_sql < "$acceptance/bootstrap-audit.sql") == t ]] || { echo 'Expected authorized bootstrap and denial audit' >&2; exit 1; }
echo 'PASS R3 bootstrap authorization and audit'
DATABASE_URL="$db_url" docker exec -d "${api[@]}" "$pg" sh -c \
  'unset POSTGRES_PASSWORD R2_MIGRATOR_PASSWORD R2_APP_PASSWORD R2_VAULT_PASSWORD; exec /tmp/api >/tmp/api.log 2>&1'
for ((i=0; i<30; i++)); do
  if docker exec "$pg" wget -qO /dev/null http://127.0.0.1:8080/readyz; then break; fi
  sleep 1
done
docker exec "$pg" wget -qO /dev/null http://127.0.0.1:8080/readyz
printf '%s\n%s\n' "$seed" "$boot" | node tests/e2e/r3.mjs "$pg" "$run"
