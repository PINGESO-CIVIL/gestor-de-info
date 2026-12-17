import { http, HttpResponse } from 'msw'
import type { components } from '../types/openapi'

type Lote = components['schemas']['LoteDetalle']
type Registro = components['schemas']['Registro']
type Entrada = components['schemas']['SolicitudLote']
type Rechazo = components['schemas']['Rechazo']

const uuid = /^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i
function tieneControl(valor: string) {
  return [...valor].some((caracter) => {
    const codigo = caracter.codePointAt(0) ?? 0
    return codigo < 32 || codigo === 127
  })
}

export function problemaMock(
  estado: number,
  codigo: string,
  detalle: string,
  datos?: unknown
) {
  return HttpResponse.json(
    {
      type: `https://api.pingeso.cl/problems/${codigo}`,
      title: detalle,
      status: estado,
      detail: detalle,
      code: codigo,
      ...(datos ? { details: datos } : {}),
    },
    { status: estado, headers: { 'Content-Type': 'application/problem+json' } }
  )
}

function invalido() {
  return problemaMock(400, 'invalid_data', 'La solicitud contiene datos inválidos')
}

function objeto(valor: unknown): valor is Record<string, unknown> {
  return valor !== null && typeof valor === 'object' && !Array.isArray(valor)
}

function texto(valor: unknown): valor is string {
  return typeof valor === 'string' && [...valor].length <= 254
}

function solicitudValida(valor: unknown): valor is Entrada {
  if (
    !objeto(valor) ||
    Object.keys(valor).some(
      (k) => !['origen', 'referencia_externa', 'registros'].includes(k)
    )
  )
    return false
  if (
    !texto(valor.origen) ||
    tieneControl(valor.origen) ||
    !texto(valor.referencia_externa) ||
    tieneControl(valor.referencia_externa)
  )
    return false
  return (
    Array.isArray(valor.registros) &&
    valor.registros.length > 0 &&
    valor.registros.length <= 5000 &&
    valor.registros.every(
      (r: unknown) =>
        objeto(r) &&
        Object.keys(r).every((k) => ['folio', 'nombre', 'correo'].includes(k)) &&
        texto(r.folio) &&
        texto(r.nombre) &&
        texto(r.correo)
    )
  )
}

// Lector CSV para el mock local: admite comas, saltos de línea y comillas escapadas.
function filasCSV(textoCSV: string): string[][] {
  const filas: string[][] = []
  let fila: string[] = []
  let campo = ''
  let comillas = false
  let cerrado = false
  for (let i = 0; i <= textoCSV.length; i++) {
    let c = i === textoCSV.length ? '\n' : textoCSV[i]
    if (c === '\r' && textoCSV[i + 1] === '\n') {
      c = '\n'
      i++
    }
    if (comillas) {
      if (c === '"' && textoCSV[i + 1] === '"') {
        campo += '"'
        i++
      } else if (c === '"') {
        comillas = false
        cerrado = true
      } else campo += c
    } else if (c === ',' || c === '\n') {
      if (c === ',' || campo || fila.length || cerrado) {
        fila.push(campo)
        if (c === '\n') filas.push(fila)
      }
      if (c === '\n') fila = []
      campo = ''
      cerrado = false
    } else if (c === '"' && !campo && !cerrado) comillas = true
    else {
      if (cerrado || c === '"') throw new Error('CSV inválido')
      campo += c
    }
  }
  if (comillas) throw new Error('CSV inválido')
  return filas
}

async function leerEntrada(request: Request): Promise<Entrada | Response> {
  const tipo = request.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase()
  if (tipo !== 'application/json' && tipo !== 'text/csv')
    return problemaMock(
      415,
      'unsupported_media_type',
      'El Content-Type debe ser application/json o text/csv'
    )
  const cuerpo = await request.text()
  if (new TextEncoder().encode(cuerpo).length > 5 * 1024 * 1024)
    return problemaMock(413, 'payload_too_large', 'El cuerpo supera el tamaño permitido')
  try {
    let datos: unknown
    if (tipo === 'application/json') datos = JSON.parse(cuerpo)
    else {
      const [cabecera, ...filas] = filasCSV(cuerpo)
      const nombres =
        cabecera?.map((c) =>
          c
            .replace(/^\uFEFF/, '')
            .trim()
            .toLowerCase()
        ) ?? []
      if (!['folio', 'nombre', 'correo'].every((c) => nombres.includes(c)))
        return invalido()
      const query = new URL(request.url).searchParams
      datos = {
        origen: query.get('origen') ?? '',
        referencia_externa: query.get('referencia_externa') ?? '',
        registros: filas.map((fila) => ({
          folio: fila[nombres.lastIndexOf('folio')] ?? '',
          nombre: fila[nombres.lastIndexOf('nombre')] ?? '',
          correo: fila[nombres.lastIndexOf('correo')] ?? '',
        })),
      }
    }
    return solicitudValida(datos) ? datos : invalido()
  } catch {
    return invalido()
  }
}

function paginar<T>(request: Request, elementos: T[]) {
  const query = new URL(request.url).searchParams
  const numeroPagina = query.get('pagina') ?? '1'
  const tamanoPagina = query.get('tamano_pagina') ?? '50'
  const pagina = Number(numeroPagina)
  const tamano = Number(tamanoPagina)
  if (
    !/^[+-]?\d+$/.test(numeroPagina) ||
    !/^[+-]?\d+$/.test(tamanoPagina) ||
    !Number.isInteger(pagina) ||
    pagina < 1 ||
    pagina > 1 << 20 ||
    !Number.isInteger(tamano) ||
    tamano < 1 ||
    tamano > 200
  )
    return invalido()
  return HttpResponse.json({
    total: elementos.length,
    pagina,
    tamano_pagina: tamano,
    elementos: elementos.slice((pagina - 1) * tamano, pagina * tamano),
  })
}

export function crearMockLotes(inicial: Lote, iniciales: Registro[]) {
  const lotes = new Map<string, Lote>()
  const registros = new Map<string, Registro>()
  const claves = new Map<string, { huella: string; lote: Lote }>()
  function reiniciar() {
    lotes.clear()
    registros.clear()
    claves.clear()
    lotes.set(inicial.id, inicial)
    for (const registro of iniciales) registros.set(registro.id, registro)
  }
  reiniciar()
  const noEncontrado = () =>
    problemaMock(404, 'not_found', 'El recurso solicitado no existe')
  const handlers = [
    http.post('*/api/v1/lotes', async ({ request }) => {
      const entrada = await leerEntrada(request)
      if (entrada instanceof Response) return entrada
      const clave = request.headers.get('Idempotency-Key') ?? ''
      if (clave && (clave.length > 128 || !/^[!-~]+$/.test(clave))) return invalido()
      const huella = JSON.stringify({
        origen: entrada.origen,
        referencia_externa: entrada.referencia_externa,
        registros: entrada.registros.map(({ folio, nombre, correo }) => ({
          folio,
          nombre,
          correo,
        })),
      })
      const anterior = claves.get(clave)
      if (anterior) {
        return anterior.huella === huella
          ? HttpResponse.json(anterior.lote, {
              status: 200,
              headers: { Location: `/api/v1/lotes/${anterior.lote.id}` },
            })
          : problemaMock(
              409,
              'conflict',
              'La Idempotency-Key ya se usó con otro contenido'
            )
      }
      const aceptados: {
        posicion: number
        folio: string
        nombre: string
        correo: string
      }[] = []
      const rechazos: Rechazo[] = []
      const vistos = new Set<string>()
      const existentes = new Set([...registros.values()].map((r) => r.folio))
      for (const [i, registro] of entrada.registros.entries()) {
        const folio = registro.folio.trim().toUpperCase()
        const nombre = registro.nombre.trim().replace(/\s+/g, ' ')
        const correo = registro.correo.trim().toLowerCase()
        const motivos: string[] = []
        if (!folio) motivos.push('falta_folio')
        if (!nombre) motivos.push('falta_nombre')
        const partes = correo.split('@')
        const dominio = partes[1] ?? ''
        if (
          /\s/.test(correo) ||
          partes.length !== 2 ||
          !partes[0] ||
          dominio.indexOf('.') < 1 ||
          dominio.endsWith('.')
        )
          motivos.push('correo_invalido')
        if (folio && vistos.has(folio)) motivos.push('folio_duplicado')
        if (!motivos.length) {
          vistos.add(folio)
          if (existentes.has(folio)) motivos.push('folio_ya_registrado')
        }
        if (motivos.length) rechazos.push({ posicion: i + 1, folio, motivos })
        else aceptados.push({ posicion: i + 1, folio, nombre, correo })
      }
      if (!aceptados.length)
        return problemaMock(
          422,
          'no_valid_records',
          'El lote no contiene registros válidos y no se creó un lote nuevo',
          {
            recibidos: entrada.registros.length,
            aceptados: 0,
            rechazados: rechazos.length,
            rechazos,
          }
        )
      const id = crypto.randomUUID()
      const creado_en = new Date().toISOString()
      const lote: Lote = {
        id,
        creado_en,
        origen: entrada.origen.trim(),
        referencia_externa: entrada.referencia_externa.trim(),
        recibidos: entrada.registros.length,
        aceptados: aceptados.length,
        rechazados: rechazos.length,
        rechazos,
      }
      lotes.set(id, lote)
      for (const registro of aceptados) {
        const registroId = crypto.randomUUID()
        registros.set(registroId, { ...registro, id: registroId, lote_id: id, creado_en })
      }
      if (clave) claves.set(clave, { huella, lote })
      return HttpResponse.json(lote, {
        status: 201,
        headers: { Location: `/api/v1/lotes/${id}` },
      })
    }),
    http.get('*/api/v1/lotes', ({ request }) =>
      paginar(request, [...lotes.values()].reverse())
    ),
    http.get('*/api/v1/lotes/:id/rechazos', ({ params }) => {
      if (!uuid.test(String(params.id))) return invalido()
      const lote = lotes.get(String(params.id))
      return lote ? HttpResponse.json({ elementos: lote.rechazos }) : noEncontrado()
    }),
    http.get('*/api/v1/lotes/:id', ({ params }) => {
      if (!uuid.test(String(params.id))) return invalido()
      const lote = lotes.get(String(params.id))
      return lote ? HttpResponse.json(lote) : noEncontrado()
    }),
    http.get('*/api/v1/registros', ({ request }) => {
      const query = new URL(request.url).searchParams
      const loteId = query.get('lote_id') ?? ''
      const folio = query.get('folio') ?? ''
      if ((loteId && !uuid.test(loteId)) || !texto(folio) || tieneControl(folio))
        return invalido()
      return paginar(
        request,
        [...registros.values()].filter(
          (r) =>
            (!loteId || r.lote_id === loteId) &&
            (!folio || r.folio === folio.trim().toUpperCase())
        )
      )
    }),
    http.get('*/api/v1/registros/:id', ({ params }) => {
      if (!uuid.test(String(params.id))) return invalido()
      const registro = registros.get(String(params.id))
      return registro ? HttpResponse.json(registro) : noEncontrado()
    }),
  ]
  return { handlers, reiniciar }
}
