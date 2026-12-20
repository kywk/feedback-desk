#!/bin/sh
set -eu
unset GOROOT
name="r10-upload-$(date +%s)-$$"
echo "$name"
tmp=$(mktemp -d)
export GOPROXY=off
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$tmp/test" ./internal/retention
python3 -IB - <<'PY' >"$tmp/policy"
import json, runpy
policy = runpy.run_path('../../deploy/v1/render.py')['bucket_policy']
for bucket in ['collie-artifacts', 'collie-evidence']:
    assert policy(bucket)['Statement'] == [dict(Effect='Allow', Action=['s3:GetObject','s3:PutObject'], Resource=['arn:aws:s3:::'+bucket+'/*'])]
print(json.dumps(policy('airedale-attachments')))
PY
pg=$(docker run --pull=never -d --name "$name" --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.11-alpine)
for i in $(seq 1 60); do
    if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
done
docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U postgres <<'SQL'
CREATE ROLE airedale_account_ops NOLOGIN;
CREATE ROLE airedale_migrator LOGIN;
CREATE ROLE airedale_app LOGIN;
CREATE DATABASE airedale OWNER airedale_migrator;
SQL
docker run --pull=never --network "container:$pg" -v "$PWD/db/migrations:/flyway/sql:ro" flyway/flyway:13.13.0 -url=jdbc:postgresql://127.0.0.1:5432/airedale -user=airedale_migrator -cleanDisabled=true migrate
export MINIO_ROOT_USER=fixture_root
MINIO_ROOT_PASSWORD=$(openssl rand -hex 24)
AIREDALE_S3_SECRET_KEY=$(openssl rand -hex 24)
export MINIO_ROOT_PASSWORD AIREDALE_S3_SECRET_KEY
s3=$(docker run --pull=never -d --name "$name-s3" --network "container:$pg" -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD quay.io/minio/minio:RELEASE.2024-08-29T01-40-52Z server /data)
docker cp "$tmp/policy" "$s3:/tmp/policy"
docker exec -e AIREDALE_S3_SECRET_KEY "$s3" sh -ec '
export MC_HOST_test="http://$MINIO_ROOT_USER:$MINIO_ROOT_PASSWORD@127.0.0.1:9000"
timeout 30 mc ready test
mc mb test/airedale-attachments test/collie-evidence
echo synthetic | mc pipe test/collie-evidence/fixture
mc admin policy create test airedale-attachments /tmp/policy
mc admin user add test airedale-attachments "$AIREDALE_S3_SECRET_KEY"
mc admin policy attach test airedale-attachments --user airedale-attachments
' >/dev/null
docker cp "$tmp/test" "$pg:/tmp/test"
docker exec -e AIREDALE_S3_SECRET_KEY -e R10_UPLOAD_TEST=1 "$pg" /tmp/test -test.v
