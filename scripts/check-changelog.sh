#!/usr/bin/env bash
# Fails unless CHANGELOG.md changed somewhere in the commit range BASE..HEAD_SHA
# and its [Unreleased] section (or a newer release) is not empty.
# Usage: scripts/check-changelog.sh BASE HEAD_SHA
#   BASE is the commit the remote already has (or "" / all zeros for a new branch).
set -euo pipefail

base="${1:-}"
head="${2:-HEAD}"
zero="0000000000000000000000000000000000000000"

if [ -z "$base" ] || [ "$base" = "$zero" ]; then
  # a new branch: compare with the default branch when we know it, else every commit
  for default in origin/main origin/master; do
    if git rev-parse --verify -q "$default" >/dev/null; then
      base="$(git merge-base "$default" "$head" 2>/dev/null || echo "")"
      break
    fi
  done
fi

if [ -n "$base" ] && [ "$base" != "$zero" ]; then
  range="$base..$head"
else
  range="$head"
fi

if [ "$base" = "$head" ]; then
  exit 0 # nothing new
fi

# Limit the diff to CHANGELOG.md. A quiet grep over the full name list exits early on a large
# push, git then dies with SIGPIPE, and pipefail reports a false failure.
if ! git diff --name-only "$range" -- CHANGELOG.md 2>/dev/null | grep -qx 'CHANGELOG.md'; then
  cat >&2 <<MSG
changelog: CHANGELOG.md was not changed in the commits you are pushing ($range).

Every push updates the changelog. Add a line under "## [Unreleased]" for what
this push changes for a user or a developer, commit it, and push again.
See docs/development.md#documentation-and-changelog.
(Emergency only: git push --no-verify)
MSG
  exit 1
fi

# the Unreleased section must hold at least one entry line, unless a release was just cut
if ! git show "$head:CHANGELOG.md" | awk '
  /^## \[Unreleased\]/ {inu=1; next}
  /^## \[/ {inu=0}
  inu && /^- / {found=1}
  END {exit !found}'; then
  if ! git diff "$range" -- CHANGELOG.md | grep -q '^+## \[[0-9]'; then
    echo "changelog: the [Unreleased] section of CHANGELOG.md has no entries." >&2
    exit 1
  fi
fi
