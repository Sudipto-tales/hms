import type { LucideIcon } from 'lucide-react'
import type { ComponentProps } from 'react'
import { TONES } from '../../../ui/styles.ts'

export function BigButton({ className = '', ...rest }: ComponentProps<'button'>) {
  return <button type="submit" className={`h-11 w-full rounded-xl bg-teal-600 text-sm font-semibold text-white hover:bg-teal-700 disabled:cursor-not-allowed disabled:opacity-50 ${className}`} {...rest} />
}

export function Heading({ icon: Icon, title, sub }: { icon?: LucideIcon; title: string; sub: string }) {
  return (
    <>
      {Icon && <span className={`grid h-12 w-12 place-items-center rounded-2xl ${TONES.teal}`}><Icon className="h-6 w-6" /></span>}
      <h2 className={`text-2xl font-bold text-slate-900 dark:text-white ${Icon ? 'mt-4' : ''}`}>{title}</h2>
      <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">{sub}</p>
    </>
  )
}
