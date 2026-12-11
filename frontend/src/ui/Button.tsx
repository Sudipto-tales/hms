import type { LucideIcon } from 'lucide-react'
import type { ComponentProps } from 'react'
import { BTN } from './styles.ts'

type Props = ComponentProps<'button'> & { kind?: keyof typeof BTN; icon?: LucideIcon; size?: string }

export function Button({ kind = 'ghost', icon: Icon, size = 'h-9 px-3.5', className = '', children, ...rest }: Props) {
  return (
    <button type="button" className={`inline-flex ${size} items-center justify-center gap-1.5 whitespace-nowrap rounded-xl text-sm font-semibold transition disabled:cursor-not-allowed disabled:opacity-50 ${BTN[kind]} ${className}`} {...rest}>
      {Icon && <Icon className="h-4 w-4" />}
      {children}
    </button>
  )
}

export function IconButton({ icon: Icon, label, ...rest }: ComponentProps<'button'> & { icon: LucideIcon; label: string }) {
  return (
    <button type="button" className="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200" aria-label={label} title={label} {...rest}>
      <Icon className="h-4 w-4" />
    </button>
  )
}
