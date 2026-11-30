---
name: Entrega Hito 2
about: Lógica real, persistencia, pruebas y umbrales de calidad
title: 'Entrega Hito 2 - Gestor de Información'
---

## Evidencia

- Release y tag `hito-2`.
- Commit evaluado de `main`.
- Run de CI exitoso de ese commit.
- Run del e2e en rojo con la protección quitada.
- Contrato y SBOM adjuntos a la release.
- Modos de falla de la versión entregada.

## Lógica real y persistencia

- [ ] Ningún endpoint devuelve datos simulados con la configuración por defecto.
- [ ] Handler, Service y Store sobre PostgreSQL, sin llamadas del handler al store.
- [ ] Esquema en migraciones goose y queries generadas con sqlc.
- [ ] UUID en la API y fechas en `timestamptz`.
- [ ] `migrate` corre antes que la API, y la API no migra al arrancar.
- [ ] Auditoría de quién, qué y cuándo en la tabla `auditoria`.

## Seguridad

- [ ] JWT validado contra `AUTH_JWKS_URL`.
- [ ] Matriz de acceso por rol en `acceso_test.go`.
- [ ] `Idempotency-Key` en la creación de lotes.
- [ ] Errores sin trazas, SQL ni rutas internas.
- [ ] Configuración validada al arrancar y sin secretos en el repositorio, la imagen ni `VITE_*`.

## Pruebas

- [ ] `docs/modos-de-falla.md` actualizado con la lógica real.
- [ ] E2E con el binario real contra PostgreSQL real y reporte comparado con golden.
- [ ] Escenario de concurrencia sobre el mismo folio.
- [ ] Evidencia del e2e en rojo al quitar la protección.
- [ ] Fechas probadas con `TZ=UTC` y `TZ=Pacific/Auckland`.

## Umbrales y observabilidad

- [ ] Quality Gate de SonarQube en verde con cobertura desde los e2e.
- [ ] Jobs `seguridad` e `imagen` en verde, sin excepciones de Trivy.
- [ ] Logs JSON con los campos obligatorios y sin datos sensibles.
- [ ] `/readyz` responde 200 solo si PostgreSQL contesta.

## Revisión del ayudante

Registrar aquí las observaciones y la aprobación.
