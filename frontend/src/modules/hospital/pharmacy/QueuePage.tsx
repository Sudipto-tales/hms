import { Eye, IndianRupee, Inbox, Pill, ScanLine, Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Tile } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { can, useHospital, useMe } from '../session.ts'
import { DispenseDialog, SlipDialog } from './dialogs.tsx'
import { WithPharmacy } from './Picker.tsx'
import { useQueue, useSales, type Counter } from './pharmacy.ts'

/** demo pages-pharmacy renderQueue. */
export default function QueuePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.rxQueue')]]
  if (!can(me, 'pharmacy:manage')) return <Page title={t('hshell.rxQueue')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.rxQueue')} sub={t('rxq.sub')} crumbs={crumbs}>
    <WithPharmacy>{(ph, picker) => <Queue key={ph.id} ph={ph} picker={picker} />}</WithPharmacy>
  </Page>
}

function Queue({ ph, picker }: { ph: Counter; picker: React.ReactNode }) {
  const { t } = useTranslation()
  const q = useQueue(ph.id)
  const [day] = useState(() => new Date().toLocaleDateString('en-CA'))
  const today = useSales(ph.id, day, '')
  const [open, setOpen] = useState<string | null>(null)
  const [slip, setSlip] = useState<string | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const list = q.data.queue
  const sales = today.data?.sales ?? []
  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Inbox} tone="sky" label={t('rxq.waiting')} value={list.length} />
        <Tile icon={ScanLine} tone="violet" label={t('rxq.paper')} value={list.filter((x) => x.kind === 'scan').length} />
        <Tile icon={Pill} tone="emerald" label={t('rxq.dispensedToday')} value={sales.filter((s) => s.kind === 'rx').length} />
        <Tile icon={IndianRupee} tone="teal" label={t('rxq.salesToday')} value={inr(sales.reduce((a, s) => a + s.totalPaise, 0))} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-5 py-3 dark:border-slate-800"><p className="font-semibold">{t('rxq.toDispense')}</p><span className="flex-1" />{picker}</div>
        {list.length === 0 ? <Empty icon={Inbox} title={t('rxq.emptyTitle')} text={t('rxq.empty')} />
          : <ul className="divide-y divide-slate-100 dark:divide-slate-800">{list.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-3 px-5 py-3">
              <div className="min-w-0 flex-1">
                <p className="flex flex-wrap items-center gap-2"><span className="font-mono text-xs font-semibold">{r.number}</span>
                  {r.sentHere ? <Badge tone="emerald" icon={Send}>{t('rxq.sent')}</Badge> : <Badge tone="slate">{t('rxq.notSent')}</Badge>}
                  {r.kind === 'scan' && <Badge tone="violet" icon={ScanLine}>{t('rxq.scan')}</Badge>}</p>
                <p className="mt-0.5 text-sm"><b>{r.patient.name}</b> <span className="text-xs text-slate-500">{r.patient.mrn} · {r.doctor} · {fmtDateTime(r.sentAt ?? r.createdAt)}</span></p>
                <p className="truncate text-xs text-slate-500">{r.kind === 'scan' ? t('rxq.pages', { n: r.pages }) : r.lines.map((l) => l.drug).join(', ')}</p>
              </div>
              <Button kind="primary" icon={Pill} onClick={() => setOpen(r.id)}>{t('rxq.dispense')}</Button>
            </li>))}</ul>}
      </div>
      {sales.some((s) => s.kind === 'rx') && <div className={CARD}>
        <div className="border-b border-slate-100 px-5 py-3 font-semibold dark:border-slate-800">{t('rxq.doneToday')}</div>
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">{sales.filter((s) => s.kind === 'rx').map((s) => (
          <li key={s.id} className="flex items-center gap-3 px-5 py-2.5 text-sm">
            <span className="font-mono text-xs font-semibold text-teal-700 dark:text-teal-300">{s.number}</span>
            <span className="min-w-0 flex-1 truncate">{s.customer}</span>
            <Badge tone={s.settle === 'charges' ? 'amber' : 'emerald'}>{t(s.settle === 'charges' ? 'sales.onBill' : 'sales.paid')}</Badge>
            <b className="tabular-nums">{inr(s.totalPaise)}</b>
            <Button icon={Eye} size="h-8 px-3" onClick={() => setSlip(s.id)}>{t('sales.view')}</Button></li>))}</ul></div>}
      {open && <DispenseDialog ph={ph.id} id={open} onClose={() => setOpen(null)} onDone={(sale) => { setOpen(null); setSlip(sale) }} />}
      {slip && <SlipDialog id={slip} onClose={() => setSlip(null)} />}
    </div>
  )
}
