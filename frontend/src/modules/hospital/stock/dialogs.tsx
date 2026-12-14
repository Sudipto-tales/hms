import { useQueryClient } from '@tanstack/react-query'
import { ArrowLeftRight, CircleX, ClipboardCheck, PackageCheck, PackagePlus, Plus, Search, SearchCheck, SlidersHorizontal, Trash2, Truck, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { inr, rupeesOf, toPaise, today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { GST } from '../items/items.ts'
import { hospital } from '../api.ts'
import {
  ADJUST_REASONS, WRITE_OFF_REASONS, checkGrnLine, firstExpiry, grnTotals, mmyy, packsText, paiseOfE4, refreshStock, suggest, taxOf, unitsOf, useSuppliers,
  type Adjustment, type BatchStock, type GrnLine, type ItemStock, type PO, type Place, type Stock, type Transfer,
} from './stock.ts'


function lineFor(x: ItemStock | undefined, count = 1): GrnLine {
  const u = x ? unitsOf(x) : []
  const unit = u[1] ?? u[0]
  return { itemId: x?.id ?? '', batchNo: '', expiry: '', unit: unit?.name ?? '', count: String(count), rate: '', mrp: '', gstBp: x?.gstBp ?? 500 }
}

/** demo pages-shop st-grn: one line per batch on the supplier's invoice. From a purchase order, its open lines come filled in. */
export function ReceiveDialog({ place, items, itemId, po, onClose }: { place: Place; items: ItemStock[]; itemId?: string; po?: PO; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const sup = useSuppliers()
  const [key] = useState(() => crypto.randomUUID())
  const opening = place.can.includes('stock:adjust') && !po
  const [kind, setKind] = useState<'purchase' | 'opening'>('purchase')
  const [supplier, setSupplier] = useState(po?.supplierId ?? items.find((x) => x.id === itemId)?.lastSupplier ?? '')
  const [invoice, setInvoice] = useState('')
  const [date, setDate] = useState(today())
  const [lines, setLines] = useState<GrnLine[]>(() => {
    if (po?.lines) {
      return po.lines.filter((l) => l.received < l.qty).map((l) => ({ itemId: l.itemId, poLineId: l.id, batchNo: '', expiry: '', unit: l.unit,
        count: String((l.qty - l.received) / l.perBase), rate: rupeesOf(l.ratePaise), mrp: '', gstBp: l.gstBp }))
    }
    const x = items.find((i) => i.id === itemId)
    if (!x) return [lineFor(items[0])]
    const pack = unitsOf(x)[1]?.perBase ?? 1
    return [lineFor(x, Math.max(1, Math.round(suggest(x) / pack)))]
  })
  const e = submit.fields
  const itemOf = (id: string) => items.find((x) => x.id === id)
  const setLine = (i: number, part: Partial<GrnLine>) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...part } : l)))
  const tot = grnTotals(lines, toPaise)
  const suppliers = (sup.data?.suppliers ?? []).filter((s) => s.active)

  const send = () => {
    const bad: Record<string, string> = {}
    if (kind === 'purchase') {
      if (!supplier) bad.supplierId = t('stock.err.supplier')
      if (!invoice.trim()) bad.invoiceNo = t('common.required')
    }
    if (!lines.length) bad.lines = t('stock.err.noLines')
    lines.forEach((l, i) => {
      const x = itemOf(l.itemId)
      for (const [k, v] of Object.entries(checkGrnLine(l, !!x?.batchTracked, toPaise))) bad[`lines.${i}.${k === 'rate' ? 'ratePaise' : k === 'mrp' ? 'mrpPaise' : k}`] = t(v as 'common.required')
    })
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string; totalPaise: number }>('/stock/grns', {
        key, placeId: place.id, kind, supplierId: kind === 'purchase' ? supplier : null, poId: po?.id ?? null, invoiceNo: kind === 'purchase' ? invoice.trim() : '',
        invoiceDate: kind === 'purchase' ? date : '',
        lines: lines.map((l) => {
          const x = itemOf(l.itemId)
          return { itemId: l.itemId, poLineId: l.poLineId ?? null, batchNo: x?.batchTracked ? l.batchNo.trim().toUpperCase() : '', expiry: x?.batchTracked ? l.expiry : '',
            unit: l.unit, count: Number(l.count), ratePaise: toPaise(l.rate), mrpPaise: l.mrp.trim() ? toPaise(l.mrp) : 0, gstBp: kind === 'opening' ? 0 : l.gstBp }
        }),
      })
      refreshStock(qc)
      toast(t('stock.received'), `${r.number} · ${t('stock.nLines', { count: lines.length })} · ${inr(r.totalPaise)}`, 'emerald', PackageCheck)
      onClose()
    })
  }

  return (
    <Modal title={t('stock.receiveTitle')} sub={t('stock.receiveSub', { place: place.name })} icon={PackagePlus} tone="emerald" size="max-w-5xl" ok={t('stock.postGrn')} submit={submit} onSubmit={send} onClose={onClose}>
      {!sup.data ? (sup.isError ? <Failed onRetry={() => void sup.refetch()} /> : <Loading />) : <>
        {opening && <div className="mb-4"><Select label={t('stock.grnKind')} value={kind} onChange={(ev) => setKind(ev.target.value as typeof kind)}
          options={[['purchase', t('stock.kind.purchase')], ['opening', t('stock.kind.opening')]]} /></div>}
        {kind === 'purchase'
          ? <div className="grid gap-4 sm:grid-cols-3">
              <Select label={t('stock.supplier')} required value={supplier} disabled={!!po} onChange={(ev) => setSupplier(ev.target.value)} error={e.supplierId}
                options={[['', t('stock.chooseSupplier')], ...suppliers.map((s): [string, string] => [s.id, s.name])]} />
              <Field label={t('stock.invoiceNo')} required mono maxLength={40} placeholder="MPD/4512" value={invoice} onChange={(ev) => setInvoice(ev.target.value)} error={e.invoiceNo} />
              <Field label={t('stock.invoiceDate')} required type="date" max={today()} value={date} onChange={(ev) => setDate(ev.target.value)} error={e.invoiceDate} />
            </div>
          : <Note tone="sky" icon={PackagePlus}>{t('stock.openingHelp')}</Note>}
        {!suppliers.length && kind === 'purchase' && <div className="mt-3"><Note tone="amber" icon={Truck}>{t('stock.noSuppliersYet')}</Note></div>}
        <div className="mb-2 mt-5 flex items-center justify-between"><p className="text-sm font-medium">{t('stock.itemsReceived')}</p>
          {!po && <Button kind="soft" size="h-8 px-3" icon={Plus} onClick={() => setLines((ls) => [...ls, lineFor(items[0])])}>{t('stock.addLine')}</Button>}</div>
        <div className="hidden grid-cols-12 gap-2 px-1 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-400 lg:grid">
          <span className="col-span-3">{t('stock.col.item')}</span><span className="col-span-2">{t('stock.col.batch')}</span><span className="col-span-2">{t('stock.col.expiry')}</span>
          <span className="col-span-1">{t('stock.col.units')}</span><span className="col-span-1">{t('stock.col.cost')}</span><span className="col-span-1">{t('stock.col.mrp')}</span><span className="col-span-2 text-right">{t('stock.col.amount')}</span>
        </div>
        <div className="space-y-2">
          {lines.map((l, i) => {
            const x = itemOf(l.itemId), n = Number(l.count) || 0, r = toPaise(l.rate)
            const err = (k: string) => e[`lines.${i}.${k}`]
            const lineErr = ['itemId', 'batchNo', 'expiry', 'count', 'ratePaise', 'mrpPaise', 'gstBp'].map(err).find(Boolean)
            return (
              <div key={i} className="rounded-xl border border-slate-200 p-2 dark:border-slate-700">
                <div className="grid grid-cols-12 items-center gap-2">
                  <select className="field col-span-12 !h-9 lg:col-span-3" value={l.itemId} disabled={!!l.poLineId} aria-label={t('stock.col.item')}
                    onChange={(ev) => setLine(i, lineFor(itemOf(ev.target.value), n || 1))}>
                    {items.map((y) => <option key={y.id} value={y.id}>{y.name}</option>)}
                  </select>
                  <input className={`field col-span-4 !h-9 font-mono uppercase lg:col-span-2 ${err('batchNo') ? 'invalid' : ''}`} value={x?.batchTracked ? l.batchNo : ''} disabled={!x?.batchTracked}
                    onChange={(ev) => setLine(i, { batchNo: ev.target.value })} aria-label={t('stock.batchNo')} placeholder={x?.batchTracked ? t('stock.col.batch') : '—'} maxLength={30} />
                  <input type="month" className={`field col-span-4 !h-9 lg:col-span-2 ${err('expiry') ? 'invalid' : ''}`} value={x?.batchTracked ? l.expiry : ''} disabled={!x?.batchTracked} min={firstExpiry()}
                    onChange={(ev) => setLine(i, { expiry: ev.target.value })} aria-label={t('stock.expiryMonth')} />
                  <div className="col-span-4 flex gap-1 lg:col-span-1">
                    <input type="number" min={1} className={`field !h-9 !px-2 tabular-nums ${err('count') ? 'invalid' : ''}`} value={l.count} onChange={(ev) => setLine(i, { count: ev.target.value })} aria-label={t('stock.col.units')} />
                  </div>
                  <input inputMode="decimal" className={`field col-span-4 !h-9 tabular-nums lg:col-span-1 ${err('ratePaise') ? 'invalid' : ''}`} value={l.rate} onChange={(ev) => setLine(i, { rate: ev.target.value })} aria-label={t('stock.costPer', { unit: l.unit })} placeholder="₹" />
                  <input inputMode="decimal" className={`field col-span-4 !h-9 tabular-nums lg:col-span-1 ${err('mrpPaise') ? 'invalid' : ''}`} value={l.mrp} onChange={(ev) => setLine(i, { mrp: ev.target.value })} aria-label={t('stock.mrpPer', { unit: l.unit })} placeholder="₹" />
                  <span className="col-span-3 text-right text-xs lg:col-span-1"><b className="block text-sm tabular-nums">{inr(Number.isNaN(r) ? 0 : n * r)}</b><span className="text-slate-400">{x && packsText(n * (unitsOf(x).find((u) => u.name === l.unit)?.perBase ?? 1), x)}</span></span>
                  {!po && <IconButton icon={Trash2} label={t('stock.removeLine', { n: i + 1 })} onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))} />}
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-slate-500">
                  {x && <select className="adm-select !h-8" value={l.unit} onChange={(ev) => setLine(i, { unit: ev.target.value })} aria-label={t('stock.unitOf', { n: i + 1 })}>
                    {unitsOf(x).map((u) => <option key={u.name} value={u.name}>{u.perBase === 1 ? u.name : `${u.name} (${u.perBase} ${x.baseUnit})`}</option>)}
                  </select>}
                  {kind === 'purchase' && <select className="adm-select !h-8" value={l.gstBp} onChange={(ev) => setLine(i, { gstBp: Number(ev.target.value) })} aria-label={t('stock.gstOf', { n: i + 1 })}>
                    {GST.map((g) => <option key={g} value={g}>GST {g / 100}%</option>)}
                  </select>}
                  {kind === 'purchase' && !Number.isNaN(r) && n > 0 && <span>+ GST {inr(taxOf(n * r, l.gstBp))}</span>}
                  {lineErr && <span className="font-medium text-rose-600 dark:text-rose-400">{lineErr}</span>}
                </div>
              </div>
            )
          })}
        </div>
        <div className="mt-4 rounded-xl bg-slate-50 p-4 text-sm dark:bg-slate-800/60">
          <div className="flex justify-between text-slate-500"><span>{t('stock.nLines', { count: lines.length })} · {t('stock.margin', { n: tot.mrp ? Math.round((1 - tot.taxable / tot.mrp) * 100) : 0 })}</span><span className="tabular-nums">{t('stock.mrpValue')} {inr(tot.mrp)}</span></div>
          {kind === 'purchase' && <div className="flex justify-between text-slate-500"><span>{t('stock.taxable')} {inr(tot.taxable)}</span><span className="tabular-nums">GST {inr(tot.gst)}</span></div>}
          <div className="mt-1 flex items-center justify-between"><span className="font-semibold">{t(kind === 'purchase' ? 'stock.invoiceValue' : 'stock.openingValue')}</span><span className="text-xl font-bold tabular-nums">{inr(kind === 'purchase' ? tot.total : tot.taxable)}</span></div>
        </div>
      </>}
      {(submit.error || e.lines) && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error || e.lines}</Note></div>}
    </Modal>
  )
}

/** Batches of an item at a place, earliest expiry first; expired ones are marked. */
function BatchSelect({ batches, value, onChange, error }: { batches: BatchStock[]; value: string; onChange: (id: string) => void; error?: string }) {
  const { t } = useTranslation()
  return (
    <Select label={t('stock.col.batch')} full value={value} onChange={(ev) => onChange(ev.target.value)} error={error}
      options={batches.length ? batches.map((b): [string, string] => [b.id, `${b.no || t('stock.noBatchNo')} · ${t('stock.exp')} ${mmyy(b.expiry)} · ${t('stock.nInStock', { n: b.qty })}${b.expired ? ` · ${t('stock.expiredCaps')}` : ''}`]) : [['', t('stock.noStock')]]} />
  )
}

/** demo st-transfer: from this place to another; the other side receives it. */
export function TransferDialog({ from, places, stock, itemId, onClose }: { from: Place; places: Place[]; stock: Stock; itemId?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const others = places.filter((p) => p.id !== from.id)
  const [to, setTo] = useState(others[0]?.id ?? '')
  const withStock = stock.items.filter((x) => x.qty > 0)
  const [item, setItem] = useState(itemId ?? withStock[0]?.id ?? '')
  const batches = stock.batches.filter((b) => b.itemId === item)
  const [batch, setBatch] = useState(batches.find((b) => !b.expired)?.id ?? '')
  const [qty, setQty] = useState('10')
  const [note, setNote] = useState('')
  const e = submit.fields
  const b = stock.batches.find((x) => x.id === batch)

  const send = () => {
    const n = Number(qty), bad: Record<string, string> = {}
    if (!to) bad.toId = t('stock.err.to')
    if (!b) bad['lines.0.batchId'] = t('stock.err.noStock')
    else if (b.expired) bad['lines.0.batchId'] = t('stock.err.expiredMove')
    if (!Number.isInteger(n) || n < 1) bad['lines.0.qty'] = t('stock.err.count')
    else if (b && n > b.qty) bad['lines.0.qty'] = t('stock.err.notEnough', { n: b.qty })
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>('/stock/transfers', { key, fromId: from.id, toId: to, note: note.trim(), lines: [{ batchId: batch, qty: n }] })
      refreshStock(qc)
      toast(t('stock.sent'), `${r.number} · ${n} × ${stock.items.find((x) => x.id === item)?.name} → ${places.find((p) => p.id === to)?.name}`, 'violet', ArrowLeftRight)
      onClose()
    })
  }
  return (
    <Modal title={t('stock.transferTitle')} sub={t('stock.transferSub')} icon={ArrowLeftRight} tone="violet" ok={t('stock.transfer')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('stock.from')} value={from.name} disabled />
        <Select label={t('stock.to')} value={to} onChange={(ev) => setTo(ev.target.value)} error={e.toId} options={others.map((p): [string, string] => [p.id, `${p.name} · ${p.branch}`])} />
        <Select label={t('stock.col.item')} full value={item} onChange={(ev) => { setItem(ev.target.value); setBatch(stock.batches.find((x) => x.itemId === ev.target.value && !x.expired)?.id ?? '') }}
          options={withStock.map((x): [string, string] => [x.id, x.name])} />
        <BatchSelect batches={batches} value={batch} onChange={setBatch} error={e['lines.0.batchId']} />
        <Field label={t('stock.col.units')} required type="number" min={1} value={qty} onChange={(ev) => setQty(ev.target.value)} error={e['lines.0.qty']} />
        <Field label={t('stock.note')} maxLength={300} placeholder={t('stock.transferNotePh')} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo st-adjust: breakage, damage or a miscount. Above the hospital's limit it waits for approval. */
export function AdjustDialog({ place, stock, itemId, onClose }: { place: Place; stock: Stock; itemId?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const withBatches = stock.items.filter((x) => stock.batches.some((b) => b.itemId === x.id))
  const [item, setItem] = useState(itemId ?? withBatches[0]?.id ?? '')
  const batches = stock.batches.filter((b) => b.itemId === item)
  const [batch, setBatch] = useState(batches[0]?.id ?? '')
  const [dir, setDir] = useState<'-' | '+'>('-')
  const [qty, setQty] = useState('1')
  const [reason, setReason] = useState(ADJUST_REASONS[0])
  const [note, setNote] = useState('')
  const e = submit.fields

  const send = () => {
    const n = Number(qty), b = stock.batches.find((x) => x.id === batch), bad: Record<string, string> = {}
    if (!b) bad['lines.0.batchId'] = t('stock.err.noBatch')
    if (!Number.isInteger(n) || n < 1) bad['lines.0.qty'] = t('stock.err.count')
    else if (b && dir === '-' && n > b.qty) bad['lines.0.qty'] = t('stock.err.notEnough', { n: b.qty })
    if (!note.trim()) bad.note = t('stock.err.what')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string; status: string }>('/stock/adjustments', { key, placeId: place.id, kind: 'adjust', reason, note: note.trim(),
        lines: [{ batchId: batch, qty: dir === '-' ? -n : n }] })
      refreshStock(qc)
      toast(t(r.status === 'pending' ? 'stock.waitsApproval' : 'stock.adjusted'), r.number, 'amber', SlidersHorizontal)
      onClose()
    })
  }
  return (
    <Modal title={t('stock.adjustTitle')} sub={t('stock.adjustSub', { place: place.name })} icon={SlidersHorizontal} tone="amber" ok={t('stock.postAdjustment')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('stock.col.item')} full value={item} onChange={(ev) => { setItem(ev.target.value); setBatch(stock.batches.find((x) => x.itemId === ev.target.value)?.id ?? '') }}
          options={withBatches.map((x): [string, string] => [x.id, x.name])} />
        <BatchSelect batches={batches} value={batch} onChange={setBatch} error={e['lines.0.batchId']} />
        <Select label={t('stock.change')} value={dir} onChange={(ev) => setDir(ev.target.value as '-' | '+')} options={[['-', t('stock.remove')], ['+', t('stock.addFound')]]} />
        <Field label={t('stock.col.units')} required type="number" min={1} value={qty} onChange={(ev) => setQty(ev.target.value)} error={e['lines.0.qty']} />
        <Select label={t('stock.reason')} full value={reason} onChange={(ev) => setReason(ev.target.value)} error={e.reason} options={ADJUST_REASONS.map((r): [string, string] => [r, t(`stock.reasons.r${ADJUST_REASONS.indexOf(r) as 0}`)])} />
        <div className="sm:col-span-2"><Field label={t('stock.note')} required maxLength={300} placeholder={t('stock.whatHappened')} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} /></div>
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo st-out: return a batch to the supplier (debit note) or write it off. */
export function OutDialog({ place, batch: b, how, item, onClose }: { place: Place; batch: BatchStock; how: 'return' | 'write_off'; item?: ItemStock; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const sup = useSuppliers()
  const [key] = useState(() => crypto.randomUUID())
  const [qty, setQty] = useState(String(b.qty))
  const [supplier, setSupplier] = useState('')
  const [reason, setReason] = useState(b.expired ? 'Expired' : WRITE_OFF_REASONS[1])
  const [note, setNote] = useState('')
  const e = submit.fields
  const ret = how === 'return'
  const picked = supplier || sup.data?.suppliers.find((s) => s.name === b.supplier)?.id || ''

  const send = () => {
    const n = Number(qty), bad: Record<string, string> = {}
    if (!Number.isInteger(n) || n < 1 || n > b.qty) bad[ret ? 'qty' : 'lines.0.qty'] = t('stock.err.notEnough', { n: b.qty })
    if (ret && !picked) bad.supplierId = t('stock.err.supplier')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      if (ret) {
        const r = await hospital.post<{ number: string; valuePaise: number }>('/stock/returns', { key, placeId: place.id, batchId: b.id, supplierId: picked, qty: n, note: note.trim() })
        toast(t('stock.debitNote'), `${r.number} · ${n} × ${item?.name} · ${inr(r.valuePaise)}`, 'rose', Truck)
      } else {
        const r = await hospital.post<{ number: string; status: string }>('/stock/adjustments', { key, placeId: place.id, kind: 'write_off', reason, note: note.trim(), lines: [{ batchId: b.id, qty: n }] })
        toast(t(r.status === 'pending' ? 'stock.waitsApproval' : 'stock.writtenOff'), `${r.number} · ${n} × ${item?.name}`, 'rose', Trash2)
      }
      refreshStock(qc)
      onClose()
    })
  }
  return (
    <Modal title={t(ret ? 'stock.returnTitle' : 'stock.writeOffTitle')} sub={`${item?.name ?? ''} · ${t('stock.col.batch')} ${b.no || '—'}${b.expiry ? ` · ${t('stock.exp')} ${fmtDate(b.expiry)}` : ''}`}
      icon={ret ? Truck : Trash2} tone="rose" ok={t(ret ? 'stock.makeDebitNote' : 'stock.writeOff')} danger submit={submit} onSubmit={send} onClose={onClose}>
      {!sup.data ? (sup.isError ? <Failed onRetry={() => void sup.refetch()} /> : <Loading />) : <>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('stock.col.units')} required type="number" min={1} max={b.qty} value={qty} onChange={(ev) => setQty(ev.target.value)} error={e.qty ?? e['lines.0.qty']}
            hint={t('stock.inBatch', { n: b.qty, value: inr(paiseOfE4(b.qty * b.costE4)) })} />
          {ret
            ? <Select label={t('stock.supplier')} value={picked} onChange={(ev) => setSupplier(ev.target.value)} error={e.supplierId}
                options={[['', t('stock.chooseSupplier')], ...sup.data.suppliers.map((s): [string, string] => [s.id, s.name])]} />
            : <Select label={t('stock.reason')} value={reason} onChange={(ev) => setReason(ev.target.value)} error={e.reason}
                options={WRITE_OFF_REASONS.filter((r) => r !== 'Expired' || b.expired).map((r): [string, string] => [r, t(`stock.woReasons.r${WRITE_OFF_REASONS.indexOf(r) as 0}`)])} />}
          <div className="sm:col-span-2"><Field label={t(ret ? 'stock.note' : 'stock.disposal')} maxLength={300} placeholder={t(ret ? 'stock.returnNotePh' : 'stock.disposalPh')} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} /></div>
        </div>
        <div className="mt-4"><Note tone={ret ? 'sky' : 'amber'} icon={ret ? Truck : Trash2}>{t(ret ? 'stock.returnHelp' : 'stock.writeOffHelp')}</Note></div>
      </>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** The destination counts what arrived; a shortage needs a note. */
export function TakeDialog({ transfer: x, from, onClose }: { transfer: Transfer; from: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [got, setGot] = useState<Record<string, string>>(() => Object.fromEntries(x.lines.map((l) => [l.batchId, String(l.sent)])))
  const [note, setNote] = useState('')
  const e = submit.fields
  const short = x.lines.some((l) => Number(got[l.batchId]) < l.sent)

  const send = () => {
    const bad: Record<string, string> = {}
    x.lines.forEach((l, i) => { const n = Number(got[l.batchId]); if (!Number.isInteger(n) || n < 0 || n > l.sent) bad[`lines.${i}.received`] = t('stock.err.arrived', { n: l.sent }) })
    if (short && !note.trim()) bad.note = t('stock.err.shortNote')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.post(`/stock/transfers/${x.id}/receive`, { lines: x.lines.map((l) => ({ batchId: l.batchId, received: Number(got[l.batchId]) })), note: note.trim() })
      refreshStock(qc)
      toast(t('stock.transferIn'), x.number, 'violet', PackageCheck)
      onClose()
    })
  }
  return (
    <Modal title={t('stock.receiveTransferTitle', { number: x.number })} sub={t('stock.fromPlace', { name: from })} icon={PackageCheck} tone="violet" ok={t('stock.receiveTransfer')} submit={submit} onSubmit={send} onClose={onClose}>
      <ul className="space-y-2">
        {x.lines.map((l, i) => (
          <li key={l.batchId} className="flex items-center gap-3 rounded-xl border border-slate-200 p-3 dark:border-slate-700">
            <div className="min-w-0 flex-1"><p className="text-sm font-medium">{l.item}</p><p className="text-xs text-slate-500">{l.batchNo || '—'} · {t('stock.exp')} {mmyy(l.expiry)} · {t('stock.nSent', { n: l.sent })}</p></div>
            <input type="number" min={0} max={l.sent} className={`field !h-9 !w-24 tabular-nums ${e[`lines.${i}.received`] ? 'invalid' : ''}`} value={got[l.batchId]}
              onChange={(ev) => setGot((g) => ({ ...g, [l.batchId]: ev.target.value }))} aria-label={t('stock.arrivedOf', { name: l.item })} />
          </li>
        ))}
      </ul>
      {short && <div className="mt-4"><TextArea label={t('stock.shortWhy')} required maxLength={300} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} /></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** Reorder level of one item at one place, in base units. */
export function ReorderDialog({ place, item: x, onClose }: { place: Place; item: ItemStock; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [level, setLevel] = useState(String(x.reorder))
  const send = () => {
    const n = Number(level)
    if (!Number.isInteger(n) || n < 0 || n > 100000000) return submit.fail({ level: t('stock.err.level') })
    void submit.run(async () => {
      await hospital.put(`/stock/places/${place.id}/reorder`, { levels: [{ itemId: x.id, level: n }] })
      refreshStock(qc)
      toast(t('stock.reorderSaved'), x.name, 'teal', SlidersHorizontal)
      onClose()
    })
  }
  return (
    <Modal title={t('stock.reorderTitle')} sub={`${x.name} · ${place.name}`} icon={SlidersHorizontal} tone="teal" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <Field label={t('stock.reorderLevel', { unit: x.baseUnit })} type="number" min={0} value={level} onChange={(ev) => setLevel(ev.target.value)} error={submit.fields.level ?? submit.fields.levels}
        hint={t('stock.reorderHint')} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo st-count-post: confirm, then one count row per difference. */
export function CountDialog({ place, lines, onClose }: { place: Place; lines: { batch: BatchStock; counted: number }[]; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const diff = lines.filter((l) => l.counted !== l.batch.qty)
  const net = paiseOfE4(diff.reduce((a, l) => a + (l.counted - l.batch.qty) * l.batch.costE4, 0))
  const send = () => void submit.run(async () => {
    const r = await hospital.post<{ number: string; status: string }>('/stock/adjustments', { key, placeId: place.id, kind: 'count', reason: '', note: '',
      lines: lines.map((l) => ({ batchId: l.batch.id, counted: l.counted })) })
    refreshStock(qc)
    toast(t(r.status === 'pending' ? 'stock.waitsApproval' : 'stock.countPosted'), `${r.number} · ${t('stock.nDiff', { count: diff.length })}`, 'teal', ClipboardCheck)
    onClose()
  })
  return (
    <Modal title={t('stock.countTitle', { count: lines.length })} icon={ClipboardCheck} tone="teal" ok={t('stock.postCount')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{diff.length ? t('stock.countDiffs', { count: diff.length, kind: t(net < 0 ? 'stock.loss' : 'stock.gain'), value: inr(Math.abs(net)) }) : t('stock.countAllMatch')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function DecideDialog({ adjustment: a, onClose }: { adjustment: Adjustment; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/stock/adjustments/${a.id}/reject`, { reason: reason.trim() })
      refreshStock(qc)
      toast(t('stock.rejected'), a.number, 'slate', X)
      onClose()
    })
  }
  return (
    <Modal title={t('stock.rejectTitle', { number: a.number })} icon={X} tone="rose" danger ok={t('stock.reject')} submit={submit} onSubmit={send} onClose={onClose}>
      <Field label={t('stock.rejectWhy')} required maxLength={200} value={reason} onChange={(ev) => setReason(ev.target.value)} error={submit.fields.reason} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

type Recall = {
  batches: { id: string; item: string; no: string; expiry: string | null; supplier: string; received: number }[]
  places: { batchId: string; place: string; qty: number }[]
  patients: { batchId: string; patientId: string; name: string; mrn: string; qty: number; at: string; refNo: string }[]
}

/** Doc i20a rule 7: where a batch is now and which patients received it. No demo screen: built from the kit. */
export function RecallDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [no, setNo] = useState('')
  const [found, setFound] = useState<Recall | null>(null)
  const send = () => {
    if (!no.trim()) return submit.fail({ batch: t('common.required') })
    void submit.run(async () => setFound(await hospital.get<Recall>(`/stock/recall?batch=${encodeURIComponent(no.trim())}`)))
  }
  return (
    <Modal title={t('stock.recallTitle')} sub={t('stock.recallSub')} icon={SearchCheck} tone="rose" size="max-w-2xl" ok={t('stock.find')} submit={submit} onSubmit={send} onClose={onClose}>
      <Field label={t('stock.batchNo')} required mono maxLength={30} value={no} onChange={(ev) => setNo(ev.target.value.toUpperCase())} error={submit.fields.batch} />
      {found && (found.batches.length === 0
        ? <p className="mt-4 text-sm text-slate-500">{t('stock.recallNone')}</p>
        : <div className="mt-4 space-y-4">
            {found.batches.map((b) => (
              <div key={b.id} className="rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
                <p className="font-medium">{b.item} · <span className="font-mono">{b.no}</span> · {t('stock.exp')} {mmyy(b.expiry)}</p>
                <p className="text-xs text-slate-500">{b.supplier || t('stock.kind.opening')} · {t('stock.nReceived', { n: b.received })}</p>
                <ul className="mt-2 space-y-1 text-xs">
                  {found.places.filter((p) => p.batchId === b.id).map((p) => <li key={p.place}><Search className="mr-1 inline h-3 w-3" />{p.place}: <b>{p.qty}</b></li>)}
                  {found.patients.filter((p) => p.batchId === b.id).map((p) => <li key={`${p.patientId}${p.at}`}>{p.name ? `${p.name} (${p.mrn})` : t('stock.aPatient')} · {p.qty} · {fmtDateTime(p.at)} · {p.refNo}</li>)}
                </ul>
                {!found.places.some((p) => p.batchId === b.id) && !found.patients.some((p) => p.batchId === b.id) && <p className="mt-1 text-xs text-slate-500">{t('stock.recallGone')}</p>}
              </div>
            ))}
          </div>)}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}


