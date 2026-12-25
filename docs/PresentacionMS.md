| **Criterio**                                          | **Excelente (100%)**                                                                                                                                                                                                                                                                                                                                                                   |
| ----------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **1. Hitos 0 y 1: contrato y arquitectura**           | (8 pts) Repositorio en PINGESO-CIVIL creado desde la plantilla, con main protegida, hooks que bloquean un secreto falso, el servicio levantado con docker compose y modos-de-falla.md escrito. Contrato publicado y al día con el código, contratos de sus proveedores en contracts/externos con su mock, y capas handler, service y store separadas.                                  |
| **2. Lógica real y persistencia**                     | (12 pts) Demuestra que ningún endpoint devuelve datos simulados: cada operación pasa por service y store, persiste en su propia base PostgreSQL con migraciones goose y queda registrada en la tabla de auditoría.                                                                                                                                                                     |
| **3. Seguridad de aplicación**                        | (8 pts) JWT validado contra AUTH_JWKS_URL, con la llave del servicio de auth o una de prueba mientras ese servicio no esté levantado, matriz de roles probada en acceso_test.go, Idempotency-Key donde corresponde y errores en RFC 9457 sin detalles internos.                                                                                                                        |
| **4. Pruebas e2e y modos de falla**                   | (8 pts) E2E que levanta el binario real contra PostgreSQL real, con un escenario de dificultad media o alta, golden en e2e/testdata/, evidencia de que falla al quitar la protección y modos-de-falla.md actualizado.                                                                                                                                                                  |
| **5. Calidad y seguridad: SonarQube y Trivy**         | (8 pts) Muestra el análisis de SonarQube del commit presentado, desde el pipeline o una instancia local, con 0 bugs y 0 vulnerabilidades nuevas, hotspots revisados, duplicación bajo 3% y cobertura de al menos 60% desde los e2e. Muestra los reportes de Trivy del repositorio y de las imágenes sin hallazgos HIGH o CRITICAL con corrección disponible, y Gitleaks sin hallazgos. |
| **6. Evidencia de funcionamiento**                    | (8 pts) Muestra operaciones reales, en vivo o con capturas donde se vean el repositorio y el commit, con datos que persisten en PostgreSQL y quedan en la tabla de auditoría, un rechazo por rol y un error bien manejado.                                                                                                                                                             |
| **7. Estado de avance, integración y próximos pasos** | (4 pts) Distingue con transparencia qué del Hito 2 está completo y qué no, qué proveedores ya consume con su API real y cuáles siguen con mocks, enlaza los bloqueos con otros grupos y presenta un plan concreto hacia el Hito 3.                                                                                                                                                     |
| **8. Claridad y gestión del tiempo**                  | (4 pts) Exposición ordenada, con la evidencia a mano (capturas, SonarQube, reportes de Trivy, release e issue de entrega), dentro de los 10 minutos de presentación, y responde con dominio.                                                                                                                                                                                           |

# Presentación de Avance Hito 2 · MS Gestor de Información (PT2)

**Tiempo total objetivo:** 9 min 30 s (dejando 30 s de margen dentro de los 10 min)
**Repositorio:** `PINGESO-CIVIL/gestor-de-info` · **Tag / Commit evaluado:** `hito-2` (`7732884`)

---

## Diapositiva 1: Portada y Rol del Servicio en la LPS (0:00 – 0:45 | 45 s)

### Qué mostrar en pantalla

- Título: **MS Gestor de Información (PT2) — Entrega Hito 2**.
- Subtítulo con repositorio `PINGESO-CIVIL/gestor-de-info`, commit `7732884` (`tag: hito-2`) e integrantes.
- Diagrama simple de flujo de la Línea de Productos de Software (LPS):
  `[PT5 Extractor OCR]` ──(`POST /api/v1/lotes` JSON/CSV)──▶ **`[PT2 Gestor de Información + PostgreSQL 17]`** ◀──(`GET /api/v1/registros`)── `[PT1 Motor de Reportes]`
  _(con validación transversal de JWT contra `[Usuarios y Roles]` vía `AUTH_JWKS_URL`)_.

### Qué decir

> "Buenas tardes. Presentamos el Hito 2 del microservicio **Gestor de Información (PT2)** sobre el commit `7732884`, etiquetado como `hito-2` en `PINGESO-CIVIL/gestor-de-info`.
> En la Línea de Productos de Software somos el dueño único de los lotes, registros normalizados y rechazos: recibimos cargas masivas sucias en JSON o CSV desde el **Extractor OCR**, limpiamos, clasificamos errores sin abortar el lote válido y persistimos en PostgreSQL para que el **Motor de Reportes** consulte datos limpios, validando sesiones contra **Usuarios y Roles**."

---

## Diapositiva 2: Hitos 0 y 1 — Contrato API-First, Proveedores y Arquitectura (0:45 – 1:55 | 1 min 10 s)

### Qué mostrar en pantalla

- Captura de GitHub mostrando **rama `main` protegida** (PR obligatorio + checks `calidad`, `seguridad`, `imagen`) y captura/terminal de **Lefthook + Gitleaks** bloqueando un commit con un secreto falso.
- Esquema de `docker-compose.yaml` (`postgres` healthy → `migrate` exitoso → `backend` `:5121` → `frontend` `:5120`).
- Árbol de capas en `apps/api/internal/`: `api/` (Huma handlers + contrato) → `service/` (reglas puras) → `store/` + `repository/` (`sqlc` + `pgx/v5`), junto a `contracts/openapi.yaml` y `contracts/externos/{identidad.yaml, extractor-ocr.yaml}`.

### Qué decir

> "Desde los Hitos 0 y 1 mantenemos `main` protegida y hooks locales con Lefthook que validan Conventional Commits, linters y bloquean secretos en `pre-commit` con Gitleaks.
> Nuestro contrato OpenAPI 3.1 nace de los structs en Huma (`pnpm codegen`), se valida en CI con `git diff --exit-code` y `oasdiff` contra cambios incompatibles, y guardamos en `contracts/externos/` los contratos reales de nuestros proveedores (**Usuarios y Roles** y **Extractor OCR**) con generación de cliente vía `oapi-codegen` y mocks con Prism/MSW.
> En backend respetamos estrictamente Clean Architecture: `Handler → Service → Store`, sin que ningún handler toque SQL ni el store contenga reglas de negocio."

---

## Diapositiva 3: Lógica Real, Persistencia PostgreSQL y Auditoría Transaccional (1:55 – 3:15 | 1 min 20 s)

### Qué mostrar en pantalla

- Comparativa corta: `API_MOCKS=false` por defecto en Compose (y bloqueado por configuración si `API_ENV != dev`; `/api/v1/mocks/datos-sucios` deshabilitado en `prod`).
- Esquema de las 4 tablas creadas por `goose` (`00001_init.sql` y `00002_auditoria.sql`): `lotes`, `registros` (`folio UNIQUE`), `rechazos` y `auditoria`.
- Fragmento clave de `PostgresBatchStore.Create` (`postgres_store.go`) mostrando `tx.Begin` → `CreateLote` → `CreateRegistro` → `CreateRechazo` → `insertarAuditoria` → `tx.Commit`.

### Qué decir

> "En este Hito 2 eliminamos cualquier respuesta simulada: Compose corre con `API_MOCKS=false` por defecto y el arranque aborta si alguien intenta activar mocks fuera de `dev`.
> El contenedor `migrate` aplica las migraciones con Goose `v3.24.1` antes de levantar la API.
> Al recibir un lote, `BatchService` trimmea textos, normaliza folios a mayúsculas y correos a minúsculas, y separa registros defectuosos indicando posición y motivos (`falta_folio`, `falta_nombre`, `correo_invalido`, `folio_duplicado`, `folio_ya_registrado`).
> Todo se guarda en PostgreSQL en **una única transacción atómica** junto con el evento en la tabla `auditoria`, registrando `actor`, `accion`, `entidad_id`, `request_id` y el resumen JSONB del lote."

---

## Diapositiva 4: Seguridad de Aplicación — JWKS, Roles, Idempotencia y RFC 9457 (3:15 – 4:30 | 1 min 15 s)

### Qué mostrar en pantalla

- Flujo de `internal/api/auth.go`: extracción desde cookie HttpOnly (`sesion` / `session`) o `Bearer`, validación EdDSA/RS256 contra `AUTH_JWKS_URL` con caché `keyfunc` y timeout de 5 s.
- Tabla resumen de `TestMatrizDeAccesoPorRol` (`acceso_test.go`): 6 roles (`anonimo`, `sin_permisos`, `lector_lotes`, `lector_registros`, `operador_ocr`, `administrador`) × 8 endpoints.
- Regla de `Idempotency-Key` + ejemplo real de respuesta de error **RFC 9457 (`application/problem+json`)** mostrando `type`, `title`, `status`, `detail`, `code` y `request_id` sin trazas internas.

### Qué decir

> "En seguridad de aplicación, validamos JWT firmados únicamente con algoritmos asimétricos (`EdDSA` o `RS256`) contra `AUTH_JWKS_URL`, rechazando `HS256` o tokens expirados. Si Identidad no está arriba al iniciar, la API no se cuelga: aplica un timeout de 5 segundos y reconecta perezosamente.
> Cada ruta exige permisos granulares (`lotes:operar`, `lotes:leer`, `registros:leer`), probados exhaustivamente en `acceso_test.go`.
> En `POST /api/v1/lotes` implementamos `Idempotency-Key` con huella SHA-256 del contenido: un reintento idéntico devuelve `200 OK` sin duplicar datos ni auditoría, y un payload distinto con la misma clave responde `409 Conflict`. Todos los errores cumplen RFC 9457 sin filtrar SQL ni detalles internos."

---

## Diapositiva 5: Pruebas E2E sobre Binario Real, Concurrencia y Modos de Falla (4:30 – 5:45 | 1 min 15 s)

### Qué mostrar en pantalla

- Diagrama/código de `TestE2EBinarioPostgres` (`apps/api/e2e/binario_test.go`): compila `./cmd/api`, levanta PostgreSQL 17 real con Testcontainers, aplica migraciones Goose y levanta un servidor JWKS EdDSA real.
- Extracto de `e2e/testdata/escenario.golden.md` destacando la sección **"Cinco lotes simultáneos con el mismo folio (`DOC-900`)"** (`Registros con folio DOC-900: 1`, 4 rechazos `folio_ya_registrado`).
- Captura del **run en rojo en GitHub Actions** cuando se quitó la restricción `UNIQUE` y la verificación del store, junto con la lista de 6 modos de falla de `docs/modos-de-falla.md`.

### Qué decir

> "Nuestra prueba principal `TestE2EBinarioPostgres` compila el binario real de Go y lo ejecuta en `API_ENV=test` contra PostgreSQL 17 real en Testcontainers y un servidor JWKS real.
> El escenario de alta dificultad lanza **5 goroutines concurrentes** enviando lotes distintos que disputan simultáneamente el folio `DOC-900`: gracias a la restricción `UNIQUE` y la reclasificación con reintentos en `BatchService`, exactamente un lote persiste `DOC-900` y los otros cuatro guardan sus demás folios válidos clasificando `DOC-900` como `folio_ya_registrado`.
> El resultado se verifica contra el archivo determinista `escenario.golden.md`. Aquí mostramos la evidencia del pipeline en rojo al retirar deliberadamente esa protección, tal como documentamos en `docs/modos-de-falla.md`."

---

## Diapositiva 6: Calidad y Seguridad — SonarQube, Trivy y Gitleaks (5:45 – 7:00 | 1 min 15 s)

### Qué mostrar en pantalla

- Captura del **Dashboard de SonarQube Cloud** (`PINGESO-CIVIL_gestor-de-info`) en el commit `7732884` (`hito-2`):
  - Quality Gate **Passed**: **0 Bugs**, **0 Vulnerabilidades**, **100% Hotspots revisados**, **Duplicación < 3%**, **Cobertura ≥ 60%** (binario compilado con `go build -cover` + `GOCOVERDIR`; E2E puro en Go = **62,5%**).
- Capturas/logs del run de CI (`seguridad` e `imagen`) mostrando:
  - **Trivy FS** (repositorio: `vuln,misconfig,secret`) = 0 HIGH/CRITICAL.
  - **Trivy Image** sobre `api`, `web` y `migrate` = 0 HIGH/CRITICAL (**sin `.trivyignore.yaml`**).
  - **Gitleaks** sobre todo el historial = 0 hallazgos (+ `govulncheck`, `hadolint` y `dockle` en verde).

### Qué decir

> "En calidad y seguridad sobre el commit `7732884` entregado: SonarQube Cloud aprueba el Quality Gate con 0 bugs, 0 vulnerabilidades, hotspots revisados, duplicación bajo 3% y cobertura superior al 60% recolectada instrumentando el binario real con `go build -cover` y `GOCOVERDIR` durante los E2E.
> En seguridad de cadena de suministro, Gitleaks no registra hallazgos en todo el historial y Trivy aprueba tanto el sistema de archivos del repositorio como las tres imágenes construidas (`api`, `web` y `migrate`) con **cero vulnerabilidades HIGH o CRITICAL y cero excepciones**; incluso recompilamos el binario de `goose` con dependencias parcheadas (`pgx v5.10.0` y Go `1.26.11`) para eliminar de raíz 28 CVEs del binario estándar."

---

## Diapositiva 7: Evidencia de Funcionamiento Real (En Vivo o Capturas con Commit) (7:00 – 8:30 | 1 min 30 s)

### Qué mostrar en pantalla

_(Recomendación: tener el entorno arriba antes de entrar y respaldar con 4 capturas de alta nitidez donde se vea el prompt con el repo y `git rev-parse --short HEAD` → `7732884`)_:

1. **Creación y limpieza real (`POST /api/v1/lotes`)**: envío de lote sucio → respuesta `201 Created` (`aceptados: 1, rechazados: 2`).
2. **Persistencia y Auditoría en PostgreSQL (`psql`)**:
   - `SELECT folio, nombre, correo FROM registros;` (datos normalizados que sobreviven a `docker compose restart backend`).
   - `SELECT actor, accion, entidad_id, request_id, detalle FROM auditoria;` (evento registrado con `request_id` y totales).
3. **Rechazo por rol (`403 Forbidden`)**: petición `POST /api/v1/lotes` autenticada con un JWT que solo tiene `registros:leer` (rol `motor_reportes`) devolviendo `HTTP 403` en `application/problem+json`.
4. **Error de negocio/validación bien manejado**: reintento con misma `Idempotency-Key` y distinto cuerpo devolviendo `HTTP 409 Conflict` (o `GET /api/v1/registros/no-es-uuid` → `HTTP 400 Bad Request`) en formato **RFC 9457** limpio.

### Qué decir

> "Aquí vemos el servicio operando sobre el commit `7732884`. Primero enviamos un lote con datos sucios: la API responde `201`, normaliza el registro válido y clasifica los dos rechazos.
> Consultamos directamente PostgreSQL: vemos el registro persistido —que se mantiene intacto tras reiniciar el contenedor del backend— y la fila correspondiente en la tabla `auditoria` con su `actor`, `accion = crear_lote`, `request_id` y detalle en JSONB.
> Luego probamos el control de acceso: con un token de `lector_reportes` (`registros:leer`) intentamos crear un lote y recibimos `403 Forbidden`. Finalmente, enviamos otro payload reutilizando la misma `Idempotency-Key` y recibimos `409 Conflict` en formato RFC 9457 `application/problem+json`, sin exponer detalles internos."

---

## Diapositiva 8: Estado de Avance, Integración con Otros Grupos y Plan Hito 3 (8:30 – 9:15 | 45 s)

### Qué mostrar en pantalla

- Tabla de transparencia del Hito 2 y estado de integración por servicio:
  - **Hito 2 interno (100% completo):** Persistencia PostgreSQL, migraciones Goose, auditoría transaccional, validación JWKS, RBAC, idempotencia, E2E concurrente, Release `hito-2` con SBOMs firmados con Cosign y paquete `@pingeso-civil/gestor-de-info-ui` publicado.
  - **Usuarios y Roles (Proveedor — `identidad.yaml`):** Contrato real integrado y cliente generado; soporta cookie `sesion` y `GET /.well-known/jwks.json` (`:5161`). Probado con JWKS local mientras se coordina el despliegue conjunto.
  - **Extractor OCR (Emisor upstream — `extractor-ocr.yaml`):** Contrato real copiado; PT2 no lo invoca (OCR hace _push_ a `POST /api/v1/lotes`). Listo el endpoint JSON/CSV para su conexión real.
  - **Motor de Reportes (Consumidor downstream):** Contrato `openapi.yaml` y paquete UI publicados en Release `hito-2` para su consumo vía `GET /api/v1/registros`.
- **Plan concreto hacia Hito 3 (Ensamblaje LPS — 21 dic):**
  1. Prueba integrada multi-contenedor levantando Identidad (`:5161`) + OCR + PT2 (`:5121`) + Reportes con `API_ENV=prod`.
  2. Validación punta a punta de cookie `sesion`, permisos del JWT real emitido por Identidad y trazabilidad de `X-Request-ID`.
  3. Integración y pruebas visuales de los microcomponentes `@pingeso-civil/gestor-de-info-ui` en las aplicaciones cliente.

### Qué decir

> "Con total transparencia: todo el alcance interno del Hito 2 está 100% cerrado y publicado. Respecto a la integración con otros grupos: ya integramos el contrato real de **Usuarios y Roles** (`/.well-known/jwks.json` y cookie `sesion`); en CI usamos un JWKS firmado de prueba para no acoplar pipelines, pero la API está lista para apuntar a su contenedor en `:5161`. Con **Extractor OCR**, ellos actúan como emisores hacia nuestro `POST /api/v1/lotes`, que ya acepta tanto JSON como CSV real, y **Motor de Reportes** ya dispone de nuestro `openapi.yaml` y paquete UI en la release.
> Nuestro plan concreto hacia el Hito 3 es ejecutar el ensamblaje multi-servicio con `API_ENV=prod`, validar los claims reales emitidos por Identidad de extremo a extremo e integrar nuestros microcomponentes React en los productos derivados."

---

## Diapositiva 9: Cierre y Evidencia de Entrega a Mano (9:15 – 9:30 | 15 s)

### Qué mostrar en pantalla

- Captura/enlaces directos listos para abrir con un clic en las preguntas:
  - **Release `hito-2`** (con `openapi.yaml`, `sbom-api.cdx.json`, `sbom-migrate.cdx.json` y firmas Cosign `.sigstore.json`).
  - **Issue `Entrega Hito 2`** con checklist completa y enlaces a CI verde + run E2E en rojo.
  - **SonarQube Cloud** y **Pipeline GitHub Actions**.

### Qué decir

> "Toda la evidencia verificable —la release `hito-2` con el contrato OpenAPI, los SBOM CycloneDX firmados con Cosign, el issue de entrega, SonarQube y los reportes de CI— está abierta aquí mismo para revisarla en detalle. Muchas gracias, quedamos atentos a sus preguntas."
