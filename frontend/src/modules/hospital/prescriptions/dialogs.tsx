import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Camera, CircleX, FileCheck, FileText, Plus, Printer, ScanLine, Trash2, TriangleAlert, Upload, User } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { printSheet } from '../../../lib/print.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { hospital } from '../api.ts'
import { useHospital, useMe } from '../session.ts'
import { DUR, FREQ, MAX_LINES, MAX_PAGES, PAGE_BYTES, allergyClash, blankLine, checkRx, useDrugs, usePatientRx, useRx, useRxDoctors, type Line, type Rx } from './rx.ts'

const refresh = (qc: ReturnType<typeof useQueryClient>) => void qc.invalidateQueries({ queryKey: ['prescriptions'] })

type Pt = Picked & { allergies?: string }

/** One medicine row: search the item list, or type freely when it isn't listed (or Inventory is off). */
function DrugField({ line, index, error, onChange }: { line: Line; index: number; error?: string; onChange: (l: Partial<Line>) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const q = useDebounced(line.drug)
  const drugs = useDrugs(q.trim().length >= 2 && open ? q : '')
  const list = drugs.data?.drugs ?? []
  return (
    <div className="relative col-span-12 sm:col-span-5">
      <input className={`field !h-9 ${error ? 'invalid' : ''}`} aria-invalid={!!error} aria-label={t('rx.drugN', { n: index + 1 })} maxLength={160} placeholder={t('rx.drugPh')}
        value={line.drug} onFocus={() => setOpen(true)} onBlur={() => setTimeout(() => setOpen(false), 150)}
        onChange={(e) => onChange({ drug: e.target.value, itemId: '' })} />
      {line.itemId && <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2"><FileCheck className="h-4 w-4 text-teal-600" aria-label={t('rx.fromList')} /></span>}
      {open && q.trim().length >= 2 && list.length > 0 && !line.itemId && (
        <ul className="absolute z-20 mt-1 w-full overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xl dark:border-slate-700 dark:bg-slate-800">
          {list.slice(0, 8).map((d) => (
            <li key={d.id}><button type="button" className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-700"
              onMouseDown={(e) => e.preventDefault()} onClick={() => { onChange({ itemId: d.id, drug: [d.name, d.strength].filter(Boolean).join(' ') }); setOpen(false) }}>
              <span className="min-w-0 flex-1 truncate"><b>{d.name}</b> {d.strength}<span className="block truncate text-xs text-slate-500">{[d.generic, d.form].filter(Boolean).join(' · ')}</span></span>
              {d.rx && <Badge tone="amber">Rx</Badge>}
            </button></li>
          ))}
        </ul>
      )}
      {error && <span className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{error}</span>}
      {drugs.data && !drugs.data.available && index === 0 && <span className="mt-1 block text-xs text-slate-500">{t('rx.freeText')}</span>}
    </div>
  )
}

/** demo pages-care openRxComposer. patient and encounter are fixed when it opens from a consultation. */
export function RxDialog({ patient, encounterId, diagnosis = '', onClose, onIssued }: { patient?: Pt; encounterId?: string; diagnosis?: string; onClose: () => void; onIssued?: (id: string) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Pt | null>(patient ?? null)
  const [dx, setDx] = useState(diagnosis)
  const [advice, setAdvice] = useState('')
  const [lines, setLines] = useState<Line[]>([blankLine()])
  const set = (i: number, part: Partial<Line>) => setLines(lines.map((l, j) => (j === i ? { ...l, ...part } : l)))
  const clash = who?.allergies ? allergyClash(who.allergies, lines) : []
  const f = submit.fields

  const send = () => {
    const bad = Object.fromEntries(Object.entries(checkRx(dx, lines)).map(([k, v]) => [k, t(v as 'common.required')]))
    if (!who) bad.patientId = t('rx.err.patient')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.post<{ id: string }>('/prescriptions', { key, patientId: who!.id, encounterId: encounterId ?? '', diagnosis: dx, advice,
        lines: lines.map((l) => ({ ...l, drug: l.drug.trim(), note: l.note.trim() })) })
      refresh(qc)
      toast(t('rx.issued'), who!.name, 'teal', FileCheck)
      onIssued?.(r.id)
      onClose()
    })
  }
  return (
    <Modal title={t('rx.new')} icon={FileText} size="max-w-3xl" ok={t('rx.issue')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {patient ? <Field label={t('rx.patient')} value={`${patient.name} · ${patient.mrn}`} readOnly /> : <PatientPick value={who} onChange={setWho} error={f.patientId} />}
        <Field label={t('rx.diagnosis')} required maxLength={200} placeholder={t('rx.diagnosisPh')} value={dx} onChange={(e) => setDx(e.target.value)} error={f.diagnosis} />
      </div>
      <div className="mb-2 mt-5 flex items-center justify-between"><p className="text-sm font-medium">{t('rx.medicines')}</p>
        {lines.length < MAX_LINES && <Button kind="soft" icon={Plus} size="h-8 px-3" onClick={() => setLines([...lines, blankLine()])}>{t('rx.addMedicine')}</Button>}</div>
      <div className="space-y-2">
        {lines.map((l, i) => (
          <div key={i} className="grid grid-cols-12 items-start gap-2">
            <DrugField line={l} index={i} error={f[`lines.${i}.drug`]} onChange={(part) => set(i, part)} />
            <select className="field col-span-4 !h-9 sm:col-span-2" aria-label={t('rx.freqN', { n: i + 1 })} value={l.frequency} onChange={(e) => set(i, { frequency: e.target.value })}>{FREQ.map((x) => <option key={x}>{x}</option>)}</select>
            <select className="field col-span-4 !h-9 sm:col-span-2" aria-label={t('rx.durN', { n: i + 1 })} value={l.duration} onChange={(e) => set(i, { duration: e.target.value })}>{DUR.map((x) => <option key={x}>{x}</option>)}</select>
            <input className="field col-span-3 !h-9 sm:col-span-2" aria-label={t('rx.noteN', { n: i + 1 })} maxLength={120} placeholder={t('rx.note')} value={l.note} onChange={(e) => set(i, { note: e.target.value })} />
            <button type="button" className="col-span-1 rounded-lg p-1.5 text-slate-400 hover:text-rose-600" aria-label={t('rx.removeN', { n: i + 1 })} onClick={() => setLines(lines.filter((_, j) => j !== i))}><Trash2 className="h-4 w-4" /></button>
          </div>
        ))}
      </div>
      {f.lines && <p className="mt-2 text-xs font-medium text-rose-600 dark:text-rose-400">{f.lines}</p>}
      {clash.length > 0 && <div className="mt-3"><Note tone="rose" icon={TriangleAlert}><b>{t('rx.allergyAlert')}</b> {t('rx.allergyText', { name: who!.name, allergies: who!.allergies, drugs: clash.join(', ') })}</Note></div>}
      <div className="mt-4"><Field label={t('rx.advice')} maxLength={1000} placeholder={t('rx.advicePh')} value={advice} onChange={(e) => setAdvice(e.target.value)} error={f.advice} /></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-care rxSheet: the hospital letterhead, printable on A4 or A5. */
export function RxSheet({ rx, branch }: { rx: Rx; branch: string }) {
  const { t } = useTranslation()
  const { name } = useHospital()
  return (
    <div className="rx-sheet rounded-xl border border-slate-200 p-5 text-sm dark:border-slate-700">
      <div className="flex items-start justify-between border-b border-slate-200 pb-3 dark:border-slate-700"><div><p className="text-base font-bold text-teal-700 dark:text-teal-300">{name}</p><p className="text-xs text-slate-500">{branch}</p></div>
        <div className="text-right"><p className="font-semibold">{rx.doctor}</p><p className="text-xs text-slate-500">{[rx.doctorQualification, rx.doctorRegNo].filter(Boolean).join(' · ')}</p></div></div>
      <div className="flex justify-between py-3 text-xs"><span><b>{rx.patient.name}</b> · {rx.patient.mrn}{rx.patient.age != null ? ` · ${rx.patient.age}${rx.patient.sex}` : ''}</span><span>{fmtDate(rx.createdAt.slice(0, 10))} · {rx.number}</span></div>
      {rx.patient.allergies && <p className="mb-2 text-xs text-rose-700 dark:text-rose-300"><b>{t('rx.allergies')}:</b> {rx.patient.allergies}</p>}
      <p className="mb-2 text-xs"><b>{t('rx.diagnosis')}:</b> {rx.diagnosis || '—'}</p>
      <p className="font-serif text-2xl italic text-slate-400">℞</p>
      <ol className="mt-1 space-y-2">{rx.lines.map((l, n) => <li key={n} className="flex gap-3"><span className="text-slate-400">{n + 1}.</span><span className="flex-1"><b>{l.drug}</b><span className="block text-xs text-slate-500">{[l.frequency, l.duration, l.note].filter(Boolean).join(' · ')}</span></span></li>)}</ol>
      {rx.advice && <p className="mt-3 text-xs"><b>{t('rx.advice')}:</b> {rx.advice}</p>}
      <p className="mt-6 text-right text-xs text-slate-400">{t('rx.signedBy', { doctor: rx.doctor })}</p>
    </div>
  )
}

const staffPage = (id: string, n: number) => hospital.get<{ url: string }>(`/prescriptions/${id}/pages/${n}`)

/** page: where the link to page n (from 1) comes from; the patient portal has its own. */
export function ScanPages({ rx, page = staffPage }: { rx: Rx; page?: (id: string, n: number) => Promise<{ url: string }> }) {
  const { t } = useTranslation()
  const links = useQuery({
    queryKey: ['prescriptions', 'pages', rx.id],
    queryFn: () => Promise.all(Array.from({ length: rx.pages }, (_, i) => page(rx.id, i + 1).then((r) => r.url))),
    staleTime: 60_000,
  })
  if (!links.data) return links.isError ? <Failed onRetry={() => void links.refetch()} /> : <Loading />
  return (
    <div className="space-y-3">
      <p className="text-xs text-slate-500">{[rx.doctor + (rx.outside ? ` (${t('rx.outside')})` : ''), fmtDate(rx.createdAt.slice(0, 10)), rx.number, rx.diagnosis].filter(Boolean).join(' · ')}</p>
      {links.data.map((url, i) => rx.pageTypes[i] === 'application/pdf'
        ? <a key={i} href={url} target="_blank" rel="noreferrer" className="flex items-center gap-2 rounded-xl border border-slate-200 p-3 text-sm font-medium text-teal-700 hover:bg-slate-50 dark:border-slate-700 dark:text-teal-300"><FileText className="h-4 w-4" />{t('rx.pdfPage', { n: i + 1 })}</a>
        : <img key={i} src={url} alt={t('rx.pageN', { n: i + 1 })} className="w-full rounded-xl border border-slate-200 dark:border-slate-700" />)}
    </div>
  )
}

/** demo rx-view: the sheet with Print; a scan shows its pages. */
export function RxView({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useRx(id)
  const sheet = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState<'A5' | 'A4'>('A5')
  const rx = q.data
  const me = useMe()
  const foot = rx?.kind === 'typed' ? (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <select className="adm-select" aria-label={t('rx.paper')} value={size} onChange={(e) => setSize(e.target.value as 'A5' | 'A4')}><option value="A5">A5</option><option value="A4">A4</option></select>
      <Button icon={Printer} onClick={() => printSheet(sheet.current, size)}>{t('rx.print')}</Button>
      <Button kind="primary" onClick={onClose}>{t('common.close')}</Button>
    </div>
  ) : undefined
  return (
    <Modal title={rx?.number ?? t('rx.title')} sub={rx ? `${rx.patient.name} · ${fmtDate(rx.createdAt.slice(0, 10))}` : undefined} icon={rx?.kind === 'scan' ? ScanLine : FileText} tone={rx?.kind === 'scan' ? 'violet' : 'teal'} size="max-w-xl" onClose={onClose} foot={foot}>
      {!rx ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : rx.kind === 'scan' ? <ScanPages rx={rx} /> : <div ref={sheet}><RxSheet rx={rx} branch={me.branches?.find((b) => b.id === rx.branchId)?.name ?? ''} /></div>}
    </Modal>
  )
}

type Page = { id: string; type: string; preview: string; name: string }

/** demo pages-rxscan openUpload: photos or a scan of the paper, saved to the patient's record. */
export function UploadDialog({ patient, camera, onClose }: { patient?: Pt; camera?: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Pt | null>(patient ?? null)
  const [doctor, setDoctor] = useState('')
  const [outside, setOutside] = useState('')
  const [dx, setDx] = useState('')
  const [pages, setPages] = useState<Page[]>([])
  const [sending, setSending] = useState(0)
  const docs = useRxDoctors(true)
  const shot = useRef<HTMLInputElement>(null)
  const f = submit.fields
  // Straight to the camera when opened from Take photo (the tap still counts as the user's gesture).
  useEffect(() => { if (camera) shot.current?.click() }, [camera])

  const add = async (list: FileList | null) => {
    const files = [...(list ?? [])].slice(0, MAX_PAGES - pages.length)
    for (const file of files) {
      if (file.size > PAGE_BYTES) { toast(t('rx.tooBig', { name: file.name }), '', 'rose', CircleX); continue }
      setSending((n) => n + 1)
      try {
        const type = file.type === 'application/pdf' ? 'application/pdf' : file.type === 'image/png' ? 'image/png' : 'image/jpeg'
        const r = await hospital.post<{ id: string; type: string }>('/prescriptions/pages', new Blob([file], { type }))
        setPages((p) => [...p, { id: r.id, type: r.type, preview: r.type === 'application/pdf' ? '' : URL.createObjectURL(file), name: file.name }])
      } catch (e) {
        toast(e instanceof ApiError ? (Object.values(e.fields ?? {})[0] ?? e.message) : t('common.serverError'), file.name, 'rose', CircleX)
      } finally {
        setSending((n) => n - 1)
      }
    }
  }
  const send = () => {
    const bad: Record<string, string> = {}
    if (!who) bad.patientId = t('rx.err.patient')
    if (doctor === '') bad.doctorId = t('rx.err.doctor')
    if (doctor === '__other' && !outside.trim()) bad.outsideDoctor = t('common.required')
    if (!pages.length) bad.pages = t('rx.err.pages')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.post('/prescriptions/scans', { key, patientId: who!.id, doctorId: doctor === '__other' ? '' : doctor, outsideDoctor: doctor === '__other' ? outside.trim() : '',
        diagnosis: dx.trim(), pages: pages.map((p) => p.id) })
      refresh(qc)
      toast(t('rx.uploaded'), t('rx.uploadedText', { name: who!.name, count: pages.length }), 'violet', ScanLine)
      onClose()
    })
  }
  return (
    <Modal title={t('rx.uploadTitle')} sub={t('rx.uploadSub')} icon={Camera} tone="violet" size="max-w-2xl" ok={t('rx.saveToRecord')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {patient ? <Field label={t('rx.patient')} value={`${patient.name} · ${patient.mrn}`} readOnly /> : <PatientPick value={who} onChange={setWho} error={f.patientId} />}
        <Select label={t('rx.writtenBy')} required value={doctor} onChange={(e) => setDoctor(e.target.value)} error={f.doctorId}
          options={[['', t('rx.chooseDoctor')], ...(docs.data?.doctors ?? []).map((d): [string, string] => [d.id, d.name]), ['__other', t('rx.outsideDoctor')]]} />
        {doctor === '__other' && <div className="sm:col-span-2"><Field label={t('rx.outsideName')} required maxLength={80} placeholder={t('rx.outsidePh')} value={outside} onChange={(e) => setOutside(e.target.value)} error={f.outsideDoctor} /></div>}
        {who && <div className="sm:col-span-2 flex flex-wrap items-center gap-2 rounded-xl bg-slate-50 px-3 py-2 text-xs text-slate-600 dark:bg-slate-800/60 dark:text-slate-300"><User className="h-3.5 w-3.5" /><b>{who.name}</b> · {who.mrn}{who.allergies && <Badge tone="rose" icon={TriangleAlert}>{t('consult.allergy', { what: who.allergies })}</Badge>}</div>}
      </div>
      <div className="mt-5">
        <div className="mb-2 flex items-center justify-between"><p className="text-sm font-medium text-slate-700 dark:text-slate-200">{t('rx.pages')} <span className="text-rose-500">*</span></p><span className="text-xs text-slate-500">{t('rx.pageCount', { n: pages.length, max: MAX_PAGES })}</span></div>
        <div className="rounded-2xl border-2 border-dashed border-slate-300 bg-slate-50/70 p-5 text-center transition dark:border-slate-700 dark:bg-slate-800/40">
          <span className={`mx-auto mb-2 grid h-12 w-12 place-items-center rounded-2xl ${TONES.violet}`}><ScanLine className="h-6 w-6" /></span>
          <p className="text-sm font-semibold text-slate-800 dark:text-slate-100">{t('rx.dropTitle')}</p>
          <p className="mx-auto mt-0.5 max-w-sm text-xs text-slate-500">{t('rx.dropText', { n: MAX_PAGES })}</p>
          <div className="mt-4 flex flex-wrap justify-center gap-2">
            <Button kind="primary" icon={Camera} size="h-11 px-5" disabled={pages.length >= MAX_PAGES} onClick={() => shot.current?.click()}>{t('rx.takePhoto')}</Button>
            <label className="inline-flex h-11 cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-5 text-sm font-semibold text-slate-700 transition hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"><Upload className="h-4 w-4" />{t('rx.chooseFile')}
              <input type="file" accept="image/png,image/jpeg,application/pdf" multiple className="sr-only" disabled={pages.length >= MAX_PAGES} onChange={(e) => { void add(e.target.files); e.target.value = '' }} /></label>
            <input ref={shot} type="file" accept="image/*" capture="environment" className="sr-only" tabIndex={-1} aria-hidden="true" onChange={(e) => { void add(e.target.files); e.target.value = '' }} />
          </div>
        </div>
        <div className="mt-3 grid grid-cols-3 gap-3 sm:grid-cols-4">
          {pages.map((p, i) => (
            <div key={p.id} className="relative overflow-hidden rounded-xl border border-slate-200 dark:border-slate-700">
              {p.preview ? <img src={p.preview} alt={t('rx.pageN', { n: i + 1 })} className="h-28 w-full object-cover" /> : <div className="grid h-28 place-items-center text-xs text-slate-500"><FileText className="h-6 w-6" />PDF</div>}
              <span className="absolute left-1 top-1 rounded bg-slate-900/70 px-1.5 text-[11px] font-semibold text-white">{i + 1}</span>
              <span className="absolute right-1 top-1"><IconButton icon={Trash2} label={t('rx.removePage', { n: i + 1 })} onClick={() => setPages(pages.filter((x) => x.id !== p.id))} /></span>
            </div>
          ))}
          {sending > 0 && <div className="grid h-28 place-items-center rounded-xl border border-dashed border-slate-300 text-xs text-slate-500 dark:border-slate-700">{t('rx.uploading')}</div>}
        </div>
        {f.pages && <p className="mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{f.pages}</p>}
      </div>
      <div className="mt-5"><Field label={t('rx.scanNote')} maxLength={200} placeholder={t('rx.scanNotePh')} value={dx} onChange={(e) => setDx(e.target.value)} error={f.diagnosis} /></div>
      <div className="mt-5"><Note tone="sky" icon={FileCheck}>{t('rx.pharmacyLater')}</Note></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** The patient record's Prescriptions tab: every branch the reader may see. */
export function PatientRx({ id }: { id: string }) {
  const { t } = useTranslation()
  const q = usePatientRx(id)
  const [open, setOpen] = useState('')
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  const list = q.data.prescriptions
  if (!list.length) return <p className="py-8 text-center text-sm text-slate-500">{t('rx.tabNone')}</p>
  return (
    <>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((r) => (
          <li key={r.id}><button type="button" onClick={() => setOpen(r.id)} className="flex w-full items-center gap-3 py-2.5 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-800/40">
            <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES[r.kind === 'scan' ? 'violet' : 'teal']}`}>{r.kind === 'scan' ? <ScanLine className="h-4 w-4" /> : <FileText className="h-4 w-4" />}</span>
            <span className="min-w-0 flex-1"><span className="block truncate font-medium">{r.diagnosis || t('rx.scanned')}</span>
              <span className="block truncate text-xs text-slate-500">{fmtDate(r.createdAt.slice(0, 10))} · {r.number} · {r.doctor}</span></span>
            <span className="text-xs text-slate-500">{r.kind === 'scan' ? t('rx.pagesN', { count: r.pages }) : t('rx.itemsN', { count: r.lines.length })}</span>
          </button></li>
        ))}
      </ul>
      {open && <RxView id={open} onClose={() => setOpen('')} />}
    </>
  )
}
