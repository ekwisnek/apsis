#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${APSIS_TEST_DATABASE_URL:?Set APSIS_TEST_DATABASE_URL to a disposable PostgreSQL database ending in _test}"
# Integration tests truncate source tables. Never fall back to DATABASE_URL.
node scripts/test-database.cjs
mkdir -p test-results
set -o pipefail
go test -race -count=1 -p 1 -timeout 10m -coverprofile=test-results/go-coverage.out ./... 2>&1 | tee test-results/go-tests.log
go tool cover -func=test-results/go-coverage.out > test-results/go-coverage.txt
