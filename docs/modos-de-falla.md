# Modos de Falla · MS Gestor de Información (PT2)

Este documento describe los modos de falla previstos para el microservicio **Gestor de Información (PT2)**, su impacto en la Línea de Productos de Software (LPS) y los mecanismos de mitigación implementados según las reglas de arquitectura de `AGENTS.md`.

## 1. Indisponibilidad o caída de PostgreSQL

- **Síntoma**: Timeouts al consultar o insertar lotes/registros; el ping de diagnóstico supera los 2 segundos.
- **Detección**: `GET /readyz`, `GET /health` y `GET /api/health` responden `HTTP 503 Service Unavailable` con `status: "degraded"` y `database.connected: false` sin exponer trazas ni credenciales internas, mientras que `GET /healthz` mantiene `HTTP 200 OK` indicando que el proceso sigue vivo.
- **Mitigación**:
  - Pool de conexiones `pgxpool` con reconexión automática.
  - Si un lote falla durante su persistencia, la operación aborta de forma atómica y el emisor (`PT5 Extractor OCR`) puede reintentar de manera segura utilizando la misma cabecera `Idempotency-Key`.
- **Verificación**: `internal/service/health_test.go` (`TestHealthCheck`) verifica el plazo máximo de 2 segundos del ping, el estado `degraded` (`503`) cuando PostgreSQL falla y la no exposición de errores internos; `apps/web/src/App.test.tsx` verifica la detección de `status-degraded` y su transición a `status-healthy` al recuperar la base de datos.

## 2. Reintentos de red y lotes duplicados (Idempotencia)

- **Síntoma**: El servicio upstream (`PT5 Extractor OCR`) reenvía un mismo lote por corte de red o timeout HTTP (> 5 s).
- **Detección**: Cabecera `Idempotency-Key` presente en `POST /api/v1/lotes`.
- **Mitigación**:
  - Se calcula la huella SHA-256 (`HuellaContenido`) del payload (`origen`, `referencia_externa` y `registros`).
  - Si la clave ya existe con la **misma huella**, se devuelve `HTTP 200 OK` con el resultado original sin duplicar registros.
  - Si la clave ya existe con **distinta huella**, se rechaza con `HTTP 409 Conflict` (`code: "conflict"`).
  - Un lote rechazado completamente devuelve `422` sin consumir su clave: el emisor puede corregirlo y reutilizarla. Un resultado histórico con cero aceptados también responde `422`, nunca `200`. Si una colisión de clave no permite recuperar el resultado anterior, se devuelve `409` y no un lote vacío con `201`.
- **Verificación**: el e2e `TestE2EBinarioPostgres` (`apps/api/e2e/binario_test.go`, sección `Reintentos` de `e2e/testdata/escenario.golden.md`) y `TestE2EBatchLifecycle` (`apps/api/e2e/e2e_test.go`) reenvían el mismo lote con la misma `Idempotency-Key` comprobando que devuelve `200 OK` con el mismo `id` de lote sin crear un nuevo evento en `auditoria`, y que al enviar distinto contenido con la misma clave responde `409 Conflict` (`application/problem+json`).

## 3. Folios duplicados intra-lote o inter-lote (Concurrencia)

- **Síntoma**: Un lote incluye el mismo folio más de una vez, o dos lotes concurrentes intentan registrar el mismo folio simultáneamente.
- **Detección**: Validación en capa `service` (intra-lote) y restricción `UNIQUE` en `store` / PostgreSQL (inter-lote).
- **Mitigación**:
  - Los registros con folio repetido dentro del mismo lote se separan automáticamente como rechazados con motivo `folio_duplicado`.
  - Si el `store` detecta colisión con un folio ya persistido (`ErrFoliosDuplicados`), el servicio reclasifica únicamente los folios en conflicto al listado de rechazos con motivo `folio_ya_registrado` y guarda el resto de los registros válidos del lote (hasta 5 reintentos ante contención concurrente).
  - Si esa reclasificación deja cero registros válidos, responde `422` con los rechazos y no guarda un lote ni un evento de creación.
- **Verificación**: el e2e `TestE2EBinarioPostgres` (`apps/api/e2e/binario_test.go`) envía cinco lotes simultáneos con el folio `DOC-900` al binario real contra PostgreSQL real, y el reporte (`e2e/testdata/escenario.golden.md`) exige que quede guardado una sola vez. Al quitar a propósito la restricción `UNIQUE` y la verificación previa del `store`, el e2e falla: los cinco lotes guardan `DOC-900`.

## 4. Datos sucios o malformados desde OCR

- **Síntoma**: Registros con espacios sobrantes, mayúsculas/minúsculas inconsistentes, folios vacíos, nombres vacíos o correos inválidos; archivos CSV sin columnas requeridas o payloads > 5 MB.
- **Detección**: Validación estructural en `internal/api` (Huma / lector CSV con límite `MaxBytesReader` de 5 MB) y normalización en `internal/service`.
- **Mitigación**:
  - Payloads > 5 MB se cortan con `HTTP 413 Payload Too Large`.
  - `Content-Type` distinto de `application/json` o `text/csv` responde `HTTP 415 Unsupported Media Type`.
  - Si queda al menos un registro válido, los registros individuales defectuosos no abortan el lote: se registran en `rechazos` indicando su `posicion` (1-indexed), `folio` normalizado y lista de `motivos` (`falta_folio`, `falta_nombre`, `correo_invalido`).
  - Si todos los registros son rechazados, responde `422` con `code: "no_valid_records"` y los motivos en `details.rechazos`, sin crear lote, registros, rechazos persistidos ni auditoría de creación. La misma regla se aplica a JSON y CSV.
- **Verificación del rechazo completo**: `TestE2ELotesTotalmenteRechazados` ejecuta el binario contra PostgreSQL y compara `e2e/testdata/lotes_rechazados.golden.md`: rechazos JSON/CSV, corrección con la misma clave y cinco lotes que disputan su único folio. Exige cero escrituras en los rechazos y cero lotes persistidos con `aceptados = 0`. Al retirar el control previo a la escritura en una copia aislada, el e2e falla porque recibe el `201` incorrecto.
- **Verificación en Compose**: `scripts/verificar-hito2.sh` exige `422` cuando todos los folios ya están registrados y compara los totales de las cuatro tablas antes y después para comprobar que no hubo escrituras. La auditoría corresponde únicamente al lote aceptado.
- **Verificación**: el e2e `TestE2EBinarioPostgres` (`apps/api/e2e/binario_test.go`, secciones `Lote con registros válidos e inválidos` y `Errores` de `e2e/testdata/escenario.golden.md`) verifica la normalización de espacios/mayúsculas, la clasificación detallada de rechazos por posición y los códigos de error RFC 9457 (`400` para lote vacío, CSV sin columna `correo` o UUID inválido, y `415` para `Content-Type` no soportado), complementado por `internal/api/api_test.go` para el límite de `5 MB` (`413`).

- **Contrato JSON**. Huma valida el cuerpo con los structs publicados antes de llamar al service. Campos obligatorios ausentes, valores nulos y propiedades adicionales producen `400`. Los límites de longitud cuentan caracteres Unicode. `origen`, `referencia_externa` y el filtro `folio` rechazan caracteres de control, y `Idempotency-Key` solo admite caracteres ASCII visibles. Los registros del OCR no llevan patrón, porque sus datos sucios se clasifican como rechazos. `TestErroresFueraDelContrato`, `TestClaveIdempotenciaCumpleElPatron` y `TestLargoUnicodeCoincideConElContrato` verifican estas condiciones.

## 4.1 Activación de la demostración fuera de desarrollo

- **Síntoma**. Una configuración intenta usar lotes en memoria en un entorno de prueba autenticado o productivo.
- **Mitigación**. La configuración rechaza `API_MOCKS=true` cuando `API_ENV` es distinto de `dev` y el proceso termina antes de atender solicitudes.
- **Verificación**. `internal/config/config_test.go` cubre el rechazo de mocks en producción y de valores inválidos de `API_MOCKS`. El job `imagen` recorre los endpoints con el modo de demostración activado en Compose.

## 5. Fallas entre servicios en el entorno integrado

Usuarios y Roles es el proveedor de identidad. OCR inicia la carga y Reportes inicia la consulta. Gestor no modifica sus datos. El proxy web solo expone las operaciones de sesión y la API de Gestor. Los errores de autenticación se devuelven como `application/problem+json`, sin copiar cuerpos internos ni credenciales.

| Caso                                  | Respuesta y estado final                                                                                                                                                                            | Cómo verificar                                                                                                                    |
| ------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| Identidad caída o lenta               | Con una llave vigente se verifica localmente. Si hace falta descargar llaves y no hay respuesta válida a tiempo, `503` sin escribir el lote. `/readyz` sigue dependiendo solo de PostgreSQL propio. | Detener Identidad, reiniciar Gestor para vaciar la caché y consultar con una sesión válida. Volver a iniciar Identidad y repetir. |
| Respuesta fuera de contrato           | Un JWKS vacío, mal formado o con claves inadmisibles no sustituye las llaves válidas. Si se necesita esa descarga, `503`. Una sesión ilegible se descarta en el frontend.                           | Pruebas de JWKS y del cliente de sesiones con respuestas inválidas.                                                               |
| Rechazo de Identidad                  | El proxy conserva `401` o `403` y entrega un problema legible. No se reintenta el login. Una firma inválida o un JWT vencido da `401`. Una sesión válida sin permiso de Gestor da `403`.            | Probar la cuenta bloqueada del proveedor y la cuenta sin permiso de carga.                                                        |
| Se pierde la confirmación de un envío | Se conserva la clave para el mismo contenido. Reenviar devuelve el mismo lote, incluso si dos solicitudes se cruzan. Cambiar el contenido con la misma clave da `409`.                              | Repetir el envío y comprobar un único lote y una sola auditoría.                                                                  |
| Se interrumpe la siembra              | El proceso informa la etapa fallida y termina con error. Se puede volver a ejecutar. Reconoce los recursos ya creados y reutiliza la clave del lote.                                                | Ejecutar la siembra dos veces y verificar el mismo identificador.                                                                 |

La consulta de llaves usa hasta tres intentos de lectura, con esperas de 100 y 200 ms y un presupuesto total de 5 s. Se reintentan fallos de transporte y estados transitorios (502, 503, 504). Un rechazo permanente o una respuesta inválida no se reintenta. El JWKS es público, por lo que no se envía un JWT sin verificar para obtenerlo. Las llamadas autenticadas utilizan la sesión del usuario. No hay una segunda escritura de negocio remota que requiera una operación inversa. Lote, registros, rechazos y auditoría se confirman en una única transacción local.

## 6. Operación sin registro de quién la hizo (Auditoría)

- **Síntoma**: Se crea un lote y no queda constancia de quién lo envió ni cuándo.
- **Mitigación**:
  - Cada lote nuevo registra un evento en la tabla `auditoria` (migración `00002_auditoria.sql`) con `actor` (el `sub` del JWT), `accion` (`crear_lote`), `entidad`, `entidad_id`, `request_id`, `ocurrido_en` y un `detalle` con los totales del lote.
  - El evento se guarda en la misma transacción que el lote: si una de las dos escrituras falla, no se guarda ninguna.
  - Un reintento idempotente no cambia datos, así que no genera un evento nuevo.
- **Verificación**: `internal/service/auditoria_test.go` y el e2e, que consulta la tabla `auditoria` directamente en PostgreSQL. En el job `imagen`, `scripts/verificar-hito2.sh` repite la comprobación contra Compose con `API_MOCKS=false`.

## 7. Estado HTTP que oculta un fallo

- **Síntoma**: una respuesta anuncia éxito aunque no existe el servicio requerido, falla la serialización JSON o se produce un panic después de comenzar a construir la respuesta. Un archivo web inexistente también puede confundirse con la página principal si responde `200`.
- **Mitigación**: las respuestas de la API se preparan antes de enviarlas. Los errores usan `application/problem+json` y el campo `status` coincide con el estado HTTP. Una dependencia no configurada o un fallo inesperado devuelve `500`; el agotamiento de reintentos por conflictos devuelve `409`. Un CSV que supera 5 MB devuelve `413`, incluso si el exceso está en su encabezado. Los métodos no admitidos devuelven `405` con `Allow`; únicamente una preflight CORS recibe `204`. Los archivos estáticos que no existen devuelven `404`, y el fallback de la SPA queda reservado a rutas de navegación.
- **Verificación**: `internal/api/http_status_test.go` prueba solicitudes HTTP ante fallos de servicio, errores de serialización y panics, además de métodos y CSV excesivos. `apps/web/server_test.go` comprueba archivos faltantes, navegación y propagación de errores del backend.

| Resultado                                                           | HTTP  |
| ------------------------------------------------------------------- | ----- |
| Consulta exitosa o reintento idempotente con el resultado original  | `200` |
| Lote creado, incluyendo su clasificación de registros rechazados    | `201` |
| Preflight CORS                                                      | `204` |
| Solicitud o UUID inválido                                           | `400` |
| Autenticación ausente o inválida                                    | `401` |
| Permiso insuficiente                                                | `403` |
| Recurso o archivo inexistente                                       | `404` |
| Método no admitido                                                  | `405` |
| Conflicto de idempotencia o demasiados conflictos concurrentes      | `409` |
| Cuerpo mayor a 5 MB                                                 | `413` |
| Tipo de contenido no soportado                                      | `415` |
| Lote sin registros válidos, incluso tras detectar folios existentes | `422` |
| Fallo interno, serialización fallida o dependencia no configurada   | `500` |
| Diagnóstico con PostgreSQL indisponible                             | `503` |

Un lote con al menos un registro aceptado conserva `201`, aunque tenga rechazos individuales. Un lote sin registros válidos devuelve `422` y no se guarda. Un fallo de la operación completa devuelve un estado de error. `/healthz` conserva `200` mientras el proceso vive; `/readyz` y `/api/health` devuelven `503` cuando PostgreSQL falla.

## 8. Éxito simulado o error de envío oculto en el frontend

- **Síntoma**: MSW devuelve siempre un lote fijo con `201`, incluso para una entrada inválida; o la vista previa local muestra registros preparados y oculta un fallo de la API.
- **Mitigación**: el mock valida la solicitud y clasifica sus registros, devuelve `422` cuando ninguno es válido y reserva `201` para una creación con registros aceptados. El cliente muestra los problemas HTTP y los fallos de conexión. La interfaz identifica la vista previa local y confirma el envío únicamente cuando recibe un resultado válido de la API.
- **Verificación**: las pruebas de los handlers MSW y de `App` recorren rechazos completos, resultados mixtos y errores HTTP o de conexión durante el envío.

Para ejecutar los e2e desde Windows con Docker Desktop, configura `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock` en la sesión de pruebas. El cliente usa el pipe de Windows y los contenedores auxiliares necesitan el socket Linux del daemon.
