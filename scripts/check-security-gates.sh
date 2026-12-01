#!/bin/sh
# Guards against weakening the security gates (DECISIONS #49). Counts every
# passing TestSecurityGate* test and subtest and fails when the count differs
# from backend/security-gates.min in either direction, when any of them is
# skipped, when the file holds no plain number, or when the number is lower
# than in HEAD. A new gate test therefore also needs the number raised; that
# friction is deliberate. It cannot see a loosened assertion or a lowered
# number that is already committed; the reviewer and the human do.
# Needs TEST_DATABASE_URL like the rest of go test. POSIX sh: macOS and Linux.
set -eu
cd "$(git rev-parse --show-toplevel)"
min_file=backend/security-gates.min

expected="$(cat "$min_file")"
case "$expected" in
  '' | *[!0-9]*)
    echo "check-security-gates: $min_file must hold one number, got '$expected'" >&2
    exit 1
    ;;
esac
if [ -n "$(git ls-files -- "$min_file")" ]; then
  committed="$(git show "HEAD:$min_file" 2>/dev/null || true)"
  case "$committed" in
    '' | *[!0-9]*) ;;
    *)
      if [ "$expected" -lt "$committed" ]; then
        echo "check-security-gates: $min_file lowered from $committed to $expected" >&2
        exit 1
      fi
      ;;
  esac
fi

log="$(mktemp)"
trap 'rm -f "$log"' EXIT
if ! (cd backend && go test -count=1 -v -run '^TestSecurityGate' ./...) >"$log" 2>&1; then
  echo "check-security-gates: security gate tests failed:" >&2
  grep -E -- '--- FAIL|^FAIL|panic:' "$log" >&2 || tail -n 20 "$log" >&2
  exit 1
fi

skipped="$(grep -E -- '^[[:space:]]*--- SKIP: TestSecurityGate' "$log" || true)"
if [ -n "$skipped" ]; then
  echo "check-security-gates: security gate tests skipped:" >&2
  echo "$skipped" >&2
  exit 1
fi

passed="$(grep -Ec -- '^[[:space:]]*--- PASS: TestSecurityGate' "$log" || true)"
if [ "$passed" -ne "$expected" ]; then
  echo "check-security-gates: $passed security gate tests passed, $min_file says $expected; they must be equal" >&2
  exit 1
fi
