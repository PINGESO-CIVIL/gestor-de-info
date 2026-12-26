# Hito 3: entregables y evidencia

En el Hito 3 los servicios dejan de probarse solos y pasan a funcionar como un sistema. Cada servicio consume las APIs reales de sus proveedores, ya no los mocks, y los flujos de negocio que cruzan varios servicios funcionan de punta a punta. Se entrega desde el mismo repositorio de la organización `PINGESO-CIVIL`. El detalle técnico de cada punto está en el DAS.

## 1. Qué cambia respecto al Hito 2

En el Hito 2 cada servicio tenía lógica real, pero podía seguir probándose contra `prism mock` o MSW para lo que venía de otros grupos. En el Hito 3 eso ya no basta:

- **Proveedores reales.** Toda llamada a otro servicio va contra su API real, levantada desde la imagen que ese grupo publicó. Los mocks quedan solo para pruebas unitarias.

- **Contratos congelados.** El contrato de cada proveedor se toma de su release `hito-2` o posterior. Un cambio incompatible en un contrato ya consumido necesita acuerdo con los consumidores y una versión nueva del endpoint.

- **Sistema completo.** El entorno integrado levanta el servicio junto con todos sus proveedores, y al menos un flujo de negocio cruza tres o más servicios sin pasos manuales. En el caso de servicios base que no consumen a otros (por ejemplo, autenticación o catálogos puros), este punto se cumple participando como proveedor dentro de un flujo de tres o más servicios junto a sus consumidores.

- **Fallas entre servicios.** Que otro servicio esté caído, lento o rechace la operación es un caso esperado, con su comportamiento escrito y probado.

### Paso previo obligatorio (para destrabar la integración)

Como en el Hito 2 no se exigió publicar la imagen en el registro, **antes de comenzar la integración** todos los grupos deben publicar la imagen de su versión actual (`hito-2` o `latest`) en `ghcr.io/pingeso-civil/<servicio>` y verificar que el paquete en GHCR tenga visibilidad **pública** (o permisos `packages: read` configurados para la organización), evitando errores `403` en el entorno integrado y en el pipeline de los consumidores.

Antes de empezar, cada grupo confirma lo siguiente:

- \[ \] Su propia imagen base (`hito-2` o `latest`) está publicada y visible en GHCR para sus consumidores.

- \[ \] Los proveedores de los que depende el servicio tienen su release `hito-2` publicada con imagen accesible en GHCR. Si alguno no la tiene, se avisa al ayudante y se abre un issue en el repositorio de ese grupo.

- \[ \] Los contratos en `contracts/externos/` coinciden con los publicados por cada proveedor.

- \[ \] Hay un canal acordado con cada grupo proveedor y consumidor para reportar incompatibilidades, idealmente issues cruzados con la etiqueta `integracion`.

## 2. Qué debe tener el hito

El entregable se verifica en el repositorio de la organización y en el entorno integrado. La fecha es común a ambas secciones.

| Hito            | Fecha | Se aprueba con                                                                                                                                   |
| --------------- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| 3\. Integración | 08/01 | Consumo real de todos los proveedores, flujo de punta a punta entre servicios, fallas entre servicios manejadas y umbrales del Hito 2 mantenidos |

### Hito 3: Integración

Cada servicio reemplaza los mocks de sus proveedores por sus APIs reales y publica su imagen para que sus consumidores hagan lo mismo. El grupo entrega un `compose.integracion.yaml` que levanta su servicio con los proveedores en las versiones publicadas, sin compilar código de otros grupos.

En este hito se revisa con nota la integración: que el flujo de negocio funcione de punta a punta, que la autenticación sea la del servicio de auth real, que un mismo `X-Request-Id` permita seguir una operación por todos los servicios que toca y que ninguna falla de otro servicio deje datos a medias.

Los umbrales del Hito 2 se siguen exigiendo sobre el commit entregado:

| Escáner                       | Umbral para aprobar                                                                                             |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------- |
| SonarQube, código nuevo       | 0 bugs y 0 vulnerabilidades nuevas, 100% de hotspots revisados, duplicación bajo 3% y cobertura de al menos 60% |
| Trivy, repositorio e imágenes | 0 hallazgos HIGH o CRITICAL con corrección disponible                                                           |
| Gitleaks                      | 0 hallazgos, sin excepciones                                                                                    |

Lo que verifica el pipeline se acepta con el run en verde. El resto lo revisa el ayudante en el repositorio y en la demostración.

## 3. Checklist del Hito 3

Es la lista de la plantilla "Entrega Hito 3". Todo lo del Hito 1 y del Hito 2 se sigue cumpliendo, y esta lista agrega lo propio de la integración.

### Consumo de proveedores reales · DAS §2

- \[ \] Ningún cliente de otro servicio apunta a `prism mock` ni a handlers MSW fuera de las pruebas unitarias.

- \[ \] Cada `<SERVICIO>_URL` apunta al servicio real en el entorno integrado, y la URL se valida al arrancar.

- \[ \] Contrato de cada proveedor en `contracts/externos/<servicio>.yaml` tomado de su release, con la versión anotada en el encabezado del archivo.

- \[ \] Cliente de cada proveedor regenerado desde ese contrato, sin cambios a mano.

- \[ \] Prueba de contrato del consumidor: las respuestas reales del proveedor se validan contra su `openapi.yaml`, por ejemplo con `prism proxy` o un validador en el e2e.

### Publicación para los consumidores · DAS §2 y §7

- \[ \] El job `imagen` publica la imagen en `ghcr.io/pingeso-civil/<servicio>` con el tag `hito-3` y el SHA del commit, con visibilidad pública en GHCR.

- \[ \] Contrato sin cambios incompatibles contra `hito-2`. Si hubo uno, está acordado con los consumidores en un issue enlazado y expuesto como versión nueva del endpoint.

- \[ \] README con la URL de la imagen, las variables de entorno que necesita y los servicios de los que depende.

### Entorno integrado · DAS §4 y §8

- \[ \] `compose.integracion.yaml` levanta el servicio, su base PostgreSQL y todos sus proveedores desde sus imágenes publicadas, con `docker compose -f compose.integracion.yaml up -d`.

- \[ \] Los proveedores se levantan con sus propias migraciones y bases. Ningún servicio comparte base con otro.

- \[ \] Datos de prueba sembrados por la API de cada dueño, no con inserts directos en bases ajenas.

- \[ \] El frontend del servicio funciona en el entorno integrado contra las APIs reales.

### Autenticación entre servicios · DAS §5

- \[ \] El JWT lo emite el servicio de autenticación real, y cada servicio lo valida contra su `AUTH_JWKS_URL`.

- \[ \] Las llamadas a otros servicios reenvían el JWT del usuario. Si alguna usa credenciales de servicio, está documentado qué permiso tiene y por qué.

- \[ \] Un usuario sin el permiso que pide el proveedor recibe el rechazo del proveedor, traducido a un error RFC 9457 claro para el cliente.

### Consistencia y resiliencia · DAS §2 y §3

- \[ \] Las operaciones que cambian datos en otro servicio usan `Idempotency-Key`, y un reintento no duplica el efecto.

- \[ \] Los reintentos se hacen solo sobre operaciones idempotentes, con un máximo de intentos y espera creciente.

- \[ \] Una operación que toca varios servicios y falla a mitad de camino se compensa o queda en un estado explícito y recuperable, nunca a medias sin registro.

- \[ \] `/readyz` depende solo de la base propia. Que un proveedor esté caído no saca de servicio al consumidor completo.

- \[ \] `docs/modos-de-falla.md` actualizado con las fallas entre servicios: proveedor caído, lento, que rechaza o que responde fuera de contrato.

### Pruebas de integración · DAS §9

- \[ \] E2E de integración sobre el entorno integrado que recorre al menos un flujo de negocio que cruza tres o más servicios (los servicios base sin dependencias demuestran este punto en coordinación con un consumidor).

- \[ \] Al menos un escenario de falla entre servicios: un proveedor detenido o lento a propósito, con el error y el estado final esperados.

- \[ \] Reporte determinista comparado con un golden en `e2e/testdata/integracion/`.

- \[ \] Evidencia de que el e2e falla al quitar a propósito la protección que prueba, por ejemplo el timeout o la `Idempotency-Key`.

- \[ \] El job de integración corre en el pipeline sobre el commit entregado.

### Observabilidad entre servicios · DAS §8

- \[ \] El `X-Request-Id` que llega se reenvía a cada proveedor y aparece en los logs de todos los servicios que toca la operación.

- \[ \] Los logs de las llamadas salientes registran `servicio_destino`, `ruta`, `estado` y `duracion_ms`.

- \[ \] Evidencia de una operación seguida por su `request_id` a través de al menos tres servicios.

### Umbrales · DAS §6 y §7

- \[ \] Quality Gate de SonarQube en verde sobre el commit entregado.

- \[ \] Jobs `calidad`, `seguridad`, `imagen` e `integracion` en verde.

- \[ \] Excepciones de Trivy en `.trivyignore.yaml` revisadas: ninguna con la fecha de revisión vencida.

### Demostración · revisión con nota

- \[ \] Demostración en vivo del flujo de negocio completo desde el frontend, con el entorno integrado levantado desde cero.

- \[ \] Demostración de un proveedor caído durante la operación y de cómo responde el servicio.

- \[ \] Guion de la demostración en `docs/demo-hito-3.md`, con los pasos, los usuarios de prueba y el resultado esperado de cada paso.

## 4. Formato de entrega

El hito se entrega como una release de GitHub en el repositorio de la organización, más un issue de entrega con la checklist. Ambos deben estar publicados antes del cierre del hito.

1. **Tag.** Crear el tag `hito-3` sobre el commit de `main` que se entrega, con el pipeline en verde.

2. **Release.** Publicar una release desde ese tag con el `openapi.yaml`, el SBOM CycloneDX generado con `trivy image --format cyclonedx` y el `compose.integracion.yaml` adjuntos. Las notas de la release llevan los cambios, las versiones de cada proveedor usado y los enlaces de la tabla.

3. **Issue de entrega.** Abrir un issue con la plantilla "Entrega Hito 3", marcar lo que se cumple y enlazar la release y los issues de integración con otros grupos. El ayudante revisa en ese issue y lo cierra cuando aprueba.

| Evidencia       | Hito 2                                                        | Hito 3                                                                                         |
| --------------- | ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| Commit evaluado | Tag `hito-2` en `main`                                        | Tag `hito-3` en `main`                                                                         |
| Pipeline        | Run en verde de ese commit                                    | Run en verde de ese commit, incluido el job `integracion`                                      |
| Contrato        | `openapi.yaml` adjunto y oasdiff contra `hito-1`              | `openapi.yaml` adjunto y oasdiff contra `hito-2`                                               |
| Proveedores     | Mocks permitidos                                              | Versión de cada proveedor en las notas de la release                                           |
| Imagen          | No se pidió publicada (se publica como paso previo al Hito 3) | Imagen `hito-3` pública en GHCR                                                                |
| SBOM            | CycloneDX adjunto a la release                                | CycloneDX adjunto a la release                                                                 |
| SonarQube       | Quality Gate en verde para ese commit                         | Quality Gate en verde para ese commit                                                          |
| Entorno         | `docker compose up -d --build`                                | `compose.integracion.yaml` adjunto a la release                                                |
| Modos de falla  | `docs/modos-de-falla.md` actualizado                          | `docs/modos-de-falla.md` con fallas entre servicios                                            |
| E2E             | Golden y un run en rojo con la protección quitada             | Golden de integración, escenario de proveedor caído y un run en rojo con la protección quitada |
| Trazabilidad    | No se pide                                                    | Logs de una operación seguida por su `request_id` en tres o más servicios                      |
| Demostración    | No se pide                                                    | `docs/demo-hito-3.md` y demostración en vivo                                                   |

Los tags `hito-*` quedan protegidos, así que no se pueden mover ni borrar. Lo que se cambie después del tag no cuenta para el hito.

Si un proveedor no llega a publicar su imagen a tiempo, el grupo consumidor no queda reprobado por eso: deja documentada la dependencia bloqueada en el issue de entrega, con el enlace al issue abierto en el repositorio del proveedor, y demuestra el resto del flujo. El ayudante decide cómo se evalúa ese punto.
