# Integración de Gestor con Usuarios y Roles

## Inicio desde la raíz del repositorio

```powershell
docker compose -f compose.integracion.yaml up -d
docker compose -f compose.integracion.yaml ps -a
docker compose -f compose.integracion.yaml logs siembra
```

Abre [la web](http://localhost:5120). El formulario usa la API real de Identidad. En este proyecto aislado, los contenedores de migración, generación de llave y siembra deben terminar con código 0. Los datos persisten entre arranques. Si ya tienes puertos ocupados, configura `INTEGRACION_WEB_PORT`, `INTEGRACION_API_PORT` e `INTEGRACION_IDENTIDAD_PORT` en la misma terminal antes de levantar el entorno y ejecutar las verificaciones.

| Cuenta de prueba             | Contraseña de prueba  | Resultado                                                                         |
| ---------------------------- | --------------------- | --------------------------------------------------------------------------------- |
| `gestor@integracion.invalid` | `gestor-local-test`   | Puede crear y consultar lotes y leer registros.                                   |
| `usuario@dev.local`          | `usuario-dev-local`   | Inicia sesión sin permiso para cargar. La API responde 403 si se intenta guardar. |
| `bloqueado@dev.local`        | `bloqueado-dev-local` | Identidad rechaza el inicio de sesión con 403.                                    |

Entra con la primera cuenta y pulsa **Procesar lote**. La vista previa es local. La confirmación muestra el identificador devuelto por [Gestor](http://localhost:5121/api/docs). Al volver a enviar el mismo contenido en el formulario se conserva la clave. Para probar una carga nueva, cambia los folios por valores que no estén registrados.

## Imágenes y aislamiento

- Gestor usa las imágenes públicas `gestor-de-info-api` y `gestor-de-info-migrate` de `hito-2` por defecto, fijadas por digest. Para usar ambas imágenes de una publicación posterior se puede definir `$env:GESTOR_VERSION = 'hito-3'` una vez disponible en GHCR. Hasta entonces, usa la variante de rama para verificar los cambios nuevos del backend.
- Usuarios y Roles usa `usuarios-roles-api` y `usuarios-roles-migrate` de `7ff3f26` en GHCR. Su [API](http://localhost:5161/api/docs) usa el modo `test`. La llave privada se genera en un volumen de Docker, solo accesible al inicializador y a Identidad. El frontend se compila desde este repositorio. No se compila código de otros equipos.
- Cada servicio tiene su PostgreSQL, red de datos, volumen y migraciones. Las bases no publican puertos. Los valores de conexión predeterminados son exclusivos de esta demostración local. Se pueden personalizar con `INTEGRACION_GESTOR_DB` e `INTEGRACION_IDENTIDAD_DB` antes del primer inicio, con valores compatibles con una URL.
- OCR envía lotes y Reportes consulta registros. Ninguno es proveedor de Gestor en este flujo. La prueba de este documento cubre Gestor e Identidad. El recorrido con un tercer servicio corresponde al apartado de pruebas de integración del equipo.

## Sesión y escrituras

El servidor web reenvía únicamente el inicio, consulta y cierre de sesión a Identidad por el mismo origen. La cookie `sesion` es HttpOnly, Secure y SameSite=Lax. En la consulta, el proxy reenvía el JWT como Bearer. En el cierre conserva la cookie y el origen para que Identidad aplique sus controles. No se guardan tokens en JavaScript. La API de Gestor valida firma, vencimiento, sujeto, emisor `pingeso-identidad`, audiencia `pingeso` y permisos. Las llaves públicas de `AUTH_JWKS_URL` se consultan bajo demanda y se conservan hasta una hora. Gestor no necesita credenciales de servicio.

El proveedor inicializa sus cuentas de prueba en modo test. El proceso `siembra` usa el administrador de prueba del proveedor para crear el rol y la cuenta de integración por API. Luego inicia sesión como esa cuenta, con solo `lotes:operar`, `lotes:leer` y `registros:leer`, para crear el lote inicial. La siembra envía claves estables para estas altas. Si el proveedor ya creó el rol o usuario, se comprueba el rol y se vuelve a iniciar sesión. Una interrupción deja el proceso en error y se puede reanudar con `docker compose -f compose.integracion.yaml run --rm --no-deps siembra`. No hay escrituras SQL en bases ajenas.

## Verificar el código de la rama

```powershell
docker compose -f compose.integracion.yaml -f compose.rama.yaml up -d --build
node scripts/verificar-integracion.mjs
```

Esta variante compila solo las imágenes propias. El verificador requiere Node 22.22.0. Comprueba el 403 del proveedor, el 403 por permisos de Gestor, el 401 sin sesión y cinco solicitudes simultáneas con la misma clave. Espera una creación, cuatro reenvíos con el mismo identificador y un 409 al cambiar el cuerpo.

Para ensayar la caída, usa únicamente un proyecto de pruebas aislado con la variante de rama.

```powershell
node scripts/verificar-integracion.mjs --caida
```

La prueba detiene Identidad, comprueba la caché y reinicia Gestor para probar una consulta sin llaves. Exige 503 al intentar escribir y 200 en `/readyz`. Vuelve a iniciar Identidad en un bloque de recuperación y comprueba que se pueda crear el lote con la misma clave. Consulta los [modos de falla](modos-de-falla.md) para interpretar cada resultado.

El job `calidad` levanta la variante de rama en un proyecto aislado, vuelve a ejecutar la siembra, simula la caída y entrega a SonarCloud el informe LCOV de los tres scripts junto con la cobertura de la web.

Para detener el entorno conservando los datos, ejecuta `docker compose -f compose.integracion.yaml down`.
