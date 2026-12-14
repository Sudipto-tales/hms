import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, CircleX, Users } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { BLOOD, ID_KINDS, PAYERS, blank, check, digits, formOf, mobileOk, todayIn, usePatient, type Form, type Match, type Patient } from './patients.ts'

/** demo pages-care renderRegister; the same form edits a record (no consent or "after saving" there). */
export default function RegisterPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const { id } = useParams()
  const title = t(id ? 'patients.editTitle' : 'patients.registerTitle')
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.patients'), '/patients'], [title]]
  if (!can(me, id ? 'patient:update' : 'patient:create')) return <Page title={title} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={title} sub={id ? undefined : t('patients.registerSub')} crumbs={crumbs}>{id ? <Edit id={id} /> : <PatientForm />}</Page>
}

function Edit({ id }: { id: string }) {
  const q = usePatient(id)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  return <PatientForm editing={q.data} />
}

type Next = 'list' | 'another'

function PatientForm({ editing }: { editing?: Patient }) {
  const { t } = useTranslation()
  const { name: hospitalName } = useHospital()
  const navigate = useNavigate()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [key, setKey] = useState(() => crypto.randomUUID())
  const [f, setF] = useState<Form>(editing ? formOf(editing) : blank)
  const [consent, setConsent] = useState({ care: false, share: true, marketing: false })
  const [next, setNext] = useState<Next>('list')
  const [duplicate, setDuplicate] = useState(false)
  const set = (k: keyof Form) => (e: { target: { value: string } }) => { setF({ ...f, [k]: e.target.value }); if (k === 'phone' || k === 'name' || k === 'dob') setDuplicate(false) }
  const phone = digits(f.phone).slice(-10)
  const dup = useQuery({
    queryKey: ['patients', 'dup', phone], enabled: !editing && mobileOk(f.phone),
    queryFn: () => hospital.get<{ matches: Match[] }>(`/patients/duplicates?phone=${phone}`),
  })
  const send = (e: FormEvent, confirm = false) => {
    e.preventDefault()
    const errs = check(f, todayIn(), !!editing)
    const shown: Record<string, string> = Object.fromEntries(Object.entries(errs).map(([k, v]) => [k, t(v)]))
    if (!editing && !consent.care) shown.consent = t('patients.err.consent')
    if (Object.keys(shown).length) return submit.fail(shown)
    const body = { ...f, idType: f.idType || 'none', idNumber: f.idType ? f.idNumber : '' }
    void submit.run(async () => {
      if (editing) {
        await hospital.put(`/patients/${editing.id}`, { ...body, version: editing.version })
        await queries.invalidateQueries({ queryKey: ['patients'] })
        toast(t('patients.saved'), f.name, 'teal', Check)
        navigate('/patients')
        return
      }
      const r = await hospital.post<{ id: string; mrn: string }>('/patients', { ...body, key, consent, confirmDuplicate: confirm })
      await queries.invalidateQueries({ queryKey: ['patients'] })
      toast(t('patients.registeredOk'), t('patients.registeredText', { name: f.name, mrn: r.mrn }), 'teal', Check)
      if (next === 'list') return navigate('/patients', { state: { flash: r.id } })
      setF(blank)
      setConsent({ care: false, share: true, marketing: false })
      setKey(crypto.randomUUID())
      setDuplicate(false)
    }, (err) => {
      if (err.code === 'duplicate') { setDuplicate(true); return true }
    })
  }
  const matches = dup.data?.matches ?? []
  const fe = submit.fields
  return (
    <form ref={submit.form} onSubmit={send} noValidate className="fade-in grid gap-5 lg:grid-cols-3">
      <div className="space-y-5 lg:col-span-2">
        <section className={`${CARD} p-5`}>
          <h3 className="mb-1 font-semibold">{t('patients.identity')}</h3>
          <p className="mb-4 text-xs text-slate-500">{t('patients.identityText', { hospital: hospitalName })}</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('patients.name')} required maxLength={100} placeholder={t('patients.namePh')} value={f.name} onChange={set('name')} error={fe.name} />
            <Field label={t('patients.mobile')} required type="tel" maxLength={16} placeholder={t('patients.mobilePh')} hint={t('patients.mobileHint')} value={f.phone} onChange={set('phone')} error={fe.phone} />
            <Field label={t('patients.dob')} type="date" max={todayIn()} value={f.dob} onChange={set('dob')} error={fe.dob} />
            <Select label={t('patients.sex')} required value={f.sex} onChange={set('sex')} error={fe.sex} options={[['', t('patients.select')], ['F', t('patients.sexes.F')], ['M', t('patients.sexes.M')], ['O', t('patients.sexes.O')]]} />
            <Select label={t('patients.blood')} value={f.blood} onChange={set('blood')} error={fe.blood} options={[['', t('patients.unknown')], ...BLOOD.map((b): [string, string] => [b, b])]} />
            <Select label={t('patients.idProof')} value={f.idType} onChange={(e) => setF({ ...f, idType: e.target.value, idNumber: '' })} error={fe.idType} options={[['', t('patients.ids.none')], ...ID_KINDS.map((k): [string, string] => [k, t(`patients.ids.${k}`)])]} />
            {f.idType && <Field label={t('patients.idNumber')} mono maxLength={20} value={f.idNumber} onChange={set('idNumber')} error={fe.idNumber}
              placeholder={editing?.idProof?.kind === f.idType ? `•••• ${editing.idProof.last4}` : ''} hint={t(f.idType === 'aadhaar' ? 'patients.aadhaarHint' : editing?.idProof?.kind === f.idType ? 'patients.keepIdHint' : 'patients.idHint')} />}
            <Field label={t('patients.address')} full maxLength={300} placeholder={t('patients.addressPh')} value={f.address} onChange={set('address')} error={fe.address} />
          </div>
        </section>
        <section className={`${CARD} p-5`}>
          <h3 className="mb-4 font-semibold">{t('patients.emergency')}</h3>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('patients.kinName')} maxLength={100} placeholder={t('patients.kinPh')} value={f.kinName} onChange={set('kinName')} error={fe.kinName} />
            <Field label={t('patients.kinPhone')} type="tel" maxLength={16} value={f.kinPhone} onChange={set('kinPhone')} error={fe.kinPhone} />
            <Field label={t('patients.kinRelation')} maxLength={30} placeholder={t('patients.kinRelationPh')} value={f.kinRelation} onChange={set('kinRelation')} error={fe.kinRelation} />
            <Field label={t('patients.allergiesKnown')} maxLength={300} placeholder={t('patients.allergiesPh')} value={f.allergies} onChange={set('allergies')} error={fe.allergies} />
            <Field label={t('patients.chronic')} maxLength={300} placeholder={t('patients.chronicPh')} value={f.chronic} onChange={set('chronic')} error={fe.chronic} />
          </div>
        </section>
        <section className={`${CARD} p-5`}>
          <h3 className="mb-4 font-semibold">{t('patients.insurance')} <span className="text-xs font-normal text-slate-400">{t('patients.optional')}</span></h3>
          <div className="grid gap-4 sm:grid-cols-2">
            <Select label={t('patients.payer')} value={f.payer} onChange={set('payer')} error={fe.payer}
              options={[['', t('patients.selfPay')], ...[...new Set([...PAYERS, f.payer].filter(Boolean))].map((p): [string, string] => [p, p])]} />
            <Field label={t('patients.policy')} mono maxLength={40} value={f.policy} onChange={set('policy')} error={fe.policy} />
          </div>
        </section>
      </div>
      <div className="space-y-5">
        {!editing && (
          <>
            <section className={`${CARD} p-5`}>
              <h3 className="mb-3 font-semibold">{t('patients.consentTitle')}</h3>
              <p className="mb-3 text-[13px] text-slate-500 dark:text-slate-400">{t('patients.consentText', { hospital: hospitalName })}</p>
              <label className="mb-2 flex items-start gap-2 text-sm"><input type="checkbox" name="consent" className={`mt-0.5 h-4 w-4 accent-teal-600 ${fe.consent ? 'invalid' : ''}`} checked={consent.care} onChange={(e) => setConsent({ ...consent, care: e.target.checked })} aria-describedby="consent-err" /> {t('patients.purposes.care')}</label>
              <label className="mb-2 flex items-start gap-2 text-sm"><input type="checkbox" name="share" className="mt-0.5 h-4 w-4 accent-teal-600" checked={consent.share} onChange={(e) => setConsent({ ...consent, share: e.target.checked })} /> {t('patients.purposes.share')}</label>
              <label className="flex items-start gap-2 text-sm"><input type="checkbox" name="mkt" className="mt-0.5 h-4 w-4 accent-teal-600" checked={consent.marketing} onChange={(e) => setConsent({ ...consent, marketing: e.target.checked })} /> {t('patients.purposes.marketing')}</label>
              {fe.consent && <span id="consent-err" className="mt-2 block text-xs text-rose-600">{fe.consent}</span>}
            </section>
            <section className={`${CARD} p-5`}>
              <h3 className="mb-3 font-semibold">{t('patients.after')}</h3>
              <label className="mb-2 flex items-center gap-2 text-sm"><input type="radio" name="next" value="list" className="h-4 w-4 accent-teal-600" checked={next === 'list'} onChange={() => setNext('list')} /> {t('patients.afterList')}</label>
              <label className="flex items-center gap-2 text-sm"><input type="radio" name="next" value="another" className="h-4 w-4 accent-teal-600" checked={next === 'another'} onChange={() => setNext('another')} /> {t('patients.afterAnother')}</label>
            </section>
          </>
        )}
        {!editing && matches.length > 0 && (
          <Note tone="amber" icon={Users}>
            {duplicate ? <b>{t('patients.dupExact')}</b> : t('patients.dupPhone')}{' '}
            {matches.map((m) => `${m.name} (${m.mrn})`).join(', ')}.
            {duplicate && <button type="button" disabled={submit.busy} className="ml-1 font-semibold underline" onClick={(e) => send(e, true)}>{t('patients.registerAnyway')}</button>}
          </Note>
        )}
        {!editing && duplicate && matches.length === 0 && <Note tone="amber" icon={Users}><b>{t('patients.dupExact')}</b> <button type="button" disabled={submit.busy} className="font-semibold underline" onClick={(e) => send(e, true)}>{t('patients.registerAnyway')}</button></Note>}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
        <div className="flex gap-2">
          <Link to="/patients" className="inline-flex h-10 flex-1 items-center justify-center rounded-xl px-4 text-sm font-semibold text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800">{t('common.cancel')}</Link>
          <button type="submit" disabled={submit.busy} className="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-xl bg-teal-600 px-4 text-sm font-semibold text-white hover:bg-teal-700 disabled:cursor-not-allowed disabled:opacity-50"><Check className="h-4 w-4" />{t(editing ? 'patients.save' : 'patients.registerBtn')}</button>
        </div>
      </div>
    </form>
  )
}
