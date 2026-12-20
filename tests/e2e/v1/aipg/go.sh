#!/bin/sh
# Serve only the two real binaries cross-built offline from this checkout.
set -eu
[ "$1 $2" = 'build -o' ] && [ "$#" = 4 ] || exit 2
case "$4" in
    ../../../cmd/collie-native) cp /qa/bin/native "$3" ;;
    .) cp /qa/bin/bridge "$3" ;;
    *) exit 2 ;;
esac
