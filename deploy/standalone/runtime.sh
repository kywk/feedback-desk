#!/bin/sh
# 僅接受應用程序使用的變數。私有檔為逐行 KEY=value，禁止執行其內容。
set -eu
while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
        ''|'#'*) continue ;;
        DATABASE_URL=*|AIREDALE_S3_ENDPOINT=*|AIREDALE_S3_REGION=*|AIREDALE_S3_BUCKET=*|AIREDALE_S3_ACCESS_KEY=*|AIREDALE_S3_SECRET_KEY=*) export "$line" ;;
        *) echo 'runtime.env contains an unexpected entry' >&2; exit 1 ;;
    esac
done < /run/runtime.env
: "${DATABASE_URL:?}"
if [ -n "${AIREDALE_S3_ENDPOINT:-}${AIREDALE_S3_REGION:-}${AIREDALE_S3_BUCKET:-}${AIREDALE_S3_ACCESS_KEY:-}${AIREDALE_S3_SECRET_KEY:-}" ]; then
  case "${AIREDALE_S3_ENDPOINT:?}" in https://*) ;; *) exit 1 ;; esac
  : "${AIREDALE_S3_REGION:?}" "${AIREDALE_S3_BUCKET:?}" "${AIREDALE_S3_ACCESS_KEY:?}" "${AIREDALE_S3_SECRET_KEY:?}"
else
  echo 'S3 not configured: attachments unavailable' >&2
fi
export AIREDALE_DB_CONFIG=/opt/database.json DB_MANIFEST=/opt/manifest.json AIREDALE_ADDR=0.0.0.0:8080
if [ "${1:-}" = verify ]; then exec /opt/dbcheck verify airedale "$DB_MANIFEST"; fi
exec /opt/airedale
