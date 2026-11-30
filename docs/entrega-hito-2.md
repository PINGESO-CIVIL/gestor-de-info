# Entrega del Hito 2

## Ejecutar el flujo real

Desde este hito el Compose usa `API_MOCKS=false` por defecto. Los lotes se guardan en PostgreSQL y no hay datos simulados en memoria.

```bash
docker compose up -d --build
```

Con el perfil `dev`, `docker compose --profile dev up -d --build` también carga un lote de ejemplo con datos sucios mediante el servicio `seed`, a través de la API.

Para recorrer el flujo completo desde Git Bash o Linux, con `curl` y `jq` instalados, usa el siguiente comando desde la raíz.

```bash
bash scripts/verificar-hito2.sh
```

El script comprueba lo siguiente, y el job `imagen` lo repite en CI sobre una base vacía.

- Un lote con datos sucios se guarda en PostgreSQL con sus registros normalizados y sus rechazos clasificados.
- Un reintento con la misma `Idempotency-Key` devuelve el mismo lote, y otro contenido con la misma clave responde `409`.
- Un folio ya guardado queda rechazado en un lote posterior.
- Cada lote nuevo deja un evento en la tabla `auditoria`.
- El lote sigue disponible después de reiniciar la API.

En `API_ENV=dev` la API no exige JWT. En `API_ENV=test` y `API_ENV=prod` lo valida contra `AUTH_JWKS_URL`, y el e2e cubre ese caso.

## Evidencia por sub-issue

| Sub-issue                  | Evidencia                                                                                                                                                                                                                                                                                                                                                                                                                           |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Lógica real                | Handler → Service → Store sobre PostgreSQL. El endpoint `/api/v1/mocks/datos-sucios` es una herramienta de prueba que solo existe con `API_ENV` `dev` o `test` (`TestMocksYDocsSoloEnDevYTest`). Este servicio no llama a otros servicios para cambiar datos: OCR le envía los lotes y Reportes los consulta (`docs/dependencias.md`). La única llamada saliente es la consulta del JWKS de identidad, con un tiempo máximo de 5 s. |
| Persistencia en PostgreSQL | Migraciones goose en `apps/api/db/migrations/`, queries sqlc en `apps/api/db/queries/`, UUID en la API, fechas `timestamptz`, contenedor `migrate` antes de la API y tabla `auditoria`.                                                                                                                                                                                                                                             |
| Seguridad de aplicación    | JWT validado con JWKS (`internal/api/auth.go`), matriz de acceso en `acceso_test.go`, `Idempotency-Key` en `POST /api/v1/lotes`, errores RFC 9457 y configuración validada al arrancar.                                                                                                                                                                                                                                             |
| Pruebas e2e                | `TestE2EBinarioPostgres` levanta el binario real contra PostgreSQL y compara su reporte con `e2e/testdata/escenario.golden.md`. Incluye cinco lotes concurrentes con el mismo folio. El run en rojo con la protección quitada queda enlazado en el issue de entrega.                                                                                                                                                                |
| Umbrales                   | Quality Gate de SonarQube, Trivy y Dockle en verde sobre el commit entregado. No hay excepciones de Trivy.                                                                                                                                                                                                                                                                                                                          |
| Observabilidad             | Logs JSON con `servicio`, `version`, `request_id`, `metodo`, `ruta`, `estado` y `duracion_ms`, sin tokens ni cuerpos. `/readyz` responde `503` si PostgreSQL no contesta.                                                                                                                                                                                                                                                           |

## Entrega

1. Integra el PR en `main` con una aprobación de otra persona del grupo y los checks `calidad`, `seguridad` e `imagen` aprobados.
2. Espera el run de `ci` correspondiente al commit resultante de `main`.
3. Crea el tag `hito-2` sobre ese commit y publica la release desde ese tag.
4. Incluye en las notas el commit, el enlace al run de CI, el enlace al run del e2e en rojo y el enlace a `docs/modos-de-falla.md` de esa versión.
5. Comprueba que el workflow `publicacion` adjuntó `openapi.yaml`, los SBOM CycloneDX de `api` y `migrate` y sus firmas.
6. Abre el issue **Entrega Hito 2**, completa su checklist y enlaza la release para la revisión del ayudante.
