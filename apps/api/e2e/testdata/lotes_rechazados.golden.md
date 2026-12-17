# Flujo de carga y consulta de lotes

## Rechazos completos sin persistencia

Folio vacío → 422 (no_valid_records)
Nombre vacío → 422 (no_valid_records)
Correo inválido → 422 (no_valid_records)
CSV sin folio → 422 (no_valid_records)
Lotes: 0, registros: 0, rechazos persistidos: 0, auditoría: 0

## Corrección y reintentos

Misma clave con datos corregidos → 201
Reintento del lote aceptado → 200, mismo lote: true
Todos los folios ya registrados → 422 (no_valid_records)
Todos los folios ya registrados → 422 (no_valid_records)

## Cinco lotes que disputan su único folio

201: 1, 422: 4
Lotes: 2, registros: 2, auditoría: 2
Lotes guardados sin aceptados: 0
