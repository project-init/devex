#!/usr/bin/env bash
# Usage: scripts/test.sh
# Runs `go test ./... -v`, then, when anything failed, repeats the failed tests and packages at the bottom
# so they need no hunting through the verbose output. Exits with go test's status.
set -u

out=$(mktemp)
trap 'rm -f "$out"' EXIT

go test ./... -v 2>&1 | tee "$out"
status=${PIPESTATUS[0]}

if [ "$status" -ne 0 ]; then
  {
    echo
    echo "==================== FAILED ===================="
    grep -E '^\s*--- FAIL:' "$out" || true
    grep -E '^(FAIL\s|panic:|# )|\[build failed\]|\[setup failed\]' "$out" || true
    echo "================================================"
  } >&2
fi
exit "$status"
