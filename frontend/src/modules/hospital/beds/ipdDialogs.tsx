import { useQueryClient } from '@tanstack/react-query'
import { ArrowLeftRight, BedDouble, CircleX, ClipboardCheck, FileText, LogIn, LogOut, PackageMinus, PenLine, Printer } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { printSheet } from '../../../lib/print.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Details, Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { canUse, useUsages } from '../department/department.ts'
import { UseDialog } from '../department/dialogs.tsx'
import { useMe } from '../session.ts'
import type { Ward } from './beds.ts'
import { DISCHARGE_KINDS, checkSummary, needsSummary, refreshBeds, useAdmission, type AdmissionDetail, type DischargeKind, type DoctorPick, type Summary } from './ipd.ts'

const dt = (iso: string) => new Date(iso).toLocaleString('en-IN', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

/** demo admitTo: patient, free bed, admitting doctor, reason. From the emergency board the patient is fixed. */
export function AdmitDialog({ wards, doctors, bedId, patient, erVisitId, onClose, onDone }: {
  wards: Ward[]; doctors: DoctorPick[]; bedId?: string; patient?: Picked; erVisitId?: string; onClose: () => void; onDone?: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Picked | null>(patient ?? null)
  const free = wards.flatMap((w) => w.beds.filter((b) => b.active && b.status === 'available').map((b): [string, string] => [b.id, `${b.code} · ${w.name}`]))
  const [bed, setBed] = useState(bedId ?? free[0]?.[0] ?? '')
  const [doctor, setDoctor] = useState(doctors[0]?.id ?? '')
  const [reason, setReason] = useState('')
  const send = () => {
    const f: Record<string, string> = {}
    if (!who) f.patientId = t('adm.err.patient')
    if (!bed) f.bedId = t('adm.err.bed')
    if (!doctor) f.doctorId = t('adm.err.doctor')
    if (reason.trim().length < 3) f.reason = t('adm.err.reason')
    if (Object.keys(f).length) return submit.fail(f)
    void submit.run(async () => {
      const r = await hospital.post<{ number: string }>('/admissions', { key, patientId: who!.id, bedId: bed, doctorId: doctor, reason: reason.trim(), erVisitId: erVisitId ?? '' })
      const label = free.find(([id]) => id === bed)?.[1] ?? ''
      toast(t('adm.done'), `${who!.name} → ${label} · ${r.number}`, 'teal', BedDouble)
      refreshBeds(qc)
      void qc.invalidateQueries({ queryKey: ['er'] })
      onDone?.()
      onClose()
    })
  }
  return (
    <Modal title={t('adm.title')} icon={LogIn} tone="teal" ok={t('adm.ok')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {patient ? <div className="sm:col-span-2"><Field label={t('adm.patient')} value={`${patient.name} · ${patient.mrn}`} readOnly /></div>
          : <PatientPick value={who} onChange={setWho} error={submit.fields.patientId} />}
        {free.length ? <Select label={t('adm.bed')} required value={bed} onChange={(e) => setBed(e.target.value)} options={free} error={submit.fields.bedId} />
          : <div className="sm:col-span-2"><Note tone="amber" icon={BedDouble}>{t('adm.noBed')}</Note></div>}
        <Select label={t('adm.doctor')} required value={doctor} onChange={(e) => setDoctor(e.target.value)} error={submit.fields.doctorId}
          options={doctors.map((d): [string, string] => [d.id, d.specialty ? `${d.name} · ${d.specialty}` : d.name])} />
        <Field full label={t('adm.reason')} required maxLength={200} placeholder={t('adm.reasonPh')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

type Step = 'view' | 'transfer' | 'discharge' | 'summary' | 'print' | 'use'

/** demo on('bed') for an occupied bed: stay details, transfer, advise discharge, discharge; plus the summary. */
export function AdmissionDialog({ id, wards, onClose }: { id: string; wards: Ward[]; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useAdmission(id)
  const [step, setStep] = useState<Step>('view')
  if (!q.data) return <Modal title={t('adm.loading')} icon={BedDouble} tone="sky" onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  const d = q.data
  if (step === 'transfer') return <TransferDialog d={d} wards={wards} onClose={() => setStep('view')} onDone={onClose} />
  if (step === 'discharge') return <DischargeDialog d={d} onClose={() => setStep('view')} onDone={onClose} onSummary={() => setStep('summary')} />
  if (step === 'summary') return <SummaryDialog d={d} onClose={() => setStep('view')} />
  if (step === 'print') return <SummaryPrint d={d} onClose={() => setStep('view')} />
  if (step === 'use') return <UseDialog patient={d.admission.patient} want={{ name: d.admission.ward, kind: 'ward' }} onClose={() => setStep('view')} />
  return <AdmissionView d={d} onClose={onClose} go={setStep} />
}

function AdmissionView({ d, onClose, go }: { d: AdmissionDetail; onClose: () => void; go: (s: Step) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const a = d.admission
  const open = a.status !== 'discharged'
  const items = canUse(useMe())
  const used = useUsages({ patient: a.patient.id }, items)
  const shown = (used.data?.usages ?? []).filter((u) => !u.reversed && u.at >= a.admittedAt && (!a.dischargedAt || u.at <= a.dischargedAt))
  const advise = () => void submit.run(async () => {
    await hospital.post(`/admissions/${a.id}/advise`, {})
    toast(t('adm.advised'), `${a.patient.name} · ${t('adm.billingTold')}`, 'amber', ClipboardCheck)
    refreshBeds(qc)
    onClose()
  })
  const foot = (
    <>
      {d.summary && <Button icon={Printer} onClick={() => go('print')}>{t('dis.print')}</Button>}
      {d.canSign && <Button icon={PenLine} onClick={() => go('summary')}>{t(d.summary ? 'dis.amend' : 'dis.write')}</Button>}
      {open && items && <Button icon={PackageMinus} onClick={() => go('use')}>{t('deptStock.use')}</Button>}
      {open && <Button icon={ArrowLeftRight} onClick={() => go('transfer')}>{t('adm.transfer')}</Button>}
      {a.status === 'admitted' && <Button icon={ClipboardCheck} disabled={submit.busy} onClick={advise}>{t('adm.advise')}</Button>}
      {open && <Button kind="primary" icon={LogOut} onClick={() => go('discharge')}>{t('adm.discharge')}</Button>}
    </>
  )
  return (
    <Modal title={`${a.bed} · ${a.ward}`} sub={`${a.patient.name} · ${a.patient.mrn}`} icon={BedDouble} tone="sky" size="max-w-2xl" onClose={onClose} foot={foot}>
      <Details items={[[t('adm.admitted'), fmtDate(a.admittedAt.slice(0, 10))], [t('adm.los'), t('adm.days', { count: a.days })],
        [t('adm.doctorShort'), a.doctor || '—'], [t('adm.charges'), inr(d.bedTotalPaise)], [t('adm.number'), a.number], [t('adm.reason'), a.reason]]} />
      {a.patient.temporary && <div className="mt-4"><Note tone="amber" icon={FileText}>{t('adm.temporary')}</Note></div>}
      {a.status === 'advised' && <div className="mt-4"><Note tone="amber" icon={LogOut}>{t('adm.advisedNote')}</Note></div>}
      {d.bedDays.some((x) => x.pricePaise == null) && <div className="mt-4"><Note tone="rose" icon={CircleX}>{t('adm.noPrice')}</Note></div>}
      <h4 className="mb-2 mt-5 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('adm.beds')}</h4>
      <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 text-sm dark:divide-slate-800 dark:border-slate-700">
        {d.stays.map((s, i) => <li key={i} className="flex flex-wrap items-center gap-2 px-3 py-2"><b>{s.bed}</b><span className="text-slate-500">{s.ward}</span><span className="flex-1" />
          <span className="text-xs text-slate-500">{dt(s.from)} – {s.to ? dt(s.to) : t('adm.now')}</span></li>)}
      </ul>
      {shown.length > 0 && <>
        <h4 className="mb-2 mt-5 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('deptStock.patientUsed')}</h4>
        <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 text-sm dark:divide-slate-800 dark:border-slate-700">
          {shown.map((u) => <li key={u.id} className="flex flex-wrap items-center gap-2 px-3 py-2"><span className="min-w-0 flex-1">{u.lines.map((l) => `${l.item} × ${l.qty}`).join(', ')}</span>
            <span className="text-xs text-slate-500">{u.by} · {dt(u.at)}</span></li>)}
        </ul></>}
      {d.summary && <p className="mt-4 text-xs text-slate-500">{t('dis.signedBy', { name: d.summary.signedBy, version: d.summary.version, at: dt(d.summary.signedAt) })}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo bed-transfer: any free bed of the branch. */
function TransferDialog({ d, wards, onClose, onDone }: { d: AdmissionDetail; wards: Ward[]; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const free = wards.flatMap((w) => w.beds.filter((b) => b.active && b.status === 'available')
    .map((b): [string, string] => [b.id, `${b.code} · ${w.name}${w.pricePaise != null ? ` · ${inr(w.pricePaise)}/${t('adm.day')}` : ''}`]))
  const [to, setTo] = useState(free[0]?.[0] ?? '')
  const [reason, setReason] = useState('')
  const a = d.admission
  const send = () => {
    if (!to) return submit.fail({ bedId: t('adm.err.bed') })
    void submit.run(async () => {
      await hospital.post(`/admissions/${a.id}/transfer`, { bedId: to, reason: reason.trim(), version: a.version })
      toast(t('adm.transferred'), `${a.patient.name} → ${free.find(([id]) => id === to)?.[1].split(' · ')[0]}`, 'sky', ArrowLeftRight)
      refreshBeds(qc)
      onDone()
    })
  }
  return (
    <Modal title={t('adm.transferTitle', { name: a.patient.name })} sub={t('adm.from', { bed: a.bed })} icon={ArrowLeftRight} ok={t('adm.transfer')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        {free.length ? <Select label={t('adm.moveTo')} value={to} onChange={(e) => setTo(e.target.value)} options={free} error={submit.fields.bedId} />
          : <Note tone="amber" icon={BedDouble}>{t('adm.noBed')}</Note>}
        <Field label={t('adm.why')} maxLength={200} placeholder={t('adm.whyPh')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo bed-discharge: the bed goes to cleaning; remaining bed-days go to the bill. */
function DischargeDialog({ d, onClose, onDone, onSummary }: { d: AdmissionDetail; onClose: () => void; onDone: () => void; onSummary: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [kind, setKind] = useState<DischargeKind>('recovered')
  const a = d.admission
  const blocked = needsSummary(kind) && !d.summary
  const send = () => {
    if (blocked) return
    void submit.run(async () => {
      const r = await hospital.post<{ noPrice: string[] | null }>(`/admissions/${a.id}/discharge`, { kind, version: a.version })
      toast(t('adm.dischargedDone'), `${a.patient.name} · ${t('adm.bedCleaning')}`, 'emerald', LogOut)
      if (r.noPrice?.length) toast(t('adm.noPriceToast'), r.noPrice.join(', '), 'rose', CircleX)
      refreshBeds(qc)
      onDone()
    })
  }
  return (
    <Modal title={t('adm.dischargeTitle', { name: a.patient.name })} icon={LogOut} tone="teal" ok={t('adm.discharge')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="mb-4 text-sm text-slate-600 dark:text-slate-300">{t('adm.dischargeText', { total: inr(d.bedTotalPaise), days: d.bedDays.length })}</p>
      <Select label={t('adm.kind')} value={kind} onChange={(e) => setKind(e.target.value as DischargeKind)} options={DISCHARGE_KINDS.map((k): [string, string] => [k, t(`adm.kinds.${k}`)])} />
      {blocked && <div className="mt-4"><Note tone="amber" icon={FileText}>{t('adm.needSummary')} {d.canSign && <button type="button" className="font-semibold underline" onClick={onSummary}>{t('dis.write')}</button>}</Note></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

const FIELDS = ['diagnosis', 'course', 'procedures', 'condition', 'medications', 'advice', 'followUp'] as const
type Form = Record<(typeof FIELDS)[number] | 'changeReason', string>

/** Built from the kit (no demo screen): each save signs a new version; the newest prints. */
function SummaryDialog({ d, onClose }: { d: AdmissionDetail; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const s = d.summary
  const [f, setF] = useState<Form>({ diagnosis: s?.diagnosis ?? d.admission.reason, course: s?.course ?? '', procedures: s?.procedures ?? '', condition: s?.condition ?? '',
    medications: s?.medications ?? '', advice: s?.advice ?? '', followUp: s?.followUp ?? '', changeReason: '' })
  const set = (k: keyof Form) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const send = () => {
    const e = checkSummary(f, d.versions)
    if (Object.keys(e).length) return submit.fail(Object.fromEntries(Object.entries(e).map(([k, v]) => [k, t(v)])))
    void submit.run(async () => {
      await hospital.post(`/admissions/${d.admission.id}/summary`, { ...f, versions: d.versions })
      toast(t('dis.signed'), d.admission.patient.name, 'teal', PenLine)
      void qc.invalidateQueries({ queryKey: ['beds', 'admission', d.admission.id] })
      onClose()
    })
  }
  const long = { course: 4000, medications: 2000, advice: 1000, procedures: 1000 } as Record<string, number>
  return (
    <Modal title={t(s ? 'dis.amendTitle' : 'dis.title')} sub={`${d.admission.patient.name} · ${d.admission.number}`} icon={FileText} tone="teal" size="max-w-3xl" ok={t('dis.sign')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {FIELDS.map((k) => long[k]
          ? <TextArea key={k} full label={t(`dis.f.${k}`)} rows={k === 'course' ? 4 : 2} maxLength={long[k]} value={f[k]} onChange={set(k)} error={submit.fields[k]} />
          : <Field key={k} full={k === 'diagnosis'} required={k === 'diagnosis'} label={t(`dis.f.${k}`)} maxLength={k === 'diagnosis' ? 500 : k === 'condition' ? 300 : 200} value={f[k]} onChange={set(k)} error={submit.fields[k]} />)}
        {s && <Field full required label={t('dis.f.changeReason')} maxLength={200} placeholder={t('dis.reasonPh')} value={f.changeReason} onChange={set('changeReason')} error={submit.fields.changeReason} />}
      </div>
      <div className="mt-4"><Note tone="sky" icon={PenLine}>{t('dis.signNote')}</Note></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** A4 discharge summary on the hospital's letterhead, with bed-days per ward. */
function SummaryPrint({ d, onClose }: { d: AdmissionDetail; onClose: () => void }) {
  const { t } = useTranslation()
  const sheet = useRef<HTMLDivElement>(null)
  const a = d.admission, s = d.summary as Summary, h = d.letterhead
  const perWard = d.bedDays.reduce<Record<string, { n: number; paise: number }>>((m, x) => {
    const w = (m[x.ward] ??= { n: 0, paise: 0 })
    w.n++; w.paise += x.pricePaise ?? 0
    return m
  }, {})
  const foot = <Button kind="primary" icon={Printer} onClick={() => printSheet(sheet.current, 'A4')}>{t('dis.print')}</Button>
  return (
    <Modal title={t('dis.printTitle')} sub={a.number} icon={Printer} size="max-w-3xl" onClose={onClose} foot={foot}>
      <div ref={sheet} className="bg-white p-6 text-[13px] leading-relaxed text-slate-900">
        <header className="border-b-2 border-slate-800 pb-3 text-center"><p className="text-lg font-bold">{h.LegalName}</p>
          <p className="text-xs">{[h.Address, h.Phone, h.Email].filter(Boolean).join(' · ')}{h.RegNo ? ` · ${t('dis.reg', { no: h.RegNo })}` : ''}</p></header>
        <h2 className="my-3 text-center text-base font-bold uppercase tracking-wider">{t('dis.printTitle')}{s.version > 1 && <span className="ml-2 text-xs font-normal normal-case">({t('dis.amended', { version: s.version })})</span>}</h2>
        <div className="grid grid-cols-2 gap-x-6 gap-y-1 border-b border-slate-300 pb-3">
          <p><b>{t('dis.p.patient')}:</b> {a.patient.name}</p><p><b>{t('dis.p.mrn')}:</b> {a.patient.mrn}</p>
          <p><b>{t('dis.p.ageSex')}:</b> {a.patient.age ?? '—'} / {a.patient.sex}</p><p><b>{t('dis.p.ip')}:</b> {a.number}</p>
          <p><b>{t('dis.p.admitted')}:</b> {dt(a.admittedAt)}</p><p><b>{t('dis.p.discharged')}:</b> {a.dischargedAt ? dt(a.dischargedAt) : '—'}</p>
          <p><b>{t('dis.p.doctor')}:</b> {a.doctor}</p><p><b>{t('dis.p.kind')}:</b> {a.dischargeKind ? t(`adm.kinds.${a.dischargeKind}`) : '—'}</p>
        </div>
        {FIELDS.filter((k) => s[k].trim()).map((k) => <section key={k} className="mt-3"><h3 className="font-bold">{t(`dis.f.${k}`)}</h3><p className="whitespace-pre-wrap">{s[k]}</p></section>)}
        <section className="mt-3"><h3 className="font-bold">{t('dis.p.beds')}</h3>
          <table className="mt-1 w-full border-collapse text-left"><tbody>{Object.entries(perWard).map(([w, x]) => (
            <tr key={w} className="border-b border-slate-200"><td className="py-1">{w}</td><td className="py-1">{t('adm.days', { count: x.n })}</td><td className="py-1 text-right">{inr(x.paise)}</td></tr>))}
          </tbody></table></section>
        {s.version > 1 && <p className="mt-3 text-xs"><b>{t('dis.p.change')}:</b> {s.changeReason}</p>}
        <footer className="mt-8 flex justify-end"><div className="text-center"><p className="font-semibold">{s.signedBy}</p><p className="text-xs">{t('dis.p.signed', { at: dt(s.signedAt) })}</p></div></footer>
      </div>
    </Modal>
  )
}

export const KindBadge = ({ k }: { k: DischargeKind }) => {
  const { t } = useTranslation()
  return <Badge tone={k === 'died' ? 'rose' : k === 'lama' ? 'amber' : 'emerald'}>{t(`adm.kinds.${k}`)}</Badge>
}
