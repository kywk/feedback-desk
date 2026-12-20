#!/bin/sh
# Run from services/airedale. No host ports, external network, or reused volumes.
set -eu
if [ "${1-}" = "--exec" ]; then
    shift
    docker cp "$1" "$pg:/tmp/platform.test"
    shift
    exec docker exec -e AIREDALE_SYNTHETIC=1 "$pg" /tmp/platform.test "$@"
fi

export GOWORK=off
name="r2-t03-airedale-$(date +%s)-$$"
echo "Isolated PostgreSQL: $name"
pg=$(docker run -d --name "$name" --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.11-alpine)
export pg
for i in $(seq 1 60); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U postgres <<'SQL'
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE DATABASE airedale;
REVOKE ALL ON DATABASE airedale FROM PUBLIC;
GRANT CONNECT ON DATABASE airedale TO airedale_migrator, airedale_app;
REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
\connect airedale
ALTER SCHEMA public OWNER TO airedale_migrator;
SQL

migrate() {
    docker run --network "container:$pg" -v "$PWD/db/migrations:/flyway/sql:ro" \
        flyway/flyway:13.13.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale \
        -user=airedale_migrator -connectRetries=0 -cleanDisabled=true migrate
}
migrate
docker restart "$pg"
migrate
CGO_ENABLED=0 GOOS=linux GOARCH="$(docker version --format '{{.Server.Arch}}')" \
    go test -count=1 -v -exec "sh $PWD/db/test.sh --exec" ./internal/platform
docker stop "$pg"
