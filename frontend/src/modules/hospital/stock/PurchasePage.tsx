import { useQueryClient } from '@tanstack/react-query'
import { Ban, CircleCheck, CircleX, ClipboardList, PackagePlus, Pencil, Plus, Send, ShoppingCart, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { inr, rupeesOf, toPaise } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { GST } from '../items/items.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { ReceiveDialog } from './dialogs.tsx'
import { PO_TONE, levelOf, refreshStock, suggest, taxOf, unitsOf, usePO, usePOs, usePlaces, useStock, useSuppliers, type ItemStock, type PO, type Place } from './stock.ts'

/** Purchase orders: draft → approval above the limit → receive. No demo screen (demo tabReorder points here): built from the kit. */
export default function PurchasePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.stock'), '/stock'], [t('hshell.purchase')]]
  if (!can(me, 'stock:view')) return <Page title={t('hshell.purchase')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.purchase')} sub={t('po.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Dialog = { kind: 'new'; draftFor?: string } | { kind: 'edit'; po: PO } | { kind: 'open'; id: string } | { kind: 'receive'; po: PO } | { kind: 'cancel'; po: PO }

function Loaded() {
  const { t } = useTranslation()
  const q = usePOs()
  const places = usePlaces()
  const sup = useSuppliers()
  const [params, setParams] = useSearchParams()
  const draft = params.get('draft')
  const [dialog, setDialog] = useState<Dialog | null>(draft ? { kind: 'new', draftFor: draft } : null)
  const [status, setStatus] = useState('')
  if (!q.data || !places.data || !sup.data) return <div className={CARD}>{q.isError || places.isError || sup.isError ? <Failed onRetry={() => { void q.refetch(); void places.refetch(); void sup.refetch() }} /> : <Loading />}</div>
  const placeName = (id: string) => places.data.places.find((p) => p.id === id)?.name ?? ''
  const supName = (id: string) => sup.data.suppliers.find((s) => s.id === id)?.name ?? ''
  const list = q.data.orders.filter((o) => !status || o.status === status)
  const close = () => { setDialog(null); if (draft) setParams({}, { replace: true }) }
  return (
    <div className="fade-in space-y-5">
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <select className="adm-select" value={status} onChange={(e) => setStatus(e.target.value)} aria-label={t('po.status')}>
            <option value="">{t('po.all')}</option>
            {(Object.keys(PO_TONE) as (keyof typeof PO_TONE)[]).map((s) => <option key={s} value={s}>{t(`po.st.${s}`)}</option>)}
          </select>
          <span className="flex-1" />
          {q.data.canCreate && <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'new' })}>{t('po.new')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[860px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('po.col.order'), t('po.col.supplier'), t('po.col.place'), t('po.col.total'), t('po.col.status')].map((h, i) => <th key={h} className={`${i ? 'px-3' : 'px-5'} py-3 font-semibold ${i === 3 ? 'text-right' : ''}`}>{h}</th>)}
                <th className="px-5 py-3"><span className="sr-only">{t('po.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((o) => (
                <tr key={o.id} className={`hover:bg-slate-50 dark:hover:bg-slate-800/40 ${o.status === 'cancelled' ? 'opacity-60' : ''}`}>
                  <td className="px-5 py-3"><span className="font-mono text-xs font-semibold">{o.number}</span><span className="block text-xs text-slate-500">{o.createdBy} · {fmtDate(o.createdAt)}</span></td>
                  <td className="px-3 py-3">{supName(o.supplierId)}</td>
                  <td className="px-3 py-3">{placeName(o.placeId)}</td>
                  <td className="px-3 py-3 text-right tabular-nums">{inr(o.totalPaise)}</td>
                  <td className="px-3 py-3"><Badge tone={PO_TONE[o.status]}>{t(`po.st.${o.status}`)}</Badge></td>
                  <td className="px-3 py-3 pr-5"><div className="flex justify-end"><Button size="h-8 px-3" icon={ClipboardList} onClick={() => setDialog({ kind: 'open', id: o.id })}>{t('po.open')}</Button></div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (q.data.orders.length === 0
          ? <Empty icon={ShoppingCart} tone="sky" title={t('po.none')} text={t('po.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('po.noMatch')}</div>)}
      </div>
      {(dialog?.kind === 'new' || dialog?.kind === 'edit') && <PODialog po={dialog.kind === 'edit' ? dialog.po : undefined} draftFor={dialog.kind === 'new' ? dialog.draftFor : undefined}
        places={places.data.places.filter((p) => p.active && p.can.includes('purchase:create'))} onClose={close} />}
      {dialog?.kind === 'open' && <PODetail id={dialog.id} canApprove={q.data.canApprove} supplier={supName} place={placeName} onAction={setDialog} onClose={close} />}
      {dialog?.kind === 'receive' && <ReceivePO po={dialog.po} place={places.data.places.find((p) => p.id === dialog.po.placeId)} onClose={close} />}
      {dialog?.kind === 'cancel' && <CancelPO po={dialog.po} onClose={close} />}
    </div>
  )
}

type Line = { itemId: string; unit: string; count: string; rate: string; gstBp: number }

function lineOf(x: ItemStock, count?: number): Line {
  const u = unitsOf(x), pack = u[1] ?? u[0]
  return { itemId: x.id, unit: pack.name, count: String(count ?? 1), rate: '', gstBp: x.gstBp }
}

/** The low items of a place, grouped under the supplier who sent most of them last. */
function draftOf(items: ItemStock[]) {
  const low = items.filter((x) => levelOf(x) !== 'ok' && suggest(x) > 0)
  const votes = new Map<string, number>()
  for (const x of low) if (x.lastSupplier) votes.set(x.lastSupplier, (votes.get(x.lastSupplier) ?? 0) + 1)
  const supplier = [...votes.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] ?? ''
  const lines = low.filter((x) => !supplier || !x.lastSupplier || x.lastSupplier === supplier)
    .map((x) => { const per = unitsOf(x)[1]?.perBase ?? 1; return lineOf(x, Math.ceil(suggest(x) / per)) })
  return { supplier, lines }
}

function PODialog({ po, draftFor, places, onClose }: { po?: PO; draftFor?: string; places: Place[]; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const sup = useSuppliers()
  const full = usePO(po?.id ?? '')
  const [key] = useState(() => crypto.randomUUID())
  const [place, setPlace] = useState(po?.placeId ?? draftFor ?? places[0]?.id ?? '')
  const stock = useStock(place)
  const [supplier, setSupplier] = useState(po?.supplierId ?? '')
  const [note, setNote] = useState(po?.note ?? '')
  const [lines, setLines] = useState<Line[] | null>(null)
  const items = stock.data?.items ?? []
  const e = submit.fields
  if (lines === null && stock.data && (!po || full.data)) {
    if (po && full.data?.lines) setLines(full.data.lines.map((l) => ({ itemId: l.itemId, unit: l.unit, count: String(l.qty / l.perBase), rate: rupeesOf(l.ratePaise), gstBp: l.gstBp })))
    else if (draftFor) { const d = draftOf(items); setLines(d.lines.length ? d.lines : items[0] ? [lineOf(items[0])] : []); if (!supplier) setSupplier(d.supplier) }
    else setLines(items[0] ? [lineOf(items[0])] : [])
  }
  const set = (i: number, part: Partial<Line>) => setLines((ls) => (ls ?? []).map((l, j) => (j === i ? { ...l, ...part } : l)))
  const total = (lines ?? []).reduce((a, l) => { const n = Number(l.count), r = toPaise(l.rate); return Number.isInteger(n) && n > 0 && !Number.isNaN(r) ? a + n * r + taxOf(n * r, l.gstBp) : a }, 0)

  const send = () => {
    const bad: Record<string, string> = {}
    if (!supplier) bad.supplierId = t('stock.err.supplier')
    if (!lines?.length) bad.lines = t('stock.err.noLines')
    lines?.forEach((l, i) => {
      const n = Number(l.count), r = toPaise(l.rate)
      if (!Number.isInteger(n) || n < 1) bad[`lines.${i}.count`] = t('stock.err.count')
      if (Number.isNaN(r)) bad[`lines.${i}.ratePaise`] = t('stock.err.rate')
      if (lines.findIndex((x) => x.itemId === l.itemId) !== i) bad[`lines.${i}.itemId`] = t('po.err.twice')
    })
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const body = { supplierId: supplier, placeId: place, note: note.trim(), lines: lines!.map((l) => ({ itemId: l.itemId, unit: l.unit, count: Number(l.count), ratePaise: toPaise(l.rate), gstBp: l.gstBp })) }
      if (po) await hospital.put(`/purchase-orders/${po.id}`, { ...body, version: full.data?.version ?? po.version })
      else await hospital.post('/purchase-orders', { ...body, key })
      refreshStock(qc)
      toast(t('po.saved'), t('po.savedText'), 'sky', ClipboardList)
      onClose()
    })
  }
  const loading = !sup.data || !stock.data || lines === null
  return (
    <Modal title={t(po ? 'po.editTitle' : 'po.newTitle', { number: po?.number })} sub={t('po.formSub')} icon={ShoppingCart} tone="sky" size="max-w-4xl" ok={t('po.saveDraft')} submit={submit} onSubmit={send} onClose={onClose}>
      {loading ? (sup.isError || stock.isError ? <Failed onRetry={() => { void sup.refetch(); void stock.refetch() }} /> : <Loading />) : <>
        <div className="grid gap-4 sm:grid-cols-2">
          <Select label={t('stock.supplier')} required value={supplier} onChange={(ev) => setSupplier(ev.target.value)} error={e.supplierId}
            options={[['', t('stock.chooseSupplier')], ...sup.data!.suppliers.filter((s) => s.active).map((s): [string, string] => [s.id, s.name])]} />
          <Select label={t('po.deliverTo')} value={place} onChange={(ev) => { setPlace(ev.target.value); setLines(null) }} error={e.placeId}
            options={places.map((p): [string, string] => [p.id, `${p.name} · ${p.branch}`])} />
          <div className="sm:col-span-2"><Field label={t('stock.note')} maxLength={300} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} /></div>
        </div>
        <div className="mb-2 mt-5 flex items-center justify-between"><p className="text-sm font-medium">{t('po.lines')}</p>
          {items.length > 0 && <Button kind="soft" size="h-8 px-3" icon={Plus} onClick={() => setLines((ls) => [...(ls ?? []), lineOf(items.find((x) => !ls?.some((l) => l.itemId === x.id)) ?? items[0])])}>{t('stock.addLine')}</Button>}</div>
        <div className="space-y-2">
          {lines!.map((l, i) => {
            const x = items.find((y) => y.id === l.itemId)
            const err = ['itemId', 'count', 'ratePaise', 'gstBp'].map((k) => e[`lines.${i}.${k}`]).find(Boolean)
            return (
              <div key={i} className="rounded-xl border border-slate-200 p-2 dark:border-slate-700">
                <div className="grid grid-cols-12 items-center gap-2">
                  <select className="field col-span-12 !h-9 sm:col-span-4" value={l.itemId} aria-label={t('stock.col.item')} onChange={(ev) => { const y = items.find((z) => z.id === ev.target.value); if (y) set(i, lineOf(y, Number(l.count) || 1)) }}>
                    {items.map((y) => <option key={y.id} value={y.id}>{y.name}</option>)}
                  </select>
                  <input type="number" min={1} className="field col-span-3 !h-9 tabular-nums sm:col-span-2" value={l.count} onChange={(ev) => set(i, { count: ev.target.value })} aria-label={t('po.count', { n: i + 1 })} />
                  {x && <select className="field col-span-4 !h-9 sm:col-span-2" value={l.unit} onChange={(ev) => set(i, { unit: ev.target.value })} aria-label={t('stock.unitOf', { n: i + 1 })}>
                    {unitsOf(x).map((u) => <option key={u.name} value={u.name}>{u.name}</option>)}
                  </select>}
                  <input inputMode="decimal" className="field col-span-3 !h-9 tabular-nums sm:col-span-2" value={l.rate} placeholder="₹" onChange={(ev) => set(i, { rate: ev.target.value })} aria-label={t('stock.costPer', { unit: l.unit })} />
                  <select className="field col-span-1 !h-9 sm:col-span-1" value={l.gstBp} onChange={(ev) => set(i, { gstBp: Number(ev.target.value) })} aria-label={t('stock.gstOf', { n: i + 1 })}>
                    {GST.map((g) => <option key={g} value={g}>{g / 100}%</option>)}
                  </select>
                  <IconButton icon={Trash2} label={t('stock.removeLine', { n: i + 1 })} onClick={() => setLines((ls) => (ls ?? []).filter((_, j) => j !== i))} />
                </div>
                {err && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{err}</p>}
              </div>
            )
          })}
        </div>
        <div className="mt-4 flex items-center justify-between rounded-xl bg-slate-50 p-4 text-sm dark:bg-slate-800/60"><span className="font-semibold">{t('po.estimate')}</span><span className="text-xl font-bold tabular-nums">{inr(total)}</span></div>
      </>}
      {(submit.error || e.lines) && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error || e.lines}</Note></div>}
    </Modal>
  )
}

function PODetail({ id, canApprove, supplier, place, onAction, onClose }: { id: string; canApprove: boolean; supplier: (id: string) => string; place: (id: string) => string; onAction: (d: Dialog) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const me = useMe()
  const q = usePO(id)
  const running = useRef(false)
  const act = async (path: 'submit' | 'approve') => {
    if (running.current) return
    running.current = true
    try {
      const r = await hospital.post<{ status?: string } | undefined>(`/purchase-orders/${id}/${path}`, {})
      toast(t(path === 'approve' || r?.status === 'approved' ? 'po.approved' : 'po.sentForApproval'), q.data?.number ?? '', 'sky', CircleCheck)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      refreshStock(qc)
    }
  }
  const o = q.data
  const buy = can(me, 'purchase:create')
  const foot = o && (
    <div className="flex flex-wrap justify-end gap-2">
      {buy && !['received', 'cancelled'].includes(o.status) && <Button icon={Ban} onClick={() => onAction({ kind: 'cancel', po: o })}>{t('po.cancel')}</Button>}
      {buy && o.status === 'draft' && <Button icon={Pencil} onClick={() => onAction({ kind: 'edit', po: o })}>{t('po.edit')}</Button>}
      {buy && o.status === 'draft' && <Button kind="primary" icon={Send} onClick={() => void act('submit')}>{t('po.submit')}</Button>}
      {canApprove && o.status === 'pending' && !o.mine && <Button kind="primary" icon={CircleCheck} onClick={() => void act('approve')}>{t('po.approve')}</Button>}
      {(o.status === 'approved' || o.status === 'partial') && can(me, 'stock:receive') && <Button kind="primary" icon={PackagePlus} onClick={() => onAction({ kind: 'receive', po: o })}>{t('po.receive')}</Button>}
    </div>
  )
  return (
    <Modal title={o ? `${o.number} · ${supplier(o.supplierId)}` : t('common.loading')} sub={o && `${t('po.deliverTo')}: ${place(o.placeId)}`} icon={ShoppingCart} tone="sky" size="max-w-3xl" foot={foot} onClose={onClose}>
      {!o ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : <>
        <div className="mb-3 flex flex-wrap items-center gap-2 text-sm"><Badge tone={PO_TONE[o.status]}>{t(`po.st.${o.status}`)}</Badge>
          <span className="text-slate-500">{o.createdBy} · {fmtDate(o.createdAt)}{o.approvedBy && <> · {t('po.approvedBy', { name: o.approvedBy })}</>}</span></div>
        {o.status === 'pending' && o.mine && <div className="mb-3"><Note tone="amber" icon={CircleCheck}>{t('po.waitsOther')}</Note></div>}
        {o.cancelReason && <div className="mb-3"><Note tone="rose" icon={Ban}>{o.cancelReason}</Note></div>}
        <table className="w-full text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500"><tr className="border-b border-slate-100 dark:border-slate-800">
            <th className="py-2 font-semibold">{t('stock.col.item')}</th><th className="py-2 text-right font-semibold">{t('po.ordered')}</th><th className="py-2 text-right font-semibold">{t('po.receivedCol')}</th><th className="py-2 text-right font-semibold">{t('po.rate')}</th>
          </tr></thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {o.lines?.map((l) => (
              <tr key={l.id}><td className="py-2"><span className="font-medium">{l.item}</span><span className="block text-xs text-slate-500">{l.code}</span></td>
                <td className="py-2 text-right tabular-nums">{l.qty / l.perBase} {l.unit}</td><td className="py-2 text-right tabular-nums">{l.received / l.perBase}</td>
                <td className="py-2 text-right tabular-nums">{inr(l.ratePaise)} + {l.gstBp / 100}%</td></tr>
            ))}
          </tbody>
        </table>
        {o.note && <p className="mt-3 text-sm text-slate-600 dark:text-slate-300">{o.note}</p>}
        <p className="mt-3 text-right text-sm font-semibold">{t('po.estimate')}: {inr(o.totalPaise)}</p>
      </>}
    </Modal>
  )
}

function ReceivePO({ po, place, onClose }: { po: PO; place?: Place; onClose: () => void }) {
  const stock = useStock(po.placeId)
  const full = usePO(po.id)
  if (!place) return null
  if (!stock.data || !full.data) return <Modal title={po.number} onClose={onClose}>{stock.isError || full.isError ? <Failed onRetry={() => { void stock.refetch(); void full.refetch() }} /> : <Loading />}</Modal>
  return <ReceiveDialog place={place} items={stock.data.items} po={full.data} onClose={onClose} />
}

function CancelPO({ po, onClose }: { po: PO; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/purchase-orders/${po.id}/cancel`, { reason: reason.trim() })
      refreshStock(qc)
      toast(t('po.cancelled'), po.number, 'slate', Ban)
      onClose()
    })
  }
  return (
    <Modal title={t('po.cancelTitle', { number: po.number })} icon={Ban} tone="rose" danger ok={t('po.cancel')} submit={submit} onSubmit={send} onClose={onClose}>
      <Field label={t('po.cancelWhy')} required maxLength={200} value={reason} onChange={(ev) => setReason(ev.target.value)} error={submit.fields.reason} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
