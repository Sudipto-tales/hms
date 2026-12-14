import { useQueryClient } from '@tanstack/react-query'
import { ClipboardList, FilePlus, FileText, FlaskRound, ScanLine, GitCommitHorizontal, History, Lock, PenLine, Save, Search, ShieldCheck, TriangleAlert, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { useLive } from '../appointments/appointments.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe, type Me } from '../session.ts'
import { RxDialog } from '../prescriptions/dialogs.tsx'
import { OrderDialog } from '../lab/dialogs.tsx'
import { StatusBadge } from '../lab/LabPage.tsx'
import { useOrdersOf } from '../lab/lab.ts'
import { OrderDialog as ImagingDialog } from '../radiology/dialogs.tsx'
import { StudyList } from '../radiology/PatientImaging.tsx'
import { useStudiesOf } from '../radiology/rad.ts'
import { bpHigh, checkVitals, draftOf, useCodes, useEncounter, useToday, type Draft, type Encounter, type Notes, type Visit, type Vitals } from './consult.ts'

const ST: Record<'signed' | 'open' | 'waiting', ['emerald' | 'sky' | 'amber', 'consult.st.signed' | 'consult.st.open' | 'consult.st.waiting']> = { signed: ['emerald', 'consult.st.signed'], open: ['sky', 'consult.st.open'], waiting: ['amber', 'consult.st.waiting'] }
const stateOf = (v: Visit) => (v.encounter?.status === 'signed' ? 'signed' : v.encounter ? 'open' : 'waiting')
const time = (iso: string) => new Date(iso).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Kolkata' })

/** demo pages-care renderConsult + encounterHTML. */
export default function ConsultPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.consult')]]
  if (!can(me, 'encounter:read')) return <Page title={t('hshell.consult')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.consult')} sub={t('consult.sub')} crumbs={crumbs}><Loaded me={me} /></Page>
}

function Loaded({ me }: { me: Me }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const mine = can(me, 'encounter:write')
  const q = useToday(mine)
  const [params, setParams] = useSearchParams()
  const [opening, setOpening] = useState('')
  useLive('/appointments/stream', ['encounters', 'today'], can(me, 'appointment:read') && 'appointments' in me.modules)
  const list = q.data?.visits ?? []
  const picked = params.get('appt') ?? (list.find((v) => stateOf(v) === 'open') ?? list.find((v) => stateOf(v) === 'waiting') ?? list[0])?.appointmentId ?? ''
  const visit = list.find((v) => v.appointmentId === picked)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>

  const open = async (v: Visit) => {
    if (opening) return
    setOpening(v.appointmentId)
    try {
      await hospital.post('/encounters', { appointmentId: v.appointmentId })
      await queries.invalidateQueries({ queryKey: ['encounters', 'today'] })
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', TriangleAlert)
    } finally {
      setOpening('')
    }
  }

  return (
    <div className="fade-in grid gap-5 lg:grid-cols-[300px_minmax(0,1fr)]">
      <aside className={`${CARD} self-start`}>
        <CardHead title={t(mine ? 'consult.mine' : 'consult.all')} sub={t('consult.openN', { n: list.filter((x) => stateOf(x) !== 'signed').length })} />
        <ul className="max-h-[70vh] divide-y divide-slate-100 overflow-y-auto thin-scroll dark:divide-slate-800">
          {list.map((x) => {
            const [tone, label] = ST[stateOf(x)]
            return (
              <li key={x.appointmentId}>
                <button type="button" onClick={() => setParams({ appt: x.appointmentId }, { replace: true })}
                  className={`flex w-full items-center gap-3 px-4 py-3 text-left transition ${x.appointmentId === picked ? 'bg-teal-50 dark:bg-teal-500/10' : 'hover:bg-slate-50 dark:hover:bg-slate-800/40'}`}>
                  <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-full text-[11px] font-bold ${TONES[x.patient.sex === 'F' ? 'rose' : 'sky']}`}>{initials(x.patient.name)}</span>
                  <span className="min-w-0 flex-1"><span className="block truncate text-sm font-medium">{x.patient.name}</span><span className="block truncate text-xs text-slate-500">{time(x.startsAt)}{x.token ? ` · #${String(x.token).padStart(2, '0')}` : ''} · {mine ? x.patient.mrn : x.doctor}</span></span>
                  <Badge tone={tone}>{t(label)}</Badge>
                </button>
              </li>
            )
          })}
        </ul>
        {list.length === 0 && <p className="px-4 py-6 text-center text-sm text-slate-500">{t('consult.noneYet')}</p>}
      </aside>
      {!visit ? <div className={CARD}><Empty icon={ClipboardList} title={t('consult.none')} text={t('consult.noneText')} /></div>
        : visit.encounter ? <Workspace key={visit.encounter.id} id={visit.encounter.id} />
        : <div className={`${CARD} p-6`}>
            <p className="font-semibold">{visit.patient.name}</p>
            <p className="mt-1 text-sm text-slate-500">{visit.patient.mrn} · {time(visit.startsAt)} · {visit.doctor}</p>
            <div className="mt-4">
              {visit.doctorId === q.data.me && q.data.canWrite
                ? visit.status === 'checked_in'
                  ? <Note tone="amber" icon={TriangleAlert}>{t('consult.callFirst')} <Link className="font-semibold underline" to="/appointments/queue">{t('hshell.queue')}</Link></Note>
                  : <Button kind="primary" icon={ClipboardList} disabled={!!opening} onClick={() => void open(visit)}>{t('consult.start')}</Button>
                : <p className="text-sm text-slate-500">{t('consult.notStarted')}</p>}
            </div>
          </div>}
    </div>
  )
}

function Workspace({ id }: { id: string }) {
  const q = useEncounter(id)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  return <Encounter key={`${q.data.id}.${q.data.rev}.${q.data.status}`} e={q.data} />
}

function Encounter({ e }: { e: Encounter }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const save = useSubmit()
  const [d, setD] = useState<Draft>(() => draftOf(e))
  const [rev, setRev] = useState(e.rev)
  const [dirty, setDirty] = useState(false)
  const [dxq, setDxq] = useState('')
  const [dialog, setDialog] = useState<'sign' | 'addendum' | 'rx' | 'lab' | 'imaging' | null>(null)
  const me = useMe()
  const prescribe = (e.canEdit || e.canAddendum) && 'prescriptions' in me.modules && can(me, 'prescription:write')
  const labOn = 'lab' in me.modules && can(me, 'lab:read')
  const orderLab = (e.canEdit || e.canAddendum) && 'lab' in me.modules && can(me, 'lab:order')
  const labs = useOrdersOf('encounter', e.id, labOn)
  const imagingOn = 'radiology' in me.modules && can(me, 'rad:read')
  const studies = useStudiesOf('encounter', e.id, imagingOn)
  const orderImaging = (e.canEdit || e.canAddendum) && 'radiology' in me.modules && can(me, 'rad:order')
  const codes = useCodes(useDebounced(dxq))
  const signed = e.status === 'signed'
  const ro = !e.canEdit
  const p = e.patient
  const f = save.fields

  // Leaving with unsaved notes asks first.
  useEffect(() => {
    if (!dirty) return
    const warn = (ev: BeforeUnloadEvent) => ev.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const setV = (k: keyof Vitals, v: string) => { setD({ ...d, vitals: { ...d.vitals, [k]: v } }); setDirty(true) }
  const setN = (k: keyof Notes, v: string) => { setD({ ...d, notes: { ...d.notes, [k]: v } }); setDirty(true) }
  const addDx = (code: string, title: string) => {
    if (!d.diagnoses.some((x) => x.code === code)) setD({ ...d, diagnoses: [...d.diagnoses, { code, title, kind: 'provisional' }] })
    setDxq('')
    setDirty(true)
  }
  const dropDx = (i: number) => { setD({ ...d, diagnoses: d.diagnoses.filter((_, j) => j !== i) }); setDirty(true) }
  const body = () => ({ rev, vitals: d.vitals, notes: d.notes, diagnoses: d.diagnoses.map(({ code, kind }) => ({ code, kind })) })
  const checked = () => {
    const bad = checkVitals(d.vitals)
    if (Object.keys(bad).length) { save.fail(Object.fromEntries(Object.entries(bad).map(([k, v]) => [k, t(v as 'common.required')]))); return false }
    return true
  }
  const saveDraft = () => {
    if (!checked()) return
    void save.run(async () => {
      const r = await hospital.put<{ rev: number }>(`/encounters/${e.id}`, body())
      setRev(r.rev)
      setDirty(false)
      toast(t('consult.saved'), p.name, 'sky', Save)
    })
  }
  const askSign = () => {
    if (!d.diagnoses.length) return toast(t('consult.dxFirst'), t('consult.dxFirstText'), 'amber', TriangleAlert)
    if (checked()) setDialog('sign')
  }

  const vit = (k: keyof Vitals, unit: string, ph: string) => {
    const err = f[`vitals.${k}`]
    return (
      <label className="block"><span className="mb-1 block text-xs text-slate-500">{t(`consult.vitals.${k}`)}</span>
        <div className="relative"><input value={d.vitals[k]} onChange={(ev) => setV(k, ev.target.value)} placeholder={ph} disabled={ro} inputMode="decimal" maxLength={7}
          className={`field !h-9 pr-12 tabular-nums ${err ? 'invalid' : ''}`} aria-invalid={!!err} /><span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-[11px] text-slate-400">{unit}</span></div>
        {err && <span className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{err}</span>}
      </label>
    )
  }
  const sec = (k: keyof Notes, ph: string) => (
    <TextArea label={t(`consult.notes.${k}`)} rows={2} value={d.notes[k]} onChange={(ev) => setN(k, ev.target.value)} placeholder={ph} disabled={ro} maxLength={4000} error={f[`notes.${k}`]} />
  )
  const list = codes.data?.codes ?? []

  return (
    <div className="space-y-5">
      <div className={`${CARD} flex flex-wrap items-center gap-4 p-5`}>
        <span className={`grid h-12 w-12 shrink-0 place-items-center rounded-full text-sm font-bold ${TONES[p.sex === 'F' ? 'rose' : 'sky']}`}>{initials(p.name)}</span>
        <div className="min-w-0 flex-1"><h3 className="text-lg font-semibold">{p.name}</h3>
          <p className="text-sm text-slate-500">{[p.mrn, p.age != null ? t('consult.yrs', { n: p.age }) : '', t(`consult.sex.${p.sex as 'M' | 'F' | 'O'}`), e.doctor].filter(Boolean).join(' · ')}</p>
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {p.allergies ? <Badge tone="rose" icon={TriangleAlert}>{t('consult.allergy', { what: p.allergies })}</Badge> : <Badge tone="slate">{t('consult.noAllergy')}</Badge>}
            <Badge tone="slate" icon={History}>{t('consult.previous', { count: e.past.length })}</Badge>
          </div></div>
        <div className="flex flex-wrap gap-2">
          <Link to={`/patients?open=${p.id}`} className="inline-flex h-9 items-center gap-1.5 rounded-xl px-3.5 text-sm font-semibold text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"><History className="h-4 w-4" />{t('consult.history')}</Link>
          {signed && <Badge tone="emerald" icon={Lock}>{t('consult.signedV', { v: e.version })}</Badge>}
        </div>
      </div>

      <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('consult.vitalsTitle')}</h3>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">{vit('bp', 'mmHg', '120/80')}{vit('pulse', 'bpm', '72')}{vit('temp', '°F', '98.6')}{vit('spo2', '%', '98')}{vit('weight', 'kg', '70')}</div>
        {bpHigh(d.vitals.bp) && <div className="mt-3"><Note tone="amber" icon={TriangleAlert}>{t('consult.bpHigh', { bp: d.vitals.bp })}</Note></div>}
      </div>

      <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('consult.notesTitle')}</h3>
        <div className="grid gap-4 md:grid-cols-2">{sec('complaint', t('consult.ph.complaint'))}{sec('history', t('consult.ph.history'))}{sec('exam', t('consult.ph.exam'))}{sec('plan', t('consult.ph.plan'))}</div>
      </div>

      <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('consult.dx')} <span className="text-xs font-normal text-slate-400">ICD-10</span></h3>
        <div className="flex flex-wrap gap-2">
          {d.diagnoses.map((x, i) => (
            <span key={x.code} className="inline-flex items-center gap-1.5 rounded-lg bg-teal-50 px-2.5 py-1 text-sm text-teal-800 dark:bg-teal-500/10 dark:text-teal-200">
              <span className="font-mono text-xs">{x.code}</span>{x.title}
              {!ro && <button type="button" className="opacity-60 hover:opacity-100" onClick={() => dropDx(i)} aria-label={t('consult.removeDx', { code: x.code })}><X className="h-3.5 w-3.5" /></button>}
            </span>
          ))}
          {d.diagnoses.length === 0 && <span className="text-sm text-slate-400">{t('consult.noDx')}</span>}
        </div>
        {f.diagnoses && <p className="mt-2 text-xs font-medium text-rose-600 dark:text-rose-400">{f.diagnoses}</p>}
        {!ro && (
          <div className="relative mt-3 max-w-md">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input className="field !pl-9" placeholder={t('consult.dxSearch')} aria-label={t('consult.dxSearch')} value={dxq} maxLength={60} onChange={(ev) => setDxq(ev.target.value)} />
            {dxq.trim().length >= 2 && codes.data && (
              <ul className="absolute z-10 mt-1 w-full overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xl dark:border-slate-700 dark:bg-slate-800">
                {list.slice(0, 6).map((c) => <li key={c.code}><button type="button" className="flex w-full gap-2 px-3 py-2 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-700" onClick={() => addDx(c.code, c.title ?? '')}><span className="w-14 font-mono text-xs text-slate-400">{c.code}</span>{c.title}</button></li>)}
                {list.length === 0 && <li className="px-3 py-2 text-sm text-slate-500">{t('consult.noMatch')}</li>}
              </ul>
            )}
          </div>
        )}
      </div>

      {signed && (
        <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('consult.versions')}</h3>
          <ol className="space-y-2 text-sm">
            <li className="flex items-center gap-2"><GitCommitHorizontal className="h-4 w-4 text-slate-400" /><b>v1</b> {t('consult.signedWhat')} · <span className="text-slate-500">{e.signedBy}, {e.signedAt ? fmtDate(e.signedAt.slice(0, 10)) : ''} {e.signedAt ? time(e.signedAt) : ''}</span></li>
            {e.addenda.map((a) => (
              <li key={a.version} className="flex items-start gap-2"><GitCommitHorizontal className="mt-0.5 h-4 w-4 shrink-0 text-slate-400" /><span><b>v{a.version}</b> {t('consult.addendumWhat')} <span className="text-slate-500">· {a.by}, {fmtDate(a.at.slice(0, 10))} {time(a.at)}</span><span className="mt-0.5 block whitespace-pre-line text-slate-700 dark:text-slate-200">{a.body}</span></span></li>
            ))}
          </ol>
          <p className="mt-2 text-xs text-slate-500">{t('consult.neverOverwritten')}</p>
        </div>
      )}

      {labOn && !!labs.data?.items.length && (
        <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('lab.inConsult')}</h3>
          <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
            {labs.data.items.map((x) => (
              <li key={x.id} className="flex items-center gap-3 py-2.5"><span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES.violet}`}><FlaskRound className="h-4 w-4" /></span>
                <div className="flex-1"><p className="font-medium">{x.name}</p><p className="text-xs text-slate-500">{x.number}{x.orderedBy && ` · ${x.orderedBy}`}</p></div><StatusBadge status={x.status} /></li>
            ))}
          </ul>
        </div>
      )}

      {imagingOn && !!studies.data?.orders.length && <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('rad.inConsult')}</h3><StudyList by="encounter" id={e.id} /></div>}

      {e.past.length > 0 && (
        <div className={`${CARD} p-5`}><h3 className="mb-3 font-semibold">{t('consult.pastTitle')}</h3>
          <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
            {e.past.slice(0, 5).map((x) => (
              <li key={x.id} className="flex flex-wrap items-center gap-2 py-2"><span className="w-24 text-slate-500">{fmtDate(x.at.slice(0, 10))}</span><span className="flex-1">{x.diagnoses.map((y) => `${y.code} ${y.title}`).join(', ') || '—'}</span><span className="text-xs text-slate-500">{x.doctor}</span></li>
            ))}
          </ul>
        </div>
      )}

      {save.error && <Note tone="rose" icon={TriangleAlert}>{save.error}</Note>}
      {(e.canEdit || e.canAddendum) && (
        <div className="sticky bottom-3 z-10 flex flex-wrap items-center justify-end gap-2 rounded-2xl border border-slate-200 bg-white/90 p-3 shadow-lg backdrop-blur dark:border-slate-700 dark:bg-slate-900/90">
          {orderImaging && <Button icon={ScanLine} onClick={() => setDialog('imaging')}>{t('rad.orderImaging')}</Button>}
          {orderLab && <Button icon={FlaskRound} onClick={() => setDialog('lab')}>{t('lab.orderTest')}</Button>}
          {prescribe && <Button icon={FileText} onClick={() => setDialog('rx')}>{t('rx.write')}</Button>}
          {e.canAddendum
            ? <Button icon={FilePlus} onClick={() => setDialog('addendum')}>{t('consult.addAddendum')}</Button>
            : <><Button icon={Save} disabled={save.busy} onClick={saveDraft}>{t('consult.saveDraft')}</Button><Button kind="primary" icon={PenLine} disabled={save.busy} onClick={askSign}>{t('consult.sign')}</Button></>}
        </div>
      )}
      {!e.canEdit && !signed && <Note tone="sky" icon={ShieldCheck}>{t('consult.readOnly', { doctor: e.doctor })}</Note>}
      {dialog === 'sign' && <SignDialog e={e} body={body()} onClose={() => setDialog(null)} onDone={() => { setDirty(false); void queries.invalidateQueries({ queryKey: ['encounters'] }) }} />}
      {dialog === 'addendum' && <AddendumDialog e={e} onClose={() => setDialog(null)} />}
      {dialog === 'imaging' && <ImagingDialog patient={e.patient} encounterId={e.id} onClose={() => setDialog(null)} />}
      {dialog === 'lab' && <OrderDialog patient={e.patient} encounterId={e.id} onClose={() => setDialog(null)} />}
      {dialog === 'rx' && <RxDialog patient={e.patient} encounterId={e.id} diagnosis={d.diagnoses.map((x) => `${x.title} (${x.code})`).join(', ').slice(0, 200)} onClose={() => setDialog(null)} />}
    </div>
  )
}

function SignDialog({ e, body, onClose, onDone }: { e: Encounter; body: object; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const send = () => void submit.run(async () => {
    await hospital.post(`/encounters/${e.id}/sign`, body)
    toast(t('consult.signedToast'), t('consult.signedToastText', { name: e.patient.name }), 'emerald', Lock)
    onDone()
    onClose()
  })
  return (
    <Modal title={t('consult.signTitle')} icon={PenLine} ok={t('consult.sign')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('consult.signText')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={TriangleAlert}>{submit.error}</Note></div>}
    </Modal>
  )
}

function AddendumDialog({ e, onClose }: { e: Encounter; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [text, setText] = useState('')
  const send = () => {
    if (!text.trim()) return submit.fail({ body: t('common.required') })
    void submit.run(async () => {
      const r = await hospital.post<{ version: number }>(`/encounters/${e.id}/addenda`, { key, body: text })
      void queries.invalidateQueries({ queryKey: ['encounters'] })
      toast(t('consult.addendumSaved'), `v${r.version}`, 'teal', FilePlus)
      onClose()
    })
  }
  return (
    <Modal title={t('consult.addAddendum')} sub={t('consult.addendumSub', { name: e.patient.name, v: e.version + 1 })} icon={FilePlus} ok={t('consult.addAddendum')} submit={submit} onSubmit={send} onClose={onClose}>
      <TextArea label={t('consult.addendum')} required rows={4} maxLength={4000} value={text} onChange={(ev) => setText(ev.target.value)} placeholder={t('consult.addendumPh')} error={submit.fields.body} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={TriangleAlert}>{submit.error}</Note></div>}
    </Modal>
  )
}
