#!/bin/sh
# Repository guards that turn past lessons into checks (docs/lessons.md).
# Run by make verify. POSIX sh, sed -E, grep -F/-E and jq only: macOS and the
# Linux CI runner behave the same.
set -eu
cd "$(git rev-parse --show-toplevel)"
failed=0
fail() {
  echo "check-guards: $*" >&2
  failed=1
}

# D1: ANTHROPIC_API_KEY reaches only the api container. Only service names are
# printed, never values.
leaking="$(docker compose --profile '*' config --format json |
  jq -r '.services | to_entries[]
    | select(.key != "api")
    | select((.value.environment // {} | has("ANTHROPIC_API_KEY")) or (.value.env_file != null))
    | .key')"
if [ -n "$leaking" ]; then
  fail "services other than api get ANTHROPIC_API_KEY or an env_file: $(echo $leaking)"
fi

# D1: the CI workflow narrows its token permissions.
for workflow in .github/workflows/*.yml; do
  if ! grep -Eq '^permissions:' "$workflow"; then
    fail "$workflow has no top-level permissions block"
  fi
done

# D2: every route registered in the router is described in docs/architecture.md.
routes="$(sed -E -n 's/.*"(GET|POST|PUT|PATCH|DELETE) (\/[^"]*)".*/\2/p' backend/internal/httpapi/router.go |
  sed -E 's/\{([a-z_]+)\}/:\1/g')"
if [ -z "$routes" ]; then
  fail "no routes found in backend/internal/httpapi/router.go; update this check"
fi
for route in $routes; do
  if ! grep -Fq "$route" docs/architecture.md; then
    fail "route $route is not in docs/architecture.md"
  fi
done

# Workflow: every lesson names what now catches it.
missing="$(grep -E '^- ' docs/lessons.md | grep -Fv 'Önlem:' || true)"
if [ -n "$missing" ]; then
  fail "lessons without an 'Önlem:' in docs/lessons.md:"
  echo "$missing" >&2
fi

exit "$failed"
