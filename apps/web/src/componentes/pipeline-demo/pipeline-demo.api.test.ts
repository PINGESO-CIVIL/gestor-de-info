// @vitest-environment node
import { afterEach, expect, it, vi } from 'vitest'
import { submitBatchToApi } from './pipeline-demo.api'

afterEach(() => vi.unstubAllGlobals())

const entrada = {
  origen: 'OCR',
  referencia_externa: 'cliente',
  registros: [{ folio: 'A', nombre: 'Ana', correo: 'ana@example.com' }],
}

it('no acepta un 201 cuyo cuerpo declara cero registros aceptados', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValue(
        Response.json({ id: 'lote', aceptados: 0, rechazados: 1 }, { status: 201 })
      )
  )
  await expect(submitBatchToApi('http://demo.local', entrada)).rejects.toThrow(
    'respuesta de éxito inválida'
  )
})

it('mantiene el estado HTTP cuando el cuerpo de error no es JSON', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue(new Response('Fallo del servidor', { status: 500 }))
  )
  await expect(submitBatchToApi('http://demo.local', entrada)).rejects.toThrow('HTTP 500')
})
