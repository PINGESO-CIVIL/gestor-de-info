#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../apps/api"
archivos=$(gofmt -l .)
if [[ -n "$archivos" ]]; then
  printf 'Ejecuta gofmt sobre estos archivos:\n%s\n' "$archivos" >&2
  exit 1
fi
go vet ./...
