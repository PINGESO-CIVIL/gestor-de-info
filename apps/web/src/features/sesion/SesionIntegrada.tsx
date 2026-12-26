import { useEffect, useState, type FormEvent } from 'react'
import { BotonAccion } from '@/components/boton-accion'
import { PipelineFeature } from '../pipeline/PipelineFeature'
import { consultarSesion, type Sesion } from './sesion.api'

export function SesionIntegrada() {
  const [sesion, guardar] = useState<Sesion | null>(null)
  const [ocupado, esperar] = useState(true)
  const [error, avisar] = useState('')

  useEffect(() => {
    let activo = true
    void consultarSesion('GET')
      .then((actual) => {
        if (activo) guardar(actual)
      })
      .catch(() => {
        if (activo) avisar('No se pudo recuperar la sesión. Vuelve a iniciar sesión.')
      })
      .finally(() => {
        if (activo) esperar(false)
      })
    return () => {
      activo = false
    }
  }, [])

  useEffect(() => {
    if (!sesion) return
    const timer = window.setTimeout(
      () => {
        guardar(null)
        avisar('Tu sesión venció. Vuelve a ingresar.')
      },
      Date.parse(sesion.expira_en) - Date.now()
    )
    return () => window.clearTimeout(timer)
  }, [sesion])

  async function cambiar(datos?: { correo: string; contrasena: string }) {
    esperar(true)
    avisar('')
    try {
      guardar(await consultarSesion(datos ? 'POST' : 'DELETE', datos))
    } catch (fallo) {
      avisar(
        fallo instanceof Error
          ? fallo.message
          : 'No se pudo contactar a Usuarios y Roles.'
      )
    } finally {
      esperar(false)
    }
  }

  function ingresar(evento: FormEvent<HTMLFormElement>) {
    evento.preventDefault()
    const formulario = new FormData(evento.currentTarget)
    void cambiar({
      correo: String(formulario.get('correo')),
      contrasena: String(formulario.get('contrasena')),
    })
  }

  return (
    <>
      {error && (
        <p role="alert" className="batch-error">
          {error}
        </p>
      )}
      {sesion ? (
        <>
          <div className="sesion-actual">
            <span>{sesion.correo}</span>
            <BotonAccion
              variante="reset"
              disabled={ocupado}
              onClick={() => void cambiar()}
            >
              Cerrar sesión
            </BotonAccion>
          </div>
          <PipelineFeature
            apiBaseUrl=""
            usuario={sesion.correo}
            permisos={sesion.permisos ?? []}
          />
        </>
      ) : (
        <section className="pipeline-demo acceso" aria-labelledby="acceso-titulo">
          <span className="demo-label">Usuarios y Roles</span>
          <h2 id="acceso-titulo">Iniciar sesión</h2>
          <form className="batch-form" onSubmit={ingresar}>
            <label htmlFor="correo">Correo</label>
            <input
              id="correo"
              name="correo"
              type="email"
              autoComplete="username"
              required
            />
            <label htmlFor="contrasena">Contraseña</label>
            <input
              id="contrasena"
              name="contrasena"
              type="password"
              autoComplete="current-password"
              required
            />
            <BotonAccion variante="run" type="submit" disabled={ocupado}>
              {ocupado ? 'Verificando sesión…' : 'Ingresar'}
            </BotonAccion>
          </form>
        </section>
      )}
    </>
  )
}
