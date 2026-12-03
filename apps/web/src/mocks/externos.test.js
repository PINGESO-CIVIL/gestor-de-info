// @vitest-environment node
import { spawn } from 'node:child_process'
import { createRequire } from 'node:module'
import { createServer } from 'node:net'
import { setTimeout as esperar } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { expect, it } from 'vitest'

const requerir = createRequire(new URL('../../package.json', import.meta.url))
const cli = requerir.resolve('@stoplight/prism-cli/dist/index.js')
const http = createRequire(cli).resolve('@stoplight/prism-http')
const esquema = createRequire(http).resolve('@stoplight/http-spec')
const postman = createRequire(esquema).resolve('postman-collection')

it('Postman genera sus variables dinámicas con Faker seguro', () => {
  const generadores = createRequire(postman)('./lib/superstring/dynamic-variables')
  for (const [nombre, entrada] of Object.entries(generadores)) {
    expect(entrada.generator, nombre).toBeTypeOf('function')
    expect(entrada.generator(), nombre).not.toBeUndefined()
  }
})

async function puertoLibre() {
  const servidor = createServer()
  await new Promise((resolve, reject) => {
    servidor.once('error', reject)
    servidor.listen(0, '127.0.0.1', resolve)
  })
  const direccion = servidor.address()
  await new Promise((resolve) => servidor.close(resolve))
  return direccion.port
}

it.each([
  { contrato: 'identidad.yaml', ruta: '/.well-known/jwks.json' },
  { contrato: 'extractor-ocr.yaml', ruta: '/api/v1/extracciones' },
])(
  'Prism responde usando el contrato $contrato',
  async ({ contrato, ruta }) => {
    const puerto = await puertoLibre()
    const archivo = fileURLToPath(
      new URL(`../../../../contracts/externos/${contrato}`, import.meta.url)
    )
    const hijo = spawn(
      process.execPath,
      [cli, 'mock', archivo, '-h', '127.0.0.1', '-p', String(puerto)],
      { windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] }
    )
    const cerrado = new Promise((resolve) => hijo.once('close', resolve))
    let salida = ''
    let errorInicio
    hijo.once('error', (error) => {
      errorInicio = error
    })
    const registrar = (texto) => {
      salida = (salida + texto).slice(-6000)
    }
    hijo.stdout.on('data', registrar)
    hijo.stderr.on('data', registrar)

    try {
      let respuesta
      const limite = Date.now() + (process.platform === 'win32' ? 60_000 : 30_000)
      while (Date.now() < limite) {
        if (errorInicio || hijo.exitCode !== null || hijo.signalCode !== null) {
          throw new Error(`Prism no inició: ${errorInicio?.message ?? salida}`)
        }
        try {
          respuesta = await fetch(`http://127.0.0.1:${puerto}${ruta}`, {
            signal: AbortSignal.timeout(1000),
          })
          break
        } catch {
          await esperar(200)
        }
      }
      if (!respuesta) throw new Error(`Prism no respondió: ${salida}`)
      expect(respuesta.status).toBe(200)
      const cuerpo = await respuesta.json()
      if (contrato === 'identidad.yaml') expect(cuerpo).toHaveProperty('keys')
      else expect(Array.isArray(cuerpo)).toBe(true)
    } finally {
      hijo.kill()
      await cerrado
    }
  },
  75_000
)
