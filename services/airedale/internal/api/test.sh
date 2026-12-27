#!/bin/sh
# Run from services/airedale. No host ports, external network, or reused volumes.
set -eu
if [ "${1-}" = "--exec" ]; then
    shift
    docker cp "$1" "$pg:/tmp/api.test"
    shift
    exec docker exec -e AIREDALE_OPS_USER=fixture_ops -e AIREDALE_OPS_PASSWORD -e AIREDALE_V07=1 -e DB_MANIFEST=/tmp/manifest.json "$pg" /tmp/api.test "$@"
fi


name="r3-t06-airedale-$(date +%s)-$$"
echo "Isolated PostgreSQL: $name"
pg=$(docker run --pull=never -d --name "$name" --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.11-alpine)
export pg
for i in $(seq 1 60); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
AIREDALE_OPS_PASSWORD=$(openssl rand -hex 24)
export AIREDALE_OPS_PASSWORD
docker exec -u postgres "$pg" sh -ec 'sed -i "1i host airedale fixture_ops 127.0.0.1/32 scram-sha-256" "$PGDATA/pg_hba.conf"; pg_ctl reload'
docker exec -i -e AIREDALE_OPS_PASSWORD "$pg" psql -X -v ON_ERROR_STOP=1 -U postgres <<'SQL'
\getenv ops_password AIREDALE_OPS_PASSWORD
CREATE ROLE airedale_account_ops NOLOGIN;
CREATE ROLE fixture_ops LOGIN PASSWORD :'ops_password' IN ROLE airedale_account_ops;
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE ROLE airedale_vault LOGIN NOINHERIT;
CREATE DATABASE airedale;
REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_vault, airedale_app, fixture_ops;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
SQL

migrate() {
    docker run --pull=never --network "container:$pg" -v "$PWD/db/migrations:/flyway/sql:ro" \
        flyway/flyway:13.13.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale \
        -user=airedale_migrator -connectRetries=0 -cleanDisabled=true migrate
}
migrate
docker cp db/manifest.json "$pg:/tmp/manifest.json"
CGO_ENABLED=0 GOOS=linux GOARCH="$(docker version --format '{{.Server.Arch}}')" \
    go test -count=1 -v -exec "sh $PWD/internal/api/test.sh --exec" ./internal/api
docker stop "$pg"
