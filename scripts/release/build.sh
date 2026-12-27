#!/bin/sh
set -eu
umask 077
unset GOROOT
exec python3 -I -B "$(dirname "$0")/build.py" "$@"
