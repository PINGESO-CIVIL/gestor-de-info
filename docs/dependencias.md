# Dependencias del Pipeline de Información

PT2 es dueño de sus lotes, registros y rechazos. OCR envía información a PT2 y Reportes consulta los registros procesados a través de su API. PT2 utiliza las llaves públicas de Usuarios y Roles para verificar las sesiones.

## Contratos de proveedores

Las copias se obtuvieron del repositorio público del proveedor el 30 de noviembre de 2026. Se conserva su contenido original.

| Copia                                   | Proveedor                                                               | Commit                                     |
| --------------------------------------- | ----------------------------------------------------------------------- | ------------------------------------------ |
| `contracts/externos/identidad.yaml`     | [Usuarios y Roles](https://github.com/PINGESO-CIVIL/usuarios-roles)     | `2d5ecccfd0fd27415ffbd4d6dd017ed895d94fd1` |
| `contracts/externos/extractor-ocr.yaml` | [Extractor OCR](https://github.com/PINGESO-CIVIL/PINGESO-extractor-ocr) | `324c50065a5f7f1f87ad064dd276cd43fb581aaf` |

Usuarios y Roles publica `GET /.well-known/jwks.json` y usa la cookie `sesion`. `AUTH_JWKS_URL` debe apuntar a esa ruta en una dirección accesible desde la API. El cliente Go de esa operación se genera en `apps/api/internal/client/identidad/client.gen.go` mediante `pnpm codegen:externos`. La validación y caché de JWT usa keyfunc.

El Compose del proveedor publica la API en `127.0.0.1:5161`. Desde el backend de nuestro Compose se puede configurar `http://host.docker.internal:5161/.well-known/jwks.json` cuando ambos servicios se ejecutan en el mismo equipo.

OCR actúa como emisor de los lotes. Para esta operación consume `POST /api/v1/lotes` de nuestro contrato. PT2 no necesita llamar a la API de OCR para recibir esa información. Su contrato externo queda copiado como referencia de integración.

## Compilación de las migraciones

La imagen conserva Goose `v3.24.1`, compilado con el `go.mod` y `go.sum` del servicio y únicamente el driver PostgreSQL. `-mod=readonly` impide modificar el grafo durante el build. `godotenv v1.5.1` y `xflag v0.1.0` son dependencias de su CLI.

La instalación aislada `go install ...@v3.24.1` indicada por la plantilla usa dependencias antiguas del módulo de Goose. Trivy detectó 28 vulnerabilidades HIGH/CRITICAL en ese binario, incluyendo pgx `v5.7.1`. La compilación usa pgx `v5.10.0` y los módulos corregidos ya fijados en este repositorio, sin cambiar la versión de Goose ni agregar excepciones al escáner. La prueba de Compose comprueba que el binario aplica las migraciones antes de iniciar la API.

## Demostración del Hito 1

`API_MOCKS=true` con `API_ENV=dev` usa un store en memoria y un lote inicial con folios `DEMO-*`. Permite recorrer las operaciones del contrato mientras identidad y OCR se desarrollan en paralelo. PostgreSQL sigue determinando el resultado de `/readyz`.

La app también permite activar los handlers MSW con `?mocks=true` para probar los microcomponentes aislados. Sus respuestas son ejemplos fijos del contrato. Para la demostración completa y con estado de los lotes se usa la API de Compose.
