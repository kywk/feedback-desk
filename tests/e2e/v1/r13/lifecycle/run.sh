#!/bin/sh
set -eu
unset GOROOT
L=tests/e2e/v1/r13/lifecycle
base="$HOME/workspace/tests/airedale/r13/10b"
case "$(pwd -P)" in "$HOME"/workspace/worktrees/airedale/*) ;; *) exit 1;; esac
[ "$(realpath "$base")" = "$base" ]
export D="$base" GOMODCACHE="$base/mod" GOPATH="$base/gopath" GOCACHE="$base/go-build" TMPDIR="$base/tmp"
export GOOS=linux GOARCH=arm64 CGO_ENABLED=0
export GOENV=off GOTOOLCHAIN=local GOPROXY=off
for dir in "$GOMODCACHE" "$GOPATH" "$GOCACHE" "$TMPDIR" "$D/docker"; do
    mkdir -p "$dir"
    [ "$(realpath "$dir")" = "$dir" ]
done
[ "$(go env GOVERSION)" = go1.27.5 ]
git rev-parse HEAD
case "$(docker context inspect --format '{{.Endpoints.docker.Host}}')" in unix://*) ;; *) exit 1;; esac
[ -z "${DOCKER_HOST:-}" ]
qa=$(mktemp -d "$D/build.XXXXXXXX")
echo "$qa"
python3 -B "$L/overlay.py" "$qa"
cp services/collie/db/migrations/V1__init.sql "$qa/init.sql"
cp "$L/suite.sh" "$qa/"
data=$(mktemp -d "$D/docker/pg.XXXXXXXX")
echo "$data"
cid=$(docker run --pull=never --network none -d --mount "type=bind,src=$data,dst=/var/lib/postgresql/data" --mount "type=bind,src=$qa,dst=/qa,readonly" -e PGDATA=/var/lib/postgresql/data/pg -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.11-bookworm)
echo "$cid"
trap 'docker stop "$cid" >/dev/null' EXIT
[ "$(docker inspect -f '{{range .Mounts}}{{println .Type .Source}}{{end}}' "$cid" | grep . | sort)" = "$(printf 'bind %s\n' "$qa" "$data" | sort)" ]
docker exec "$cid" timeout 240 sh /qa/suite.sh
docker stop "$cid" >/dev/null
trap - EXIT
docker rm "$cid" >/dev/null
# Both paths were newly allocated above and the container has been removed.
python3 -B - "$qa" "$data" <<'CLEAN'
import shutil, sys
for path in sys.argv[1:]:
    shutil.rmtree(path)
CLEAN
