#!/bin/sh
# Reuse the isolated V1 and T21 setup, replacing only the composition test.
set -eu
sed 's/R9_COMPOSE=1 .*$/R9_ATTEST=1 go test -count=1 -v .\/cmd\/collie-attest/' internal/verification/test-postgres.sh | sh -s composition
