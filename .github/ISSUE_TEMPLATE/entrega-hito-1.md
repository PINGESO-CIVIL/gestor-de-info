---
name: Entrega Hito 1
about: Contrato, demostración y evidencia de la implementación inicial
title: 'Entrega Hito 1 · Gestor de Información'
---

## Evidencia

- Release y tag `hito-1`.
- Commit evaluado de `main`.
- Run de CI exitoso de ese commit.
- Contrato adjunto a la release.
- Modos de falla de la versión entregada.

## Contrato

- [ ] Structs con tags JSON, validaciones y ejemplos.
- [ ] OpenAPI 3.1 y tipos TypeScript generados, commiteados y sincronizados.
- [ ] Endpoints en español y plural, con identificadores UUID.
- [ ] Entradas validadas de acuerdo con el contrato y permisos declarados.
- [ ] Contrato publicado para los consumidores.

## Demostración y dependencias

- [ ] Endpoints respondiendo con datos simulados que cumplen el contrato.
- [ ] `/api/docs` disponible con `API_ENV=dev`.
- [ ] `/healthz` y `/readyz` responden correctamente.
- [ ] Compose levanta postgres, migrate, backend y frontend en 5120 y 5121.
- [ ] Contratos de proveedores copiados y cliente generado.
- [ ] Mocks disponibles para desarrollar con los proveedores.
- [ ] Dirección de las dependencias documentada en `docs/dependencias.md`.

## Arquitectura y pipeline

- [ ] Handler, Service y Store separados.
- [ ] Dueño único por dato y dependencias sin ciclos.
- [ ] Estructura de la plantilla y modos de falla documentados.
- [ ] Jobs `calidad`, `seguridad` e `imagen` aprobados sobre el commit entregado.
- [ ] Generación del contrato sin diferencias y oasdiff aprobado.
- [ ] `main` exige PR, una aprobación y checks obligatorios.
- [ ] Tags `hito-*` protegidos.

## Revisión del ayudante

Registrar aquí las observaciones y la aprobación de la arquitectura.
