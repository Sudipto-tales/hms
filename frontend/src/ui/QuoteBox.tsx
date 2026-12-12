import { Repeat } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../lib/date.ts'
import { inr } from '../lib/money.ts'

type Cycle = 'monthly' | 'yearly'
type Side = { name: string; version: number; cycle: Cycle; pricePaise: number | null }

/** What a plan change costs and when it starts, as the server worked it out. */
export type Quote = {
  kind: 'now' | 'upgrade' | 'renewal'
  from: Side
  to: Side
  days?: number
  periodDays?: number
  taxablePaise: number
  taxPaise: number
  totalPaise: number
  appliesAt?: string
}

/** The price rows of a plan change (demo: changePlan), with the line saying when it starts. */
export function QuoteBox({ quote: q }: { quote: Quote }) {
  const { t } = useTranslation()
  const price = (s: Side) => (s.pricePaise == null ? t('planChange.custom') : inr(s.pricePaise))
  const row = (k: string, v: string, b = false) => (
    <div key={k} className={`flex justify-between py-1.5 text-sm ${b ? 'border-t border-slate-200 pt-3 font-semibold dark:border-slate-700' : ''}`}>
      <span className={b ? '' : 'text-slate-500 dark:text-slate-400'}>{k}</span><span className="tabular-nums">{v}</span>
    </div>
  )
  const label = (s: Side) => t('planChange.rowPlan', { plan: s.name, cycle: t(`planChange.cycle.${s.cycle}`) })
  return (
    <>
      <div className="rounded-xl bg-slate-50 p-4 dark:bg-slate-800/60">
        {q.kind === 'upgrade' ? [
          row(label(q.to), price(q.to)),
          row(t('planChange.rowFrom', { plan: q.from.name, cycle: t(`planChange.cycle.${q.from.cycle}`) }), '− ' + price(q.from)),
          row(t('planChange.rowDiff', { days: q.days, period: q.periodDays }), inr(q.taxablePaise)),
          row(t('planChange.gst'), inr(q.taxPaise)),
          row(t('planChange.chargedToday'), inr(q.totalPaise), true),
        ] : [row(label(q.to), price(q.to)), row(t('planChange.dueToday'), inr(0), true)]}
      </div>
      <p className="mt-3 text-xs text-slate-500 dark:text-slate-400">
        {q.kind === 'upgrade' ? t('planChange.upgradeText') : q.kind === 'renewal' ? t('planChange.renewalText', { date: fmtDate(q.appliesAt!) }) : t('planChange.nowText')}
      </p>
    </>
  )
}

/** A plan change waiting for its invoice or the renewal. */
export type PlanChange = { id: string; kind: 'upgrade' | 'renewal'; from: string; to: string; fromCycle: Cycle; toCycle: Cycle; source: 'console' | 'hospital'; by: string; at: string; invoiceId: string | null; cancellable: boolean }

export function PendingChange({ change: c, onCancel, busy }: { change: PlanChange; onCancel?: () => void; busy?: boolean }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-xl border border-sky-200 bg-sky-50 px-4 py-3 text-sm text-sky-800 dark:border-sky-500/30 dark:bg-sky-500/10 dark:text-sky-200">
      <Repeat className="h-4 w-4 shrink-0" />
      <p className="min-w-0 flex-1">{t(`planChange.pending.${c.kind}`, { to: c.to, cycle: t(`planChange.cycle.${c.toCycle}`) })} <span className="text-sky-700/80 dark:text-sky-300/80">{t('planChange.by', { by: c.by, date: fmtDate(c.at) })}</span></p>
      {onCancel && c.cancellable && <button type="button" disabled={busy} onClick={onCancel} className="text-sm font-semibold underline">{t('planChange.cancel')}</button>}
    </div>
  )
}
