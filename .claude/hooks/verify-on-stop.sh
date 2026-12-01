#!/usr/bin/env bash
# Stop hook: runs `make verify` when backend/, frontend/, scripts/, .claude/ or
# the Makefile changed since the last green run.
# Exit 2 blocks the stop and feeds stderr back to Claude.
set -uo pipefail

input="$(cat)"
cd "${CLAUDE_PROJECT_DIR:-$(pwd)}" || exit 0

git_dir="$(git rev-parse --absolute-git-dir 2>/dev/null)" || exit 0
stamp_ok="$git_dir/claude-verify-ok"
stamp_failed="$git_dir/claude-verify-failed"
log="$git_dir/claude-verify.log"

paths="backend frontend scripts .claude Makefile"
state="$(
  {
    git diff HEAD -- $paths
    git ls-files --others --exclude-standard -z -- $paths | xargs -0 shasum 2>/dev/null
  } | shasum | cut -d' ' -f1
)"
empty="$(printf '' | shasum | cut -d' ' -f1)"

if [ "$state" = "$empty" ]; then
  exit 0
fi
if [ -f "$stamp_ok" ] && [ "$(cat "$stamp_ok")" = "$state" ]; then
  exit 0
fi

stop_hook_active="$(printf '%s' "$input" | jq -r '.stop_hook_active // false')"
if [ "$stop_hook_active" = "true" ] && [ -f "$stamp_failed" ] && [ "$(cat "$stamp_failed")" = "$state" ]; then
  printf '{"systemMessage":"make verify is still red and nothing changed since the last run. See %s"}\n' "$log"
  exit 0
fi

if make verify >"$log" 2>&1; then
  printf '%s' "$state" >"$stamp_ok"
  rm -f "$stamp_failed"
  exit 0
fi

printf '%s' "$state" >"$stamp_failed"
{
  echo "make verify failed. Fix it before finishing. Full log: $log"
  echo "--- relevant lines ---"
  grep -E -- '--- FAIL|^FAIL|panic:|\.go:[0-9]+:[0-9]+|error TS|✗|×|FAIL |Error:|gofmt needed|^make: \*\*\*' "$log" | head -n 40
  echo "--- last 15 lines ---"
  tail -n 15 "$log"
} >&2
exit 2
