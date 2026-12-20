#!/usr/bin/env bash
set -euo pipefail
unset GOROOT
umask 077
run=$(mktemp -d /tmp/airedale-r3.XXXXXXXX)
echo "R3 artifacts: $run"
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" GOPROXY=off GOTOOLCHAIN=local \
  "${GO:-go}" -C services/airedale build -o "$run/api" ./cmd/airedale
cp apps/airedale-cli/dist/index.js "$run/airedale.mjs"

# Docker allocates a new anonymous volume. Only stop our own container.
pg=$(docker run -d --pull=never --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.11-alpine)
trap 'docker stop "$pg" >/dev/null' EXIT
echo "R3 PostgreSQL: $pg"
for ((i=0; i<60; i++)); do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
docker exec -i "$pg" psql -X -h 127.0.0.1 -v ON_ERROR_STOP=1 -U postgres <<'SQL'
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE DATABASE airedale;
REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_app;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
SQL
docker run --pull=never --network "container:$pg" \
  --mount "type=bind,source=$PWD/services/airedale/db/migrations,target=/flyway/sql,readonly" \
  flyway/flyway:13.13.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale \
  -user=airedale_migrator -cleanDisabled=true -target=1 migrate
history=$(docker exec "$pg" psql -XAt -U postgres -d airedale -c \
  "SELECT version,success FROM flyway_schema_history")
[[ "$history" == '1|t' ]] || { echo 'Expected only successful V1' >&2; exit 1; }

docker cp "$run/api" "$pg:/tmp/api"
docker cp services/airedale/db/manifest.json "$pg:/tmp/manifest.json"
docker exec "$pg" chmod 755 /tmp/api
docker exec "$pg" chmod 644 /tmp/manifest.json
api=(-u postgres -e 'DATABASE_URL=postgres://airedale_app@127.0.0.1:5432/airedale?sslmode=disable'
     -e DB_MANIFEST=/tmp/manifest.json -e AIREDALE_ADDR=127.0.0.1:8080 "$pg")
seed=$(node --input-type=module <<'JS'
import { randomBytes } from 'node:crypto'
const account = login => ({ login, displayName: login, password: randomBytes(32).toString('hex') })
console.log(JSON.stringify({
  organization: 'R3', project: 'R3 test', slug: 'r3-test', keyPrefix: 'RQA', publicReporting: true,
  admin: account('r3-admin'), members: [account('r3-reporter'), account('r3-developer')],
}))
JS
)
boot=$(printf '%s' "$seed" | docker exec -i "${api[@]}" /tmp/api bootstrap)
docker exec -d "${api[@]}" sh -c 'exec /tmp/api >/tmp/api.log 2>&1'
for ((i=0; i<30; i++)); do
  if docker exec "$pg" wget -qO /dev/null http://127.0.0.1:8080/readyz; then break; fi
  sleep 1
done
docker exec "$pg" wget -qO /dev/null http://127.0.0.1:8080/readyz
printf '%s\n%s\n' "$seed" "$boot" | node tests/e2e/r3.mjs "$pg" "$run"
