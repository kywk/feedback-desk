#!/bin/bash
# 在 workspace 展開基準版，以預先準備的離線依賴建置。
set -euo pipefail
umask 077
unset GOROOT
root=$(cd "$(dirname "$0")/../.." && pwd -P)
sha=$(git -C "$root" rev-parse --verify "${1:-HEAD}^{commit}")
base=$(cd "${BUILD_ROOT:?}" && pwd -P)
work=$(mktemp -d "$base/build.XXXXXXXX")
echo "workspace=$work"
cd "$work"
export TMPDIR="$work/tmp" GOCACHE="$work/go-build" GOENV=off GOTOOLCHAIN=local GOPROXY=off
export GO=$(command -v go)
: "${GOMODCACHE:?}" "${PNPM_CONFIG_STORE_DIR:?}" "${PNPM_CONFIG_CACHE_DIR:?}"
mkdir -p tmp src payload/{bin,db/migrations,web}
git -C "$root" archive "$sha" | tar -xf - -C src
printf '%s\n' "$sha" > payload/REVISION
cd src
node --version | grep '^v26\.15\.'
pnpm --version | grep '^12\.30\.1$'
go version | grep ' go1.27.5 '
pnpm install --offline --frozen-lockfile
python3 -B - <<'PY'
from pathlib import Path
for path,old,new in [
    ('apps/airedale-web/src/api.ts',"fetch('/api/v1' + path", "fetch('/airedale/api/v1' + path"),
    ('apps/airedale-web/package.json','"vite build"', '"vite build --base=/airedale/"'),
]:
    p = Path(path)
    source = p.read_text()
    if source.count(old) != 1:
        raise SystemExit('請重新核對子路徑 '+path)
    p.write_text(source.replace(old,new))
PY
make build-airedale-web
export GOOS=linux GOARCH=amd64 CGO_ENABLED=0 GOFLAGS='-trimpath -buildvcs=false'
make -f Makefile -f scripts/release/build.mk build-airedale build-airedale-admin build-dbcheck
out="$work/payload"
cp services/airedale/dist/{airedale,airedale-admin} services/dbcheck/dist/dbcheck "$out/bin/"
cp services/airedale/db/manifest.json "$out/db/"
cp services/airedale/db/migrations/V1__init.sql "$out/db/migrations/"
cp -R apps/airedale-web/dist/. "$out/web/"
cd "$out"
for bin in bin/*; do file "$bin" | grep x86-64; done
grep -q 'src="/airedale/assets/' web/index.html
grep -q '/airedale/api/v1' web/assets/*.js
chmod -R u=rwX,go=rX bin db web
shasum -a 256 REVISION bin/* db/manifest.json db/migrations/* web/index.html web/assets/* > SHA256SUMS
COPYFILE_DISABLE=1 tar -czf "$work/release.tar.gz" REVISION SHA256SUMS bin db web
echo "$work/release.tar.gz"
