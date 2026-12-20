#!/bin/sh
set -eu
umask 077

case "$1" in
    serve)
        uid=$2
        gid=$3
        shift 3
        # Only prepare an empty, run-owned volume. Retain existing objects.
        if [ ! -d /data/.minio.sys ]; then
            test -z "$(ls -A /data)"
            chown "$uid:$gid" /data
            chmod 0700 /data
        fi
        exec chroot --userspec="$uid:$gid" / "$@"
        ;;
    init)
        shift
        mc_run() {
            timeout 20 mc --quiet --no-color "$@" >/dev/null 2>&1
        }
        mc_run ready v1
        for bucket in "$@"; do
            mc_run mb --ignore-existing "v1/$bucket"
            mc_run anonymous set none "v1/$bucket"
            mc_run admin policy create v1 "$bucket" "/run/v1/storage/$bucket.json"
            password=$(cat "/run/v1/storage/$bucket.txt")
            mc_run admin user add v1 "$bucket" "$password"
            # Reattachment may report "no net effect". Check the resulting
            # policy and group membership even after a successful attach.
            mc_run admin policy attach v1 "$bucket" --user "$bucket" || true
            info=$(timeout 20 mc admin user info v1 "$bucket" 2>/dev/null)
            case "$info" in
                *"PolicyName: $bucket
MemberOf: []"*) ;;
                *) exit 1 ;;
            esac
        done
        ;;
    *)
        exit 2
        ;;
esac
