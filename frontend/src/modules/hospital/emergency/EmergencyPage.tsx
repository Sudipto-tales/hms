import { useQueryClient } from '@tanstack/react-query'
import { Activity, Bed, CircleX, HeartPulse, LogIn, LogOut, Plus, Settings2, Siren } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Details, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { PatientPick, type Picked } from '../appointments/dialogs.tsx'
import { useLive } from '../appointments/appointments.ts'
import { useBoard } from '../beds/beds.ts'
import { AdmitDialog } from '../beds/ipdDialogs.tsx'
import { can, useHospital, useMe } from '../session.ts'
import { ARRIVALS, EST, OUTCOMES, TRI, byPriority, checkRegister, erStream, nowTime, triKey, useER, type ERBoard, type Outcome, type Visit } from './er.ts'

/** demo pages-ops renderEmergency. */
export default function EmergencyPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.emergency')]]
  if (!can(me, 'emergency:manage')) return <Page title={t('hshell.emergency')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.emergency')} sub={t('er.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Dialog = { kind: 'new' } | { kind: 'assign'; v: Visit } | { kind: 'out'; v: Visit } | { kind: 'admit'; v: Visit } | { kind: 'triage'; v: Visit } | { kind: 'setup' }

function Loaded() {
  const { t } = useTranslation()
  const q = useER()
  useLive(erStream(), ['er'])
  const [dialog, setDialog] = useState<Dialog | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const d = q.data
  const active = [...d.active].sort(byPriority)
  const used = new Set(active.map((v) => v.bayId).filter(Boolean))
  const bays = d.bays.filter((b) => b.active)
  const close = () => setDialog(null)
  const count = (s: string) => d.closed.filter((v) => v.status === s).length
  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-gradient-to-r from-rose-600 to-rose-500 p-5 text-white shadow-card">
        <span className="grid h-12 w-12 place-items-center rounded-xl bg-white/20"><Siren className="h-6 w-6" /></span>
        <div className="min-w-0 flex-1"><p className="text-lg font-bold">{t('er.active', { count: active.length })}</p>
          <p className="text-sm text-rose-100">{t('er.summary', { critical: active.filter((v) => v.triage <= 2).length, waiting: active.filter((v) => v.status === 'waiting').length, oncall: d.oncall || '—' })}</p></div>
        <button type="button" className="inline-flex h-10 items-center gap-2 rounded-xl bg-white px-4 text-sm font-bold text-rose-700 shadow hover:bg-rose-50" onClick={() => setDialog({ kind: 'new' })}><Plus className="h-4 w-4" />{t('er.quick')}</button>
      </div>
      <div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_320px]">
        <div className={CARD}><CardHead title={t('er.board')} sub={t('er.boardSub')} />
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {active.map((v) => (
              <li key={v.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
                <span className={`grid h-11 w-11 shrink-0 place-items-center rounded-xl text-sm font-black text-white ${TRI[v.triage].solid}`} title={t(triKey(v.triage))}>P{v.triage}</span>
                <div className="min-w-[180px] flex-1">
                  <p className="font-semibold">{v.patient.name} <span className="text-xs font-normal text-slate-500">{v.patient.age ?? '?'}{v.patient.sex} · {v.number}</span>
                    {v.mlc && <span className="ml-1.5"><Badge tone="rose">{t('er.mlc')}</Badge></span>}{v.patient.temporary && <span className="ml-1.5"><Badge tone="amber">{t('er.temp')}</Badge></span>}</p>
                  <p className="text-sm text-slate-600 dark:text-slate-300">{v.complaint}</p>
                  <p className="mt-0.5 text-xs text-slate-500"><Activity className="inline h-3 w-3" /> {v.vitals || t('er.vitalsPending')} · {t('er.arrived', { at: nowTime(v.arrivedAt) })} · {t(`er.arrival.${v.arrival}`)}</p>
                </div>
                <div className="text-right text-xs"><p><Badge tone={EST[v.status]}>{t(`er.status.${v.status}`)}</Badge></p><p className="mt-1 text-slate-500">{v.bay || '—'}{v.doctor ? ` · ${v.doctor}` : ''}</p></div>
                <div className="flex flex-wrap gap-1.5">
                  <Button size="h-8 px-3" icon={HeartPulse} onClick={() => setDialog({ kind: 'triage', v })}>{t('er.retriage')}</Button>
                  {v.status === 'waiting' ? <Button kind="primary" size="h-8 px-3" icon={Bed} onClick={() => setDialog({ kind: 'assign', v })}>{t('er.assign')}</Button> : <>
                    {d.canAdmit && <Button size="h-8 px-3" icon={LogIn} onClick={() => setDialog({ kind: 'admit', v })}>{t('er.admit')}</Button>}
                    <Button size="h-8 px-3" icon={LogOut} onClick={() => setDialog({ kind: 'out', v })}>{t('er.discharge')}</Button></>}
                </div>
              </li>
            ))}
            {active.length === 0 && <li><Empty icon={HeartPulse} title={t('er.noneTitle')} text={t('er.none')} /></li>}
          </ul>
        </div>
        <div className="space-y-5">
          <div className={CARD}><CardHead title={t('er.bays')} right={<Button size="h-8 px-2.5" icon={Settings2} onClick={() => setDialog({ kind: 'setup' })}>{t('er.setup')}</Button>} />
            {bays.length === 0 ? <div className="p-4"><Note tone="amber" icon={Bed}>{t('er.noBays')}</Note></div> : (
              <div className="grid grid-cols-2 gap-2 p-4">{bays.map((b) => {
                const v = active.find((x) => x.bayId === b.id)
                return <div key={b.id} className={`rounded-xl border p-3 text-xs ${v ? (v.triage <= 2 ? 'border-rose-200 bg-rose-50 dark:border-rose-500/30 dark:bg-rose-500/10' : 'border-sky-200 bg-sky-50 dark:border-sky-500/30 dark:bg-sky-500/10') : 'border-dashed border-slate-200 dark:border-slate-700'}`}>
                  <p className="font-semibold">{b.name}</p><p className="truncate text-slate-500">{v ? v.patient.name : t('er.free')}</p></div>
              })}</div>)}
          </div>
          <div className={CARD}><CardHead title={t('er.today')} sub={t('er.outcomes')} />
            <div className="p-5"><Details items={[[t('er.status.admitted'), count('admitted')], [t('er.status.discharged'), count('discharged')], [t('er.status.referred'), count('referred') + count('lama')],
              [t('er.doorToDoctor'), d.doorToDoctorMin == null ? '—' : t('er.min', { n: d.doorToDoctorMin })]]} /></div></div>
        </div>
      </div>
      {dialog?.kind === 'new' && <QuickDialog d={d} onClose={close} />}
      {dialog?.kind === 'assign' && <AssignDialog d={d} v={dialog.v} free={bays.filter((b) => !used.has(b.id))} onClose={close} />}
      {dialog?.kind === 'triage' && <TriageDialog v={dialog.v} onClose={close} />}
      {dialog?.kind === 'out' && <OutDialog v={dialog.v} onClose={close} />}
      {dialog?.kind === 'admit' && <AdmitFromER d={d} v={dialog.v} onClose={close} />}
      {dialog?.kind === 'setup' && <SetupDialog d={d} onClose={close} />}
    </div>
  )
}

/** demo er-new: minimum fields, an unknown name allowed; P1/P2 alert the on-call doctor. */
function QuickDialog({ d, onClose }: { d: ERBoard; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [known, setKnown] = useState(false)
  const [who, setWho] = useState<Picked | null>(null)
  const [f, setF] = useState({ name: '', age: '30', sex: 'M', triage: '3', arrival: 'walk_in', complaint: '', vitals: '', mlc: false })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const send = () => {
    const e = checkRegister({ complaint: f.complaint, age: f.age, known, patientId: who?.id ?? '' })
    if (Object.keys(e).length) return submit.fail(Object.fromEntries(Object.entries(e).map(([k, v]) => [k, t(v)])))
    void submit.run(async () => {
      const body = { key, branchId: d.branch.id, arrival: f.arrival, triage: Number(f.triage), complaint: f.complaint.trim(), vitals: f.vitals.trim(), mlc: f.mlc,
        ...(known ? { patientId: who!.id } : { name: f.name.trim(), sex: f.sex, age: f.age.trim() === '' ? null : Number(f.age) }) }
      const r = await hospital.post<{ number: string; alerted: boolean }>('/er', body)
      if (r.alerted) toast(t('er.alerted'), t('er.alertedText', { name: d.oncall }), 'rose', Siren)
      else toast(t('er.registered'), `${r.number} · ${t(triKey(f.triage))}`, 'rose', Siren)
      void qc.invalidateQueries({ queryKey: ['er'] })
      onClose()
    })
  }
  return (
    <Modal title={t('er.quickTitle')} sub={t('er.quickSub')} icon={Siren} tone="rose" ok={t('er.quickOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {d.canRegister && <div className="sm:col-span-2"><Switch on={known} onChange={setKnown} label={t('er.known')} /></div>}
        {known ? <PatientPick value={who} onChange={setWho} error={submit.fields.patientId} /> : <>
          <Field label={t('er.name')} maxLength={100} placeholder={t('er.namePh')} value={f.name} onChange={set('name')} error={submit.fields.name} />
          <Field label={t('er.age')} type="number" min={0} max={120} value={f.age} onChange={set('age')} error={submit.fields.age} />
          <Select label={t('er.sex')} value={f.sex} onChange={set('sex')} options={[['M', t('er.male')], ['F', t('er.female')], ['O', t('er.other')]]} error={submit.fields.sex} /></>}
        <Select label={t('er.triage')} value={f.triage} onChange={set('triage')} options={[1, 2, 3, 4, 5].map((n): [string, string] => [String(n), t(triKey(n))])} error={submit.fields.triage} />
        <Select label={t('er.arrivalLabel')} value={f.arrival} onChange={set('arrival')} options={ARRIVALS.map((a): [string, string] => [a, t(`er.arrival.${a}`)])} />
        <Field full required label={t('er.complaint')} maxLength={200} placeholder={t('er.complaintPh')} value={f.complaint} onChange={set('complaint')} error={submit.fields.complaint} />
        <Field full label={t('er.vitals')} maxLength={120} placeholder={t('er.vitalsPh')} value={f.vitals} onChange={set('vitals')} error={submit.fields.vitals} />
        <div className="sm:col-span-2"><Switch on={f.mlc} onChange={(on) => setF((x) => ({ ...x, mlc: on }))} label={t('er.mlcLabel')} /></div>
      </div>
      {Number(f.triage) <= 2 && <div className="mt-4"><Note tone="rose" icon={Siren}>{d.oncall ? t('er.willAlert', { name: d.oncall }) : t('er.noOncall')}</Note></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo er-assign. */
function AssignDialog({ d, v, free, onClose }: { d: ERBoard; v: Visit; free: { id: string; name: string }[]; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [bay, setBay] = useState(free[0]?.id ?? '')
  const [doc, setDoc] = useState(d.oncallId ?? d.doctors[0]?.id ?? '')
  if (!free.length) return <Modal title={t('er.assignTitle', { name: v.patient.name })} icon={Bed} tone="rose" onClose={onClose} foot={false}><Note tone="amber" icon={Bed}>{t('er.allBusy')}</Note></Modal>
  const send = () => void submit.run(async () => {
    await hospital.post(`/er/${v.id}/assign`, { bayId: bay, doctorId: doc })
    toast(t('er.assigned'), `${v.patient.name} → ${free.find((b) => b.id === bay)?.name} · ${d.doctors.find((x) => x.id === doc)?.name}`, 'sky', Bed)
    void qc.invalidateQueries({ queryKey: ['er'] })
    onClose()
  })
  return (
    <Modal title={t('er.assignTitle', { name: v.patient.name })} icon={Bed} tone="rose" ok={t('er.assign')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('er.bay')} value={bay} onChange={(e) => setBay(e.target.value)} options={free.map((b): [string, string] => [b.id, b.name])} error={submit.fields.bayId} />
        <Select label={t('er.doctor')} value={doc} onChange={(e) => setDoc(e.target.value)} options={d.doctors.map((x): [string, string] => [x.id, x.name])} error={submit.fields.doctorId} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function TriageDialog({ v, onClose }: { v: Visit; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [level, setLevel] = useState(String(v.triage))
  const [vitals, setVitals] = useState(v.vitals)
  const send = () => void submit.run(async () => {
    const r = await hospital.post<{ alerted: boolean }>(`/er/${v.id}/triage`, { triage: Number(level), vitals: vitals.trim() })
    toast(r.alerted ? t('er.alerted') : t('er.retriaged'), `${v.patient.name} · ${t(triKey(level))}`, r.alerted ? 'rose' : 'sky', HeartPulse)
    void qc.invalidateQueries({ queryKey: ['er'] })
    onClose()
  })
  return (
    <Modal title={t('er.retriageTitle', { name: v.patient.name })} icon={HeartPulse} tone="rose" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Select label={t('er.triage')} value={level} onChange={(e) => setLevel(e.target.value)} options={[1, 2, 3, 4, 5].map((n): [string, string] => [String(n), t(triKey(n))])} />
        <Field label={t('er.vitals')} maxLength={120} placeholder={t('er.vitalsPh')} value={vitals} onChange={(e) => setVitals(e.target.value)} error={submit.fields.vitals} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo er-out (discharged); also referred, left against advice, died, each with a note. */
function OutDialog({ v, onClose }: { v: Visit; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [outcome, setOutcome] = useState<Outcome>('discharged')
  const [note, setNote] = useState('')
  const send = () => {
    if (outcome !== 'discharged' && note.trim().length < 3) return submit.fail({ note: t(`er.err.note_${outcome}`) })
    void submit.run(async () => {
      await hospital.post(`/er/${v.id}/close`, { outcome, note: note.trim() })
      toast(t('er.closed'), `${v.patient.name} · ${t(`er.status.${outcome}`)}`, 'emerald', LogOut)
      void qc.invalidateQueries({ queryKey: ['er'] })
      onClose()
    })
  }
  return (
    <Modal title={t('er.outTitle', { name: v.patient.name })} icon={LogOut} tone="teal" ok={t('er.discharge')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Select label={t('er.outcome')} value={outcome} onChange={(e) => setOutcome(e.target.value as Outcome)} options={OUTCOMES.map((o): [string, string] => [o, t(`er.status.${o}`)])} />
        <Field label={t('er.note')} required={outcome !== 'discharged'} maxLength={300} placeholder={t(`er.notePh_${outcome}`)} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function AdmitFromER({ d, v, onClose }: { d: ERBoard; v: Visit; onClose: () => void }) {
  const beds = useBoard()
  const { t } = useTranslation()
  if (!beds.data) return <Modal title={t('adm.title')} icon={LogIn} onClose={onClose} foot={false}>{beds.isError ? <Failed onRetry={() => void beds.refetch()} /> : <Loading />}</Modal>
  return <AdmitDialog wards={beds.data.wards} doctors={d.doctors} patient={{ id: v.patient.id, name: v.patient.name, mrn: v.patient.mrn }} erVisitId={v.id} onClose={onClose} />
}

/** Built from the kit: the branch's bays and its on-call doctor (alerted for P1/P2). */
function SetupDialog({ d, onClose }: { d: ERBoard; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [name, setName] = useState('')
  const [oncall, setOncall] = useState(d.oncallId ?? '')
  const refresh = () => void qc.invalidateQueries({ queryKey: ['er'] })
  const add = () => {
    if (!name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => { await hospital.post('/er/bays', { branchId: d.branch.id, name: name.trim() }); setName(''); refresh() })
  }
  const toggle = (id: string, active: boolean) => void submit.run(async () => { await hospital.put(`/er/bays/${id}`, { active }); refresh() })
  const saveOncall = (id: string) => {
    setOncall(id)
    void submit.run(async () => {
      await hospital.put('/er/oncall', { branchId: d.branch.id, doctorId: id })
      toast(t('er.oncallSaved'), d.doctors.find((x) => x.id === id)?.name ?? t('er.nobody'), 'teal', Siren)
      refresh()
    })
  }
  return (
    <Modal title={t('er.setupTitle')} icon={Settings2} tone="rose" onClose={onClose} foot={false}>
      <Select label={t('er.oncallLabel')} value={oncall} onChange={(e) => saveOncall(e.target.value)} hint={t('er.oncallHint')}
        options={[['', t('er.nobody')], ...d.doctors.map((x): [string, string] => [x.id, x.name])]} />
      <h4 className="mb-2 mt-5 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('er.bays')}</h4>
      <ul className="divide-y divide-slate-100 rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700">
        {d.bays.map((b) => <li key={b.id} className="flex items-center gap-3 px-3 py-2 text-sm"><span className={`flex-1 ${b.active ? '' : 'text-slate-400 line-through'}`}>{b.name}</span>
          <Switch on={b.active} onChange={(on) => toggle(b.id, on)} label={t('er.inUse', { name: b.name })} /></li>)}
        {d.bays.length === 0 && <li className="px-3 py-3 text-sm text-slate-500">{t('er.noBays')}</li>}
      </ul>
      <form className="mt-3 flex items-end gap-2" onSubmit={(e) => { e.preventDefault(); add() }}>
        <div className="flex-1"><Field label={t('er.newBay')} maxLength={20} placeholder={t('er.newBayPh')} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} /></div>
        <Button kind="primary" icon={Plus} type="submit" disabled={submit.busy}>{t('er.addBay')}</Button>
      </form>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
