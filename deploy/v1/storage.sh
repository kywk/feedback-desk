#!/bin/sh
set -eu
umask 077

bucket=airedale-attachments
mc_run() {
    timeout 20 mc --quiet --no-color "$@" 2>/dev/null
}

case "${1:-}" in
    serve)
        uid=$2
        gid=$3
        shift 3
        [ "$uid" -gt 0 ] && [ "$gid" -ge 0 ] || exit 2
        [ "$1" = minio ] && [ "$2" = server ] || exit 2
        # The launcher has already verified the run-owned bind. Never
        # chown populated storage or allow MinIO to reformat a partial run.
        contents=$(ls -A /data)
        if [ -z "$contents" ]; then
            chown "$uid:$gid" /data
            chmod 0700 /data
        else
            [ ! -L /data/.minio.sys ]
            [ ! -L /data/.minio.sys/format.json ]
            [ -f /data/.minio.sys/format.json ]
            [ -s /data/.minio.sys/format.json ]
        fi
        exec chroot --userspec="$uid:$gid" / "$@"
        ;;
    init|verify)
        [ "$#" = 2 ] && [ "$2" = "$bucket" ] || exit 2
        policy=/run/v1/storage/$bucket.json
        [ -s "$policy" ]
        password=$(cat "/run/v1/storage/$bucket.txt")
        case "$password" in
            ''|*[!0-9a-f]*) exit 1 ;;
        esac
        [ "${#password}" -ge 12 ]
        case "$MC_HOST_v1" in
            https://*@airedale-s3:9000) ;;
            *) exit 1 ;;
        esac
        mc_run ready v1 >/dev/null
        # A failed request is never evidence that a bucket is absent.
        # Provision only an empty installation. On resume use read-only
        # checks, leaving partial setup and credentials intact for review.
        buckets=$(mc_run ls v1)
        if [ -z "$buckets" ]; then
            [ "$1" = init ]
            users=$(mc_run admin user list v1)
            [ -z "$users" ]
            mc_run mb "v1/$bucket" >/dev/null
            mc_run anonymous set none "v1/$bucket" >/dev/null
            mc_run admin policy create v1 "$bucket" "$policy" >/dev/null
            mc_run admin user add v1 "$bucket" "$password" >/dev/null
            mc_run admin policy attach v1 "$bucket" --user "$bucket" >/dev/null
        fi
        access=$(mc_run anonymous get "v1/$bucket")
        case "$access" in
            *' private'|*' `private`') ;;
            *) exit 1 ;;
        esac
        info=$(mc_run admin user info v1 "$bucket")
        case "$info" in
            *"Status: enabled
PolicyName: $bucket
MemberOf: []") ;;
            *) exit 1 ;;
        esac
        export MC_HOST_app="https://$bucket:$password@airedale-s3:9000"
        mc_run stat "app/$bucket" >/dev/null
        ;;
    *) exit 2 ;;
esac
