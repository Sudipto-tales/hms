import { useQuery } from '@tanstack/react-query'
import { Banknote, Clock, IndianRupee, Lock, Receipt } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Bars } from '../../../ui/Bars.tsx'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Bar } from '../../../ui/display.tsx'
import type { Tone } from '../../../ui/styles.ts'
import { hospital } from '../api.ts'
import { METHODS, useDay, type Bill, type Method } from '../billing/billing.ts'
import { CollectDialog, DayDialog } from '../billing/pay.tsx'
import { sum, useMonth } from '../payroll/payroll.ts'
import { showDay, showMonth } from '../hr/hr.ts'
import { can, useMe } from '../session.ts'
import { shortRupees, useTrend } from './home.ts'
import { Box, More, None, Num, Row, Rows } from './parts.tsx'

const RUN = { draft: 'amber', processed: 'sky', approved: 'violet', published: 'emerald', closed: 'slate' } as const
const MODE: Record<Method, Tone> = { upi: 'teal', cash: 'amber', card: 'sky', other: 'violet' }

export function Collected() {
  const { t } = useTranslation()
  const q = useDay('')
  return <Num q={q} icon={IndianRupee} tone="emerald" label={t('home.collected')} value={() => inr(q.data!.netPaise)} to="/billing" />
}
export function Billed() {
  const { t } = useTranslation()
  const q = useDay('')
  return <Num q={q} icon={Receipt} tone="amber" label={t('home.billed')} value={() => inr(q.data!.billedPaise)} to="/billing" />
}
export function Outstanding() {
  const { t } = useTranslation()
  const q = useTrend()
  return <Num q={q} icon={Clock} tone="rose" label={t('home.outstanding')} value={() => inr(q.data!.duePaise)} sub={() => t('home.bills', { count: q.data!.dueBills })} to="/billing" />
}
export function Unbilled() {
  const { t } = useTranslation()
  const q = useDay('')
  return <Num q={q} icon={Banknote} tone="sky" label={t('home.unbilled')} value={() => inr(q.data!.unbilled.paise)} to="/billing" />
}

export function TwoWeeks() {
  const { t } = useTranslation()
  const q = useTrend()
  return (
    <Box q={q} title={t('home.trend')} sub={() => t('home.trendSub')}>
      {() => <Bars label={t('home.trend')} show={inr} axis={shortRupees} series={[{ name: t('home.billedShort'), color: 'amber' }, { name: t('home.collectedShort'), color: 'sky' }]}
        groups={q.data!.days.map((d) => ({ label: showDay(d.day, { day: 'numeric', month: 'short' }), full: showDay(d.day), values: [d.billedPaise, d.collectedPaise] }))} />}
    </Box>
  )
}

export function Dues() {
  const { t } = useTranslation()
  const me = useMe()
  const q = useTrend()
  const [id, setId] = useState('')
  const see = can(me, 'invoice:create'), collect = see && can(me, 'payment:collect')
  return (
    <>
      <Box q={q} title={t('home.dues')} sub={() => t('home.duesSub', { amount: inr(q.data!.duePaise), count: q.data!.dueBills })} right={see && <More to="/billing">{t('hshell.billing')}</More>}>
        {() => q.data!.owed.length === 0 ? <None>{t('home.nothingDue')}</None> : <Rows>{q.data!.owed.map((b) => (
          <Row key={b.id} name={b.patient} tone="amber" title={b.patient} sub={<><span className="font-mono">{b.number}</span> · {fmtDate(b.at)}</>}>
            <Badge tone={b.part ? 'amber' : 'rose'}>{t(`bills.st.${b.part ? 'partial' : 'due'}`)}</Badge>
            <span className="w-24 text-right text-sm font-semibold tabular-nums text-rose-600 dark:text-rose-400">{inr(b.duePaise)}</span>
            {collect && <Button kind="primary" size="h-8 px-3" aria-label={t('home.collectFrom', { name: b.patient })} onClick={() => setId(b.id)}>{t('cpay.collectShort')}</Button>}
          </Row>))}</Rows>}
      </Box>
      {id && <Collect id={id} onClose={() => setId('')} />}
    </>
  )
}

/** The bill is read again first: what is owed may have changed since the list was. Its own key, so that saving doesn't close the dialog. */
function Collect({ id, onClose }: { id: string; onClose: () => void }) {
  const q = useQuery({ queryKey: ['home', 'collect', id], gcTime: 0, queryFn: () => hospital.get<Bill>(`/bills/${id}`) })
  return q.data ? <CollectDialog b={q.data} onClose={onClose} /> : null
}

export function Modes() {
  const { t } = useTranslation()
  const q = useTrend()
  return (
    <Box q={q} title={t('home.modes')} sub={() => t('home.modesSub')}>
      {() => {
        const all = METHODS.reduce((s, m) => s + Math.max(0, q.data!.modes[m]), 0)
        return <div className="space-y-3.5 p-5">{METHODS.map((m) => {
          const v = q.data!.modes[m], pct = all ? Math.max(0, v) / all * 100 : 0
          return <div key={m}><p className="mb-1 flex justify-between text-sm"><span>{t(`cpay.methods.${m}`)}</span><span className="tabular-nums text-slate-500">{inr(v)} · {Math.round(pct)}%</span></p><Bar pct={pct} tone={MODE[m]} label={t(`cpay.methods.${m}`)} /></div>
        })}</div>
      }}
    </Box>
  )
}

export function DayClose() {
  const { t } = useTranslation()
  const q = useDay('')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Box q={q} title={t('home.close')} sub={() => t(q.data!.closed ? 'home.closed' : 'home.closeSub')}>
        {() => <div className="space-y-2 p-5 text-sm">
          {METHODS.map((m) => <p key={m} className="flex justify-between"><span>{t(`cpay.methods.${m}`)}</span><span className="tabular-nums">{inr(q.data!.inPaise[m] - q.data!.outPaise[m])}</span></p>)}
          <p className="flex justify-between border-t border-slate-100 pt-2 font-semibold dark:border-slate-800"><span>{t('cpay.r.cash')}</span><span className="tabular-nums">{inr(q.data!.cashPaise)}</span></p>
          <Button kind={q.data!.closed ? 'ghost' : 'primary'} icon={Lock} className="mt-2 w-full" onClick={() => setOpen(true)}>{t(q.data!.closed ? 'home.dayReport' : 'cpay.closeDay')}</Button>
        </div>}
      </Box>
      {open && <DayDialog canClose onClose={() => setOpen(false)} />}
    </>
  )
}

export function PayRun() {
  const { t } = useTranslation()
  const q = useMonth('')
  return (
    <Box q={q} title={t('home.payroll')} sub={() => showMonth(q.data!.month)} right={q.data && <Badge tone={RUN[q.data.status]}>{t(`home.run.${q.data.status}`)}</Badge>}>
      {() => <div className="p-5">
        <p className="text-3xl font-bold tabular-nums">{q.data!.lines.length ? inr(sum(q.data!.lines, (l) => l.net)) : '—'}</p>
        <p className="mb-4 text-xs text-slate-500">{t('home.netPay', { count: q.data!.lines.length })}</p>
        <More to="/payroll">{t('home.openPayroll')}</More>
      </div>}
    </Box>
  )
}
