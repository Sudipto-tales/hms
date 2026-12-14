import { useQueryClient } from '@tanstack/react-query'
import { Clock, Eye, FileBarChart, IndianRupee, Link2, Undo2, Plus, Printer, Receipt, Search, ShieldCheck } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Tile } from '../../../ui/display.tsx'
import { Segmented, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { STATUS_TONE, useBill, useBills, type Bill, type Template } from './billing.ts'
import { CollectDialog, CreditDialog, DayDialog, Ledger, RefundDialog } from './pay.tsx'
import { LinkDialog, LinkView } from './OnlinePages.tsx'
import type { PayLink } from './online.ts'
import { ChoicesPanel } from './BuilderPage.tsx'
import { BillSheet } from './templates.tsx'

type Seg = 'all' | 'due' | 'partial' | 'paid'

/** demo pages-ops renderBilling. Payments, "Collect" and the day-end report come with 17b. */
export default function BillingPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.billing')]]
  if (!can(me, 'invoice:create')) return <Page title={t('hshell.billing')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.billing')} sub={t('bills.sub')} crumbs={crumbs}><Loaded /></Page>
}

const todayOf = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Kolkata' }).format(new Date())

function Loaded() {
  const { t } = useTranslation()
  const q = useBills()
  const [seg, setSeg] = useState<Seg>('all')
  const [needle, setNeedle] = useState('')
  const [view, setView] = useState('')
  const [pick, setPick] = useState(false)
  const [day, setDay] = useState(false)
  const [collect, setCollect] = useState<Bill | null>(null)
  const me = useMe()
  const all = useMemo(() => q.data?.bills ?? [], [q.data])
  const today = todayOf()
  const isToday = (b: Bill) => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Kolkata' }).format(new Date(b.createdAt)) === today
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const n = needle.trim().toLowerCase()
  const list = all.filter((b) => (seg === 'all' || b.status === seg) && (!n || [b.header.patient.name, b.header.patient.mrn, b.number].some((v) => v.toLowerCase().includes(n))))
  const todays = all.filter(isToday)
  const th = 'px-3 py-3 font-semibold'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={IndianRupee} tone="emerald" label={t('bills.tiles.billedToday')} value={inr(todays.reduce((s, b) => s + b.totalPaise, 0))} />
        <Tile icon={Receipt} tone="teal" label={t('bills.tiles.today')} value={todays.length} />
        <Tile icon={Clock} tone="rose" label={t('bills.tiles.unbilled')} value={inr(q.data.unbilled.paise)} sub={t('bills.tiles.patients', { count: q.data.unbilled.patients })} />
        <Tile icon={ShieldCheck} tone="violet" label={t('bills.tiles.dues')} value={inr(all.reduce((s, b) => s + b.duePaise, 0))} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('bills.show')} value={seg} onChange={setSeg} options={[['all', `${t('bills.all')} ${all.length}`], ...(['due', 'partial', 'paid'] as const).map((k): [Seg, string] => [k, `${t(`bills.st.${k}`)} ${all.filter((b) => b.status === k).length}`])]} />
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('bills.search')} aria-label={t('bills.search')} className="adm-select w-full !pl-9" maxLength={100} />
          </div>
          <span className="flex-1" />
          {can(me, 'report:finance') && <Button icon={FileBarChart} onClick={() => setDay(true)}>{t('cpay.dayTitle')}</Button>}
          <Button kind="primary" icon={Plus} onClick={() => setPick(true)}>{t('bills.new')}</Button>
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[960px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800"><th className="px-5 py-3 font-semibold">{t('bills.col.invoice')}</th><th className={th}>{t('bills.col.patient')}</th><th className={th}>{t('bills.col.items')}</th>
                <th className={th}>{t('bills.col.payer')}</th><th className={`${th} text-right`}>{t('bills.col.total')}</th><th className={`${th} text-right`}>{t('bills.col.due')}</th><th className={th}>{t('bills.col.status')}</th><th className="px-5 py-3"><span className="sr-only">{t('bills.col.actions')}</span></th></tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((b) => (
                <tr key={b.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                  <td className="px-5 py-3"><button type="button" className="font-mono text-xs font-semibold text-teal-700 hover:underline dark:text-teal-300" onClick={() => setView(b.id)}>{b.number}</button><span className="block text-xs text-slate-500">{fmtDate(b.createdAt.slice(0, 10))}</span></td>
                  <td className="px-3 py-3"><div className="flex items-center gap-2.5"><span className={`grid h-8 w-8 shrink-0 place-items-center rounded-full text-[11px] font-bold ${TONES.amber}`}>{initials(b.header.patient.name)}</span>
                    <div className="min-w-0"><p className="truncate font-medium">{b.header.patient.name}</p><p className="text-xs text-slate-500">{b.header.patient.mrn}</p></div></div></td>
                  <td className="px-3 py-3"><span className="block max-w-[200px] truncate">{b.lines.map((l) => l.description).join(', ')}</span></td>
                  <td className="px-3 py-3"><span className="text-xs text-slate-500">{t('bills.self')}</span></td>
                  <td className="px-3 py-3 text-right font-semibold tabular-nums">{inr(b.totalPaise)}</td>
                  <td className="px-3 py-3 text-right tabular-nums">{b.duePaise ? <span className="font-semibold text-rose-600">{inr(b.duePaise)}</span> : '—'}</td>
                  <td className="px-3 py-3"><Badge tone={STATUS_TONE[b.status]}>{t(`bills.st.${b.status}`)}</Badge></td>
                  <td className="px-5 py-3"><div className="flex justify-end gap-1">{b.duePaise > 0 && b.status !== 'credited' && can(me, 'payment:collect') && <Button kind="soft" size="h-8 px-3" onClick={() => setCollect(b)}>{t('cpay.collectShort')}</Button>}<IconButton icon={Eye} label={t('bills.view', { number: b.number })} onClick={() => setView(b.id)} /></div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (all.length === 0 ? <Empty icon={Receipt} tone="teal" title={t('bills.none')} text={t('bills.noneText')} /> : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('bills.noMatch')}</div>)}
      </div>
      {view && <BillView id={view} onClose={() => setView('')} />}
      {pick && <PickPatient onClose={() => setPick(false)} />}
      {day && <DayDialog canClose onClose={() => setDay(false)} />}
      {collect && <CollectDialog b={collect} onClose={() => setCollect(null)} />}
    </div>
  )
}

function PickPatient({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const submit = useSubmit()
  const [who, setWho] = useState<Picked | null>(null)
  return (
    <Modal title={t('bills.new')} sub={t('bills.pickSub')} icon={Receipt} onClose={onClose} submit={submit} ok={t('bills.open')}
      onSubmit={() => (who ? navigate(`/billing/patient/${who.id}`) : submit.fail({ patientId: t('rx.err.patient') }))}>
      <PatientPick value={who} onChange={setWho} error={submit.fields.patientId} />
    </Modal>
  )
}

/** demo pages-invoice view: the bill as issued; print again with other choices (audited). */
export function BillView({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const qc = useQueryClient()
  const q = useBill(id)
  const sheet = useRef<HTMLDivElement>(null)
  const [shown, setShown] = useState<Bill | null>(null)
  const [edit, setEdit] = useState(false)
  const [size, setSize] = useState<'A4' | 'A5'>('A4')
  const [act, setAct] = useState<'collect' | 'refund' | 'credit' | 'link' | 'qr' | null>(null)
  const [link, setLink] = useState<PayLink | null>(null)
  const submit = useSubmit()
  const b = shown ? { ...shown, ...(q.data && { status: q.data.status, paidPaise: q.data.paidPaise, refundedPaise: q.data.refundedPaise, duePaise: q.data.duePaise, payments: q.data.payments, creditNumber: q.data.creditNumber }) } : q.data
  const net = b ? b.paidPaise - b.refundedPaise : 0
  const reprint = (choices: Bill['choices'], template: Template) => void submit.run(async () => {
    setShown(await hospital.post<Bill>(`/bills/${id}/reprint`, { choices, template }))
    void qc.invalidateQueries({ queryKey: ['audit'] })
    setEdit(false)
  })
  const foot = b ? (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <Button onClick={() => setEdit(!edit)}>{t('bills.changeChoices')}</Button>
      {can(me, 'payment:refund') && net > 0 && <Button icon={Undo2} onClick={() => setAct('refund')}>{t('cpay.refund')}</Button>}
      {can(me, 'payment:refund') && net === 0 && b.status !== 'credited' && <Button icon={Undo2} onClick={() => setAct('credit')}>{t('cpay.creditTitle')}</Button>}
      <Select label={t('rx.paper')} value={size} onChange={(e) => setSize(e.target.value as 'A4' | 'A5')} options={[['A4', 'A4'], ['A5', 'A5']]} />
      <Button kind={b.duePaise > 0 && b.status !== 'credited' && can(me, 'payment:collect') ? 'ghost' : 'primary'} icon={Printer} onClick={() => printSheet(sheet.current, size)}>{t('rx.print')}</Button>
      {b.duePaise >= 100 && b.status !== 'credited' && can(me, 'payment:collect') && <Button icon={Link2} onClick={() => setAct('link')}>{t('cpay.sendLink')}</Button>}
      {b.duePaise > 0 && b.status !== 'credited' && can(me, 'payment:collect') && <Button kind="primary" icon={IndianRupee} onClick={() => setAct('collect')}>{t('cpay.collect')}</Button>}
    </div>
  ) : undefined
  return (
    <Modal title={b?.number ?? t('bills.bill')} sub={b ? `${b.header.patient.name} · ${fmtDate(b.createdAt.slice(0, 10))}` : undefined} icon={Receipt} size="max-w-3xl" onClose={onClose} foot={foot}>
      {!b ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : (
        <div className="space-y-4">
          {edit && <ChoicesPanel initial={b.choices} template={b.template} canDiagnosis={can(me, 'invoice:show_diagnosis') && !!q.data?.diagnosis} busy={submit.busy} ok={t('bills.reprint')} onDone={reprint} />}
          {submit.error && <p className="text-sm text-rose-600">{submit.error}</p>}
          <div ref={sheet}><BillSheet b={b} /></div>
          <Ledger b={b} />
        </div>
      )}
      {b && act === 'collect' && <CollectDialog b={b} onClose={() => setAct(null)} onQr={() => setAct('qr')} />}
      {b && (act === 'link' || act === 'qr') && <LinkDialog billId={b.id!} billNumber={b.number} patient={b.header.patient.name} phone={b.header.patient.phone} duePaise={b.duePaise} kind={act === 'qr' ? 'counter' : 'link'}
        onDone={(l) => { setAct(null); setLink(l) }} onClose={() => setAct(null)} />}
      {link && <LinkView link={link} onClose={() => setLink(null)} />}
      {b && act === 'refund' && <RefundDialog b={b} onClose={() => setAct(null)} />}
      {b && act === 'credit' && <CreditDialog b={b} onClose={() => setAct(null)} />}
    </Modal>
  )
}
