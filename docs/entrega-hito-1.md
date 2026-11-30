# Entrega del Hito 1

## Ejecutar la demostración

Configura el `.env` local con `make env` y define `API_ENV=dev` y `API_MOCKS=true` para esta demostración. Desde el Hito 2, el valor por defecto es `API_MOCKS=false`.

```bash
docker compose up -d --build
```

Abre el [frontend](http://localhost:5120) y la [documentación interactiva](http://localhost:5121/api/docs). El entorno inicia PostgreSQL, las migraciones, la API y el frontend. Los lotes de demostración viven en memoria y se reinician al recrear el backend.

Para ejecutar la comprobación de endpoints desde Git Bash o Linux, con `curl` y `jq` instalados, usa el siguiente comando desde la raíz.

```bash
bash scripts/verificar-hito1.sh
```

El job `imagen` repite esta comprobación en CI después de levantar Compose. Verifica salud, documentación, consultas de lotes y registros, recepción de JSON, generación de datos JSON/CSV y rechazo de solicitudes fuera del contrato.

La app de desarrollo permite probar MSW desde el enlace **Probar con mocks MSW**. Ese modo usa respuestas estáticas en el navegador. Los microcomponentes exportados reciben la URL de su API por props.

El paquete UI se compila con `pnpm --filter @pingeso-civil/gestor-de-info-ui build:ui`. Publica JavaScript y declaraciones TypeScript de los microcomponentes en `dist-ui`. La app de desarrollo y el worker MSW se distribuyen con la imagen web de demostración.

Para ejecutar el flujo persistente, configura `API_MOCKS=false`. En `API_ENV=test` y `API_ENV=prod`, la API requiere JWT y un `AUTH_JWKS_URL` accesible del proveedor de identidad.

## Preparar la entrega

1. Integra el PR en `main` con una aprobación de otra persona del grupo y los checks `calidad`, `seguridad` e `imagen` aprobados.
2. Espera el run de `ci` correspondiente al commit resultante de `main`.
3. Crea el tag `hito-1` sobre ese commit y publica la release desde ese tag.
4. Incluye en las notas el commit, el enlace al run de CI, los cambios y el enlace a `docs/modos-de-falla.md` de esa versión.
5. Comprueba que el workflow `publicacion` adjuntó `openapi.yaml` a la release. El workflow valida que el commit pertenezca a `main` y tenga los tres jobs aprobados.
6. Abre el issue **Entrega Hito 1**, completa su checklist y enlaza la release para la revisión del ayudante.

El Hito 1 adjunta el contrato de la versión entregada. El SBOM CycloneDX corresponde al Hito 2. Los tags `hito-*` se conservan como evidencia de la versión evaluada.

## Notas de release

Completa estos campos con los datos del commit integrado antes de publicar.

- Commit evaluado y tag `hito-1`.
- Enlace al run exitoso de `ci` para ese commit.
- Contrato `openapi.yaml` adjunto.
- Enlace a los modos de falla de ese commit.
- Modo de prueba y comandos indicados en este documento.

La entrega incorpora la validación del cuerpo JSON mediante el esquema de Huma, los mocks de desarrollo para recorrer los endpoints, los microcomponentes con MSW, los contratos externos y la comprobación de Compose en CI.
