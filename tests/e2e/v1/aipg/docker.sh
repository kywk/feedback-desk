#!/bin/sh
# Only inside the isolated PG container. Each serial Go fixture owns a cluster.
set -eu
base=/var/lib/postgresql/data/fixtures
case "$1" in
run)
    [ "$*" = "run --pull=never --rm -d --tmpfs /var/lib/postgresql/data -e $8 -p 127.0.0.1::5432 postgres:16.11-alpine" ]
    case "$8" in POSTGRES_PASSWORD=?*) ;; *) exit 2 ;; esac
    dir=$(mktemp -d "$base/pg.XXXXXXXX")
    printf '%s\n' "${8#*=}" | initdb -D "$dir" --auth-host=scram-sha-256 --auth-local=trust \
        --pwfile=/dev/stdin --locale=C --encoding=UTF8 >/dev/null
    pg_ctl -D "$dir" -l "$dir/server.log" -o "-h 127.0.0.1 -p 55432" -w start >/dev/null
    basename "$dir"
    ;;
port)
    [ "$*" = "port $2 5432/tcp" ] && [ -f "$base/$2/postmaster.pid" ] || exit 2
    echo 127.0.0.1:55432
    ;;
stop)
    [ "$*" = "stop -t 1 $4" ]
    case "$4" in pg.????????) ;; *) exit 2 ;; esac
    pg_ctl -D "$base/$4" -m fast -w stop >/dev/null
    ;;
*) exit 2 ;;
esac
