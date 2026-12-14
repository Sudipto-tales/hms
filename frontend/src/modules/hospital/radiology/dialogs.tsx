import { useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, CalendarCheck, CircleX, Copy, Eye, FileText, Image as ImageIcon, MessageCircle, PenLine, Printer, ScanLine, Siren, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { hospital } from '../api.ts'
import { waLink } from '../lab/lab.ts'
import { useMe } from '../session.ts'
import { IMAGE_BYTES, MAX_IMAGES, MODALITIES, checkOrder, checkSign, nextSlot, refreshRad, slotOf, useForm, useSheet, useStudy, type Modality, type OrderForm, type Sheet, type Study } from './rad.ts'

/** demo pages-care rad-new. From a consultation the patient and doctor are fixed. */
export function OrderDialog({ patient, encounterId, onClose }: { patient?: Picked; encounterId?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const form = useForm()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Picked | null>(patient ?? null)
  const [doctor, setDoctor] = useState('')
  const [outside, setOutside] = useState('')
  const [f, setF] = useState<OrderForm>(() => ({ modality: 'xray', study: '', tariffId: '', contrast: false, priority: 'routine', slot: nextSlot(), room: '', note: '' }))
  const set = <K extends keyof OrderForm>(k: K, v: OrderForm[K]) => setF((o) => ({ ...o, [k]: v }))
  const e = submit.fields
  const billing = !!form.data?.billing

  const send = () => {
    const bad = Object.fromEntries(Object.entries(checkOrder(f, billing)).map(([k, v]) => [k, t(v as 'common.required')]))
    if (!who) bad.patientId = t('rx.err.patient')
    if (!encounterId && doctor === '__other' && !outside.trim()) bad.outsideDoctor = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>('/radiology/orders', { key, patientId: who!.id, encounterId: encounterId ?? '',
        doctorId: encounterId || doctor === '__other' ? '' : doctor, outsideDoctor: !encounterId && doctor === '__other' ? outside.trim() : '',
        modality: f.modality, study: f.study.trim(), tariffId: billing ? f.tariffId : '', contrast: f.contrast, priority: f.priority, slotAt: slotOf(f.slot),
        room: f.room.trim(), note: f.note.trim() })
      refreshRad(qc)
      toast(t('rad.scheduled'), `${r.number} · ${t(`rad.mod.${f.modality}`)} ${f.study.trim()}`, 'violet', CalendarCheck)
      onClose()
    })
  }
  return (
    <Modal title={t('rad.newOrder')} sub={patient?.name} icon={ScanLine} tone="violet" size="max-w-2xl" ok={t('rad.schedule')} submit={submit} onSubmit={send} onClose={onClose}>
      {!form.data ? (form.isError ? <Failed onRetry={() => void form.refetch()} /> : <Loading />) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {!patient && <PatientPick value={who} onChange={setWho} error={e.patientId} />}
          {!encounterId && <>
            <Select label={t('lab.askedBy')} value={doctor} onChange={(ev) => setDoctor(ev.target.value)} error={e.doctorId}
              options={[['', t('lab.selfRequest')], ...form.data.doctors.map((d): [string, string] => [d.id, d.name]), ['__other', t('rx.outsideDoctor')]]} />
            {doctor === '__other' ? <Field label={t('rx.outsideName')} required maxLength={80} value={outside} onChange={(ev) => setOutside(ev.target.value)} error={e.outsideDoctor} /> : <div />}
          </>}
          <Select label={t('rad.modality')} value={f.modality} onChange={(ev) => set('modality', ev.target.value as Modality)} error={e.modality}
            options={MODALITIES.map((m): [string, string] => [m, t(`rad.mod.${m}`)])} />
          <Field label={t('rad.study')} required maxLength={80} placeholder={t('rad.studyPh')} value={f.study} onChange={(ev) => set('study', ev.target.value)} error={e.study} />
          {billing && <div className="sm:col-span-2"><Select label={t('rad.service')} required value={f.tariffId} onChange={(ev) => set('tariffId', ev.target.value)} error={e.tariffId}
            options={[['', t('labt.f.chooseService')], ...form.data.services.map((s): [string, string] => [s.id, `${s.name} (${s.code}) · ${inr(s.pricePaise)}`])]} /></div>}
          <Field label={t('rad.slot')} required type="datetime-local" value={f.slot} onChange={(ev) => set('slot', ev.target.value)} error={e.slotAt} />
          <Field label={t('rad.room')} maxLength={40} placeholder={form.data.rooms[f.modality]} value={f.room} onChange={(ev) => set('room', ev.target.value)} error={e.room} />
          <Select label={t('rad.contrast')} value={f.contrast ? 'yes' : 'no'} onChange={(ev) => set('contrast', ev.target.value === 'yes')}
            options={[['no', t('rad.contrastNo')], ['yes', t('rad.contrastYes')]]} />
          <Select label={t('lab.priority')} value={f.priority} onChange={(ev) => set('priority', ev.target.value as OrderForm['priority'])} error={e.priority}
            options={[['routine', t('lab.routine')], ['urgent', t('lab.urgent')]]} />
          <div className="sm:col-span-2"><Field label={t('lab.note')} maxLength={200} value={f.note} onChange={(ev) => set('note', ev.target.value)} error={e.note} /></div>
        </div>
      )}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function CancelDialog({ study: x, onClose }: { study: Study; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const me = useMe()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/radiology/orders/${x.id}/cancel`, { reason: reason.trim() })
      refreshRad(qc)
      toast(t('rad.cancelled'), `${x.number} · ${x.study}`, 'slate', CircleX)
      onClose()
    }, (err) => { if (err.code === 'moved_on' || err.code === 'already_billed') { refreshRad(qc); submit.fail({}, err.message); return true } })
  }
  return (
    <Modal title={t('rad.cancelTitle')} sub={`${x.number} · ${x.study} · ${x.patient.name}`} icon={ScanLine} tone="rose" danger ok={t('rad.cancelOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <TextArea label={t('lab.cancelReason')} required rows={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      {'billing' in me.modules && <p className="mt-2 text-xs text-slate-500">{t('rad.cancelBill')}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-care rad-report: the images, then findings, impression and the critical box; signed versions below. */
export function StudyDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useStudy(id)
  if (!q.data) return <Modal title={t('rad.studyTitle')} icon={ScanLine} tone="violet" onClose={onClose}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  return <StudyLoaded key={q.dataUpdatedAt} data={q.data} onClose={onClose} />
}

function StudyLoaded({ data, onClose }: { data: NonNullable<ReturnType<typeof useStudy>['data']>; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const { order: x, images, reports, canWork, canReport } = data
  const newest = reports[0]
  const [writing, setWriting] = useState(!newest && x.status === 'awaiting_report' && canReport)
  const [f, setF] = useState({ findings: newest?.findings ?? '', impression: newest?.impression ?? '', critical: newest?.critical ?? false, reason: '' })
  const [sending, setSending] = useState(0)
  const picker = useRef<HTMLInputElement>(null)
  const e = submit.fields
  const canUpload = canWork && (x.status === 'scanning' || x.status === 'awaiting_report') && images.length < MAX_IMAGES
  const canSign = canReport && (x.status === 'awaiting_report' || x.status === 'reported')

  const add = async (list: FileList | null) => {
    for (const file of [...(list ?? [])].slice(0, MAX_IMAGES - images.length)) {
      if (file.size > IMAGE_BYTES) { toast(t('rad.tooBig', { name: file.name }), '', 'rose', CircleX); continue }
      setSending((n) => n + 1)
      try {
        const type = file.type === 'application/pdf' ? 'application/pdf' : file.type === 'image/png' ? 'image/png' : 'image/jpeg'
        await hospital.post(`/radiology/orders/${x.id}/images`, new Blob([file], { type }))
      } catch (err) {
        toast(err instanceof ApiError ? (Object.values(err.fields ?? {})[0] ?? err.message) : t('common.serverError'), file.name, 'rose', CircleX)
      } finally {
        setSending((n) => n - 1)
      }
    }
    void qc.invalidateQueries({ queryKey: ['rad', 'study', x.id] })
  }
  const open = async (img: string) => {
    try {
      const r = await hospital.get<{ url: string }>(`/radiology/images/${img}`)
      window.open(r.url, '_blank', 'noopener,noreferrer')
    } catch (err) {
      toast(err instanceof ApiError ? err.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }
  const send = () => {
    const bad = checkSign(f, !!newest)
    if (Object.keys(bad).length) return submit.fail(Object.fromEntries(Object.entries(bad).map(([k, v]) => [k, t(v as 'rad.err.findings')])))
    void submit.run(async () => {
      const r = await hospital.post<{ alerted: boolean; sent: boolean }>(`/radiology/orders/${x.id}/report`, { version: newest?.version ?? 0, findings: f.findings.trim(),
        impression: f.impression.trim(), critical: f.critical, reason: newest ? f.reason.trim() : '' })
      refreshRad(qc)
      if (f.critical) toast(t('rad.criticalSent'), t(r.alerted ? 'rad.criticalAlerted' : 'lab.criticalNoDoctor', { doctor: x.orderedBy }), 'rose', Siren)
      else toast(t('rad.signed'), t(r.sent ? 'rad.signedSent' : 'rad.signedText', { number: x.number }), 'emerald', BadgeCheck)
      onClose()
    }, (err) => { if (err.code === 'stale' || err.code === 'moved_on' || err.code === 'not_ready') { refreshRad(qc); submit.fail({}, err.message); return true } })
  }
  return (
    <Modal title={`${t(`rad.mod.${x.modality}`)} · ${x.study}`} sub={`${x.number} · ${x.patient.name}`} icon={ScanLine} tone="violet" size="max-w-2xl"
      ok={writing ? t(newest ? 'rad.signAgain' : 'rad.sign') : undefined} submit={writing ? submit : undefined} onSubmit={writing ? send : undefined} onClose={onClose}>
      <div className="mb-4 grid grid-cols-4 gap-2">
        {images.map((img, i) => (
          <button key={img.id} type="button" onClick={() => void open(img.id)} className="grid aspect-square place-items-center rounded-xl bg-slate-900 text-[11px] text-slate-400 hover:ring-2 hover:ring-violet-500">
            {img.type === 'application/pdf' ? <FileText className="h-5 w-5" /> : <ImageIcon className="h-5 w-5" />}<span>{t('rad.imageN', { n: i + 1 })}</span>
          </button>
        ))}
        {sending > 0 && <div className="grid aspect-square place-items-center rounded-xl border border-dashed border-slate-300 text-xs text-slate-500">{t('rx.uploading')}</div>}
        {canUpload && <>
          <button type="button" onClick={() => picker.current?.click()} className="grid aspect-square place-items-center rounded-xl border-2 border-dashed border-slate-300 text-xs text-slate-500 hover:border-violet-400 dark:border-slate-700">
            <Upload className="h-5 w-5" /><span>{t('rad.addImages')}</span>
          </button>
          <input ref={picker} type="file" accept="image/png,image/jpeg,application/pdf" multiple className="sr-only" aria-label={t('rad.addImages')} onChange={(ev) => { void add(ev.target.files); ev.target.value = '' }} />
        </>}
        {!images.length && !canUpload && <p className="col-span-4 text-sm text-slate-500">{t('rad.noImages')}</p>}
      </div>
      {writing ? (
        <div className="space-y-4">
          <TextArea label={t('rad.findings')} required rows={4} maxLength={4000} placeholder={t('rad.findingsPh')} value={f.findings} onChange={(ev) => setF({ ...f, findings: ev.target.value })} error={e.findings} />
          <TextArea label={t('rad.impression')} required rows={2} maxLength={1000} value={f.impression} onChange={(ev) => setF({ ...f, impression: ev.target.value })} error={e.impression} />
          {newest && <Field label={t('rad.reason')} required maxLength={200} placeholder={t('rad.reasonPh')} value={f.reason} onChange={(ev) => setF({ ...f, reason: ev.target.value })} error={e.reason} />}
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" className="h-4 w-4 accent-rose-600" checked={f.critical} onChange={(ev) => setF({ ...f, critical: ev.target.checked })} /> {t('rad.criticalBox')}</label>
        </div>
      ) : newest ? (
        <div className="space-y-3 text-sm">
          <div><p className="text-xs font-semibold uppercase tracking-wider text-slate-500">{t('rad.findings')}</p><p className="whitespace-pre-line">{newest.findings}</p></div>
          <div><p className="text-xs font-semibold uppercase tracking-wider text-slate-500">{t('rad.impression')}</p><p className="whitespace-pre-line font-medium">{newest.impression}</p></div>
          {newest.critical && <Badge tone="rose" icon={Siren}>{t('lab.critical')}</Badge>}
          {canSign && <Button icon={PenLine} size="h-8 px-3" onClick={() => setWriting(true)}>{t('rad.addendum')}</Button>}
        </div>
      ) : <Note tone="sky" icon={ScanLine}>{t(x.status === 'awaiting_report' ? 'rad.waitingReport' : x.status === 'cancelled' ? 'rad.isCancelled' : 'rad.notScanned')}</Note>}
      {reports.length > 0 && <ol className="mt-4 space-y-1 border-t border-slate-100 pt-3 text-xs text-slate-600 dark:border-slate-800 dark:text-slate-300">
        {reports.map((r) => <li key={r.id}><b>v{r.version}</b> · {t('rad.signedBy', { name: r.signedBy, at: fmtDateTime(r.signedAt) })}{r.reason && ` · ${r.reason}`}{r.critical && ` · ${t('lab.critical')}`}</li>)}
      </ol>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** The printed imaging report on the letterhead: the newest signed version only, no images. */
export function SheetView({ s }: { s: Sheet }) {
  const { t } = useTranslation()
  const h = s.hospital, x = s.order, r = s.report
  return (
    <div className="bg-white p-6 text-slate-900">
      <div className="flex items-start justify-between gap-4 border-b-2 border-slate-800 pb-3">
        <div><p className="text-lg font-bold">{h.legalName || h.name}</p><p className="text-xs">{[h.address, h.phone, h.email].filter(Boolean).join(' · ')}</p>{h.regNo && <p className="text-xs">{t('lab.regNo', { no: h.regNo })}</p>}</div>
        <p className="text-right text-sm font-semibold">{t('rad.reportTitle')}<span className="block font-mono text-xs font-normal">{x.number}</span></p>
      </div>
      <div className="grid grid-cols-2 gap-x-6 gap-y-1 border-b border-slate-200 py-3 text-xs">
        <span><b>{x.patient.name}</b> · {x.patient.mrn}{x.patient.age != null ? ` · ${x.patient.age}${x.patient.sex}` : ''}</span>
        <span className="text-right">{t('lab.col.orderedBy')}: {x.orderedBy || t('lab.selfRequest')}</span>
        <span>{t(`rad.mod.${x.modality}`)} · {x.study}{x.contrast ? ` · ${t('rad.withContrast')}` : ''}</span>
        <span className="text-right">{t('rad.scannedOn', { at: fmtDateTime(x.slotAt) })}</span>
      </div>
      {r && <div className="space-y-3 py-3 text-sm">
        {r.version > 1 && r.reason && <p className="text-xs font-semibold text-rose-700">{t('rad.amended', { n: r.version, reason: r.reason })}</p>}
        <div><p className="text-xs font-bold uppercase">{t('rad.findings')}</p><p className="whitespace-pre-line">{r.findings}</p></div>
        <div><p className="text-xs font-bold uppercase">{t('rad.impression')}</p><p className="whitespace-pre-line font-semibold">{r.impression}</p></div>
        <p className="text-xs text-slate-500">{t('rad.signedLine', { name: r.signedBy, at: fmtDateTime(r.signedAt) })}</p>
      </div>}
      <p className="pt-2 text-xs text-slate-500">{t('rad.reportFoot', { name: h.name })}</p>
    </div>
  )
}

/** The report for staff: print, copy the 30-day link, share on WhatsApp from this phone. */
export function SheetDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useSheet(id)
  const sheet = useRef<HTMLDivElement>(null)
  const s = q.data
  const copy = async () => {
    try { await navigator.clipboard.writeText(s!.link!); toast(t('lab.linkCopied'), t('lab.linkDays'), 'teal', Copy) } catch { toast(t('common.serverError'), '', 'rose', CircleX) }
  }
  const foot = s?.report && (
    <div className="flex flex-wrap justify-end gap-2 border-t border-slate-100 px-6 py-4 dark:border-slate-800">
      <Button icon={Copy} onClick={() => void copy()}>{t('lab.copyLink')}</Button>
      <a className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-emerald-600 px-3.5 text-sm font-semibold text-white hover:bg-emerald-700" target="_blank" rel="noreferrer noopener"
        href={waLink('', t('rad.waText', { name: s.order.patient.name, hospital: s.hospital.name, link: s.link }))}><MessageCircle className="h-4 w-4" />{t('lab.whatsapp')}</a>
      <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('lab.print')}</Button>
    </div>
  )
  return (
    <Modal title={s ? `${t(`rad.mod.${s.order.modality}`)} · ${s.order.study}` : t('rad.reportTitle')} sub={s?.order.patient.name} icon={Eye} tone="emerald" size="max-w-3xl" onClose={onClose} foot={foot}>
      {!s ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />)
        : !s.report ? <Note tone="amber" icon={ScanLine}>{t('rad.noReport')}</Note>
        : <div ref={sheet} className="overflow-x-auto rounded-xl ring-1 ring-slate-200 dark:ring-slate-700"><SheetView s={s} /></div>}
    </Modal>
  )
}
