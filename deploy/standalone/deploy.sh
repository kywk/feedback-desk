#!/bin/bash
# 在 Docker 所在主機執行，所有部署參數由維運環境提供。
set -euo pipefail
cd "$(dirname "$0")"
action=${1-preflight}
[[ $# -le 1 ]] || exit 2
case "$action" in preflight|check|up) ;; *) echo 'usage: deploy.sh [preflight|check|up]' >&2; exit 2 ;; esac
python3 -I -B preflight.py
if [[ $action = preflight ]]; then exit 0; fi
compose=(docker compose -p "$AIREDALE_PROJECT" --env-file /dev/null -f compose.yaml)
"${compose[@]}" config --quiet
docker run --pull=never --rm --network "$DB_NETWORK" --env-file "$FLYWAY_ENV" \
  -e FLYWAY_USER=airedale_migrator -e FLYWAY_TARGET=1 -e FLYWAY_CLEAN_DISABLED=true \
  -e FLYWAY_CREATE_SCHEMAS=false -v "$AIREDALE_RELEASE/db/migrations:/flyway/sql:ro" \
  flyway/flyway:13.13.0 validate
docker run --pull=never --rm --network "$DB_NETWORK" --user "$AIREDALE_USER" --read-only \
  -v "$AIREDALE_RELEASE/bin/dbcheck:/opt/dbcheck:ro" -v "$AIREDALE_RELEASE/db/manifest.json:/opt/manifest.json:ro" \
  -v "$DB_CONFIG:/opt/database.json:ro" -v "$PWD/runtime.sh:/opt/runtime.sh:ro" \
  -v "$RUNTIME_ENV:/run/runtime.env:ro" --entrypoint /bin/sh "$AIREDALE_IMAGE" /opt/runtime.sh verify
if [[ $action = up ]]; then
  "${compose[@]}" up -d --wait --wait-timeout 120 --pull never api web
fi
