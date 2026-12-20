#!/usr/bin/env bash
# Test an immutable candidate without switching branches or modifying its files.
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../../.." && pwd)
sha=${1:?usage: archive.sh full-sha [recheck|integration|all]}
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] && [[ "$(git -C "$root" rev-parse "$sha^{commit}")" == "$sha" ]]
mkdir -p "$root/.feedback-desk/r5-qa"
archive=$(mktemp -d "$root/.feedback-desk/r5-qa/archive-${sha:0:8}-XXXXXXXX")
git -C "$root" archive "$sha" | tar -x -C "$archive"
printf '%s\n' "$sha" > "$archive/.r5qa-base"
mkdir -p "$archive/services/collie/test/r5qa"
cp -R "$here/." "$archive/services/collie/test/r5qa/"
export R5QA_GO_CACHE="$root/.feedback-desk/r5-qa/go-build"
printf 'Private archive %s\n' "$archive"
exec "$archive/services/collie/test/r5qa/run.sh" "${2:-recheck}"
