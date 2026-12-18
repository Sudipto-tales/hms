import type { UseQueryResult } from '@tanstack/react-query'
import { ArrowRight, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { CardHead, Tile } from '../../../ui/display.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD, initials, TONES, type Tone } from '../../../ui/styles.ts'

type Q = Pick<UseQueryResult, 'data' | 'isError' | 'refetch'>

/** One number. A failed question shows a dash, so the rest of the page still works. */
export function Num({ q, icon, tone, label, value, sub, to }: { q: Q; icon: LucideIcon; tone: Tone; label: string; value: () => ReactNode; sub?: () => ReactNode; to: string }) {
  const go = useNavigate()
  return <Tile icon={icon} tone={tone} label={label} value={q.data ? value() : q.isError ? '—' : '…'} sub={q.data ? sub?.() : undefined} onClick={() => void go(to)} />
}

export function Box({ q, title, sub, right, children }: { q: Q; title: string; sub?: () => ReactNode; right?: ReactNode; children: () => ReactNode }) {
  return (
    <section className={CARD} aria-label={title}>
      <CardHead title={title} sub={q.data ? sub?.() : undefined} right={right} />
      {q.data ? children() : q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}
    </section>
  )
}

export const More = ({ to, children }: { to: string; children: ReactNode }) => (
  <Link to={to} className="inline-flex h-8 items-center gap-1.5 rounded-xl border border-slate-200 px-3 text-sm font-semibold hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800">{children}<ArrowRight className="h-4 w-4" /></Link>
)

export const Rows = ({ children }: { children: ReactNode }) => <ul className="divide-y divide-slate-100 dark:divide-slate-800">{children}</ul>

export function Row({ name, icon: Icon, badge, tone = 'teal', title, sub, children }: { name?: string; icon?: LucideIcon; badge?: string; tone?: Tone; title: ReactNode; sub?: ReactNode; children?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center gap-3 px-5 py-3">
      <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-xl text-xs font-bold ${TONES[tone]}`}>{Icon ? <Icon className="h-4 w-4" /> : badge ?? initials(name ?? '')}</span>
      <div className="min-w-[120px] flex-1"><p className="truncate text-sm font-medium">{title}</p>{sub && <p className="truncate text-xs text-slate-500">{sub}</p>}</div>
      {children}
    </li>
  )
}

export const None = ({ children }: { children: ReactNode }) => <p className="px-5 py-8 text-center text-sm text-slate-500">{children}</p>
