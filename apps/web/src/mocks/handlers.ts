import { http, HttpResponse } from 'msw'
import type { components } from '../types/openapi'

type HealthResponse = components['schemas']['HealthResponse']
type LoteDetalle = components['schemas']['LoteDetalle']
type Registro = components['schemas']['Registro']

const loteId = '550e8400-e29b-41d4-a716-446655440000'
const registros: Registro[] = [
  {
    id: '660e8400-e29b-41d4-a716-446655440000',
    lote_id: loteId,
    posicion: 1,
    folio: 'DOC-001',
    nombre: 'Camila Soto',
    correo: 'camila@example.com',
    creado_en: '2026-11-20T12:00:00Z',
  },
  {
    id: '660e8400-e29b-41d4-a716-446655440001',
    lote_id: loteId,
    posicion: 2,
    folio: 'DOC-002',
    nombre: 'Diego Pérez',
    correo: 'diego@example.com',
    creado_en: '2026-11-20T12:00:00Z',
  },
]

const lote: LoteDetalle = {
  id: loteId,
  origen: 'Extractor OCR',
  referencia_externa: 'lote-msw-001',
  recibidos: 5,
  aceptados: 2,
  rechazados: 3,
  creado_en: '2026-11-20T12:00:00Z',
  rechazos: [
    { posicion: 3, folio: 'DOC-003', motivos: ['falta_nombre'] },
    { posicion: 4, folio: 'DOC-004', motivos: ['correo_invalido'] },
    { posicion: 5, folio: 'DOC-001', motivos: ['folio_duplicado'] },
  ],
}

function noEncontrado() {
  return HttpResponse.json(
    {
      type: 'about:blank',
      title: 'Not Found',
      status: 404,
      detail: 'Recurso inexistente',
      code: 'not_found',
    },
    { status: 404, headers: { 'Content-Type': 'application/problem+json' } }
  )
}

export function createMockHealthResponse(connected = true): HealthResponse {
  return {
    status: connected ? 'healthy' : 'degraded',
    service_name: 'MS Gestor de Información',
    environment: 'development',
    uptime: '1m30s',
    timestamp: '2026-11-20T12:00:00Z',
    database: {
      engine: 'PostgreSQL',
      connected,
      message: connected
        ? 'Base de datos conectada y operativa'
        : 'PostgreSQL no está disponible',
    },
    role: 'Gestor de Información',
    line_of_work: {
      depends_on: ['Extractor de Datos OCR'],
      consumers: ['Motor de Reportes'],
      capabilities: [
        'Carga de información',
        'Limpieza y validación de datos',
        'Inserción masiva de datos',
      ],
    },
  }
}

export const handlers = [
  http.get('*/healthz', () => HttpResponse.json({ status: 'ok' })),
  http.get('*/readyz', () => HttpResponse.json(createMockHealthResponse())),
  http.get('*/api/health', () => {
    return HttpResponse.json(createMockHealthResponse(true), { status: 200 })
  }),
  http.post('*/api/v1/lotes', () => HttpResponse.json(lote, { status: 201 })),
  http.get('*/api/v1/lotes', () =>
    HttpResponse.json({ total: 1, pagina: 1, tamano_pagina: 50, elementos: [lote] })
  ),
  http.get('*/api/v1/lotes/:id/rechazos', ({ params }) =>
    params.id === loteId
      ? HttpResponse.json({ elementos: lote.rechazos })
      : noEncontrado()
  ),
  http.get('*/api/v1/lotes/:id', ({ params }) =>
    params.id === loteId ? HttpResponse.json(lote) : noEncontrado()
  ),
  http.get('*/api/v1/registros', () =>
    HttpResponse.json({ total: 2, pagina: 1, tamano_pagina: 50, elementos: registros })
  ),
  http.get('*/api/v1/registros/:id', ({ params }) => {
    const registro = registros.find((item) => item.id === params.id)
    return registro ? HttpResponse.json(registro) : noEncontrado()
  }),
  http.get('*/api/v1/mocks/datos-sucios', ({ request }) => {
    const query = new URL(request.url).searchParams
    const cantidad = Number(query.get('cantidad') ?? 20)
    const formato = query.get('formato') ?? 'json'
    if (
      !Number.isInteger(cantidad) ||
      cantidad < 1 ||
      cantidad > 5000 ||
      !['json', 'csv'].includes(formato)
    ) {
      return HttpResponse.json(
        {
          type: 'about:blank',
          title: 'Bad Request',
          status: 400,
          detail: 'Parámetros inválidos',
          code: 'invalid_data',
        },
        { status: 400, headers: { 'Content-Type': 'application/problem+json' } }
      )
    }
    const entradas = Array.from({ length: cantidad }, () => ({
      folio: ' doc-001 ',
      nombre: ' Camila   Soto ',
      correo: ' CAMILA@EXAMPLE.COM ',
    }))
    if (formato === 'csv') {
      const filas = entradas.map(({ folio, nombre, correo }) =>
        [folio, nombre, correo].join(',')
      )
      return new HttpResponse(['folio,nombre,correo', ...filas].join('\n'), {
        headers: { 'Content-Type': 'text/csv; charset=utf-8' },
      })
    }
    return HttpResponse.json({
      origen: 'Extractor OCR',
      referencia_externa: 'lote-msw-001',
      registros: entradas,
    })
  }),
]
