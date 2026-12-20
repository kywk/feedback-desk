#!/bin/sh
# The publish bridges need an IPv4 gateway for Docker's port proxy. Strip
# their default routes before the listening process starts and drop root.
set -eu
umask 077

case "$1" in
    isolated)
        shift
        while [ -n "$(ip -4 route show default)" ]; do
            ip -4 route del default
        done
        test -z "$(ip -4 route show default)"
        test -z "$(ip -6 route show default)"
        exec su -p -s /bin/sh -c 'exec "$@"' -- v1service sh "$@"
        ;;
    vault)
        # A stale socket requires operator verification. Keep it on failure.
        test ! -e "$COLLIE_VAULT_SOCKET"
        test ! -L "$COLLIE_VAULT_SOCKET"
        install -m 0600 -o v1vault -g v1shared /run/v1/bootstrap/vault.json "$COLLIE_VAULT_CONFIG"
        install -m 0500 -o v1vault -g v1shared /run/v1/start.sh /run/v1/config/start.sh
        chown v1vault:v1shared /run/v1/config /run/v1/vault
        chmod 0710 /run/v1/vault
        exec su -p -s /bin/sh -c 'exec /bin/sh /run/v1/config/start.sh vault-run' -- v1vault
        ;;
    vault-run)
        test ! -e "$COLLIE_VAULT_SOCKET"
        test ! -L "$COLLIE_VAULT_SOCKET"
        /opt/v1/bin/collie-vault &
        child=$!
        socket_id=""
        stop() {
            kill -TERM "$child" 2>/dev/null || true
            wait "$child" || true
            if [ -n "$socket_id" ] && [ -S "$COLLIE_VAULT_SOCKET" ] &&
                [ "$(stat -c '%d:%i' "$COLLIE_VAULT_SOCKET")" = "$socket_id" ]; then
                rm -- "$COLLIE_VAULT_SOCKET"
            fi
            exit 0
        }
        trap stop TERM INT
        while kill -0 "$child" 2>/dev/null; do
            if [ -z "$socket_id" ] && [ -S "$COLLIE_VAULT_SOCKET" ]; then
                socket_id=$(stat -c '%d:%i' "$COLLIE_VAULT_SOCKET")
            fi
            sleep 1
        done
        wait "$child"
        ;;
    *)
        exit 2
        ;;
esac
