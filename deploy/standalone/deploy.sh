#!/bin/bash
# 在 Docker 所在主機執行，所有部署參數由維運環境提供。
set -euo pipefail
cd "$(dirname "$0")"
case ${1:-check} in check|up) ;; *) exit 2 ;; esac
: "${AIREDALE_RELEASE:?}" "${DB_CONFIG:?}" "${RUNTIME_ENV:?}" "${FLYWAY_ENV:?}"
for path in "$DB_CONFIG" "$RUNTIME_ENV" "$FLYWAY_ENV"; do
  [[ $path = /* && -f $path ]]
done
[[ $AIREDALE_RELEASE = /* ]]
(cd "$AIREDALE_RELEASE" && shasum -a 256 -c SHA256SUMS)
compose=(docker compose --env-file /dev/null -f compose.yaml)
"${compose[@]}" config --quiet
docker run --pull=never --rm --network "$DB_NETWORK" --env-file "$FLYWAY_ENV" \
  -e FLYWAY_USER=airedale_migrator -e FLYWAY_TARGET=1 -e FLYWAY_CLEAN_DISABLED=true \
  -e FLYWAY_CREATE_SCHEMAS=false -v "$AIREDALE_RELEASE/db/migrations:/flyway/sql:ro" \
  flyway/flyway:13.13.0 validate
docker run --pull=never --rm --network "$DB_NETWORK" --user "$AIREDALE_USER" --read-only \
  -v "$AIREDALE_RELEASE/bin/dbcheck:/opt/dbcheck:ro" -v "$AIREDALE_RELEASE/db/manifest.json:/opt/manifest.json:ro" \
  -v "$DB_CONFIG:/opt/database.json:ro" -v "$PWD/runtime.sh:/opt/runtime.sh:ro" \
  -v "$RUNTIME_ENV:/run/runtime.env:ro" --entrypoint /bin/sh "$AIREDALE_IMAGE" /opt/runtime.sh verify
if [[ ${1:-check} = up ]]; then
  "${compose[@]}" up -d --wait --wait-timeout 120 --pull never api web
fi
