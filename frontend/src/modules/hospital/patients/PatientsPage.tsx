import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarPlus, GitMerge, Receipt, CircleX, Eye, ExternalLink, FileText, Paperclip, Trash2, FileWarning, Link2, Pencil, Printer, Rotate3d, Search, ShieldCheck, User, UserPlus, Users } from 'lucide-react'
import { useRef, useState } from 'react'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Details, Note, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { PatientRx } from '../prescriptions/dialogs.tsx'
import { PatientLab } from '../lab/results.tsx'
import { StudyList } from '../radiology/PatientImaging.tsx'
import { usePatientVisits } from '../consult/consult.ts'
import { cardOf, cardUrl } from './card.ts'
import { HealthCard } from './HealthCard.tsx'
import { MergeDialog } from './MergeDialog.tsx'
import { live, toneOf, useCounts, usePatient, usePatients, type Filter, type Patient, type Purpose, type Row } from './patients.ts'

/** demo pages-care renderPatients. Last visit and doctor come with appointments (15). */
export default function PatientsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.patients')]]
  if (!can(me, 'patient:read')) return <Page title={t('hshell.patients')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.patients')} sub={t('patients.sub')} crumbs={crumbs}><Loaded /></Page>
}


function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const location = useLocation()
  const flash = (location.state as { flash?: string } | null)?.flash
  const [needle, setNeedle] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [params, setParams] = useSearchParams()
  const [open, setOpenState] = useState<string | null>(params.get('open'))
  const setOpen = (id: string | null) => { setOpenState(id); if (!id && params.has('open')) setParams({}, { replace: true }) }
  const q = usePatients(useDebounced(needle), filter)
  const c = useCounts()
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { patients } = q.data
  const n = (k: 'total' | 'thisMonth' | 'insured' | 'noConsent') => (c.data ? c.data[k].toLocaleString('en-IN') : '—')
  const branch = (id: string) => me.branches?.find((b) => b.id === id)?.name ?? '—'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Users} tone="teal" label={t('patients.tiles.all')} value={n('total')} />
        <Tile icon={UserPlus} tone="sky" label={t('patients.tiles.month')} value={n('thisMonth')} />
        <Tile icon={ShieldCheck} tone="emerald" label={t('patients.tiles.insured')} value={n('insured')} />
        <Tile icon={FileWarning} tone="amber" label={t('patients.tiles.noConsent')} value={n('noConsent')} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('patients.search')} className="adm-select w-full !pl-9" aria-label={t('patients.search')} maxLength={60} />
          </div>
          <select className="adm-select" value={filter} onChange={(e) => setFilter(e.target.value as Filter)} aria-label={t('patients.filter')}>
            <option value="all">{t('patients.filters.all')}</option>
            <option value="insured">{t('patients.filters.insured')}</option>
            <option value="noconsent">{t('patients.filters.noconsent')}</option>
          </select>
          <span className="flex-1" />
          {q.data.canRegister && <Link to="/patients/new" className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-teal-600 px-3.5 text-sm font-semibold text-white shadow-sm hover:bg-teal-700"><UserPlus className="h-4 w-4" />{t('patients.register')}</Link>}
        </div>
        <div className="thin-scroll overflow-x-auto">
          <table className="w-full min-w-[760px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('patients.cols.patient'), t('patients.cols.ageSex'), t('patients.cols.phone'), t('patients.cols.registered'), t('patients.cols.insurance'), ''].map((h, i) => <th key={i} scope="col" className={`${i === 0 ? 'pl-5 pr-3' : 'px-3'} py-3 font-semibold`}>{h}</th>)}
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {patients.map((p) => <PatientRow key={p.id} p={p} flash={p.id === flash} branch={branch(p.homeBranchId)} onOpen={() => setOpen(p.id)} />)}
            </tbody>
          </table>
          {patients.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500 dark:text-slate-400">{t(q.data.short ? 'patients.short' : needle || filter !== 'all' ? 'patients.noMatch' : 'patients.none')}</div>}
        </div>
        <div className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">{t('patients.footer', { count: patients.length })}</div>
      </div>
      {open && <PatientDialog id={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

function PatientRow({ p, flash, branch, onOpen }: { p: Row; flash: boolean; branch: string; onOpen: () => void }) {
  const { t } = useTranslation()
  return (
    <tr className={`cursor-pointer transition hover:bg-slate-50 dark:hover:bg-slate-800/40 ${flash ? 'row-flash' : ''}`} onClick={onOpen}>
      <td className="py-3 pl-5 pr-3 align-middle">
        <button type="button" className="flex items-center gap-3 text-left" onClick={(e) => { e.stopPropagation(); onOpen() }}>
          <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES[toneOf(p.sex)]}`}>{initials(p.name)}</span>
          <span className="min-w-0"><span className="block truncate font-medium text-slate-900 dark:text-white">{p.name}</span><span className="block truncate font-mono text-xs text-slate-500 dark:text-slate-400">{p.mrn}</span></span>
        </button>
      </td>
      <td className="px-3 py-3 align-middle">{p.age ?? '—'} · {p.sex}</td>
      <td className="px-3 py-3 align-middle"><span className="font-mono text-xs">•••• {p.phone}</span></td>
      <td className="px-3 py-3 align-middle">{fmtDate(p.registered)}<span className="block text-xs text-slate-400">{branch}</span></td>
      <td className="px-3 py-3 align-middle">{p.insurance ? <Badge tone="emerald" icon={ShieldCheck}>{p.insurance}</Badge> : <span className="text-xs text-slate-400">{t('patients.selfPay')}</span>}</td>
      <td className="py-3 pl-3 pr-5 text-right align-middle">{!p.consent && <Badge tone="amber" icon={FileWarning}>{t('patients.noConsent')}</Badge>}</td>
    </tr>
  )
}

/** demo openPatient, Overview tab; visits, prescriptions, lab and bills arrive with their steps. Opening it is audited. */
export function PatientDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const me = useMe()
  const q = usePatient(id)
  const [tab, setTab] = useState<'overview' | 'visits' | 'rx' | 'lab' | 'imaging' | 'files'>('overview')
  const [merging, setMerging] = useState(false)
  const p = q.data
  const sexName = (s: string) => t(`patients.sexes.${s as 'F' | 'M' | 'O'}`)
  if (!p) {
    return (
      <Modal title={t('patients.record')} icon={User} onClose={onClose} foot={false}>
        {q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}
      </Modal>
    )
  }
  const book = 'appointments' in me.modules && can(me, 'appointment:create')
  const rx = 'prescriptions' in me.modules && can(me, 'prescription:read')
  const lab = 'lab' in me.modules && can(me, 'lab:read')
  const imaging = 'radiology' in me.modules && can(me, 'rad:read')
  const visits = 'emr' in me.modules && can(me, 'encounter:read')
  const bill = 'billing' in me.modules && can(me, 'invoice:create')
  if (merging) return <MergeDialog from={p} onClose={() => setMerging(false)} />
  const foot = p.canEdit || book || bill || p.canMerge ? (
    <>
      {p.canMerge && <Button icon={GitMerge} onClick={() => setMerging(true)}>{t('merge.btn')}</Button>}
      {bill && <Button icon={Receipt} onClick={() => navigate(`/billing/patient/${p.id}`)}>{t('bills.new')}</Button>}
      {book && <Button icon={CalendarPlus} onClick={() => navigate(`/appointments?book=${p.id}`)}>{t('appts.bookBtn')}</Button>}
      {p.canEdit && <Button kind="primary" icon={Pencil} onClick={() => navigate(`/patients/${p.id}/edit`)}>{t('patients.edit')}</Button>}
    </>
  ) : false
  return (
    <Modal title={p.name} sub={`${p.mrn} · ${p.age != null ? t('patients.yrs', { age: p.age }) + ' · ' : ''}${sexName(p.sex)}`} icon={User} tone={toneOf(p.sex)} size="max-w-2xl" onClose={onClose} foot={foot}>
      {p.mergedInto ? <div className="mb-4"><Note tone="sky" icon={GitMerge}>{t('merge.merged')}</Note></div>
        : p.temporary && <div className="mb-4"><Note tone="amber" icon={FileWarning}>{t('merge.temporary')}</Note></div>}
      <div className="thin-scroll mb-4 overflow-x-auto"><Segmented label={t('patients.tabs.label')} value={tab} onChange={setTab} options={[['overview', t('patients.tabs.overview')], ...(visits ? [['visits', t('patients.tabs.visits')] as ['visits', string]] : []), ...(rx ? [['rx', t('rx.tab')] as ['rx', string]] : []), ...(lab ? [['lab', t('lab.tab')] as ['lab', string]] : []), ...(imaging ? [['imaging', t('rad.tab')] as ['imaging', string]] : []), ['files', t('patients.tabs.files')]]} /></div>
      {tab === 'files' ? <Files id={p.id} canEdit={p.canEdit} /> : tab === 'rx' ? <PatientRx id={p.id} /> : tab === 'lab' ? <PatientLab id={p.id} /> : tab === 'imaging' ? <StudyList by="patient" id={p.id} none /> : tab === 'visits' ? <Visits id={p.id} /> : <Overview p={p} />}
    </Modal>
  )
}

function Overview({ p }: { p: Patient }) {
  const { t } = useTranslation()
  const me = useMe()
  const sexName = (s: string) => t(`patients.sexes.${s as 'F' | 'M' | 'O'}`)
  return (
    <>
      <CardBlock p={p} />
      {!live(p, 'care') && <div className="mb-4"><Note tone="amber" icon={FileWarning}><b>{t('patients.consentMissing')}</b> {t('patients.consentMissingText')}</Note></div>}
      <Details items={[
        [t('patients.mrn'), <span key="mrn" className="font-mono">{p.mrn}</span>],
        [t('patients.ageSex'), `${p.age ?? '—'} / ${sexName(p.sex)}`],
        [t('patients.blood'), p.blood ?? '—'],
        [t('patients.phone'), p.phone],
        [t('patients.registered'), fmtDate(p.registered)],
        [t('patients.homeBranch'), me.branches?.find((b) => b.id === p.homeBranchId)?.name ?? '—'],
        [t('patients.insurance'), p.insurance ? `${p.insurance.payer}${p.insurance.policy ? ' · ' + p.insurance.policy : ''}` : t('patients.selfPay')],
        [t('patients.allergies'), p.allergies ? <span key="allergies" className="text-rose-600">{p.allergies}</span> : t('patients.noneKnown')],
        [t('patients.chronic'), p.chronic || '—'],
        [t('patients.idProof'), p.idProof ? `${t(`patients.ids.${p.idProof.kind}`)} •••• ${p.idProof.last4}` : '—'],
        [t('patients.kin'), p.kin ? `${p.kin.name}${p.kin.relation ? ` (${p.kin.relation})` : ''}${p.kin.phone ? ' · ' + p.kin.phone : ''}` : '—'],
        [t('patients.address'), p.address || '—'],
      ]} />
      <Consents id={p.id} consents={p.consents} canEdit={p.canEdit} />
    </>
  )
}

type FileRow = { id: string; name: string; type: string; size: number; uploadedAt: string }
const kb = (n: number) => (n < 1 << 20 ? `${Math.max(1, Math.round(n / 1024))} KB` : `${(n / (1 << 20)).toFixed(1)} MB`)

/** No demo screen for patient files (Doc i13 lists the tab): built from the kit. */
function Files({ id, canEdit }: { id: string; canEdit: boolean }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const input = useRef<HTMLInputElement>(null)
  const q = useQuery({ queryKey: ['patients', 'files', id], queryFn: () => hospital.get<{ files: FileRow[] }>(`/patients/${id}/files`) })
  const refresh = () => queries.invalidateQueries({ queryKey: ['patients', 'files', id] })
  const upload = (file: File | undefined) => {
    if (!file) return
    if (file.size > 10 << 20) return submit.fail({}, t('patients.files.tooBig'))
    void submit.run(async () => {
      await hospital.post(`/patients/${id}/files?name=${encodeURIComponent(file.name)}`, file)
      await refresh()
      toast(t('patients.files.added'), file.name, 'teal', Paperclip)
    })
  }
  const view = (f: FileRow) => void submit.run(async () => {
    const r = await hospital.get<{ url: string }>(`/patients/${id}/files/${f.id}`)
    window.open(r.url, '_blank', 'noopener')
  })
  const remove = (f: FileRow) => void submit.run(async () => {
    await hospital.del(`/patients/${id}/files/${f.id}`)
    await refresh()
    toast(t('patients.files.removed'), f.name, 'slate', Trash2)
  })
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  return (
    <div>
      {canEdit && (
        <>
          <input ref={input} type="file" accept="application/pdf,image/png,image/jpeg" className="hidden" aria-label={t('patients.files.choose')}
            onChange={(e) => { upload(e.target.files?.[0]); e.target.value = '' }} />
          <button type="button" disabled={submit.busy} onClick={() => input.current?.click()}
            className="mb-3 flex w-full items-center gap-3 rounded-xl border-2 border-dashed border-teal-200 bg-teal-50/50 p-3 text-left transition hover:border-teal-400 hover:bg-teal-50 disabled:opacity-50 dark:border-teal-500/30 dark:bg-teal-500/5">
            <span className="grid h-10 w-10 place-items-center rounded-xl bg-teal-600 text-white"><Paperclip className="h-5 w-5" /></span>
            <span className="flex-1 text-sm"><b className="text-teal-800 dark:text-teal-200">{t('patients.files.add')}</b><span className="block text-xs text-slate-500">{t('patients.files.addText')}</span></span>
          </button>
        </>
      )}
      {submit.error && <div className="mb-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {q.data.files.map((f) => (
          <li key={f.id} className="flex items-center gap-3 py-2.5">
            <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-lg ${TONES.sky}`}><FileText className="h-4 w-4" /></span>
            <div className="min-w-0 flex-1 text-sm"><p className="truncate font-medium">{f.name}</p><p className="text-xs text-slate-500">{fmtDate(f.uploadedAt)} · {kb(f.size)}</p></div>
            <Button icon={Eye} size="h-8 px-2.5" disabled={submit.busy} onClick={() => view(f)}>{t('patients.files.view')}</Button>
            {canEdit && <Button icon={Trash2} size="h-8 px-2.5" disabled={submit.busy} onClick={() => remove(f)}>{t('patients.files.remove')}</Button>}
          </li>
        ))}
        {q.data.files.length === 0 && <li className="py-6 text-center text-sm text-slate-500">{t('patients.files.none')}</li>}
      </ul>
    </div>
  )
}

function Consents({ id, consents, canEdit }: { id: string; consents: { purpose: Purpose; grantedAt: string; withdrawnAt: string | null }[]; canEdit: boolean }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const change = (purpose: Purpose, on: boolean) => void submit.run(async () => {
    if (on) await hospital.post(`/patients/${id}/consents/${purpose}`, {})
    else await hospital.del(`/patients/${id}/consents/${purpose}`)
    await queries.invalidateQueries({ queryKey: ['patients'] })
    toast(t(on ? 'patients.consentGiven' : 'patients.consentWithdrawn'), t(`patients.purposes.${purpose}`), on ? 'teal' : 'slate', ShieldCheck)
  })
  return (
    <section className="mt-5 border-t border-slate-100 pt-4 dark:border-slate-800">
      <h3 className="mb-2 text-sm font-semibold">{t('patients.consentTitle')}</h3>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {(['care', 'share', 'marketing'] as Purpose[]).map((purpose) => {
          const on = consents.find((c) => c.purpose === purpose && !c.withdrawnAt)
          const last = consents.find((c) => c.purpose === purpose)
          return (
            <li key={purpose} className="flex flex-wrap items-center gap-2 py-2 text-sm">
              <span className="flex-1">{t(`patients.purposes.${purpose}`)}
                <span className="block text-xs text-slate-500">{on ? t('patients.givenOn', { date: fmtDate(on.grantedAt) }) : last?.withdrawnAt ? t('patients.withdrawnOn', { date: fmtDate(last.withdrawnAt) }) : t('patients.notGiven')}</span>
              </span>
              {on ? <Badge tone="emerald" icon={ShieldCheck}>{t('patients.given')}</Badge> : <Badge tone="slate">{t('patients.notYet')}</Badge>}
              {canEdit && <Button size="h-8 px-3" disabled={submit.busy} onClick={() => change(purpose, !on)}>{t(on ? 'patients.withdraw' : 'patients.give')}</Button>}
            </li>
          )
        })}
      </ul>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </section>
  )
}

/** demo pages-extras cardBlock + cardActions: the card with Flip, Copy link, Open and Print. */
function CardBlock({ p }: { p: Patient }) {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const area = useRef<HTMLDivElement>(null)
  const [flipped, setFlipped] = useState(false)
  const token = useQuery({ queryKey: ['patients', 'card', p.id], queryFn: () => hospital.get<{ token: string }>(`/patients/${p.id}/card`), staleTime: Infinity })
  const d = cardOf(p, { hospital: name, branch: me.branches?.find((b) => b.id === p.homeBranchId)?.name ?? '' })
  const link = token.data ? cardUrl(d, token.data.token) : ''
  const copy = async () => {
    try { await navigator.clipboard.writeText(link); toast(t('card.linkCopied'), t('card.linkCopiedText'), 'teal', Link2) }
    catch { toast(t('card.copyFailed'), '', 'rose', CircleX) }
  }
  const print = () => {
    area.current?.classList.add('print-area')
    window.print()
    setTimeout(() => area.current?.classList.remove('print-area'), 500)
  }
  return (
    <div className="mb-5 rounded-2xl bg-gradient-to-b from-slate-50 to-transparent px-2 pb-2 pt-5 dark:from-slate-800/40">
      <div className="flex flex-col items-center">
        <div ref={area} className="pc-print-area flex w-full justify-center">
          {link ? <HealthCard d={d} link={link} flipped={flipped} onFlip={() => setFlipped(!flipped)} /> : token.isError ? <Failed onRetry={() => void token.refetch()} /> : <Loading />}
        </div>
        <div className="mt-3 flex flex-wrap justify-center gap-2">
          <Button icon={Rotate3d} size="h-8 px-3" onClick={() => setFlipped(!flipped)}>{t('card.flip')}</Button>
          <Button icon={Link2} size="h-8 px-3" disabled={!link} onClick={() => void copy()}>{t('card.copy')}</Button>
          <Button icon={ExternalLink} size="h-8 px-3" disabled={!link} onClick={() => window.open(link, '_blank', 'noopener')}>{t('card.open')}</Button>
          <Button icon={Printer} size="h-8 px-3" disabled={!link} onClick={print}>{t('card.print')}</Button>
        </div>
      </div>
    </div>
  )
}

/** The record's Visits tab: consultations, newest first (16a's list). */
function Visits({ id }: { id: string }) {
  const { t } = useTranslation()
  const q = usePatientVisits(id, true)
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  if (!q.data.encounters.length) return <p className="py-8 text-center text-sm text-slate-500">{t('patients.noVisits')}</p>
  return (
    <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
      {q.data.encounters.map((v) => (
        <li key={v.id} className="flex flex-wrap items-center gap-2 py-2.5"><span className="w-24 text-slate-500">{fmtDate(v.at.slice(0, 10))}</span>
          <span className="min-w-0 flex-1">{v.diagnoses.map((d) => `${d.code} ${d.title}`).join(', ') || '—'}<span className="block text-xs text-slate-500">{v.doctor}</span></span>
          <Badge tone={v.status === 'signed' ? 'emerald' : 'amber'}>{t(v.status === 'signed' ? 'patients.visitSigned' : 'patients.visitOpen')}</Badge></li>
      ))}
    </ul>
  )
}
