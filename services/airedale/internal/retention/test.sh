#!/bin/sh
# Storage protocol tests only. Database and S3 integration belong to isolated QA.
set -eu
unset GOROOT
cd "$(dirname "$0")/../.."
go test ./internal/retention ./internal/api ./cmd/airedale -run '^(TestRetention|TestStorageConfirmation|TestUnifiedRoutes)'
