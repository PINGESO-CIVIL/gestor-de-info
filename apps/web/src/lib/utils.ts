// Utilidad base para combinar clases CSS en componentes generados por shadcn (base-nova)
export function cn(...inputs: Array<string | undefined | null | false>): string {
  return inputs.filter(Boolean).join(' ')
}
