#!/usr/bin/env bash
set -euo pipefail

base="${HITO1_API_URL:-http://127.0.0.1:5121}"
web="${HITO1_WEB_URL:-http://127.0.0.1:5120}"
temporal=$(mktemp -d)
trap 'rm -rf "$temporal"' EXIT

curl --fail --silent --show-error "$base/healthz" | jq -e '.status == "ok"'
curl --fail --silent --show-error "$base/readyz" | jq -e '.database.connected == true'
curl --fail --silent --show-error "$base/api/docs" > /dev/null
curl --fail --silent --show-error "$base/api/openapi.json" | jq -e '.openapi == "3.1.0"'
curl --fail --silent --show-error "$web/api/health" | jq -e '.database.connected == true'

# El modo Hito 1 devuelve lotes de ejemplo sin depender de identidad.
curl --fail --silent --show-error "$base/api/v1/lotes" > "$temporal/lotes.json"
lote=$(jq -er '.elementos[0].id' "$temporal/lotes.json")
curl --fail --silent --show-error "$base/api/v1/lotes/$lote" | jq -e '.recibidos > 0'
curl --fail --silent --show-error "$base/api/v1/lotes/$lote/rechazos" | jq -e '.elementos | type == "array"'
curl --fail --silent --show-error "$base/api/v1/registros?lote_id=$lote" > "$temporal/registros.json"
registro=$(jq -er '.elementos[0].id' "$temporal/registros.json")
curl --fail --silent --show-error "$base/api/v1/registros/$registro" | jq -e '.folio | length > 0'
curl --fail --silent --show-error "$base/api/v1/mocks/datos-sucios?cantidad=5&semilla=7" | jq -e '.registros | length == 5'
curl --fail --silent --show-error "$base/api/v1/mocks/datos-sucios?cantidad=5&semilla=7&formato=csv" | head -n 1 | tr -d '\r' | grep -qx 'folio,nombre,correo'

curl --fail --silent --show-error -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: hito-1' \
  --data-binary @apps/api/internal/api/lote-sucio.json \
  "$base/api/v1/lotes" | jq -e '.aceptados + .rechazados == .recibidos'

codigo=$(curl --silent --show-error -o "$temporal/error.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' \
  --data '{"registros":[{"folio":"X","nombre":"X","correo":"x@x.cl"}]}' "$base/api/v1/lotes")
[[ "$codigo" == '400' ]]
jq -e '.code == "invalid_data"' "$temporal/error.json"
echo 'Hito 1 verificado con datos simulados y PostgreSQL disponible.'
