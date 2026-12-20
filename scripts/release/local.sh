#!/usr/bin/env bash
set +x
set -eu
umask 077
unset GOROOT

exec python3 -I "$(dirname "$0")/local.py" "$@"
