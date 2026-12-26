export interface Sesion {
  correo: string
  permisos: string[] | null
  expira_en: string
}

export async function consultarSesion(
  metodo: 'GET' | 'POST' | 'DELETE',
  datos?: { correo: string; contrasena: string }
): Promise<Sesion | null> {
  const respuesta = await fetch(
    metodo === 'POST' ? '/api/sesiones' : '/api/sesiones/actual',
    {
      method: metodo,
      credentials: 'same-origin',
      headers: datos ? { 'Content-Type': 'application/json' } : {},
      body: datos ? JSON.stringify(datos) : undefined,
      signal: AbortSignal.timeout(6000),
      redirect: 'error',
    }
  )
  if (respuesta.status === 401 && metodo !== 'POST') return null
  if (!respuesta.ok) {
    const problema = await respuesta.json().catch(() => null)
    throw new Error(
      `${problema?.detail ?? 'No se pudo gestionar la sesión'} (HTTP ${respuesta.status})`
    )
  }
  if (metodo === 'DELETE') return null
  const sesion = (await respuesta.json()) as Sesion
  if (
    !sesion ||
    typeof sesion.correo !== 'string' ||
    !(Date.parse(sesion.expira_en) > Date.now()) ||
    (sesion.permisos !== null &&
      (!Array.isArray(sesion.permisos) ||
        !sesion.permisos.every((p) => typeof p === 'string')))
  ) {
    throw new Error('Usuarios y Roles entregó una sesión inválida o vencida.')
  }
  return sesion
}
