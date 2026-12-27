#!/bin/sh
# Published bridges need a gateway for Docker's loopback port proxy.
# Drop the default route and root privileges before opening a listener.
set -eu
umask 077

[ "${1:-}" = isolated ] || exit 2
shift
case "${1:-}" in
    nginx|/opt/v1/bin/receiver) ;;
    *) exit 2 ;;
esac

# Check the command status separately so a failed lookup cannot pass as
# an empty route table. IPv6 is disabled by the rendered sysctls.
routes=$(ip -4 route show default)
while [ -n "$routes" ]; do
    ip -4 route del default
    routes=$(ip -4 route show default)
done
routes=$(ip -6 route show default)
[ -z "$routes" ]
[ "$(id -u v1service)" -gt 0 ]
exec su -p -s /bin/sh -c 'exec "$@"' -- v1service sh "$@"
