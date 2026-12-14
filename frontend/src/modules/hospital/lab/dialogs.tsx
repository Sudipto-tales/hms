import { useQueryClient } from '@tanstack/react-query'
import { Barcode, CircleX, FlaskRound, Printer, Search, TestTube, XCircle } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { hospital } from '../api.ts'
import { useMe } from '../session.ts'
import { MAX_TESTS, code128, refreshLab, useLabDoctors, useOrderable, type Item, type Label } from './lab.ts'

/** demo pages-care enc-lab: tick tests, choose the priority. From the lab desk it also asks for the patient and who asked. */
export function OrderDialog({ patient, encounterId, onClose }: { patient?: Picked; encounterId?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const me = useMe()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Picked | null>(patient ?? null)
  const [picked, setPicked] = useState<string[]>([])
  const [priority, setPriority] = useState<'routine' | 'urgent'>('routine')
  const [doctor, setDoctor] = useState('')
  const [outside, setOutside] = useState('')
  const [note, setNote] = useState('')
  const [q, setQ] = useState('')
  const tests = useOrderable()
  const docs = useLabDoctors(!encounterId)
  const f = submit.fields
  const billing = 'billing' in me.modules

  const list = tests.data?.tests ?? []
  const shown = list.filter((x) => !q.trim() || `${x.name} ${x.code} ${x.section}`.toLowerCase().includes(q.trim().toLowerCase()))
  const total = list.filter((x) => picked.includes(x.id)).reduce((s, x) => s + x.pricePaise, 0)
  const flip = (id: string) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : p.length >= MAX_TESTS ? p : [...p, id]))

  const send = () => {
    const bad: Record<string, string> = {}
    if (!who) bad.patientId = t('rx.err.patient')
    if (!picked.length) bad.tests = t('lab.err.pickTest')
    if (doctor === '__other' && !outside.trim()) bad.outsideDoctor = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>('/lab/orders', { key, patientId: who!.id, encounterId: encounterId ?? '', priority, note: note.trim(), tests: picked,
        doctorId: encounterId || doctor === '__other' ? '' : doctor, outsideDoctor: !encounterId && doctor === '__other' ? outside.trim() : '' })
      refreshLab(qc)
      toast(t('lab.ordered', { count: picked.length }), t(billing ? 'lab.orderedBill' : 'lab.orderedText', { number: r.number }), 'sky', FlaskRound)
      onClose()
    }, (e) => {
      // A test that went off meanwhile: the list reloads so the biller sees why.
      if (Object.keys(e.fields ?? {}).some((k) => k.startsWith('tests.'))) {
        void tests.refetch()
        submit.fail({ tests: Object.values(e.fields)[0] })
        return true
      }
    })
  }

  return (
    <Modal title={t('lab.orderTitle')} sub={patient?.name} icon={FlaskRound} tone="sky" size="max-w-2xl" ok={t('lab.placeOrder')} submit={submit} onSubmit={send} onClose={onClose}>
      {!patient && <div className="mb-4 grid gap-4 sm:grid-cols-2">
        <PatientPick value={who} onChange={setWho} error={f.patientId} />
        <Select label={t('lab.askedBy')} value={doctor} onChange={(e) => setDoctor(e.target.value)} error={f.doctorId}
          options={[['', t('lab.selfRequest')], ...(docs.data?.doctors ?? []).map((d): [string, string] => [d.id, d.name]), ['__other', t('rx.outsideDoctor')]]} />
        {doctor === '__other' && <div className="sm:col-span-2"><Field label={t('rx.outsideName')} required maxLength={80} placeholder={t('rx.outsidePh')} value={outside} onChange={(e) => setOutside(e.target.value)} error={f.outsideDoctor} /></div>}
      </div>}
      {!tests.data ? (tests.isError ? <Failed onRetry={() => void tests.refetch()} /> : <Loading />) : list.length === 0 ? (
        <Note tone="amber" icon={FlaskRound}>{t('lab.noTests')}</Note>
      ) : <>
        {list.length > 8 && <div className="relative mb-3">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('lab.findTest')} className="adm-select w-full !pl-9" aria-label={t('lab.findTest')} maxLength={60} />
        </div>}
        <div className="grid max-h-[45vh] gap-2 overflow-y-auto thin-scroll sm:grid-cols-2">
          {shown.map((x) => (
            <label key={x.id} className="flex items-center gap-2 rounded-xl border border-slate-200 p-2.5 text-sm dark:border-slate-700">
              <input type="checkbox" className="h-4 w-4 accent-teal-600" checked={picked.includes(x.id)} onChange={() => flip(x.id)} disabled={billing && !x.priced} />
              <span className="flex-1">{x.name}<span className="block text-xs text-slate-500">{x.section}</span></span>
              {billing && <span className="text-xs tabular-nums text-slate-500">{x.priced ? inr(x.pricePaise) : t('lab.noPrice')}</span>}
            </label>
          ))}
        </div>
        {f.tests && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400" role="alert">{f.tests}</p>}
      </>}
      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Select label={t('lab.priority')} value={priority} onChange={(e) => setPriority(e.target.value as 'routine' | 'urgent')} error={f.priority}
          options={[['routine', t('lab.routine')], ['urgent', t('lab.urgent')]]} />
        <Field label={t('lab.note')} maxLength={200} placeholder={t('lab.notePh')} value={note} onChange={(e) => setNote(e.target.value)} error={f.note} />
      </div>
      {picked.length > 0 && <p className="mt-3 text-sm text-slate-600 dark:text-slate-300">{t('lab.picked', { count: picked.length })}{billing && <> · <b className="tabular-nums">{inr(total)}</b> {t('lab.toBill')}</>}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** A Code 128 barcode as SVG bars; height in the SVG's own units (one unit = one narrow bar). */
export function Code128({ text, height = 30, className = '' }: { text: string; height?: number; className?: string }) {
  const { widths } = code128(text)
  const quiet = 10
  let x = quiet
  const bars: { x: number; w: number }[] = []
  widths.forEach((w, i) => { if (i % 2 === 0) bars.push({ x, w }); x += w })
  return (
    <svg viewBox={`0 0 ${x + quiet} ${height}`} preserveAspectRatio="none" className={className} role="img" aria-label={text} shapeRendering="crispEdges">
      <rect width={x + quiet} height={height} fill="#fff" />
      {bars.map((b) => <rect key={b.x} x={b.x} width={b.w} height={height} fill="#000" />)}
    </svg>
  )
}

/** No demo screen: a 50 × 25 mm tube label built from the kit, the barcode the sample number. */
export function LabelDialog({ labels, onClose }: { labels: Label[]; onClose: () => void }) {
  const { t } = useTranslation()
  const sheet = useRef<HTMLDivElement>(null)
  const foot = (
    <div className="flex justify-end gap-2 border-t border-slate-100 px-6 py-4 dark:border-slate-800">
      <Button onClick={onClose}>{t('common.close')}</Button>
      <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'label')}>{t('lab.printLabels', { count: labels.length })}</Button>
    </div>
  )
  return (
    <Modal title={t('lab.labelsTitle')} sub={t('lab.labelsSub')} icon={Barcode} tone="slate" onClose={onClose} foot={foot}>
      <div ref={sheet} className="space-y-3">
        {labels.map((l) => (
          <div key={l.sample} className="lab-label mx-auto overflow-hidden rounded-md border border-slate-300 bg-white px-2 py-1 text-black" style={{ width: '50mm', height: '25mm' }}>
            <div className="flex items-baseline justify-between text-[9px] leading-tight"><b className="truncate">{l.patient.name}</b><span>{l.patient.mrn}</span></div>
            <Code128 text={l.sample} className="my-0.5 h-[9mm] w-full" />
            <div className="flex items-baseline justify-between text-[9px] leading-tight"><b className="font-mono">{l.sample}</b><span>{t(`lab.sample.${l.kind}` as 'lab.sample.blood')}{l.priority === 'urgent' ? ` · ${t('lab.urgent')}` : ''}</span></div>
            <div className="truncate text-[8px] leading-tight">{l.tests.join(' ')} · {fmtDateTime(l.collectedAt)}</div>
          </div>
        ))}
      </div>
    </Modal>
  )
}

export function CancelDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const me = useMe()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/lab/items/${item.id}/cancel`, { reason: reason.trim() })
      refreshLab(qc)
      toast(t('lab.cancelled'), `${item.number} · ${item.name}`, 'slate', XCircle)
      onClose()
    }, (e) => {
      if (e.code === 'moved_on' || e.code === 'already_billed') { refreshLab(qc); submit.fail({}, e.message); return true }
    })
  }
  return (
    <Modal title={t('lab.cancelTitle')} sub={`${item.number} · ${item.name} · ${item.patient.name}`} icon={TestTube} tone="rose" danger ok={t('lab.cancelOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <TextArea label={t('lab.cancelReason')} required rows={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      {'billing' in me.modules && <p className="mt-2 text-xs text-slate-500">{t('lab.cancelBill')}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
