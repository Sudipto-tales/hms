import { useQueryClient } from '@tanstack/react-query'
import { CircleX, Eye, IndianRupee, Pencil, Plus, Truck, Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr, rupeesOf, toPaise, today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Tile } from '../../../ui/display.tsx'
import { Field, Select, Switch, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { PAY_MODES, refreshStock, useSupplier, useSuppliers, type PayMode, type Supplier } from './stock.ts'

/** Suppliers and what the hospital owes them. No demo screen (demo uses a plain supplier list): built from the kit. */
export default function SuppliersPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.stock'), '/stock'], [t('hshell.suppliers')]]
  if (!can(me, 'stock:view')) return <Page title={t('hshell.suppliers')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.suppliers')} sub={t('sup.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Dialog = { kind: 'edit'; supplier: Supplier | null } | { kind: 'open'; id: string } | { kind: 'pay'; supplier: Supplier }

function Loaded() {
  const { t } = useTranslation()
  const q = useSuppliers()
  const [dialog, setDialog] = useState<Dialog | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { suppliers, canEdit, canPay } = q.data
  const due = suppliers.reduce((a, s) => a + Math.max(0, s.duePaise), 0)
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Truck} tone="sky" label={t('sup.tiles.active')} value={suppliers.filter((s) => s.active).length} />
        <Tile icon={Wallet} tone={due ? 'amber' : 'slate'} label={t('sup.tiles.due')} value={inr(due)} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <span className="flex-1" />
          {canEdit && <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'edit', supplier: null })}>{t('sup.add')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[820px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('sup.col.name'), t('sup.col.gstin'), t('sup.col.billed'), t('sup.col.due'), t('sup.col.status')].map((h, i) => <th key={h} className={`${i ? 'px-3' : 'px-5'} py-3 font-semibold ${i === 2 || i === 3 ? 'text-right' : ''}`}>{h}</th>)}
                <th className="px-5 py-3"><span className="sr-only">{t('sup.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {suppliers.map((s) => (
                <tr key={s.id} className={`hover:bg-slate-50 dark:hover:bg-slate-800/40 ${s.active ? '' : 'opacity-60'}`}>
                  <td className="px-5 py-3"><span className="font-medium text-slate-900 dark:text-white">{s.name}</span><span className="block text-xs text-slate-500">{[s.phone, s.drugLicence].filter(Boolean).join(' · ')}</span></td>
                  <td className="px-3 py-3 font-mono text-xs">{s.gstin || '—'}</td>
                  <td className="px-3 py-3 text-right tabular-nums">{inr(s.billedPaise)}</td>
                  <td className={`px-3 py-3 text-right font-semibold tabular-nums ${s.duePaise > 0 ? 'text-amber-600' : ''}`}>{inr(s.duePaise)}</td>
                  <td className="px-3 py-3"><Badge tone={s.active ? 'emerald' : 'slate'}>{t(s.active ? 'sup.active' : 'sup.inactive')}</Badge></td>
                  <td className="px-3 py-3 pr-5"><div className="flex justify-end gap-1">
                    <IconButton icon={Eye} label={t('sup.open', { name: s.name })} onClick={() => setDialog({ kind: 'open', id: s.id })} />
                    {canEdit && <IconButton icon={Pencil} label={t('sup.edit', { name: s.name })} onClick={() => setDialog({ kind: 'edit', supplier: s })} />}
                    {canPay && s.duePaise > 0 && <Button kind="soft" size="h-8 px-3" icon={IndianRupee} onClick={() => setDialog({ kind: 'pay', supplier: s })}>{t('sup.pay')}</Button>}
                  </div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {suppliers.length === 0 && <Empty icon={Truck} tone="sky" title={t('sup.none')} text={t(canEdit ? 'sup.noneText' : 'sup.noneView')} />}
      </div>
      {dialog?.kind === 'edit' && <SupplierDialog supplier={dialog.supplier} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'open' && <SupplierDetail id={dialog.id} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'pay' && <PayDialog supplier={dialog.supplier} onClose={() => setDialog(null)} />}
    </div>
  )
}

function SupplierDialog({ supplier: s, onClose }: { supplier: Supplier | null; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [f, setF] = useState({ name: s?.name ?? '', gstin: s?.gstin ?? '', drugLicence: s?.drugLicence ?? '', phone: s?.phone.replace(/^\+91/, '') ?? '', email: s?.email ?? '', address: s?.address ?? '', active: s?.active ?? true })
  const set = (k: keyof typeof f) => (ev: { target: { value: string } }) => setF((o) => ({ ...o, [k]: ev.target.value }))
  const e = submit.fields
  const send = () => {
    const bad: Record<string, string> = {}
    if (!f.name.trim()) bad.name = t('common.required')
    if (f.gstin.trim() && !/^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$/.test(f.gstin.trim().toUpperCase())) bad.gstin = t('sup.err.gstin')
    if (f.phone.trim() && !/^[6-9][0-9]{9}$/.test(f.phone.replace(/[\s-]/g, '').replace(/^(\+91|0)/, ''))) bad.phone = t('sup.err.phone')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const body = { name: f.name.trim(), gstin: f.gstin.trim().toUpperCase(), drugLicence: f.drugLicence.trim(), phone: f.phone.trim(), email: f.email.trim(), address: f.address.trim() }
      if (s) await hospital.put(`/suppliers/${s.id}`, { ...body, active: f.active, version: s.version })
      else await hospital.post('/suppliers', { ...body, key })
      refreshStock(qc)
      toast(t('sup.saved'), body.name, 'sky', Truck)
      onClose()
    })
  }
  return (
    <Modal title={t(s ? 'sup.editTitle' : 'sup.addTitle')} icon={Truck} tone="sky" size="max-w-2xl" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('sup.f.name')} required full maxLength={100} value={f.name} onChange={set('name')} error={e.name} />
        <Field label={t('sup.f.gstin')} mono maxLength={15} value={f.gstin} onChange={set('gstin')} error={e.gstin} />
        <Field label={t('sup.f.licence')} maxLength={60} value={f.drugLicence} onChange={set('drugLicence')} error={e.drugLicence} />
        <Field label={t('sup.f.phone')} inputMode="tel" maxLength={20} value={f.phone} onChange={set('phone')} error={e.phone} />
        <Field label={t('sup.f.email')} type="email" maxLength={254} value={f.email} onChange={set('email')} error={e.email} />
        <div className="sm:col-span-2"><TextArea label={t('sup.f.address')} maxLength={300} value={f.address} onChange={set('address')} error={e.address} /></div>
        {s && <label className="flex items-center gap-3 sm:col-span-2"><Switch on={f.active} onChange={(v) => setF((o) => ({ ...o, active: v }))} label={t('sup.f.active')} /><span className="text-sm">{t('sup.f.active')}</span></label>}
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function SupplierDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useSupplier(id)
  const d = q.data
  return (
    <Modal title={d?.supplier.name ?? t('common.loading')} sub={d && [d.supplier.gstin, d.supplier.phone].filter(Boolean).join(' · ')} icon={Truck} tone="sky" size="max-w-3xl" foot={false} onClose={onClose}>
      {!d ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : <div className="space-y-5 text-sm">
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {([['sup.col.billed', d.supplier.billedPaise], ['sup.returned', d.supplier.returnedPaise], ['sup.paid', d.supplier.paidPaise], ['sup.col.due', d.supplier.duePaise]] as const).map(([k, v]) => (
            <div key={k} className="rounded-xl bg-slate-50 p-3 dark:bg-slate-800/60"><p className="text-xs text-slate-500">{t(k)}</p><p className="font-bold tabular-nums">{inr(v)}</p></div>
          ))}
        </div>
        <section><h4 className="mb-2 font-semibold">{t('sup.invoices')}</h4>
          {d.grns.length ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{d.grns.map((g) => <li key={g.id} className="flex justify-between py-2"><span><span className="font-mono text-xs">{g.number}</span> · {g.invoiceNo} · {g.invoiceDate && fmtDate(g.invoiceDate)}</span><span className="tabular-nums">{inr(g.totalPaise)}</span></li>)}</ul> : <p className="text-slate-500">{t('sup.noInvoices')}</p>}</section>
        <section><h4 className="mb-2 font-semibold">{t('sup.debitNotes')}</h4>
          {d.returns.length ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{d.returns.map((r) => <li key={r.id} className="flex justify-between py-2"><span><span className="font-mono text-xs">{r.number}</span> · {r.item} {r.batchNo} × {r.qty}</span><span className="tabular-nums text-rose-600">−{inr(r.valuePaise)}</span></li>)}</ul> : <p className="text-slate-500">{t('sup.noReturns')}</p>}</section>
        <section><h4 className="mb-2 font-semibold">{t('sup.payments')}</h4>
          {d.payments.length ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{d.payments.map((p) => <li key={p.id} className="flex justify-between py-2"><span><span className="font-mono text-xs">{p.number}</span> · {fmtDate(p.paidOn)} · {t(`sup.mode.${p.mode}`)} {p.reference} · {p.by}</span><span className="tabular-nums text-emerald-600">−{inr(p.amountPaise)}</span></li>)}</ul> : <p className="text-slate-500">{t('sup.noPayments')}</p>}</section>
      </div>}
    </Modal>
  )
}

function PayDialog({ supplier: s, onClose }: { supplier: Supplier; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [amount, setAmount] = useState(rupeesOf(s.duePaise))
  const [mode, setMode] = useState<PayMode>('bank')
  const [ref, setRef] = useState('')
  const [date, setDate] = useState(today())
  const [note, setNote] = useState('')
  const e = submit.fields
  const send = () => {
    const p = toPaise(amount), bad: Record<string, string> = {}
    if (Number.isNaN(p) || p <= 0) bad.amountPaise = t('sup.err.amount')
    else if (p > s.duePaise) bad.amountPaise = t('sup.err.overDue', { due: inr(s.duePaise) })
    if (mode !== 'cash' && !ref.trim()) bad.reference = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>(`/suppliers/${s.id}/payments`, { key, amountPaise: p, mode, reference: ref.trim(), paidOn: date, note: note.trim() })
      refreshStock(qc)
      toast(t('sup.paidToast'), `${r.number} · ${inr(p)} → ${s.name}`, 'emerald', IndianRupee)
      onClose()
    })
  }
  return (
    <Modal title={t('sup.payTitle')} sub={`${s.name} · ${t('sup.col.due')} ${inr(s.duePaise)}`} icon={IndianRupee} tone="emerald" ok={t('sup.record')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('sup.amount')} required inputMode="decimal" value={amount} onChange={(ev) => setAmount(ev.target.value)} error={e.amountPaise} />
        <Select label={t('sup.modeLabel')} value={mode} onChange={(ev) => setMode(ev.target.value as PayMode)} error={e.mode} options={PAY_MODES.map((m): [string, string] => [m, t(`sup.mode.${m}`)])} />
        <Field label={t('sup.reference')} required={mode !== 'cash'} mono maxLength={60} value={ref} onChange={(ev) => setRef(ev.target.value)} error={e.reference} />
        <Field label={t('sup.paidOn')} required type="date" max={today()} value={date} onChange={(ev) => setDate(ev.target.value)} error={e.paidOn} />
        <div className="sm:col-span-2"><Field label={t('stock.note')} maxLength={300} value={note} onChange={(ev) => setNote(ev.target.value)} error={e.note} /></div>
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
