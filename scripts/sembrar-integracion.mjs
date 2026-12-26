// Solo en la red de pruebas de Compose. No recibe credenciales de PostgreSQL.
import { cliente, esperarAPI } from './cliente-integracion.mjs'
import { randomUUID } from 'node:crypto'

// En CI se repite la siembra desde el host para comprobar que sea reanudable.
const identidad = process.env.INTEGRACION_IDENTIDAD_PORT
  ? 'http://127.0.0.1:' + Number(process.env.INTEGRACION_IDENTIDAD_PORT)
  : 'http://identidad:8080'
const gestor = process.env.INTEGRACION_API_PORT
  ? 'http://127.0.0.1:' + Number(process.env.INTEGRACION_API_PORT)
  : 'http://gestor:8080'
const traza = randomUUID()
const permisos = ['lotes:operar', 'lotes:leer', 'registros:leer']
const nombre = 'gestor_integracion'
const cuenta = { correo: 'gestor@integracion.invalid', contrasena: 'gestor-local-test' }

const peticion = cliente(traza)
function solicitar(url, opciones) {
  return peticion(url, { estados: [200], ...opciones })
}

async function ingresar(datos) {
  const respuesta = await solicitar(identidad + '/api/sesiones', {
    datos,
    clave: randomUUID(),
  })
  const token = respuesta.headers['set-cookie']?.[0]?.match(/\bsesion=([^;]+)/)?.[1]
  if (!token) throw new Error('Identidad no entregó la cookie de sesión')
  return token
}

async function prepararUsuario() {
  const token = await ingresar({
    correo: 'admin@dev.local',
    contrasena: 'admin-dev-local',
  })
  const ruta = identidad + '/api/roles'
  const alta = await solicitar(ruta, {
    token,
    datos: { nombre, permisos },
    clave: 'pt2-rol-v1',
    estados: [201, 409],
  })
  const rol =
    alta.status === 201
      ? alta.json()
      : (await solicitar(ruta, { token })).json().datos.find((r) => r.nombre === nombre)
  if (
    !rol?.id ||
    rol.permisos?.length !== permisos.length ||
    !permisos.every((p) => rol.permisos.includes(p))
  ) {
    throw new Error('El rol de integración no coincide con los permisos esperados')
  }
  await solicitar(identidad + '/api/usuarios', {
    token,
    datos: { ...cuenta, roles: [rol.id] },
    clave: 'pt2-usuario-v1',
    estados: [201, 409],
  })
  return ingresar(cuenta)
}

async function sembrar() {
  await Promise.all([esperarAPI(peticion, identidad), esperarAPI(peticion, gestor)])
  const token = await prepararUsuario()
  const respuesta = await solicitar(gestor + '/api/v1/lotes', {
    token,
    datos: {
      origen: 'Integración PT2',
      referencia_externa: 'semilla-pt2',
      registros: [
        { folio: 'PT2-INICIAL', nombre: 'Ana Pérez', correo: 'ana@example.com' },
      ],
    },
    clave: 'pt2-lote-inicial-v1',
    estados: [200, 201],
  })
  const lote = respuesta.json()
  if (!lote.id || lote.aceptados !== 1) throw new Error('Lote inicial sin confirmar')
  console.log('Siembra confirmada. Lote ' + lote.id)
}

sembrar().catch((error) => {
  console.error(
    'Siembra incompleta. Repetir la siembra tras corregir el fallo.',
    error.message
  )
  process.exitCode = 1
})
