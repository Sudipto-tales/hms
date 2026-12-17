import { CircleCheck, CircleX, Clock, Eye, IndianRupee, Lock, Receipt, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { fmtDate } from '../../lib/date.ts'
import { inr } from '../../lib/money.ts'
import { Button } from '../../ui/Button.tsx'
import { Badge, Card, Note } from '../../ui/display.tsx'
import { Empty } from '../../ui/states.tsx'
import { TONES } from '../../ui/styles.ts'
import { useSubmit } from '../../ui/useSubmit.ts'
import { STATUS_TONE, type Bill } from '../hospital/billing/billing.ts'
import { BillSheet } from '../hospital/billing/templates.tsx'
import { leave } from './leave.ts'
import { Loaded, PortalPage, SheetDialog } from './parts.tsx'
import { dueOf, isDue, portal, useBills, useItem, useMe, usePerson } from './portal.ts'

/** demo pages-people renderMyBills. Each bill is paid on its own, on the gateway's page. */
export default function BillsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { person } = usePerson()
  const q = useBills()
  const [search] = useSearchParams()
  const { busy, error, run } = useSubmit()
  const [open, setOpen] = useState<Bill | null>(null)
  const pay = (b: Bill) => void run(async () => {
    const { url } = await portal.post<{ url: string }>(`/p/${person.id}/bills/${b.id}/pay`)
    leave(url)
  })
  return (
    <PortalPage title={t('portal.nav.bills')} sub={t('portal.billsSub')}>
      <Loaded q={q}>{(d) => {
        const unpaid = d.bills.filter(isDue)
        const canPay = d.payOnline && !me.readOnly
        const payButton = (b: Bill) => canPay && isDue(b) && <Button kind="primary" size="h-8 px-3" disabled={busy} aria-label={t('portal.payOf', { amount: inr(b.duePaise), number: b.number })} onClick={() => pay(b)}>{t('portal.payAmount', { amount: inr(b.duePaise) })}</Button>
        return (
          <div className="space-y-5">
            {search.has('back') && <Note tone="sky" icon={Clock}><span className="flex flex-wrap items-center gap-3">{t('portal.back')}<Button size="h-8 px-3" icon={RefreshCw} disabled={q.isFetching} onClick={() => void q.refetch()}>{t('portal.refresh')}</Button></span></Note>}
            {error && <Note tone="rose" icon={CircleX}>{error}</Note>}
            {unpaid.length > 0
              ? <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-rose-200 bg-rose-50 p-5 dark:border-rose-500/20 dark:bg-rose-500/10">
                  <span className="grid h-11 w-11 place-items-center rounded-xl bg-rose-600 text-white"><IndianRupee className="h-5 w-5" /></span>
                  <div className="flex-1"><p className="font-semibold">{t('portal.dueTitle', { amount: inr(dueOf(d.bills)) })}</p><p className="text-sm text-slate-600 dark:text-slate-300">{t('portal.unpaid', { count: unpaid.length })}</p></div>
                  <p className="flex max-w-xs items-start gap-1.5 text-xs text-slate-500">{d.payOnline ? <><Lock className="mt-0.5 h-3 w-3 shrink-0" />{t('portal.payNote')}</> : t('portal.payDesk')}</p>
                </div>
              : d.bills.length > 0 && <Note tone="sky" icon={CircleCheck}>{t('portal.noDue')}</Note>}
            <Card>
              {d.bills.length === 0 ? <Empty icon={Receipt} title={t('portal.noBills')} text={t('portal.noBillsText')} /> : (
                <ul className="divide-y divide-slate-100 dark:divide-slate-800">
                  {d.bills.map((b) => (
                    <li key={b.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
                      <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES[isDue(b) ? 'rose' : 'emerald']}`}><Receipt className="h-4 w-4" /></span>
                      <div className="min-w-[160px] flex-1"><p className="font-semibold">{b.number}</p><p className="text-xs text-slate-500">{fmtDate(b.createdAt)} · {b.lines.map((l) => l.description).join(', ')}</p></div>
                      <p className="font-semibold tabular-nums">{inr(b.totalPaise)}</p>
                      <Badge tone={STATUS_TONE[b.status]}>{t(`bills.st.${b.status}`)}</Badge>
                      <Button size="h-8 px-3" icon={isDue(b) ? Eye : Receipt} aria-label={t('portal.viewOf', { what: b.number })} onClick={() => setOpen(b)}>{t(isDue(b) ? 'portal.view' : 'portal.receipt')}</Button>
                      {payButton(b)}
                    </li>
                  ))}
                </ul>
              )}
            </Card>
            {open && <BillDialog bill={open} extra={payButton(open)} onClose={() => setOpen(null)} />}
          </div>
        )
      }}</Loaded>
    </PortalPage>
  )
}

function BillDialog({ bill, extra, onClose }: { bill: Bill; extra: React.ReactNode; onClose: () => void }) {
  const q = useItem<Bill>(`bills/${bill.id}`)
  return <SheetDialog q={q} title={bill.number} icon={Receipt} extra={extra} onClose={onClose}>{(b) => <BillSheet b={b} />}</SheetDialog>
}
