// @vitest-environment node
import { afterAll, beforeAll, beforeEach, expect, it } from 'vitest'
import { setupServer } from 'msw/node'
import { handlers, reiniciarMocks } from './handlers'

const servidor = setupServer(...handlers)
const base = 'http://demo.local'

beforeAll(() => servidor.listen({ onUnhandledRequest: 'error' }))
beforeEach(reiniciarMocks)
afterAll(() => servidor.close())

it('recorre lotes, registros y generación CSV usando los mocks del contrato', async () => {
  const salud = await fetch(`${base}/api/health`).then((response) => response.json())
  expect(salud.status).toBe('healthy')

  const creado = await fetch(`${base}/api/v1/lotes`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      origen: 'OCR',
      referencia_externa: 'msw-1',
      registros: [
        { folio: 'MSW-NUEVO', nombre: 'Camila Soto', correo: 'camila@example.com' },
      ],
    }),
  })
  expect(creado.status).toBe(201)
  const lote = await creado.json()
  expect(lote.aceptados + lote.rechazados).toBe(lote.recibidos)

  for (const ruta of [
    '/api/v1/lotes',
    `/api/v1/lotes/${lote.id}`,
    `/api/v1/lotes/${lote.id}/rechazos`,
  ]) {
    expect((await fetch(base + ruta)).status).toBe(200)
  }
  const registros = await fetch(`${base}/api/v1/registros`).then((response) =>
    response.json()
  )
  const detalle = await fetch(`${base}/api/v1/registros/${registros.elementos[0].id}`)
  expect(detalle.status).toBe(200)

  const csv = await fetch(`${base}/api/v1/mocks/datos-sucios?cantidad=3&formato=csv`)
  expect(csv.headers.get('content-type')).toContain('text/csv')
  expect((await csv.text()).split('\n')).toHaveLength(4)
  expect((await fetch(`${base}/api/v1/mocks/datos-sucios?cantidad=0`)).status).toBe(400)
})

function enviar(registros: unknown[], clave?: string) {
  return fetch(`${base}/api/v1/lotes`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(clave ? { 'Idempotency-Key': clave } : {}),
    },
    body: JSON.stringify({ origen: 'OCR', referencia_externa: 'prueba', registros }),
  })
}

it.each([
  [{ folio: '', nombre: 'Ana', correo: 'ana@example.com' }, 'falta_folio'],
  [{ folio: 'NUEVO', nombre: ' ', correo: 'ana@example.com' }, 'falta_nombre'],
  [{ folio: 'NUEVO', nombre: 'Ana', correo: 'incorrecto' }, 'correo_invalido'],
  [{ folio: 'DOC-001', nombre: 'Ana', correo: 'ana@example.com' }, 'folio_ya_registrado'],
] as const)(
  'rechaza todo el lote sin simular una creación: %s',
  async (registro, motivo) => {
    for (let i = 0; i < 2; i++) {
      const respuesta = await enviar([registro], 'corregible')
      expect(respuesta.status).toBe(422)
      expect(respuesta.headers.get('Location')).toBeNull()
      expect(respuesta.headers.get('Content-Type')).toContain('application/problem+json')
      const problema = await respuesta.json()
      expect(problema.status).toBe(422)
      expect(problema.code).toBe('no_valid_records')
      expect(problema.details.rechazos[0].motivos).toContain(motivo)
    }
    expect((await fetch(`${base}/api/v1/lotes`).then((r) => r.json())).total).toBe(1)
  }
)

it('conserva la carga parcial y protege los reintentos y los folios', async () => {
  const valido = { folio: 'nuevo', nombre: ' Ana  Soto ', correo: ' ANA@EXAMPLE.COM ' }
  const invalido = { folio: '', nombre: 'Ana', correo: 'ana@example.com' }
  expect((await enviar([invalido], 'misma-clave')).status).toBe(422)
  const respuesta = await enviar([valido, invalido], 'misma-clave')
  expect(respuesta.status).toBe(201)
  const lote = await respuesta.json()
  expect(lote.aceptados).toBe(1)
  expect(lote.rechazados).toBe(1)
  const repetido = await enviar([valido, invalido], 'misma-clave')
  expect(repetido.status).toBe(200)
  expect((await repetido.json()).id).toBe(lote.id)
  expect((await enviar([valido], 'misma-clave')).status).toBe(409)
  expect((await enviar([valido])).status).toBe(422)
  const registros = await fetch(`${base}/api/v1/registros?lote_id=${lote.id}`).then((r) =>
    r.json()
  )
  expect(registros.elementos).toHaveLength(1)
  expect(registros.elementos[0]).toMatchObject({
    folio: 'NUEVO',
    nombre: 'Ana Soto',
    correo: 'ana@example.com',
  })
})

it('aplica la misma regla de rechazo a CSV y acepta campos entre comillas', async () => {
  const post = (body: string) =>
    fetch(`${base}/api/v1/lotes`, {
      method: 'POST',
      headers: { 'Content-Type': 'text/csv' },
      body,
    })
  expect((await post('folio,nombre,correo\n,Ana,ana@example.com\n')).status).toBe(422)
  expect((await post('folio,nombre\nA,Ana\n')).status).toBe(400)
  expect((await post('folio,nombre,correo\nA,"sin cierre,ana@example.com')).status).toBe(
    400
  )
  const creado = await post(
    '\uFEFFfolio,nombre,correo\r\nCSV-NUEVO,"Soto, Ana",ana@example.com\r\n'
  )
  expect(creado.status).toBe(201)
  expect((await creado.json()).aceptados).toBe(1)
})

it('no devuelve éxito para solicitudes o parámetros fuera del contrato', async () => {
  expect((await enviar([])).status).toBe(400)
  expect((await enviar([{ nombre: 'Ana', correo: 'ana@example.com' }])).status).toBe(400)
  expect(
    (
      await fetch(`${base}/api/v1/lotes`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{',
      })
    ).status
  ).toBe(400)
  expect(
    (
      await fetch(`${base}/api/v1/lotes`, {
        method: 'POST',
        headers: { 'Content-Type': 'text/plain' },
        body: '{}',
      })
    ).status
  ).toBe(415)
  for (const ruta of [
    '/api/v1/lotes?pagina=0',
    '/api/v1/lotes?pagina=1.0',
    '/api/v1/registros?lote_id=invalido',
    '/api/v1/mocks/datos-sucios?semilla=-1',
    '/api/v1/mocks/datos-sucios?cantidad=1.0',
  ]) {
    expect((await fetch(base + ruta)).status).toBe(400)
  }
})
