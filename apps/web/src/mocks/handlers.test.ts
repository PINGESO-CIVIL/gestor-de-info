// @vitest-environment node
import { afterAll, beforeAll, expect, it } from 'vitest'
import { setupServer } from 'msw/node'
import { handlers } from './handlers'

const servidor = setupServer(...handlers)
const base = 'http://demo.local'

beforeAll(() => servidor.listen({ onUnhandledRequest: 'error' }))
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
        { folio: 'DOC-001', nombre: 'Camila Soto', correo: 'camila@example.com' },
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
