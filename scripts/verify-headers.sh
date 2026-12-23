#!/usr/bin/env bash
# Verify the public responses carry the observatory's security headers and no token.
set -euo pipefail
BASE="${1:-http://127.0.0.1:8090}"
fail=0
for path in / /sessions /questions /artifacts /observations /api/live /healthz; do
  headers="$(curl -sS -D - -o /dev/null "$BASE$path")"
  echo "=== $path ==="
  echo "$headers" | grep -iE '^(HTTP/|content-security-policy|referrer-policy|x-content-type-options|x-frame-options|cross-origin|permissions-policy|cache-control|x-request-id)' || true
  for required in "content-security-policy" "x-content-type-options" "referrer-policy"; do
    if ! echo "$headers" | grep -iq "^$required:"; then
      echo "MISSING $required on $path" >&2
      fail=1
    fi
  done
  if echo "$headers" | grep -iq '^set-cookie:'; then
    echo "UNEXPECTED cookie on $path" >&2
    fail=1
  fi
done
exit "$fail"
