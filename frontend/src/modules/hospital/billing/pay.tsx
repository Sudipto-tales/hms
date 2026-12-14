import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, FileBarChart, IndianRupee, Info, Lock, Printer, QrCode, ShieldAlert, Undo2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate, fmtDateTime as fmtTime } from '../../../lib/date.ts'
import { amountInWords, inr, rupeesOf, toPaise } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Details, Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useGateways } from './online.ts'
import { METHODS, useDay, type Bill, type Method, type Payment } from './billing.ts'

const refresh = (qc: ReturnType<typeof useQueryClient>) => qc.invalidateQueries({ queryKey: ['bills'] })

function MethodPick({ value, onChange }: { value: Method; onChange: (m: Method) => void }) {
  const { t } = useTranslation()
  return (
    <div className="mb-4 grid grid-cols-4 gap-2" role="radiogroup" aria-label={t('cpay.method')}>
      {METHODS.map((m) => (
        <label key={m} className="cursor-pointer"><input type="radio" name="mode" value={m} checked={value === m} onChange={() => onChange(m)} className="peer sr-only" />
          <span className="block rounded-xl border border-slate-200 py-2.5 text-center text-sm font-medium peer-checked:border-teal-600 peer-checked:bg-teal-50 peer-checked:text-teal-700 peer-focus-visible:ring-2 peer-focus-visible:ring-teal-500 dark:border-slate-700 dark:peer-checked:bg-teal-500/10 dark:peer-checked:text-teal-300">{t(`cpay.methods.${m}`)}</span></label>
      ))}
    </div>
  )
}

/** demo pages-ops inv-pay: cash shows the change to give back. */
export function CollectDialog({ b, onClose, onQr }: { b: Bill; onClose: () => void; onQr?: () => void }) {
  const { t } = useTranslation()
  const gws = useGateways()
  const online = !!onQr && !!gws.data?.gateways.some((g) => g.enabled)
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [method, setMethod] = useState<Method>('upi')
  const [amount, setAmount] = useState(rupeesOf(b.duePaise))
  const [given, setGiven] = useState('')
  const [ref, setRef] = useState('')
  const paise = toPaise(amount), tendered = toPaise(given)
  const send = () => {
    if (Number.isNaN(paise) || paise < 1) return submit.fail({ amountPaise: t('cpay.err.amount') })
    if (paise > b.duePaise) return submit.fail({ amountPaise: t('cpay.err.more', { due: inr(b.duePaise) }) })
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>(`/bills/${b.id}/payments`, { key, method, amountPaise: paise, reference: ref.trim(), reason: '' })
      await refresh(qc)
      toast(t('cpay.recorded'), `${inr(paise)} · ${t(`cpay.methods.${method}`)} · ${r.number}`, 'emerald', CircleCheck)
      onClose()
    })
  }
  return (
    <Modal title={t('cpay.collect')} sub={`${b.number} · ${b.header.patient.name} · ${t('cpay.dueSub', { amount: inr(b.duePaise) })}`} icon={IndianRupee} tone="emerald" ok={t('cpay.record')} submit={submit} onSubmit={send} onClose={onClose}>
      <MethodPick value={method} onChange={setMethod} />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('cpay.amount')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.amountPaise} />
        {method === 'cash'
          ? <Field label={t('cpay.given')} inputMode="decimal" value={given} onChange={(e) => setGiven(e.target.value)} hint={!Number.isNaN(tendered) && !Number.isNaN(paise) && tendered >= paise ? t('cpay.change', { amount: inr(tendered - paise) }) : undefined} />
          : <Field label={t('cpay.reference')} mono maxLength={60} placeholder={t('cpay.referencePh')} value={ref} onChange={(e) => setRef(e.target.value)} error={submit.fields.reference} />}
      </div>
      {method === 'upi' && (online
        ? <div className="mt-4 rounded-xl bg-slate-50 p-4 text-center dark:bg-slate-800/50"><Button icon={QrCode} onClick={onQr}>{t('cpay.showQr')}</Button></div>
        : <div className="mt-4"><Note tone="sky" icon={Info}>{t('cpay.qrLater')}</Note></div>)}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-ops inv-refund. */
export function RefundDialog({ b, onClose }: { b: Bill; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const net = b.paidPaise - b.refundedPaise
  const [method, setMethod] = useState<Method>(b.payments.find((p) => p.kind === 'payment')?.method ?? 'cash')
  const [amount, setAmount] = useState(rupeesOf(net))
  const [why, setWhy] = useState('')
  const paise = toPaise(amount)
  const send = () => {
    const bad: Record<string, string> = {}
    if (Number.isNaN(paise) || paise < 1) bad.amountPaise = t('cpay.err.amount')
    else if (paise > net) bad.amountPaise = t('cpay.err.more', { due: inr(net) })
    if (!why.trim()) bad.reason = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.post(`/bills/${b.id}/refunds`, { key, method, amountPaise: paise, reference: '', reason: why.trim() })
      await refresh(qc)
      toast(t('cpay.refunded'), `${inr(paise)} · ${t(`cpay.methods.${method}`)}`, 'rose', Undo2)
      onClose()
    })
  }
  return (
    <Modal title={t('cpay.refund')} sub={`${b.number} · ${t('cpay.paidSub', { amount: inr(net) })}`} icon={Undo2} tone="rose" danger ok={t('cpay.refundOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <Note tone="amber" icon={ShieldAlert}>{t('cpay.refundNote')}</Note>
      <div className="mt-4"><MethodPick value={method} onChange={setMethod} /></div>
      <div className="grid gap-4">
        <Field label={t('cpay.amount')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.amountPaise} />
        <Field label={t('cpay.reason')} required maxLength={200} placeholder={t('cpay.reasonPh')} value={why} onChange={(e) => setWhy(e.target.value)} error={submit.fields.reason} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** A wrong bill: cancelled by a credit note; its charges come back for a correct bill. */
export function CreditDialog({ b, onClose }: { b: Bill; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [why, setWhy] = useState('')
  const send = () => {
    if (!why.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>(`/bills/${b.id}/credit`, { key, reason: why.trim() })
      await refresh(qc)
      toast(t('cpay.credited'), `${b.number} · ${r.number}`, 'slate', Undo2)
      onClose()
    })
  }
  return (
    <Modal title={t('cpay.creditTitle')} sub={`${b.number} · ${inr(b.totalPaise)}`} icon={Undo2} tone="rose" danger ok={t('cpay.creditOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('cpay.creditText')}</p>
      <div className="mt-4"><Field label={t('cpay.reason')} required maxLength={200} value={why} onChange={(e) => setWhy(e.target.value)} error={submit.fields.reason} /></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** The bill's payments, refunds and credit note, under the sheet; each receipt prints on its own. */
export function Ledger({ b }: { b: Bill }) {
  const { t } = useTranslation()
  const [slip, setSlip] = useState<Payment | null>(null)
  if (!b.payments.length && !b.creditNumber) return null
  return (
    <div className="rounded-xl border border-slate-200 p-4 text-sm dark:border-slate-700">
      <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('cpay.history')}</p>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {b.payments.map((p) => (
          <li key={p.id} className="flex flex-wrap items-center gap-2 py-1.5"><span className="font-mono text-xs">{p.number}</span><span className="text-xs text-slate-500">{fmtTime(p.at)} · {t(`cpay.methods.${p.method}`)}{p.reference ? ` · ${p.reference}` : ''} · {p.by}{p.reason ? ` · ${p.reason}` : ''}</span>
            <span className="flex-1" /><span className={`font-semibold tabular-nums ${p.kind === 'refund' ? 'text-rose-600' : 'text-emerald-700'}`}>{p.kind === 'refund' ? '−' : ''}{inr(p.amountPaise)}</span>
            <IconButton icon={Printer} label={t('cpay.printSlip', { number: p.number })} onClick={() => setSlip(p)} /></li>
        ))}
        {b.creditNumber && <li className="py-1.5 text-xs text-slate-500">{t('cpay.creditedBy', { number: b.creditNumber })}</li>}
      </ul>
      {slip && <SlipDialog b={b} p={slip} onClose={() => setSlip(null)} />}
    </div>
  )
}

/** A receipt or refund slip (A5). No demo screen: built from the kit, in the bill's header style. */
function SlipDialog({ b, p, onClose }: { b: Bill; p: Payment; onClose: () => void }) {
  const { t } = useTranslation()
  const sheet = useRef<HTMLDivElement>(null)
  const h = b.header.hospital
  const title = t(p.kind === 'refund' ? 'cpay.slipRefund' : 'cpay.slipReceipt')
  return (
    <Modal title={title} sub={p.number} icon={Printer} onClose={onClose} size="max-w-md"
      foot={<div className="flex justify-end"><Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A5')}>{t('rx.print')}</Button></div>}>
      <div ref={sheet} className="bg-white p-5 text-sm text-slate-800">
        <div className="border-b border-slate-200 pb-3 text-center"><p className="text-base font-bold">{h.name}</p><p className="text-xs text-slate-500">{h.address}{h.phone ? ` · ${h.phone}` : ''}</p>{h.gstin && <p className="text-xs text-slate-500">GSTIN {h.gstin}</p>}</div>
        <p className="mt-3 text-center text-xs font-semibold uppercase tracking-[.2em] text-slate-500">{title}</p>
        <dl className="mt-3 space-y-1.5 text-xs">
          {([[t('cpay.slip.number'), p.number], [t('cpay.slip.date'), fmtTime(p.at)], [t('cpay.slip.patient'), `${b.header.patient.name} · ${b.header.patient.mrn}`], [t('cpay.slip.bill'), b.number],
            [t('cpay.method'), t(`cpay.methods.${p.method}`)], ...(p.reference ? [[t('cpay.reference'), p.reference]] : []), ...(p.reason ? [[t('cpay.reason'), p.reason]] : []),
            [t('cpay.slip.by'), p.by]] as [string, string][]).map(([k, v]) => <div key={k} className="flex justify-between gap-4"><dt className="text-slate-500">{k}</dt><dd className="text-right font-medium">{v}</dd></div>)}
        </dl>
        <div className="mt-4 rounded-lg bg-slate-50 px-3 py-2 text-center"><p className="text-xl font-bold tabular-nums">{inr(p.amountPaise)}</p><p className="text-[11px] text-slate-500">{amountInWords(p.amountPaise)}</p></div>
      </div>
    </Modal>
  )
}

/** demo pages-ops bill-dayend: every figure from the ledger; closing locks the day at this branch. */
export function DayDialog({ onClose, canClose }: { onClose: () => void; canClose: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [date, setDate] = useState('')
  const q = useDay(date)
  const submit = useSubmit()
  const [counted, setCounted] = useState('')
  const [note, setNote] = useState('')
  const sheet = useRef<HTMLDivElement>(null)
  const d = q.data
  const close = () => {
    if (!d) return
    const c = counted.trim() ? toPaise(counted) : null
    if (c !== null && Number.isNaN(c)) return submit.fail({ cashCountedPaise: t('cpay.err.amount') })
    void submit.run(async () => {
      await hospital.post('/billing/day/close', { date: d.date, cashCountedPaise: c, note: note.trim() })
      await refresh(qc)
      toast(t('cpay.dayClosed'), fmtDate(d.date), 'teal', Lock)
    })
  }
  const foot = d ? (
    <div className="flex flex-wrap justify-end gap-2">
      <Button icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('rx.print')}</Button>
      {canClose && !d.closed && <Button kind="primary" icon={Lock} disabled={submit.busy} onClick={close}>{t('cpay.closeDay')}</Button>}
    </div>
  ) : undefined
  return (
    <Modal title={t('cpay.dayModal')} sub={d ? fmtDate(d.date) : undefined} icon={FileBarChart} tone="teal" onClose={onClose} foot={foot} size="max-w-xl">
      <div className="mb-4 max-w-[200px]"><Field label={t('cpay.date')} type="date" value={date || d?.date || ''} onChange={(e) => setDate(e.target.value)} /></div>
      {!d ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : (
        <div ref={sheet} className="space-y-4">
          <Details items={[[t('cpay.r.bills'), String(d.bills)], [t('cpay.r.billed'), inr(d.billedPaise)], ...METHODS.map((m): [string, string] => [t(`cpay.methods.${m}`), d.outPaise[m] ? `${inr(d.inPaise[m])} − ${inr(d.outPaise[m])}` : inr(d.inPaise[m])]),
            [t('cpay.r.net'), inr(d.netPaise)], [t('cpay.r.cash'), inr(d.cashPaise)], [t('cpay.r.due'), inr(d.duePaise)], [t('cpay.r.credited'), inr(d.creditedPaise)],
            [t('cpay.r.unbilled'), t('cpay.r.unbilledText', { amount: inr(d.unbilled.paise), count: d.unbilled.patients })]]} />
          {d.closed ? <Note tone="emerald" icon={Lock}>{t('cpay.closedBy', { who: d.closed.by, at: fmtTime(d.closed.at) })}{d.closed.cashCountedPaise != null ? ` · ${t('cpay.counted', { amount: inr(d.closed.cashCountedPaise) })}` : ''}{d.closed.note ? ` · ${d.closed.note}` : ''}</Note> : canClose && (
            <>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t('cpay.cashCounted')} inputMode="decimal" value={counted} onChange={(e) => setCounted(e.target.value)} error={submit.fields.cashCountedPaise}
                  hint={counted.trim() && !Number.isNaN(toPaise(counted)) && toPaise(counted) !== d.cashPaise ? t('cpay.diff', { amount: inr(toPaise(counted) - d.cashPaise) }) : undefined} />
                <Field label={t('cpay.closeNote')} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} />
              </div>
              <Note tone="sky" icon={Info}>{t('cpay.closeInfo')}</Note>
            </>
          )}
          {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
        </div>
      )}
    </Modal>
  )
}
