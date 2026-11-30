#!/usr/bin/env bash
set -euo pipefail

base="${HITO2_API_URL:-http://127.0.0.1:5121}"
temporal=$(mktemp -d)
trap 'rm -rf "$temporal"' EXIT

sufijo="$(date +%s)-$RANDOM"
clave="hito-2-$sufijo"

lote_json() {
  jq -n --arg s "$sufijo" --arg ref "$1" '{
    origen: "Extractor OCR",
    referencia_externa: $ref,
    registros: [
      {folio: ("  h2-\($s)-1 "), nombre: "  ana   soto ", correo: "ANA@EXAMPLE.COM"},
      {folio: ("h2-\($s)-2"), nombre: "Luis Rojas", correo: "correo-invalido"},
      {folio: ("h2-\($s)-1"), nombre: "Ana Soto", correo: "ana@example.com"}
    ]
  }'
}

enviar() {
  curl --silent --show-error -o "$temporal/respuesta.json" -w '%{http_code}' \
    -H 'Content-Type: application/json' -H "Idempotency-Key: $1" \
    --data-binary "$2" "$base/api/v1/lotes"
}

consultar_db() {
  docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tAc "$1"' sh "$1"
}

curl --fail --silent --show-error "$base/readyz" | jq -e '.database.connected == true' > /dev/null

codigo=$(enviar "$clave" "$(lote_json "ref-$sufijo")")
test "$codigo" = '201'
lote=$(jq -er '.id' "$temporal/respuesta.json")
jq -e '.recibidos == 3 and .aceptados == 1 and .rechazados == 2' "$temporal/respuesta.json" > /dev/null
echo "Lote creado en PostgreSQL: 1 aceptado y 2 rechazados"

curl --fail --silent --show-error "$base/api/v1/registros?lote_id=$lote" > "$temporal/registros.json"
jq -e --arg f "H2-$sufijo-1" '.total == 1 and .elementos[0].folio == $f and .elementos[0].nombre == "ana soto" and .elementos[0].correo == "ana@example.com"' "$temporal/registros.json" > /dev/null
curl --fail --silent --show-error "$base/api/v1/lotes/$lote/rechazos" \
  | jq -e '[.elementos[].motivos[]] | sort == ["correo_invalido", "folio_duplicado"]' > /dev/null
echo "Registro normalizado y rechazos clasificados"

codigo=$(enviar "$clave" "$(lote_json "ref-$sufijo")")
test "$codigo" = '200'
jq -e --arg id "$lote" '.id == $id' "$temporal/respuesta.json" > /dev/null
codigo=$(enviar "$clave" "$(lote_json "otra-ref-$sufijo")")
test "$codigo" = '409'
echo "Reintento idempotente y conflicto con otro contenido"

codigo=$(enviar "$clave-b" "$(lote_json "ref-b-$sufijo")")
test "$codigo" = '201'
jq -e '.aceptados == 0' "$temporal/respuesta.json" > /dev/null
lote_b=$(jq -er '.id' "$temporal/respuesta.json")
curl --fail --silent --show-error "$base/api/v1/lotes/$lote_b/rechazos" \
  | jq -e '[.elementos[].motivos[]] | index("folio_ya_registrado") != null' > /dev/null
echo "Folio ya registrado rechazado en un lote posterior"

test "$(consultar_db "SELECT count(*) FROM auditoria WHERE entidad_id IN ('$lote', '$lote_b') AND accion = 'crear_lote'")" = '2'
echo "Auditoría registrada en PostgreSQL"

docker compose restart backend > /dev/null
for _ in $(seq 1 30); do
  curl --fail --silent "$base/readyz" > /dev/null 2>&1 && break
  sleep 1
done
curl --fail --silent --show-error "$base/api/v1/lotes/$lote" | jq -e '.aceptados == 1' > /dev/null
echo "El lote sigue disponible después de reiniciar la API"

echo 'Hito 2 verificado con lógica real y PostgreSQL.'
