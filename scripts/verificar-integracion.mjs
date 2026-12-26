// Ejecutar en el host con el Compose de la rama. --caida solo para un proyecto aislado.
import { cliente, esperarAPI } from './cliente-integracion.mjs'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { setTimeout as esperar } from 'node:timers/promises'

const web = 'http://127.0.0.1:' + (process.env.INTEGRACION_WEB_PORT ?? 5120)
const api = 'http://127.0.0.1:' + (process.env.INTEGRACION_API_PORT ?? 5121)
const id = randomUUID()
const referencia = 'PT2-' + id
const lote = {
  origen: 'Integración',
  referencia_externa: referencia,
  registros: [{ folio: referencia, nombre: 'Ana Pérez', correo: 'ana@example.com' }],
}

const llamar = cliente(id)

async function problema(respuesta, estado) {
  assert.equal(respuesta.status, estado)
  assert.match(respuesta.headers['content-type'], /^application\/problem\+json/)
  const error = respuesta.json()
  assert.equal(error.status, estado)
  assert.ok(error.detail)
  assert.equal(error.request_id, id)
}

async function ingresar(correo, contrasena, bloqueado = false) {
  const res = await llamar(web + '/api/sesiones', {
    datos: { correo, contrasena },
    clave: randomUUID(),
  })
  if (bloqueado) return problema(res, 403)
  assert.equal(res.status, 200, 'login de ' + correo)
  const token = res.headers['set-cookie']?.[0]?.match(/\bsesion=([^;]+)/)?.[1]
  assert.ok(token, 'falta la cookie del proveedor')
  return token
}

function compose(accion, servicio) {
  const ejecutables = {
    win32: 'C:\\Program Files\\Docker\\Docker\\resources\\bin\\docker.exe',
    darwin: '/Applications/Docker.app/Contents/Resources/bin/docker',
    linux: '/usr/bin/docker',
  }
  execFileSync(
    ejecutables[process.platform],
    [
      'compose',
      '-f',
      'compose.integracion.yaml',
      '-f',
      'compose.rama.yaml',
      accion,
      servicio,
    ],
    {
      stdio: 'inherit',
      timeout: 60000,
    }
  )
}

const ruta = api + '/api/v1/lotes'
await esperarAPI(llamar, web)
await ingresar('bloqueado@dev.local', 'bloqueado-dev-local', true)
const lector = await ingresar('usuario@dev.local', 'usuario-dev-local')
await problema(await llamar(ruta, { token: lector, datos: lote, clave: id }), 403)
await problema(await llamar(ruta), 401)
const token = await ingresar('gestor@integracion.invalid', 'gestor-local-test')
const enviar = () => llamar(ruta, { token, datos: lote, clave: id })
console.log('Sesiones y permisos verificados')

if (process.argv.includes('--caida') || process.env.INTEGRACION_PROBAR_CAIDA === 'true') {
  assert.equal((await llamar(ruta, { token })).status, 200)
  try {
    compose('stop', 'identidad')
    assert.equal((await llamar(ruta, { token })).status, 200, 'sesión con llave en caché')
    await problema(await llamar(web + '/api/sesiones/actual', { token }), 503)
    compose('restart', 'gestor')
    await esperarAPI(llamar, api)
    await problema(await enviar(), 503)
    assert.equal((await llamar(api + '/readyz')).status, 200)
  } finally {
    compose('start', 'identidad')
    await esperarAPI(
      llamar,
      'http://127.0.0.1:' + (process.env.INTEGRACION_IDENTIDAD_PORT ?? 5161)
    )
    await esperar(1100)
  }
  console.log('Caída y recuperación de Identidad verificadas')
}

const respuestas = await Promise.all(Array.from({ length: 5 }, enviar))
assert.deepEqual(respuestas.map((r) => r.status).sort(), [200, 200, 200, 200, 201])
const lotes = respuestas.map((r) => r.json())
assert.ok(lotes[0].id)
assert.ok(lotes.every((l) => l.id === lotes[0].id && l.aceptados === 1))
await problema(
  await llamar(ruta, { token, datos: { ...lote, origen: 'Otro' }, clave: id }),
  409
)
const lectura = await llamar(ruta + '/' + lotes[0].id, { token })
assert.equal(lectura.status, 200)
assert.equal(lectura.json().id, lotes[0].id)
console.log(
  'Cinco envíos concurrentes, una creación y cuatro reintentos. Conflicto 409 verificado.'
)
