## Evidencia

- Release y tag `hito-3`: https://github.com/PINGESO-CIVIL/gestor-de-info/releases/tag/hito-3
- Commit evaluado de `main`: `<SHA_COMMIT>`
- Run de CI exitoso de ese commit (incluyendo job `integracion`): `<URL_RUN_CI>`
- Imágenes públicas en GHCR (`hito-3` y `<SHA_CORTO>`):
  - `ghcr.io/pingeso-civil/gestor-de-info-api:hito-3` (`digest: sha256:...`)
  - `ghcr.io/pingeso-civil/gestor-de-info-migrate:hito-3` (`digest: sha256:...`)
- Paquete UI en GitHub Packages: `@pingeso-civil/gestor-de-info-ui@0.3.0`
- Contrato y compatibilidad contra `hito-2`: `openapi.yaml` adjunto a la release y verificación `oasdiff` (`<URL_O_ARTEFACTO>`)
- Versiones de proveedores utilizadas (documentadas en notas de la release y `contracts/externos/`):
  - Usuarios y Roles: `<TAG_O_SHA>`
  - Extractor OCR: `<TAG_O_SHA>`
  - Flujo integrado con consumidores (Reportes / Plantillas): `<TAG_O_SHA>`
- SBOM CycloneDX adjuntos a la release: `sbom-api.cdx.json` y `sbom-migrate.cdx.json` (con firmas Cosign)
- SonarQube Quality Gate en verde sobre el commit entregado: https://sonarcloud.io/project/overview?id=PINGESO-CIVIL_gestor-de-info
- Escaneos Trivy (repositorio e imágenes) y Gitleaks en verde: `<URL_JOB_SEGURIDAD_E_IMAGEN>`
- Entorno integrado adjunto a la release: `compose.integracion.yaml`
- Modos de falla con fallas entre servicios: `https://github.com/PINGESO-CIVIL/gestor-de-info/blob/<SHA_COMMIT>/docs/modos-de-falla.md`
- E2E de integración (golden en `e2e/testdata/integracion/` y escenario de proveedor caído): `<URL_O_ARTEFACTO_E2E>`
- Run del E2E en rojo con la protección quitada: `<URL_RUN_ROJO>`
- Trazabilidad entre servicios (`request_id` seguido en logs de tres o más servicios): `<URL_O_EVIDENCIA_LOGS>`
- Guion de demostración: `https://github.com/PINGESO-CIVIL/gestor-de-info/blob/<SHA_COMMIT>/docs/demo-hito-3.md`
- Issues de integración cruzados / dependencias bloqueadas: #88 `<Y_OTROS_ISSUES_SI_APLICA>`

## Paso previo obligatorio

- [ ] Imagen base propia (`hito-2` / `latest`) de `gestor-de-info-api` y `gestor-de-info-migrate` publicada y con visibilidad pública en `ghcr.io/pingeso-civil/`.
- [ ] Proveedores de los que depende el servicio con release `hito-2` publicada e imagen accesible en GHCR (o issue abierto en su repositorio y aviso al ayudante).
- [ ] Contratos en `contracts/externos/` coinciden con los publicados por cada proveedor.
- [ ] Canal acordado con cada grupo proveedor y consumidor mediante issues cruzados con la etiqueta `integracion`.

## Consumo de proveedores reales · DAS §2

- [ ] Ningún cliente de otro servicio apunta a `prism mock` ni a handlers MSW fuera de las pruebas unitarias.
- [ ] Cada `<SERVICIO>_URL` apunta al servicio real en el entorno integrado, y la URL se valida al arrancar.
- [ ] Contrato de cada proveedor en `contracts/externos/<servicio>.yaml` tomado de su release, con la versión anotada en el encabezado del archivo.
- [ ] Cliente de cada proveedor regenerado desde ese contrato, sin cambios a mano.
- [ ] Prueba de contrato del consumidor: las respuestas reales del proveedor se validan contra su `openapi.yaml` (por ejemplo con `prism proxy` o un validador en el e2e).

## Publicación para los consumidores · DAS §2 y §7

- [ ] El job `imagen` / publicación sube las imágenes a `ghcr.io/pingeso-civil/gestor-de-info-api` y `ghcr.io/pingeso-civil/gestor-de-info-migrate` con el tag `hito-3` y el SHA del commit, con visibilidad pública en GHCR.
- [ ] Contrato sin cambios incompatibles contra `hito-2` (o, si hubo alguno, acordado con los consumidores en un issue enlazado y expuesto como versión nueva del endpoint).
- [ ] `README.md` con la URL de las imágenes, las variables de entorno que necesita y los servicios de los que depende.

## Entorno integrado · DAS §4 y §8

- [ ] `compose.integracion.yaml` levanta el servicio, su base PostgreSQL y todos sus proveedores desde sus imágenes publicadas, con `docker compose -f compose.integracion.yaml up -d`.
- [ ] Los proveedores se levantan con sus propias migraciones y bases. Ningún servicio comparte base con otro.
- [ ] Datos de prueba sembrados por la API de cada dueño, no con inserts directos en bases ajenas.
- [ ] El frontend del servicio funciona en el entorno integrado contra las APIs reales.

## Autenticación entre servicios · DAS §5

- [ ] El JWT lo emite el servicio de autenticación real, y cada servicio lo valida contra su `AUTH_JWKS_URL`.
- [ ] Las llamadas a otros servicios reenvían el JWT del usuario (y si alguna usa credenciales de servicio, está documentado qué permiso tiene y por qué).
- [ ] Un usuario sin el permiso que pide el proveedor recibe el rechazo del proveedor, traducido a un error RFC 9457 claro para el cliente.

## Consistencia y resiliencia · DAS §2 y §3

- [ ] Las operaciones que cambian datos en otro servicio usan `Idempotency-Key`, y un reintento no duplica el efecto.
- [ ] Los reintentos se hacen solo sobre operaciones idempotentes, con un máximo de intentos y espera creciente.
- [ ] Una operación que toca varios servicios y falla a mitad de camino se compensa o queda en un estado explícito y recuperable, nunca a medias sin registro.
- [ ] `/readyz` depende solo de la base propia. Que un proveedor esté caído no saca de servicio al consumidor completo.
- [ ] `docs/modos-de-falla.md` actualizado con las fallas entre servicios: proveedor caído, lento, que rechaza o que responde fuera de contrato.

## Pruebas de integración · DAS §9

- [ ] E2E de integración sobre el entorno integrado que recorre al menos un flujo de negocio que cruza tres o más servicios (o en coordinación con un consumidor en caso de actuar como proveedor base).
- [ ] Al menos un escenario de falla entre servicios: un proveedor detenido o lento a propósito, con el error y el estado final esperados.
- [ ] Reporte determinista comparado con un golden en `e2e/testdata/integracion/`.
- [ ] Evidencia de que el e2e falla al quitar a propósito la protección que prueba (por ejemplo el timeout o la `Idempotency-Key`).
- [ ] El job de integración corre en el pipeline sobre el commit entregado.

## Observabilidad entre servicios · DAS §8

- [ ] El `X-Request-Id` que llega se reenvía a cada proveedor y aparece en los logs de todos los servicios que toca la operación.
- [ ] Los logs de las llamadas salientes registran `servicio_destino`, `ruta`, `estado` y `duracion_ms`.
- [ ] Evidencia de una operación seguida por su `request_id` a través de al menos tres servicios.

## Umbrales · DAS §6 y §7

- [ ] Quality Gate de SonarQube en verde sobre el commit entregado.
- [ ] Jobs `calidad`, `seguridad`, `imagen` e `integracion` en verde.
- [ ] Excepciones de Trivy en `.trivyignore.yaml` revisadas: ninguna con la fecha de revisión vencida (o sin `.trivyignore.yaml`).

## Demostración · revisión con nota

- [ ] Demostración en vivo del flujo de negocio completo desde el frontend, con el entorno integrado levantado desde cero.
- [ ] Demostración de un proveedor caído durante la operación y de cómo responde el servicio.
- [ ] Guion de la demostración en `docs/demo-hito-3.md`, con los pasos, los usuarios de prueba y el resultado esperado de cada paso.

## Revisión del ayudante

Registrar aquí las observaciones y la aprobación.
