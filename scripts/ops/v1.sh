#!/bin/sh
set +x
set -eu
umask 077
exec python3 -I "$(dirname "$0")/v1.py" "$@"
