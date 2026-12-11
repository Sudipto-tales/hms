import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { BADGE, BAR, CARD, NOTE, TONES, type NoteTone, type Tone } from './styles.ts'

export function Badge({ tone = 'slate', icon: Icon, children }: { tone?: Tone; icon?: LucideIcon; children: ReactNode }) {
  return (
    <span className={`inline-flex items-center gap-1 whitespace-nowrap rounded-full px-2 py-0.5 text-[11px] font-semibold ring-1 ring-inset ${BADGE[tone]}`}>
      {Icon && <Icon className="h-3 w-3" />}
      {children}
    </span>
  )
}

export function Card({ className = '', children }: { className?: string; children: ReactNode }) {
  return <div className={`${CARD} ${className}`}>{children}</div>
}

export function CardHead({ title, sub, right }: { title: string; sub?: ReactNode; right?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-4 dark:border-slate-800">
      <div className="min-w-0 flex-1">
        <h3 className="font-semibold text-slate-900 dark:text-white">{title}</h3>
        {sub && <p className="text-xs text-slate-500 dark:text-slate-400">{sub}</p>}
      </div>
      {right}
    </div>
  )
}

export function Note({ tone = 'sky', icon: Icon, children }: { tone?: NoteTone; icon: LucideIcon; children: ReactNode }) {
  return (
    <div role={tone === 'rose' ? 'alert' : 'status'} className={`flex gap-3 rounded-xl border p-3 text-[13px] ${NOTE[tone]}`}>
      <Icon className="mt-0.5 h-4 w-4 shrink-0" />
      <div className="min-w-0">{children}</div>
    </div>
  )
}

type TileProps = { icon: LucideIcon; tone: Tone; label: string; value: ReactNode; sub?: ReactNode; onClick?: () => void }

export function Tile({ icon: Icon, tone, label, value, sub, onClick }: TileProps) {
  const inner = (
    <div className="flex items-center gap-3">
      <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
      <div className="min-w-0">
        <p className="text-xl font-bold tabular-nums text-slate-900 dark:text-white">{value}</p>
        <p className="truncate text-xs text-slate-500 dark:text-slate-400">{label}</p>
      </div>
      {sub && <span className="ml-auto self-start text-[11px] font-semibold text-slate-400">{sub}</span>}
    </div>
  )
  if (!onClick) return <div className={`${CARD} p-4 text-left`}>{inner}</div>
  return <button type="button" onClick={onClick} className={`${CARD} p-4 text-left transition hover:-translate-y-0.5 hover:shadow-md`}>{inner}</button>
}

export function Bar({ pct, tone = 'teal', label }: { pct: number; tone?: Tone; label: string }) {
  const v = Math.max(0, Math.min(100, pct))
  return (
    <div role="progressbar" aria-label={label} aria-valuenow={v} className="h-2 overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800">
      <div className={`h-full rounded-full transition-all duration-700 ${BAR[tone]}`} style={{ width: `${v}%` }} />
    </div>
  )
}

export function Details({ items }: { items: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
      {items.map(([k, v]) => (
        <div key={k} className="min-w-0">
          <dt className="text-xs text-slate-500 dark:text-slate-400">{k}</dt>
          <dd className="mt-0.5 truncate font-medium text-slate-900 dark:text-white">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

export type Column<T> = { head: string; cell: (row: T) => ReactNode; right?: boolean; className?: string }
type TableProps<T> = { columns: Column<T>[]; rows: T[]; rowKey: (row: T) => string; empty?: ReactNode; minWidth?: string; rowClass?: (row: T) => string }

export function Table<T>({ columns, rows, rowKey, empty, minWidth = '720px', rowClass }: TableProps<T>) {
  const { t } = useTranslation()
  const cls = (i: number, c: Column<T>) => `${i === 0 ? 'pl-5 pr-3' : 'px-3'} py-3 ${c.right ? 'text-right' : ''}`
  return (
    <div className="thin-scroll overflow-x-auto">
      <table className="w-full text-left text-sm" style={{ minWidth }}>
        <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
          <tr className="border-b border-slate-100 dark:border-slate-800">
            {columns.map((c, i) => <th key={c.head} scope="col" className={`${cls(i, c)} font-semibold`}>{c.head}</th>)}
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
          {rows.map((r) => (
            <tr key={rowKey(r)} className={rowClass?.(r)}>
              {columns.map((c, i) => <td key={c.head} className={`${cls(i, c)} align-middle ${c.className ?? ''}`}>{c.cell(r)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500 dark:text-slate-400">{empty ?? t('common.nothing')}</div>}
    </div>
  )
}
