import type { ButtonProps } from '@/components/ui/button'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

export type VarianteBoton = 'run' | 'reset' | 'refresh'

export interface BotonAccionProps extends ButtonProps {
  variante?: VarianteBoton
}

const clasesPorVariante: Record<VarianteBoton, string> = {
  run: 'run-button',
  reset: 'reset-button',
  refresh: 'btn-refresh',
}

// Wrapper de variantes sobre la primitiva generada en src/components/ui/button.tsx (AGENTS.md sección 9)
export function BotonAccion({
  variante = 'run',
  className,
  type = 'button',
  ...props
}: BotonAccionProps) {
  return (
    <Button
      type={type}
      className={cn(clasesPorVariante[variante], className)}
      {...props}
    />
  )
}
