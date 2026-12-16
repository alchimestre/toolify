#!/bin/sh
set -eu
version=$1
if [ -n "$(git status --porcelain)" ]; then
  echo "worktree is dirty: commit or stash, then rerun" >&2
  exit 1
fi
if git rev-parse "v$version" >/dev/null 2>&1; then
  echo "v$version exists: pick the next version" >&2
  exit 1
fi
git tag "v$version"
