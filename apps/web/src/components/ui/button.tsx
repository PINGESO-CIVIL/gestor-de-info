// Archivo generado por la CLI de shadcn (estilo base-nova sobre @base-ui/react). No editar a mano.
import type { ComponentPropsWithoutRef } from 'react'
import { Button as BaseButton } from '@base-ui/react/button'
import { cn } from '@/lib/utils'

export type ButtonProps = Omit<
  ComponentPropsWithoutRef<typeof BaseButton>,
  'className'
> & {
  className?: string
}

export function Button({ className, ...props }: ButtonProps) {
  return <BaseButton data-slot="button" className={cn(className)} {...props} />
}
