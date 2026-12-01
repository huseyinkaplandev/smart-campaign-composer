#!/usr/bin/env bash
# PostToolUse hook for Edit|Write|MultiEdit (DECISIONS #50). Runs right after
# each edit, unlike the Stop hook: gofmt -w on Go files, and the raw
# invisible-character check on every file. Exit 2 shows stderr to Claude; the
# edit itself has already happened and is not undone.
set -uo pipefail

if ! command -v jq >/dev/null 2>&1; then
  echo "format-on-edit: jq not found; install jq, the edit was not checked" >&2
  exit 2
fi
if ! file="$(jq -r '.tool_input.file_path // empty')"; then
  echo "format-on-edit: cannot read the hook input with jq; the edit was not checked" >&2
  exit 2
fi
if [ -z "$file" ] || [ ! -f "$file" ]; then
  exit 0
fi
project="${CLAUDE_PROJECT_DIR:-$(pwd)}"
status=0

if [[ "$file" == *.go ]]; then
  if ! output="$(gofmt -w "$file" 2>&1)"; then
    echo "gofmt failed on $file; the file does not parse:" >&2
    echo "$output" >&2
    status=2
  fi
fi

if ! "$project/scripts/check-invisible.pl" "$file"; then
  status=2
fi

exit "$status"
