// Cliente de los dos procesos de prueba de Node. No sigue redirecciones.
import { request } from 'node:http'
import { text } from 'node:stream/consumers'
import { setTimeout as esperar } from 'node:timers/promises'

export function cliente(traza) {
  return (url, { token, datos, clave, estados, plazo = 5000 } = {}) => {
    const headers = { 'X-Request-Id': traza }
    if (token) headers.Authorization = 'Bearer ' + token
    if (datos) {
      if (!clave) throw new Error('La operación requiere una clave de idempotencia')
      headers['Content-Type'] = 'application/json'
      headers['Idempotency-Key'] = clave
    }
    return new Promise((resolve, reject) => {
      const peticion = request(
        url,
        {
          headers,
          method: datos ? 'POST' : 'GET',
          signal: AbortSignal.timeout(plazo),
        },
        (res) => {
          text(res).then((cuerpo) => {
            if (estados && !estados.includes(res.statusCode)) {
              reject(new Error(url + ' respondió HTTP ' + res.statusCode))
              return
            }
            resolve({
              status: res.statusCode,
              headers: res.headers,
              json: () => JSON.parse(cuerpo),
            })
          }, reject)
        }
      )
      peticion.on('error', reject)
      peticion.end(JSON.stringify(datos))
    })
  }
}

export async function esperarAPI(llamar, url) {
  for (let intento = 1; intento <= 15; intento++) {
    const respuesta = await llamar(url + '/readyz', { plazo: 2000 }).catch(() => null)
    if (respuesta?.status === 200) return
    await esperar(Math.min(200 * intento, 2000))
  }
  throw new Error('No se pudo iniciar ' + url)
}
