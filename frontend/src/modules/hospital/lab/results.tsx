import { useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, CircleX, ClipboardCheck, Copy, FileText, FlaskRound, History, MessageCircle, PenLine, Printer, Send, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { TONES } from '../../../ui/styles.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { FLAG_TONE, TONE, checkValues, judge, refreshLab, useOrdersOf, useReport, useResult, waLink, type Flag, type Report } from './lab.ts'

export function FlagBadge({ flag }: { flag: Flag }) {
  const { t } = useTranslation()
  if (!flag) return <span className="text-xs text-slate-400">—</span>
  return <Badge tone={FLAG_TONE[flag]} icon={flag.length === 2 ? TriangleAlert : undefined}>{t(`lab.flag.${flag}`)}</Badge>
}

type Mode = 'enter' | 'verify' | 'correct'

/** demo pages-care openResults: enter results, verify & release, or correct a released report with a reason. */
export function ResultsDialog({ itemId, onClose }: { itemId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useResult(itemId)
  if (!q.data) {
    return <Modal title={t('lab.resultsTitle')} icon={FlaskRound} tone="sky" onClose={onClose}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  }
  return <Loaded key={q.dataUpdatedAt} data={q.data} onClose={onClose} />
}

function Loaded({ data, onClose }: { data: NonNullable<ReturnType<typeof useResult>['data']>; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const { item: x, versions, canEnter, canVerify } = data
  const newest = versions[0]
  const mode: Mode | null = x.status === 'released' ? (canVerify ? 'correct' : null)
    : x.status === 'review' && canVerify && newest && !newest.verifiedAt ? 'verify'
    : (x.status === 'processing' || x.status === 'review') && canEnter ? 'enter' : null
  const [editing, setEditing] = useState(mode === 'enter')
  // Entry and corrections start from the newest saved values.
  const [values, setValues] = useState(() => data.lines.map((_, i) => newest?.lines[i]?.value ?? ''))
  const [remark, setRemark] = useState(newest?.remark ?? '')
  const [reason, setReason] = useState('')
  const writable = !!mode && editing
  const lines = writable ? data.lines : (newest?.lines ?? data.lines)
  const f = submit.fields

  const send = () => {
    const version = newest?.version ?? 0
    if (mode === 'verify' && !editing) {
      void submit.run(async () => {
        const r = await hospital.post<{ sent: boolean }>(`/lab/items/${x.id}/verify`, { version })
        refreshLab(qc)
        toast(t('lab.released'), t(r.sent ? 'lab.releasedSent' : 'lab.releasedText', { patient: x.patient.name, test: x.name }), 'emerald', Send)
        onClose()
      }, (e) => { if (e.code === 'stale' || e.code === 'moved_on') { refreshLab(qc); submit.fail({}, e.message); return true } })
      return
    }
    const bad = checkValues(lines, values)
    if (mode === 'correct' && !reason.trim()) bad.reason = 'lab.err.reason'
    if (Object.keys(bad).length) return submit.fail(Object.fromEntries(Object.entries(bad).map(([k, v]) => [k, t(v as 'lab.err.value')])))
    void submit.run(async () => {
      const r = await hospital.post<{ critical: boolean; alerted: boolean }>(`/lab/items/${x.id}/${mode === 'correct' ? 'correct' : 'results'}`,
        { version, values: values.map((v) => v.trim()), remark: remark.trim(), reason: reason.trim() })
      refreshLab(qc)
      if (r.critical) toast(t('lab.criticalSaved'), t(r.alerted ? 'lab.criticalAlerted' : 'lab.criticalNoDoctor', { doctor: x.orderedBy }), 'rose', TriangleAlert)
      else toast(t(mode === 'correct' ? 'lab.corrected' : 'lab.submitted'), t(mode === 'correct' ? 'lab.correctedText' : 'lab.submittedText'), 'teal', ClipboardCheck)
      onClose()
    }, (e) => { if (e.code === 'stale' || e.code === 'moved_on') { refreshLab(qc); submit.fail({}, e.message); return true } })
  }

  const title = mode === 'verify' && !editing ? t('lab.verifyTitle') : mode === 'correct' ? t('lab.correctTitle') : mode === 'enter' || editing ? t('lab.enterTitle') : t('lab.resultsTitle')
  const ok = mode === 'verify' && !editing ? t('lab.verifyOk') : mode === 'correct' ? t('lab.correctOk') : mode ? t('lab.submitOk') : undefined
  return (
    <Modal title={title} sub={`${x.number} · ${x.name} · ${x.patient.name}`} icon={mode === 'verify' ? BadgeCheck : FlaskRound} tone="sky" size="max-w-2xl"
      ok={ok} submit={mode ? submit : undefined} onSubmit={mode ? send : undefined} onClose={onClose}>
      <div className="overflow-x-auto thin-scroll">
        <table className="w-full min-w-[520px] text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500"><tr>
            <th className="py-2 text-left">{t('lab.col.parameter')}</th><th className="py-2 text-left">{t('lab.col.value')}</th><th className="py-2 text-left">{t('labt.f.unit')}</th>
            <th className="py-2 text-left">{t('lab.col.reference')}</th><th className="py-2">{t('lab.col.flag')}</th>
          </tr></thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {lines.map((l, i) => {
              const v = writable ? values[i] : l.value
              return (
                <tr key={l.name}>
                  <td className="py-2 font-medium">{l.name}</td>
                  <td className="py-2">{writable
                    ? <><input className={`field !h-8 w-28 tabular-nums ${f[`values.${i}`] ? 'invalid' : ''}`} aria-label={l.name} aria-invalid={!!f[`values.${i}`]} maxLength={60}
                        inputMode={l.kind === 'number' ? 'decimal' : 'text'} value={v} onChange={(e) => setValues(values.map((o, j) => (j === i ? e.target.value : o)))} />
                      {f[`values.${i}`] && <span className="mt-0.5 block text-xs text-rose-600 dark:text-rose-400">{f[`values.${i}`]}</span>}</>
                    : <span className="tabular-nums">{v}</span>}</td>
                  <td className="py-2 text-slate-500">{l.unit}</td>
                  <td className="py-2 text-slate-500">{l.ref || '—'}</td>
                  <td className="py-2 text-center"><FlagBadge flag={writable ? judge(l, v) : l.flag} /></td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {f.values && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{f.values}</p>}
      {mode === 'verify' && !editing && <div className="mt-4 space-y-3">
        {newest?.remark && <p className="text-sm text-slate-600 dark:text-slate-300"><b>{t('lab.remark')}:</b> {newest.remark}</p>}
        <Note tone="sky" icon={BadgeCheck}>{t('lab.verifyNote', { doctor: x.orderedBy || t('lab.selfRequest'), by: newest?.enteredBy })}</Note>
        {canEnter && <Button icon={PenLine} size="h-8 px-3" onClick={() => setEditing(true)}>{t('lab.reenter')}</Button>}
      </div>}
      {writable && <div className="mt-4"><Field label={t('lab.remark')} maxLength={300} placeholder={t('lab.remarkPh')} value={remark} onChange={(e) => setRemark(e.target.value)} error={f.remark} /></div>}
      {mode === 'correct' && <div className="mt-4 space-y-3">
        {!editing
          ? <Button icon={PenLine} onClick={() => setEditing(true)}>{t('lab.startCorrect')}</Button>
          : <TextArea label={t('lab.correctReason')} required rows={2} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={f.reason} />}
        <p className="text-xs text-slate-500">{t('lab.correctNote')}</p>
      </div>}
      {!mode && x.status !== 'released' && <Note tone="sky" icon={FlaskRound}>{t('lab.notYours')}</Note>}
      {versions.length > 0 && <details className="mt-4 text-sm">
        <summary className="flex cursor-pointer items-center gap-1.5 text-slate-600 dark:text-slate-300"><History className="h-4 w-4" />{t('lab.versions', { count: versions.length })}</summary>
        <ol className="mt-2 space-y-1.5">{versions.map((v) => (
          <li key={v.id} className="text-xs text-slate-600 dark:text-slate-300"><b>v{v.version}</b> · {t('lab.enteredBy', { name: v.enteredBy, at: fmtDateTime(v.enteredAt) })}
            {v.verifiedAt ? ` · ${t('lab.verifiedBy', { name: v.verifiedBy, at: fmtDateTime(v.verifiedAt) })}` : ` · ${t('lab.notVerified')}`}
            {v.reason && <span className="block text-slate-500">{t('lab.reason')}: {v.reason}</span>}
            <span className="block text-slate-500">{v.lines.map((l) => `${l.name} ${l.value}${l.flag ? ` (${l.flag})` : ''}`).join(' · ')}</span></li>
        ))}</ol>
      </details>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-care lab-report, as an A4 sheet on the hospital's letterhead. Only verified results reach it. */
export function ReportSheet({ r }: { r: Report }) {
  const { t } = useTranslation()
  const h = r.hospital
  return (
    <div className="bg-white p-6 text-slate-900">
      <div className="flex items-start justify-between gap-4 border-b-2 border-slate-800 pb-3">
        <div><p className="text-lg font-bold">{h.legalName || h.name}</p><p className="text-xs">{[h.address, h.phone, h.email].filter(Boolean).join(' · ')}</p>{h.regNo && <p className="text-xs">{t('lab.regNo', { no: h.regNo })}</p>}</div>
        <p className="text-right text-sm font-semibold">{t('lab.reportTitle')}<span className="block font-mono text-xs font-normal">{r.number}</span></p>
      </div>
      <div className="grid grid-cols-2 gap-x-6 gap-y-1 border-b border-slate-200 py-3 text-xs">
        <span><b>{r.patient.name}</b> · {r.patient.mrn}{r.patient.age != null ? ` · ${r.patient.age}${r.patient.sex}` : ''}</span>
        <span className="text-right">{t('lab.col.orderedBy')}: {r.orderedBy || t('lab.selfRequest')}</span>
        <span>{r.collectedAt ? t('lab.collectedOn', { at: fmtDateTime(r.collectedAt) }) : ''}</span>
        <span className="text-right">{t('lab.orderedOn', { at: fmtDateTime(r.orderedAt) })}</span>
      </div>
      {r.tests.map((x) => (
        <section key={x.code} className="break-inside-avoid border-b border-slate-200 py-3">
          <h3 className="text-sm font-bold">{x.name} <span className="font-normal text-slate-500">· {x.section} · {t(`lab.sample.${x.sample}` as 'lab.sample.blood')}{x.sampleNumber ? ` · ${x.sampleNumber}` : ''}</span></h3>
          {x.version > 1 && x.reason && <p className="text-xs font-semibold text-rose-700">{t('lab.correctedReport', { n: x.version, reason: x.reason })}</p>}
          <table className="mt-1 w-full text-sm"><tbody className="divide-y divide-slate-100">
            {x.lines.map((l) => (
              <tr key={l.name}><td className="py-1.5">{l.name}</td>
                <td className={`py-1.5 font-semibold tabular-nums ${l.flag ? 'text-rose-600' : ''}`}>{l.value} {l.unit} {l.flag ? `(${l.flag})` : ''}</td>
                <td className="py-1.5 text-right text-slate-500">{l.ref}{l.ref && l.kind === 'number' ? ` ${l.unit}` : ''}</td></tr>
            ))}
          </tbody></table>
          {x.remark && <p className="mt-1 text-xs text-slate-600">{t('lab.remark')}: {x.remark}</p>}
          <p className="mt-1 text-xs text-slate-500">{t('lab.verifiedLine', { name: x.verifiedBy, at: x.verifiedAt ? fmtDateTime(x.verifiedAt) : '' })}</p>
        </section>
      ))}
      {r.pending > 0 && <p className="pt-3 text-xs text-slate-500">{t('lab.pendingTests', { count: r.pending })}</p>}
      <p className="pt-3 text-xs text-slate-500">{t('lab.reportFoot', { name: h.name })}</p>
    </div>
  )
}

/** The report for staff: print, copy the 30-day link, share it on WhatsApp from this phone. */
export function ReportDialog({ orderId, onClose }: { orderId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useReport(orderId)
  const sheet = useRef<HTMLDivElement>(null)
  const r = q.data
  const copy = async () => {
    try { await navigator.clipboard.writeText(r!.link!); toast(t('lab.linkCopied'), t('lab.linkDays'), 'teal', Copy) } catch { toast(t('common.serverError'), '', 'rose', CircleX) }
  }
  const foot = r && r.tests.length > 0 && (
    <div className="flex flex-wrap justify-end gap-2 border-t border-slate-100 px-6 py-4 dark:border-slate-800">
      <Button icon={Copy} onClick={() => void copy()}>{t('lab.copyLink')}</Button>
      <a className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-emerald-600 px-3.5 text-sm font-semibold text-white hover:bg-emerald-700" target="_blank" rel="noreferrer noopener"
        href={waLink('', t('lab.waText', { name: r.patient.name, hospital: r.hospital.name, link: r.link }))}><MessageCircle className="h-4 w-4" />{t('lab.whatsapp')}</a>
      <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('lab.print')}</Button>
    </div>
  )
  return (
    <Modal title={r?.number ?? t('lab.reportTitle')} sub={r ? r.patient.name : undefined} icon={FileText} tone="emerald" size="max-w-3xl" onClose={onClose} foot={foot}>
      {!r ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />)
        : r.tests.length === 0 ? <Note tone="amber" icon={FlaskRound}>{t('lab.noneReleased')}</Note>
        : <div ref={sheet} className="overflow-x-auto rounded-xl ring-1 ring-slate-200 dark:ring-slate-700"><ReportSheet r={r} /></div>}
    </Modal>
  )
}

/** demo pages-care openPatient "labs": the patient's tests at branches the reader may see; a released one opens its report. */
export function PatientLab({ id }: { id: string }) {
  const { t } = useTranslation()
  const q = useOrdersOf('patient', id)
  const [open, setOpen] = useState('')
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  const list = q.data.items
  if (!list.length) return <p className="py-8 text-center text-sm text-slate-500">{t('lab.tabNone')}</p>
  return (
    <>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((x) => (
          <li key={x.id} className="flex items-center gap-3 py-2.5">
            <span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES.violet}`}><FlaskRound className="h-4 w-4" /></span>
            <div className="min-w-0 flex-1 text-sm"><p className="truncate font-medium">{x.name}</p><p className="truncate text-xs text-slate-500">{x.number} · {fmtDateTime(x.orderedAt)}{x.orderedBy && ` · ${x.orderedBy}`}</p></div>
            {x.critical && x.verified && <Badge tone="rose" icon={TriangleAlert}>{t('lab.critical')}</Badge>}
            <Badge tone={TONE[x.status]}>{t(`lab.status.${x.status}`)}</Badge>
            {x.status === 'released' && <IconButton icon={FileText} label={t('lab.viewReport', { test: x.name })} onClick={() => setOpen(x.orderId)} />}
          </li>
        ))}
      </ul>
      {open && <ReportDialog orderId={open} onClose={() => setOpen('')} />}
    </>
  )
}
