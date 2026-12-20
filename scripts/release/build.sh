#!/bin/sh
set -eu
umask 077
unset GOROOT
exec python3 -I "$(dirname "$0")/build.py" "$@"
