#!/bin/sh
# Only start an empty tmpfs database. Preserve the container if a check fails.
set -eu
cd "$(dirname "$0")/../.."
unset GOROOT DB_MANIFEST
export GOPROXY=off
tmp=$(mktemp -d)
export GOOS=linux CGO_ENABLED=0
GOARCH=$(docker image inspect --format '{{.Architecture}}' postgres:16.11-alpine)
export GOARCH
go test -c -o "$tmp/check" ./internal/native
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export FLYWAY_PASSWORD="$(openssl rand -hex 24)"
export PGPASSWORD="$(openssl rand -hex 24)"
pg=$(docker run --pull=never -d --tmpfs /var/lib/postgresql/data --network none \
 -e POSTGRES_PASSWORD -e POSTGRES_DB=collie -e R2_VAULT_PASSWORD="$(openssl rand -hex 24)" \
 -e R2_APP_PASSWORD="$PGPASSWORD" -e R2_MIGRATOR_PASSWORD="$FLYWAY_PASSWORD" \
 -e POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C" \
 -v "$PWD/../../deploy/r2/init-roles.sh:/docker-entrypoint-initdb.d/roles.sh:ro" postgres:16.11-alpine)
echo "R7 native fixture $pg"
for i in $(seq 1 60); do
 if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
 sleep 1
done
docker run --pull=never --rm --network "container:$pg" -e FLYWAY_PASSWORD \
 -e JAVA_ARGS="-Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=1" \
 -v "$PWD/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 \
 -url=jdbc:postgresql://127.0.0.1:5432/collie -user=collie_migrator migrate validate
docker exec -i "$pg" psql -X -U postgres -d collie -v ON_ERROR_STOP=1 <<'SQL'
insert into organizations(id,slug,name,state) values('01940000-0000-7000-8000-000000000001','demo','demo','active');
insert into secrets(id,organization_id,provider,key_version,secret_ref)
select v::uuid,id,'fixture','1',v from organizations cross join (values ('01940000-0000-7000-8000-000000000002'),('01940000-0000-7000-8000-000000000003')) x(v);
SQL
docker cp "$tmp/check" "$pg:/tmp/check"
docker exec -u postgres -e PGPASSWORD -e R7_NATIVE_FRESH=1 "$pg" /tmp/check -test.v -test.timeout=20s
docker stop "$pg"
