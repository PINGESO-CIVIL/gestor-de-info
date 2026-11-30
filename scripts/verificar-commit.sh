#!/usr/bin/env bash
set -euo pipefail

if ! grep -qE '^(Merge |Revert "|(feat|fix|chore|docs|style|refactor|perf|test|build|ci|revert)(\([a-zA-Z0-9_.-]+\))?!?: .+)' "$1"; then
  echo 'ERROR: El mensaje debe seguir Conventional Commits, por ejemplo: feat: agregar endpoint.' >&2
  exit 1
fi
