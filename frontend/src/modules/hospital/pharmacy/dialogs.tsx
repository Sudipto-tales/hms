import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, Pause, Pill, Printer, Receipt, Search, ShieldAlert, Trash2, TriangleAlert, Undo2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { amountInWords, inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { SchBadge } from './PosPage.tsx'
import {
  cartTotals, METHODS, qtyOf, refreshPharmacy, unitPaise, useHeld, useRxForDispense, useSale, useSales, type Held, type Method, type Sale, type ShelfItem,
} from './pharmacy.ts'

/** demo pages-shop heldList. */
export function HeldDialog({ ph, onResume, onClose }: { ph: string; onResume: (h: Held) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useHeld(ph)
  const drop = async (h: Held) => {
    try {
      await hospital.del(`/pharmacy/held/${h.id}?pharmacy=${ph}`)
      void qc.invalidateQueries({ queryKey: ['pharmacy', 'held'] })
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }
  return (
    <Modal title={t('pos.held')} sub={t('pos.heldSub')} icon={Pause} tone="sky" onClose={onClose} foot={false}>
      {!q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />)
        : q.data.held.length === 0 ? <Empty icon={Pause} title={t('pos.noHeld')} />
        : <ul className="divide-y divide-slate-100 dark:divide-slate-800">{q.data.held.map((h) => (
          <li key={h.id} className="flex items-center gap-3 py-3">
            <div className="min-w-0 flex-1"><p className="truncate text-sm font-semibold">{h.label}</p>
              <p className="text-xs text-slate-500">{t('pos.heldLine', { n: h.lines.length, by: h.by, at: fmtDateTime(h.at) })}</p></div>
            <Button kind="soft" size="h-8 px-3" onClick={() => onResume(h)}>{t('pos.resume')}</Button>
            <IconButton icon={Trash2} label={t('pos.drop')} onClick={() => void drop(h)} /></li>))}</ul>}
    </Modal>
  )
}

/** Find a sale of today by number or customer, then return from it. */
export function ReturnPicker({ ph, onClose }: { ph: string; onClose: () => void }) {
  const { t } = useTranslation()
  const [q, setQ] = useState('')
  const [now] = useState(() => new Date().toLocaleDateString('en-CA'))
  const [day, setDay] = useState(now)
  const [pick, setPick] = useState<string | null>(null)
  const sales = useSales(ph, day, q)
  if (pick) return <ReturnDialog id={pick} onClose={onClose} />
  return (
    <Modal title={t('pos.saleReturn')} sub={t('ret.pickSub')} icon={Undo2} tone="rose" size="max-w-2xl" onClose={onClose} foot={false}>
      <div className="mb-3 grid gap-2 sm:grid-cols-3">
        <label className="relative sm:col-span-2"><span className="sr-only">{t('ret.find')}</span><Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input className="field pl-9" maxLength={40} placeholder={t('ret.findPh')} value={q} onChange={(e) => setQ(e.target.value)} /></label>
        <label><span className="sr-only">{t('sales.day')}</span><input type="date" className="field" value={day} max={now} onChange={(e) => setDay(e.target.value)} /></label>
      </div>
      {!sales.data ? (sales.isError ? <Failed onRetry={() => void sales.refetch()} /> : <Loading />)
        : sales.data.sales.length === 0 ? <Empty icon={Receipt} title={t('sales.none')} />
        : <ul className="max-h-[50vh] divide-y divide-slate-100 overflow-y-auto thin-scroll dark:divide-slate-800">{sales.data.sales.map((s) => (
          <li key={s.id}><button type="button" className="flex w-full items-center gap-3 px-1 py-3 text-left hover:bg-slate-50 dark:hover:bg-slate-800/60" onClick={() => setPick(s.id)}>
            <span className="font-mono text-xs font-semibold text-teal-700 dark:text-teal-300">{s.number}</span>
            <span className="min-w-0 flex-1 truncate text-sm">{s.customer || t('pos.walkIn')}</span>
            <span className="text-xs text-slate-500">{fmtDateTime(s.soldAt)}</span>
            <b className="tabular-nums">{inr(s.totalPaise)}</b></button></li>))}</ul>}
    </Modal>
  )
}

/** Credit note for a sale: pick quantities, the money goes back the way chosen. */
export function ReturnDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useSale(id)
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [qty, setQty] = useState<Record<number, number>>({})
  const [reason, setReason] = useState('')
  const [method, setMethod] = useState<Method>('cash')
  if (!q.data) return <Modal title={t('pos.saleReturn')} icon={Undo2} tone="rose" onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const s = q.data.sale
  const lines = s.lines ?? []
  const charged = s.settle === 'charges'
  const estimate = lines.reduce((a, l) => a + (qty[l.position] ? Math.round((l.amountPaise * qty[l.position]) / l.qty) : 0), 0)
  const send = () => {
    const ls = lines.filter((l) => (qty[l.position] ?? 0) > 0).map((l) => ({ position: l.position, qty: qty[l.position] }))
    if (!ls.length) return submit.fail({ lines: t('ret.err.none') }, t('ret.err.none'))
    if (!reason.trim()) return submit.fail({ reason: t('ret.err.reason') })
    void submit.run(async () => {
      const r = await hospital.post<{ number: string; totalPaise: number }>(`/pharmacy/sales/${id}/returns`, { key, reason: reason.trim(), method: charged ? '' : method, reference: '', lines: ls })
      toast(t('ret.done'), `${r.number} · ${inr(r.totalPaise)}`, 'emerald', CircleCheck)
      refreshPharmacy(qc)
      onClose()
    })
  }
  return (
    <Modal title={t('ret.title', { number: s.number })} sub={`${s.customer || t('pos.walkIn')} · ${fmtDateTime(s.soldAt)} · ${inr(s.totalPaise)}`} icon={Undo2} tone="rose" size="max-w-2xl"
      ok={t('ret.ok')} submit={submit} onSubmit={send} onClose={onClose}>
      {charged && <div className="mb-3"><Note tone="sky" icon={ShieldAlert}>{t('ret.charged')}</Note></div>}
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">{lines.map((l) => {
        const left = l.qty - l.returned
        return <li key={l.position} className="flex items-center gap-3 py-2.5">
          <div className="min-w-0 flex-1"><p className="truncate text-sm font-medium">{l.name}</p>
            <p className="text-xs text-slate-500"><span className="font-mono">{l.batchNo}</span> · {t('ret.sold', { n: l.qty, back: l.returned })} · {inr(l.amountPaise)}</p></div>
          {left > 0 ? (charged
            ? <label className="flex items-center gap-2 text-sm"><input type="checkbox" className="h-4 w-4 accent-rose-600" checked={(qty[l.position] ?? 0) === left} onChange={(e) => setQty({ ...qty, [l.position]: e.target.checked ? left : 0 })} />{t('ret.whole')}</label>
            : <input type="number" min={0} max={left} aria-label={t('ret.qty', { name: l.name })} className="field !h-9 !w-20 text-center tabular-nums" value={qty[l.position] ?? 0}
                onChange={(e) => setQty({ ...qty, [l.position]: Math.max(0, Math.min(left, Number.parseInt(e.target.value, 10) || 0)) })} />)
            : <Badge tone="slate">{t('ret.allBack')}</Badge>}</li>
      })}</ul>
      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Field label={t('ret.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} full={charged} />
        {!charged && <Select label={t('ret.method')} value={method} onChange={(e) => setMethod(e.target.value as Method)} options={METHODS.map((m) => [m, t(`pos.methods.${m}`)] as [string, string])} error={submit.fields.method} />}
      </div>
      {!charged && estimate > 0 && <p className="mt-3 text-sm text-slate-600 dark:text-slate-300">{t('ret.estimate', { amount: inr(estimate) })}</p>}
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** The payment slip: GST split per line, printable on A5. */
export function SlipDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useSale(id)
  const sheet = useRef<HTMLDivElement>(null)
  const [ret, setRet] = useState(false)
  if (ret) return <ReturnDialog id={id} onClose={onClose} />
  const v = q.data
  return (
    <Modal title={v ? t('slip.title', { number: v.sale.number }) : t('slip.titleBare')} icon={Receipt} tone="emerald" size="max-w-2xl" onClose={onClose}
      foot={v ? <div className="flex flex-wrap justify-end gap-2">
        {v.sale.settle === 'counter' && <Button icon={Undo2} onClick={() => setRet(true)}>{t('pos.saleReturn')}</Button>}
        <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A5')}>{t('slip.print')}</Button></div> : false}>
      {!v ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : <div ref={sheet}><Slip s={v.sale} pharmacy={v.pharmacy} head={v.letterhead} /></div>}
    </Modal>
  )
}

export function Slip({ s, pharmacy, head }: { s: Sale; pharmacy: string; head: { name: string; regNo: string; phone: string; address: string } }) {
  const { t } = useTranslation()
  const due = s.settle === 'charges'
  return (
    <div className="text-[13px] text-slate-800 dark:text-slate-100">
      <div className="flex items-start justify-between gap-3 border-b border-slate-200 pb-3 dark:border-slate-700">
        <div><p className="text-base font-bold">{head.name}</p><p className="text-xs text-slate-500">{pharmacy}{head.address ? ` · ${head.address}` : ''}{head.phone ? ` · ${head.phone}` : ''}</p>
          {head.regNo && <p className="text-xs text-slate-500">{t('slip.reg', { no: head.regNo })}</p>}</div>
        <div className="text-right"><p className="font-semibold">{t(s.taxPaise > 0 ? 'slip.taxInvoice' : 'slip.billOfSupply')}</p><p className="font-mono text-xs">{s.number}</p><p className="text-xs text-slate-500">{fmtDateTime(s.soldAt)}</p></div>
      </div>
      <div className="grid grid-cols-2 gap-2 py-2 text-xs">
        <p><span className="text-slate-500">{t('slip.customer')}:</span> <b>{s.customer || t('pos.walkIn')}</b></p>
        {s.prescriber && <p className="text-right"><span className="text-slate-500">{t('slip.doctor')}:</span> <b>{s.prescriber}</b>{s.prescriberReg ? ` (${s.prescriberReg})` : ''}</p>}
      </div>
      <table className="w-full text-xs"><thead><tr className="border-y border-slate-200 text-left text-slate-500 dark:border-slate-700">
        <th className="py-1.5">{t('slip.item')}</th><th>{t('slip.batch')}</th><th className="text-right">{t('slip.qty')}</th><th className="text-right">{t('slip.mrp')}</th><th className="text-right">GST</th><th className="text-right">{t('slip.amount')}</th></tr></thead>
        <tbody>{(s.lines ?? []).map((l) => <tr key={l.position} className="border-b border-slate-100 dark:border-slate-800">
          <td className="py-1.5"><span className="flex items-center gap-1">{l.name}<SchBadge s={l.schedule} /></span>{l.hsn && <span className="text-[10px] text-slate-400">HSN {l.hsn}</span>}</td>
          <td className="font-mono">{l.batchNo}{l.expiry ? <span className="block text-[10px] text-slate-400">{t('slip.exp')} {fmtDate(l.expiry)}</span> : null}</td>
          <td className="text-right tabular-nums">{l.qty}{l.returned ? <span className="block text-[10px] text-rose-600">−{l.returned}</span> : null}</td>
          <td className="text-right tabular-nums">{inr(unitPaise(l.mrpE4))}{l.discountBp ? <span className="block text-[10px] text-emerald-600">−{l.discountBp / 100}%</span> : null}</td>
          <td className="text-right tabular-nums">{l.gstBp / 100}%</td>
          <td className="text-right tabular-nums">{inr(l.amountPaise)}</td></tr>)}</tbody></table>
      <div className="ml-auto mt-2 w-64 space-y-1 text-xs">
        <Row k={t('pos.mrpTotal')} v={inr(s.grossPaise)} />
        {s.discountPaise > 0 && <Row k={t('pos.discount')} v={`−${inr(s.discountPaise)}`} />}
        <Row k={t('pos.taxable')} v={inr(s.taxablePaise)} />
        <Row k={t('slip.cgst')} v={inr(Math.floor(s.taxPaise / 2))} />
        <Row k={t('slip.sgst')} v={inr(s.taxPaise - Math.floor(s.taxPaise / 2))} />
        {s.roundPaise !== 0 && <Row k={t('pos.round')} v={inr(s.roundPaise)} />}
        <div className="flex justify-between border-t border-slate-200 pt-1 text-sm font-bold dark:border-slate-700"><span>{t('slip.total')}</span><span className="tabular-nums">{inr(s.totalPaise)}</span></div>
        <p className="text-[10px] text-slate-500">{amountInWords(s.totalPaise)}</p>
      </div>
      <div className="mt-3 border-t border-dashed border-slate-200 pt-2 text-xs dark:border-slate-700">
        {due ? <p className="font-semibold text-amber-700">{t('slip.onBill')}</p>
          : (s.money ?? []).map((m, i) => <p key={i}>{t(m.kind === 'payment' ? 'slip.paid' : 'slip.refunded', { amount: inr(m.amountPaise), method: t(`pos.methods.${m.method}`) })}{m.reference ? ` · ${m.reference}` : ''} · {fmtDateTime(m.at)}</p>)}
        {(s.returns ?? []).map((r) => <p key={r.id} className="text-rose-600">{t('slip.return', { number: r.number, amount: inr(r.totalPaise), reason: r.reason })}</p>)}
        <p className="mt-1 text-slate-500">{t('slip.by', { name: s.soldBy })}</p>
      </div>
    </div>
  )
}

const Row = ({ k, v }: { k: string; v: string }) => <div className="flex justify-between"><span className="text-slate-500">{k}</span><span className="tabular-nums">{v}</span></div>

type DLine = { itemId: string; qty: number }

/** demo pages-pharmacy ph-dispense: medicines to hand over, picked earliest expiry first; pay now or later. */
export function DispenseDialog({ ph, id, onDone, onClose }: { ph: string; id: string; onDone: (sale: string) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useRxForDispense(ph, id)
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [lines, setLines] = useState<DLine[] | null>(null)
  const [extra, setExtra] = useState<ShelfItem[]>([])
  const [find, setFind] = useState('')
  const [settle, setSettle] = useState<'counter' | 'charges'>('counter')
  const [method, setMethod] = useState<Method>('cash')
  if (!q.data) return <Modal title={t('disp.title')} icon={Pill} tone="emerald" onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const { prescription: rx, shelf } = q.data
  const items = [...shelf, ...extra]
  const ls: DLine[] = lines ?? rx.lines.filter((l) => l.itemId && shelf.some((x) => x.id === l.itemId)).map((l) => ({ itemId: l.itemId, qty: qtyOf(l.frequency, l.duration) }))
  const cart = ls.flatMap((l) => { const item = items.find((x) => x.id === l.itemId); return item && l.qty > 0 ? [{ item, qty: l.qty, discountBp: 0 }] : [] })
  const k = cartTotals(cart)
  const set = (i: number, n: number) => setLines(ls.map((l, j) => (j === i ? { ...l, qty: Math.max(0, n) } : l)))
  const addItem = async () => {
    if (!find.trim()) return
    try {
      const r = await hospital.get<{ items: ShelfItem[] }>(`/pharmacy/shelf?pharmacy=${ph}&q=${encodeURIComponent(find.trim())}`)
      const x = r.items.find((y) => y.qty > 0)
      if (!x) return toast(t('disp.notFound'), find.trim(), 'amber', TriangleAlert)
      if (!items.some((y) => y.id === x.id)) setExtra([...extra, x])
      setLines([...ls, { itemId: x.id, qty: 1 }])
      setFind('')
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }
  const send = () => {
    const out = ls.filter((l) => l.qty > 0)
    if (!out.length) return submit.fail({}, t('disp.err.none'))
    if (k.short.length) return submit.fail({}, t('pos.err.short', { names: k.short.join(', ') }))
    void submit.run(async () => {
      const r = await hospital.post<{ id: string; number: string; totalPaise: number }>(`/pharmacy/rx/${id}/dispense`, {
        pharmacyId: ph, key, settle, lines: out.map((l) => ({ itemId: l.itemId, qty: l.qty, discountBp: 0 })),
        payments: settle === 'counter' && k.total > 0 ? [{ method, amountPaise: k.total, reference: '' }] : [],
      })
      toast(t('disp.done'), `${rx.patient.name} · ${r.number} · ${inr(r.totalPaise)}`, 'emerald', Receipt)
      refreshPharmacy(qc)
      onDone(r.id)
    }, (e) => { if (e.code === 'not_enough_stock') void q.refetch(); return false })
  }
  return (
    <Modal title={t('disp.titleNo', { number: rx.number })} sub={`${rx.patient.name} · ${rx.doctor}${rx.kind === 'scan' ? ` · ${t('disp.readScan')}` : ''}`} icon={Pill} tone="emerald" size="max-w-5xl"
      ok={t('disp.ok')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-5 lg:grid-cols-2">
        <div className="lg:sticky lg:top-0 lg:self-start">
          <div className="rounded-xl border border-slate-200 p-4 text-sm dark:border-slate-700">
            <p className="font-semibold">{rx.number} · {fmtDate(rx.createdAt)}</p>
            {rx.diagnosis && <p className="mt-1 text-slate-500">{rx.diagnosis}</p>}
            {rx.kind === 'scan' && <p className="mt-2 text-xs text-slate-500">{t('disp.scanHint', { n: rx.pages })}</p>}
            <ol className="mt-3 space-y-1.5">{rx.lines.map((l, i) => <li key={i}><b>{l.drug}</b> <span className="text-slate-500">· {l.frequency} · {l.duration}{l.note ? ` · ${l.note}` : ''}</span>
              {l.itemId && !shelf.some((x) => x.id === l.itemId && x.qty > 0) && <Badge tone="rose">{t('pos.outOfStock')}</Badge>}</li>)}</ol>
            {rx.advice && <p className="mt-3 text-xs text-slate-500">{rx.advice}</p>}
          </div>
        </div>
        <div>
          {rx.patient.allergies && <div className="mb-3"><Note tone="rose" icon={TriangleAlert}><b>{t('disp.allergy')}:</b> {rx.patient.allergies}</Note></div>}
          <p className="mb-2 text-sm font-medium">{t('disp.handOver')}</p>
          <div className="space-y-2">{ls.map((l, i) => {
            const x = items.find((y) => y.id === l.itemId)
            if (!x) return null
            const m = cartTotals([{ item: x, qty: l.qty, discountBp: 0 }], false)
            return <div key={`${l.itemId}-${i}`} className="rounded-xl border border-slate-200 p-2.5 dark:border-slate-700"><div className="flex items-center gap-2">
              <span className="min-w-0 flex-1 truncate text-sm font-medium">{x.name}</span>
              <label><span className="sr-only">{t('pos.qty')}</span><input type="number" min="0" className="field !h-9 !w-20 tabular-nums" value={l.qty} onChange={(e) => set(i, Number.parseInt(e.target.value, 10) || 0)} /></label>
              <span className="w-24 text-right text-xs"><span className="block font-semibold tabular-nums">{inr(m.taxable + m.tax)}</span>
                {x.qty === 0 ? <Badge tone="rose">{t('pos.outOfStock')}</Badge> : x.qty < l.qty ? <Badge tone="amber">{t('disp.only', { n: x.qty })}</Badge> : <span className="text-slate-400">{inr(unitPaise(x.batches[0]?.mrpE4 ?? 0))} {t('pos.each')}</span>}</span>
              <IconButton icon={Trash2} label={t('pos.remove')} onClick={() => set(i, 0)} /></div></div>
          })}</div>
          <div className="mt-2 flex gap-2"><label className="flex-1"><span className="sr-only">{t('disp.add')}</span><input className="field !h-9" maxLength={60} placeholder={t('disp.addPh')} value={find} onChange={(e) => setFind(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); void addItem() } }} /></label>
            <Button kind="soft" size="h-9 px-3" onClick={() => void addItem()}>{t('disp.add')}</Button></div>
          <div className="mt-4 rounded-xl bg-slate-50 p-4 text-sm dark:bg-slate-800/60">
            <div className="flex justify-between text-slate-500"><span>{t('disp.summary', { n: cart.length })}</span><span className="tabular-nums">GST {inr(k.tax)}</span></div>
            <div className="mt-1 flex items-center justify-between"><span className="font-semibold">{t('disp.total')}</span><span className="text-xl font-bold tabular-nums">{inr(k.total)}</span></div></div>
          <div className="mt-4"><Select label={t('disp.pay')} value={settle} onChange={(e) => setSettle(e.target.value as 'counter' | 'charges')}
            options={[['counter', t('disp.payNow')], ['charges', t('disp.payLater')]]} /></div>
          {settle === 'counter' && <div className="mt-3"><Select label={t('pos.payBy')} value={method} onChange={(e) => setMethod(e.target.value as Method)} options={METHODS.map((m) => [m, t(`pos.methods.${m}`)] as [string, string])} /></div>}
          {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
        </div>
      </div>
    </Modal>
  )
}
