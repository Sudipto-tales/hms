import { CircleX, Download, Eye, IndianRupee, Receipt, Search, ShieldCheck, Undo2, Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Table, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { SlipDialog } from './dialogs.tsx'
import { WithPharmacy } from './Picker.tsx'
import { METHODS, useH1, useSales, type Counter, type Sale } from './pharmacy.ts'

const isoDay = (d: Date) => d.toLocaleDateString('en-CA')

/** demo pages-pharmacy renderSales + pages-shop tabH1. */
export default function SalesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.pharmSales')]]
  if (!can(me, 'pharmacy:manage')) return <Page title={t('hshell.pharmSales')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.pharmSales')} sub={t('sales.sub')} crumbs={crumbs}>
    <WithPharmacy>{(ph, picker) => <Sales key={ph.id} ph={ph} picker={picker} h1={can(me, 'schedule_h:read') && 'schedh' in me.modules} />}</WithPharmacy>
  </Page>
}

function Sales({ ph, picker, h1 }: { ph: Counter; picker: React.ReactNode; h1: boolean }) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<'sales' | 'h1'>('sales')
  return <div className="space-y-5">
    <div className="flex flex-wrap items-center gap-2">{h1 && <Segmented label={t('sales.tabs')} value={tab} onChange={setTab} options={[['sales', t('sales.tab')], ['h1', t('h1.tab')]]} />}<span className="flex-1" />{picker}</div>
    {tab === 'sales' ? <Day ph={ph} /> : <Register ph={ph} />}
  </div>
}

function Day({ ph }: { ph: Counter }) {
  const { t } = useTranslation()
  const [now] = useState(() => isoDay(new Date()))
  const [day, setDay] = useState(now)
  const [q, setQ] = useState('')
  const [slip, setSlip] = useState<string | null>(null)
  const s = useSales(ph.id, day, q)
  if (!s.data) return <div className={CARD}>{s.isError ? <Failed onRetry={() => void s.refetch()} /> : <Loading />}</div>
  const { sales, money } = s.data
  const paid = METHODS.reduce((a, m) => a + (money.payment[m] ?? 0), 0), back = METHODS.reduce((a, m) => a + (money.refund[m] ?? 0), 0)
  const charged = sales.filter((x) => x.settle === 'charges').reduce((a, x) => a + x.totalPaise, 0)
  const cols = [
    { head: t('sales.slip'), cell: (x: Sale) => <button type="button" className="font-mono text-xs font-semibold text-teal-700 hover:underline dark:text-teal-300" onClick={() => setSlip(x.id)}>{x.number}</button> },
    { head: t('sales.time'), cell: (x: Sale) => <span className="whitespace-nowrap text-xs">{fmtDateTime(x.soldAt)}</span> },
    { head: t('sales.customer'), cell: (x: Sale) => <>{x.customer || t('pos.walkIn')}<span className="block text-xs text-slate-500">{t(x.kind === 'rx' ? 'sales.fromRx' : 'sales.counter')} · {x.soldBy}</span></> },
    { head: t('sales.status'), cell: (x: Sale) => <>{x.settle === 'charges' ? <Badge tone="amber">{t('sales.onBill')}</Badge> : <Badge tone="emerald">{t('sales.paid')}</Badge>}{x.returnedPaise > 0 && <> <Badge tone="rose" icon={Undo2}>{inr(x.returnedPaise)}</Badge></>}</> },
    { head: t('sales.total'), right: true, cell: (x: Sale) => <b className="tabular-nums">{inr(x.totalPaise)}</b> },
    { head: '', right: true, cell: (x: Sale) => <Button icon={Eye} size="h-8 px-3" onClick={() => setSlip(x.id)}>{t('sales.view')}</Button> },
  ]
  return <>
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <Tile icon={Receipt} tone="sky" label={t('sales.slips')} value={sales.length} />
      <Tile icon={Wallet} tone="emerald" label={t('sales.collected')} value={inr(paid)} sub={METHODS.filter((m) => money.payment[m]).map((m) => `${t(`pos.methods.${m}`)} ${inr(money.payment[m] ?? 0)}`).join(' · ')} />
      <Tile icon={Undo2} tone="rose" label={t('sales.refunded')} value={inr(back)} />
      <Tile icon={IndianRupee} tone="amber" label={t('sales.toBills')} value={inr(charged)} />
    </div>
    <div className={CARD}>
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-5 py-3 dark:border-slate-800">
        <label className="relative min-w-[200px] flex-1"><span className="sr-only">{t('ret.find')}</span><Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input className="field !h-9 pl-9" maxLength={40} placeholder={t('ret.findPh')} value={q} onChange={(e) => setQ(e.target.value)} /></label>
        <label><span className="sr-only">{t('sales.day')}</span><input type="date" className="field !h-9 !w-auto" value={day} max={now} onChange={(e) => e.target.value && setDay(e.target.value)} /></label>
      </div>
      <Table columns={cols} rows={sales} rowKey={(x) => x.id} empty={t('sales.none')} />
    </div>
    {slip && <SlipDialog id={slip} onClose={() => setSlip(null)} />}
  </>
}

function Register({ ph }: { ph: Counter }) {
  const { t } = useTranslation()
  const [from, setFrom] = useState(() => isoDay(new Date(Date.now() - 30 * 864e5)))
  const [now] = useState(() => isoDay(new Date()))
  const [to, setTo] = useState(now)
  const r = useH1(ph.id, from, to)
  const download = async () => {
    try {
      const blob = await hospital.file(`/pharmacy/h1?pharmacy=${ph.id}&from=${from}&to=${to}&format=csv`)
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = `h1-register-${from}-${to}.csv`
      a.click()
      setTimeout(() => URL.revokeObjectURL(a.href), 1000)
      toast(t('h1.exported'), t('h1.rows', { n: r.data?.rows.length ?? 0 }), 'teal', Download)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }
  return <div className={CARD}>
    <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-5 py-3 dark:border-slate-800">
      <p className="flex items-center gap-2 font-semibold"><ShieldCheck className="h-4 w-4 text-rose-600" />{t('h1.title')}</p><span className="flex-1" />
      <label className="text-xs text-slate-500">{t('h1.from')} <input type="date" className="field !h-9 !w-auto" value={from} max={to} onChange={(e) => e.target.value && setFrom(e.target.value)} /></label>
      <label className="text-xs text-slate-500">{t('h1.to')} <input type="date" className="field !h-9 !w-auto" value={to} min={from} max={now} onChange={(e) => e.target.value && setTo(e.target.value)} /></label>
      <Button icon={Download} onClick={() => void download()} disabled={!r.data?.rows.length}>{t('h1.csv')}</Button>
    </div>
    {!r.data ? (r.isError ? <Failed onRetry={() => void r.refetch()} /> : <Loading />)
      : <Table minWidth="860px" rows={r.data.rows} rowKey={(x) => `${x.saleId}-${x.item}-${x.batchNo}`} empty={t('h1.none')} columns={[
        { head: t('h1.date'), cell: (x) => <span className="whitespace-nowrap text-xs">{fmtDateTime(x.at)}</span> },
        { head: t('h1.bill'), cell: (x) => <span className="font-mono text-xs">{x.saleNo}</span> },
        { head: t('h1.patient'), cell: (x) => <>{x.patient}{x.phone && <span className="block text-xs text-slate-500">{x.phone}</span>}</> },
        { head: t('h1.prescriber'), cell: (x) => <>{x.prescriber}<span className="block font-mono text-xs text-slate-500">{x.prescriberReg}</span></> },
        { head: t('h1.medicine'), cell: (x) => <>{x.item} <Badge tone="rose">{x.schedule.toUpperCase()}</Badge></> },
        { head: t('h1.batch'), cell: (x) => <span className="font-mono text-xs">{x.batchNo}</span> },
        { head: t('h1.qty'), right: true, cell: (x) => <span className="tabular-nums">{x.qty}</span> },
      ]} />}
    <p className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">{t('h1.note')}</p>
  </div>
}
