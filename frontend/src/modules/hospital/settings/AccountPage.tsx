import { useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, Building2, Check, CircleAlert, CircleDashed, CircleX, Eye, FileText, Files, Globe, Landmark, MapPin, Pencil, Plus, RefreshCw, Save, ShieldCheck, Upload, type LucideIcon } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { STATES } from '../../../lib/states.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, initials, TONES, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { OwnerCard, RecentCard } from './AccountCards.tsx'
import { BUSINESS, checks, DOC_TYPES, KINDS, MAX_DOC, required, useAccount, type Account, type Contact, type Kind, type Org, type Review } from './account.ts'

type Section = 'org' | 'contact' | 'bank'

/** Demo pages-admin renderAccount. */
export default function AccountPage() {
  const { t } = useTranslation()
  const me = useMe()
  const q = useAccount(can(me, 'settings:manage'))
  const crumbs: [string, string?][] = [[t('hshell.overview'), '/'], [t('acct.title')]]
  if (!can(me, 'settings:manage')) return <Page title={t('acct.title')} crumbs={crumbs}><NoAccess /></Page>
  return (
    <Page title={t('acct.title')} sub={t('acct.sub')} crumbs={crumbs}>
      {q.data ? <Loaded a={q.data} /> : <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>}
    </Page>
  )
}

function Loaded({ a }: { a: Account }) {
  const [editing, setEditing] = useState<Section | null>(null)
  const open = (s: Section | 'docs') => {
    if (s !== 'docs') setEditing(s)
    setTimeout(() => document.getElementById(`acc-${s}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' }), 60)
  }
  return (
    <div className="fade-in space-y-5">
      <Hero a={a} open={open} />
      <div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_380px]">
        <div className="space-y-5">
          <OrgSection a={a} editing={editing === 'org'} setEditing={setEditing} />
          <ContactSection a={a} editing={editing === 'contact'} setEditing={setEditing} />
          <BankSection a={a} editing={editing === 'bank'} setEditing={setEditing} />
        </div>
        <div className="space-y-5"><Docs a={a} /><OwnerCard /><RecentCard /></div>
      </div>
    </div>
  )
}

function Pill({ on, icon: Icon, children }: { on: boolean; icon: LucideIcon; children: ReactNode }) {
  const I = on ? Icon : CircleDashed
  return <span className={`inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-[11px] font-semibold ${on ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300' : 'bg-slate-100 text-slate-500 dark:bg-slate-800 dark:text-slate-400'}`}><I className="h-3 w-3" />{children}</span>
}

function Hero({ a, open }: { a: Account; open: (s: Section | 'docs') => void }) {
  const { t } = useTranslation()
  const { name, theme } = useHospital()
  const c = checks(a)
  const items: [Section | 'docs', string, LucideIcon, boolean][] = [['org', t('acct.org'), Building2, c.org], ['contact', t('acct.contact'), MapPin, c.contact], ['bank', t('acct.bank'), Landmark, c.bank], ['docs', t('acct.docs'), Files, c.docs]]
  const pct = c.verified ? 100 : Math.round(items.filter((i) => i[3]).length / items.length * 100)
  const R = 26, C = 2 * Math.PI * R
  return (
    <section className={`${CARD} overflow-hidden`}>
      <div className="relative h-28 bg-gradient-to-r from-teal-700 via-teal-600 to-sky-600 sm:h-32">
        <div className="absolute inset-0 opacity-25" style={{ backgroundImage: 'radial-gradient(rgba(255,255,255,.55) 1px,transparent 1px)', backgroundSize: '18px 18px' }} />
        <div className="absolute -right-12 -top-16 h-56 w-56 rounded-full bg-white/10" />
        <span className="absolute right-4 top-4 inline-flex items-center gap-1.5 rounded-full bg-white/15 px-3 py-1 font-mono text-xs text-white backdrop-blur"><Globe className="h-3.5 w-3.5" />{a.slug}.hms.com</span>
      </div>
      <div className="flex flex-wrap items-end gap-x-5 gap-y-4 px-5 pb-5 sm:px-6">
        <div className="relative -mt-10 shrink-0">
          <div className="grid h-20 w-20 place-items-center overflow-hidden rounded-2xl bg-white text-2xl font-extrabold text-teal-700 shadow-lg ring-4 ring-white dark:bg-slate-800 dark:text-teal-300 dark:ring-slate-900">
            {theme?.logoUrl ? <img src={theme.logoUrl} alt={t('acct.logo')} className="h-full w-full object-cover" /> : initials(a.org.displayName || name)}
          </div>
        </div>
        <div className="min-w-[220px] flex-1 pt-1">
          <h2 className="text-xl font-bold tracking-tight text-slate-900 dark:text-white">{a.org.legalName || name}</h2>
          <p className="text-sm text-slate-500 dark:text-slate-400">{a.org.displayName || name}{a.org.businessType && ` · ${t(`acct.types.${a.org.businessType as 'llp'}`)}`}</p>
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            <Pill on={!!a.org.pan} icon={BadgeCheck}>{t('acct.pan')}</Pill>
            <Pill on={!!a.org.gstin} icon={BadgeCheck}>{t('acct.gstRegistered')}</Pill>
            <Pill on={a.bank?.status === 'verified'} icon={Landmark}>{t('acct.bankVerified')}</Pill>
          </div>
        </div>
        <div className="flex items-center gap-3 rounded-2xl bg-slate-50 px-4 py-3 dark:bg-slate-800/60">
          <svg viewBox="0 0 64 64" className="h-14 w-14 -rotate-90" aria-hidden><circle cx="32" cy="32" r={R} fill="none" stroke="currentColor" strokeWidth="6" className="text-slate-200 dark:text-slate-700" />
            <circle cx="32" cy="32" r={R} fill="none" stroke="currentColor" strokeWidth="6" strokeLinecap="round" className={`${pct === 100 ? 'text-emerald-500' : 'text-teal-500'} transition-all duration-700`} strokeDasharray={C} strokeDashoffset={C * (1 - pct / 100)} /></svg>
          <div><p className="text-lg font-bold tabular-nums text-slate-900 dark:text-white">{pct}%</p><p className="text-xs text-slate-500 dark:text-slate-400">{t(pct === 100 ? 'acct.allVerified' : 'acct.complete')}</p></div>
        </div>
      </div>
      <div className="grid grid-cols-2 gap-px border-t border-slate-100 bg-slate-100 sm:grid-cols-4 dark:border-slate-800 dark:bg-slate-800">
        {items.map(([k, l, Icon, done]) => (
          <button key={k} type="button" onClick={() => open(k)} className="group flex items-center gap-2.5 bg-white px-4 py-3 text-left transition hover:bg-slate-50 dark:bg-slate-900 dark:hover:bg-slate-800/60">
            <span className={`grid h-7 w-7 shrink-0 place-items-center rounded-full ${done ? 'bg-emerald-500 text-white' : 'bg-amber-100 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'}`}>{done ? <Check className="h-3.5 w-3.5" /> : <Icon className="h-3.5 w-3.5" />}</span>
            <span className="min-w-0"><span className="block truncate text-[13px] font-semibold text-slate-800 dark:text-slate-100">{l}</span><span className={`block text-[11px] ${done ? 'text-emerald-600' : 'text-amber-600'}`}>{t(done ? 'acct.done' : 'acct.action')}</span></span>
          </button>
        ))}
      </div>
    </section>
  )
}

function Frame({ id, icon: Icon, tone, title, sub, status, editing, onEdit, children }: { id: Section; icon: LucideIcon; tone: Tone; title: string; sub: string; status: ReactNode; editing: boolean; onEdit: () => void; children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <section id={`acc-${id}`} className={`${CARD} scroll-mt-24 overflow-hidden transition ${editing ? 'ring-2 ring-teal-500/40' : ''}`}>
      <header className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-4 sm:px-6 dark:border-slate-800">
        <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
        <div className="min-w-0 flex-1"><div className="flex flex-wrap items-center gap-2"><h3 className="font-semibold text-slate-900 dark:text-white">{title}</h3>{status}</div><p className="text-xs text-slate-500 dark:text-slate-400">{sub}</p></div>
        {!editing && <Button icon={Pencil} size="h-8 px-3" onClick={onEdit}>{t('hset.edit')}</Button>}
      </header>
      {children}
    </section>
  )
}

function FormFoot({ submit, onCancel, icon, label }: { submit: ReturnType<typeof useSubmit>; onCancel: () => void; icon: LucideIcon; label: string }) {
  const { t } = useTranslation()
  const Icon = icon
  return (
    <>
      {submit.error && <div className="px-5 pb-4 sm:px-6"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      <div className="flex flex-wrap justify-end gap-2 border-t border-slate-100 bg-slate-50/60 px-5 py-4 sm:px-6 dark:border-slate-800 dark:bg-slate-800/30">
        <Button size="h-10 px-4" onClick={onCancel}>{t('common.cancel')}</Button>
        <button type="submit" disabled={submit.busy} className="inline-flex h-10 items-center gap-1.5 rounded-xl bg-teal-600 px-4 text-sm font-semibold text-white shadow-sm hover:bg-teal-700 disabled:opacity-50"><Icon className="h-4 w-4" />{label}</button>
      </div>
    </>
  )
}

function Kv({ label, value, mono, full }: { label: string; value: ReactNode; mono?: boolean; full?: boolean }) {
  const { t } = useTranslation()
  return (
    <div className={full ? 'sm:col-span-2' : ''}>
      <dt className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">{label}</dt>
      <dd className={`mt-1 flex min-w-0 items-center gap-1 text-sm font-medium text-slate-900 dark:text-white ${mono ? 'font-mono' : ''}`}>{value ? <span className="min-w-0 break-words">{value}</span> : <span className="font-normal italic text-slate-400">{t('acct.notAdded')}</span>}</dd>
    </div>
  )
}

const ok = (text: string) => <Badge tone="emerald" icon={Check}>{text}</Badge>
const todo = (text: string) => <Badge tone="amber" icon={CircleAlert}>{text}</Badge>

function useSave(section: Section, done: () => void) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const save = (path: string, body: unknown, toastTitle: string) => void submit.run(async () => {
    await hospital.put(path, body)
    await queries.invalidateQueries({ queryKey: ['account'] })
    void queries.invalidateQueries({ queryKey: ['setup'] })
    void queries.invalidateQueries({ queryKey: ['settings', 'profile'] })
    toast(toastTitle, t(`acct.saved.${section}`), 'teal', Check)
    done()
  })
  return { submit, save }
}

function OrgSection({ a, editing, setEditing }: { a: Account; editing: boolean; setEditing: (s: Section | null) => void }) {
  const { t } = useTranslation()
  const o = a.org
  const { submit, save } = useSave('org', () => setEditing(null))
  const [v, setV] = useState<Org>(o)
  const set = (k: keyof Org, upper = false) => (e: { target: { value: string } }) => setV({ ...v, [k]: upper ? e.target.value.toUpperCase() : e.target.value })
  const send = (e: FormEvent) => {
    e.preventDefault()
    const bad: Record<string, string> = {}
    if (!/^[A-Z]{5}[0-9]{4}[A-Z]$/.test(v.pan.trim())) bad.pan = t('acct.panFormat')
    if (v.gstin.trim() && !/^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$/.test(v.gstin.trim())) bad.gstin = t('acct.gstinFormat')
    else if (v.gstin.trim() && v.pan.trim() && v.gstin.trim().slice(2, 12) !== v.pan.trim()) bad.gstin = t('acct.gstinPan')
    if (Object.keys(bad).length) return submit.fail(bad)
    save('/account/org', { legalName: v.legalName, businessType: v.businessType, pan: v.pan, gstin: v.gstin, cin: v.cin, regNo: v.regNo, website: v.website }, t('acct.orgSaved'))
  }
  const f = submit.fields
  return (
    <Frame id="org" icon={Building2} tone="teal" title={t('acct.org')} sub={t('acct.orgSub')} status={o.pan ? ok(t('acct.added')) : todo(t('acct.panMissing'))} editing={editing} onEdit={() => { setV(o); setEditing('org') }}>
      {editing ? (
        <form ref={submit.form} onSubmit={send} noValidate>
          <div className="step-in grid gap-4 p-5 sm:grid-cols-2 sm:p-6">
            <Field label={t('acct.legal')} value={v.legalName} onChange={set('legalName')} error={f.legalName} required full maxLength={150} hint={t('acct.legalHint')} />
            <Field label={t('acct.display')} value={o.displayName} readOnly hint={t('acct.displayHint')} />
            <Select label={t('acct.type')} value={v.businessType} onChange={set('businessType')} error={f.businessType} options={[['', '—'], ...BUSINESS.map((b): [string, string] => [b, t(`acct.types.${b}`)])]} />
            <Field label={t('acct.pan')} value={v.pan} onChange={set('pan', true)} error={f.pan} mono required maxLength={10} placeholder="AAAAA9999A" />
            <Field label={t('hset.gstin')} value={v.gstin} onChange={set('gstin', true)} error={f.gstin} mono maxLength={15} placeholder="19AAAAA9999A1Z5" hint={t('acct.gstinHint')} />
            <Field label={t('acct.cin')} value={v.cin} onChange={set('cin', true)} error={f.cin} mono maxLength={21} placeholder={t('acct.cinPh')} />
            <Field label={t('hset.reg')} value={v.regNo} onChange={set('regNo')} error={f.regNo} mono required maxLength={60} />
            <Field label={t('acct.website')} value={v.website} onChange={set('website')} error={f.website} full type="url" placeholder="https://" maxLength={200} />
          </div>
          <FormFoot submit={submit} onCancel={() => setEditing(null)} icon={Save} label={t('acct.saveOrg')} />
        </form>
      ) : (
        <div className="p-5 sm:p-6"><dl className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
          <Kv label={t('acct.legal')} value={o.legalName} full />
          <Kv label={t('acct.display')} value={o.displayName} />
          <Kv label={t('acct.type')} value={o.businessType && t(`acct.types.${o.businessType as 'llp'}`)} />
          <Kv label={t('acct.pan')} value={o.pan} mono />
          <Kv label={t('hset.gstin')} value={o.gstin} mono />
          <Kv label={t('acct.cin')} value={o.cin} mono />
          <Kv label={t('hset.reg')} value={o.regNo} mono />
          <Kv label={t('acct.website')} value={o.website && <a href={o.website} target="_blank" rel="noopener noreferrer" className="text-teal-700 hover:underline dark:text-teal-400">{o.website.replace(/^https?:\/\//, '')}</a>} full />
        </dl></div>
      )}
    </Frame>
  )
}

function ContactSection({ a, editing, setEditing }: { a: Account; editing: boolean; setEditing: (s: Section | null) => void }) {
  const { t } = useTranslation()
  const c = a.contact
  const { submit, save } = useSave('contact', () => setEditing(null))
  const [v, setV] = useState<Contact>(c)
  const set = (k: keyof Contact) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value })
  const send = (e: FormEvent) => {
    e.preventDefault()
    const bad: Record<string, string> = {}
    for (const k of ['name', 'email', 'mobile', 'line1', 'city', 'state'] as const) if (!v[k].trim()) bad[k] = t('common.required')
    if (!/^[1-9][0-9]{5}$/.test(v.pin.trim())) bad.pin = t('acct.pinFormat')
    if (Object.keys(bad).length) return submit.fail(bad)
    save('/account/contact', v, t('acct.contactSaved'))
  }
  const f = submit.fields
  const addr = [c.line1, c.line2, c.city, c.state, c.pin].filter(Boolean).join(', ')
  return (
    <Frame id="contact" icon={MapPin} tone="sky" title={t('acct.contact')} sub={t('acct.contactSub')} status={c.email && c.pin ? ok(t('acct.added')) : todo(t('acct.incomplete'))} editing={editing} onEdit={() => { setV(c); setEditing('contact') }}>
      {editing ? (
        <form ref={submit.form} onSubmit={send} noValidate>
          <div className="step-in grid gap-4 p-5 sm:grid-cols-2 sm:p-6">
            <Field label={t('acct.person')} value={v.name} onChange={set('name')} error={f.name} required maxLength={100} />
            <Field label={t('acct.designation')} value={v.designation} onChange={set('designation')} error={f.designation} maxLength={80} placeholder={t('acct.designationPh')} />
            <Field label={t('acct.billingEmail')} type="email" value={v.email} onChange={set('email')} error={f.email} required autoComplete="email" />
            <Field label={t('acct.mobile')} type="tel" value={v.mobile} onChange={set('mobile')} error={f.mobile} required placeholder={t('acct.mobilePh')} autoComplete="tel" />
            <Field label={t('acct.alt')} type="tel" value={v.alt} onChange={set('alt')} error={f.alt} />
            <span className="hidden sm:block" />
            <Field label={t('acct.line1')} value={v.line1} onChange={set('line1')} error={f.line1} required full maxLength={150} />
            <Field label={t('acct.line2')} value={v.line2} onChange={set('line2')} error={f.line2} full maxLength={150} />
            <Field label={t('acct.city')} value={v.city} onChange={set('city')} error={f.city} required maxLength={100} />
            <Select label={t('acct.state')} value={v.state} onChange={set('state')} error={f.state} hint={t('acct.stateHint')} options={[['', '—'], ...STATES.map((s): [string, string] => [s, s])]} />
            <Field label={t('acct.pin')} value={v.pin} onChange={set('pin')} error={f.pin} required mono inputMode="numeric" maxLength={6} placeholder="700029" />
          </div>
          <FormFoot submit={submit} onCancel={() => setEditing(null)} icon={Save} label={t('acct.saveAddress')} />
        </form>
      ) : (
        <div className="p-5 sm:p-6"><dl className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
          <Kv label={t('acct.person')} value={c.name && <>{c.name}{c.designation && <span className="font-normal text-slate-500"> · {c.designation}</span>}</>} />
          <Kv label={t('acct.billingEmail')} value={c.email} full />
          <Kv label={t('acct.mobile')} value={c.mobile} />
          <Kv label={t('acct.alt')} value={c.alt} />
          <Kv label={t('acct.address')} value={addr} full />
        </dl></div>
      )}
    </Frame>
  )
}

function ReviewBadge({ r }: { r: Review }) {
  const { t } = useTranslation()
  return r.status === 'verified' ? <Badge tone="emerald" icon={BadgeCheck}>{t('acct.st.verified')}</Badge>
    : r.status === 'rejected' ? <Badge tone="rose" icon={CircleX}>{t('acct.st.rejected')}</Badge>
      : <Badge tone="amber" icon={CircleAlert}>{t('acct.st.pending')}</Badge>
}

function BankSection({ a, editing, setEditing }: { a: Account; editing: boolean; setEditing: (s: Section | null) => void }) {
  const { t } = useTranslation()
  const me = useMe()
  const b = a.bank
  const { submit, save } = useSave('bank', () => setEditing(null))
  const [v, setV] = useState({ holder: b?.holder ?? a.org.legalName, number: '', confirm: '', ifsc: b?.ifsc ?? '', type: b?.type ?? 'current' })
  const set = (k: keyof typeof v, upper = false) => (e: { target: { value: string } }) => setV({ ...v, [k]: upper ? e.target.value.toUpperCase() : e.target.value })
  const send = (e: FormEvent) => {
    e.preventDefault()
    const bad: Record<string, string> = {}
    const num = v.number.replace(/\s/g, '')
    if (!/^[0-9]{9,18}$/.test(num)) bad.number = t('acct.numberFormat')
    else if (v.confirm.replace(/\s/g, '') !== num) bad.confirm = t('acct.numberMatch')
    if (!/^[A-Z]{4}0[A-Z0-9]{6}$/.test(v.ifsc.trim())) bad.ifsc = t('acct.ifscFormat')
    if (!v.holder.trim()) bad.holder = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    save('/account/bank', v, t('acct.bankSaved'))
  }
  const f = submit.fields
  const edit = () => { setV({ ...v, number: '', confirm: '' }); setEditing('bank') }
  const view = b ? (
    <div className="grid gap-6 md:grid-cols-[300px_minmax(0,1fr)]">
      <div className="relative aspect-[1.7] overflow-hidden rounded-2xl bg-gradient-to-br from-slate-800 via-slate-900 to-slate-950 p-5 text-white shadow-xl">
        <div className="absolute -right-10 -top-10 h-40 w-40 rounded-full bg-teal-500/20" /><div className="absolute -bottom-12 left-10 h-32 w-32 rounded-full bg-sky-500/10" />
        <div className="relative flex h-full flex-col">
          <div className="flex items-start justify-between gap-2"><div><p className="text-[10px] uppercase tracking-[.2em] text-slate-400">{t('acct.settlement')}</p><p className="mt-1 font-mono font-semibold">{b.ifsc}</p></div>
            {b.status === 'verified' && <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/20 px-2 py-0.5 text-[10px] font-semibold text-emerald-300"><BadgeCheck className="h-3 w-3" />{t('acct.st.verified')}</span>}</div>
          <p className="mt-auto font-mono text-lg tracking-[.18em]" aria-label={t('acct.endingIn', { last4: b.last4 })}>•••• •••• {b.last4}</p>
          <div className="mt-3 flex items-end justify-between gap-3 text-xs"><div className="min-w-0"><p className="text-slate-400">{t('acct.holder')}</p><p className="truncate font-medium">{b.holder}</p></div>
            <div className="text-right"><p className="text-slate-400">{t('acct.accountType')}</p><p>{t(`acct.${b.type}`)}</p></div></div>
        </div>
      </div>
      <dl className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
        <Kv label={t('acct.changed')} value={fmtDateTime(b.changedAt)} />
        <Kv label={t('acct.checked')} value={b.reviewedAt ? fmtDate(b.reviewedAt) : ''} />
        {b.status === 'rejected' && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{t('acct.rejectedWhy', { reason: b.reason })}</Note></div>}
        {b.status === 'pending' && <div className="sm:col-span-2"><Note tone="sky" icon={ShieldCheck}>{t('acct.bankPending')}</Note></div>}
      </dl>
    </div>
  ) : (
    <div className="rounded-2xl border-2 border-dashed border-slate-200 p-8 text-center dark:border-slate-700">
      <Landmark className="mx-auto h-8 w-8 text-slate-300" />
      <p className="mt-3 font-semibold text-slate-900 dark:text-white">{t('acct.noBank')}</p><p className="mx-auto mt-1 max-w-sm text-sm text-slate-500">{t('acct.noBankText')}</p>
      {!me.persona && <div className="mt-4"><Button kind="primary" icon={Plus} onClick={edit}>{t('acct.addBank')}</Button></div>}
    </div>
  )
  return (
    <Frame id="bank" icon={Landmark} tone="emerald" title={t('acct.bank')} sub={t('acct.bankSub')} status={b ? <ReviewBadge r={b} /> : todo(t('acct.notAddedShort'))} editing={editing} onEdit={edit}>
      {editing && !me.persona ? (
        <form ref={submit.form} onSubmit={send} noValidate>
          <div className="step-in p-5 sm:p-6">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('acct.holder')} value={v.holder} onChange={set('holder')} error={f.holder} required full maxLength={120} hint={t('acct.holderHint')} />
              <Field label={t('acct.number')} type="password" autoComplete="off" inputMode="numeric" value={v.number} onChange={set('number')} error={f.number} required mono maxLength={22} />
              <Field label={t('acct.confirm')} autoComplete="off" inputMode="numeric" value={v.confirm} onChange={set('confirm')} error={f.confirm} required mono maxLength={22} onPaste={(e) => e.preventDefault()} />
              <Field label={t('acct.ifsc')} value={v.ifsc} onChange={set('ifsc', true)} error={f.ifsc} required mono maxLength={11} placeholder="HDFC0000052" />
              <Select label={t('acct.accountType')} value={v.type} onChange={set('type')} error={f.type} options={[['current', t('acct.current')], ['savings', t('acct.savings')]]} />
            </div>
            <div className="mt-4"><Note tone="sky" icon={ShieldCheck}>{t('acct.bankNote')}</Note></div>
          </div>
          <FormFoot submit={submit} onCancel={() => setEditing(null)} icon={BadgeCheck} label={t('acct.saveBank')} />
        </form>
      ) : <div className="p-5 sm:p-6">{view}</div>}
    </Frame>
  )
}

const DOC_ICON: Record<Kind, LucideIcon> = { pan: BadgeCheck, gst: FileText, registration: Building2, cheque: Landmark }

function Docs({ a }: { a: Account }) {
  const { t } = useTranslation()
  const me = useMe()
  const queries = useQueryClient()
  const [busy, setBusy] = useState<Kind | null>(null)
  const kinds = KINDS.filter((k) => k !== 'gst' || a.org.gstin || a.docs.some((d) => d.kind === 'gst'))
  const verified = a.docs.filter((d) => d.status === 'verified').length

  const upload = async (k: Kind, file: File) => {
    if (busy) return
    if (file.size > MAX_DOC) return toast(t('acct.tooBig'), t('acct.tooBigText'), 'rose', CircleX)
    if (!DOC_TYPES.includes(file.type)) return toast(t('acct.wrongType'), t('acct.wrongTypeText'), 'rose', CircleX)
    setBusy(k)
    try {
      await hospital.put(`/account/kyc/${k}?name=${encodeURIComponent(file.name)}`, file)
      toast(t('acct.sent'), t('acct.sentText', { doc: t(`acct.kinds.${k}`) }), 'teal', Upload)
    } catch (e) {
      toast(e instanceof ApiError ? (e.fields.file || e.message) : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy(null)
      void queries.invalidateQueries({ queryKey: ['account'] })
      void queries.invalidateQueries({ queryKey: ['setup'] })
    }
  }
  const view = async (k: Kind) => {
    try {
      const { url } = await hospital.get<{ url: string }>(`/account/kyc/${k}/file`)
      window.open(url, '_blank', 'noopener')
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }

  return (
    <section id="acc-docs" className={`${CARD} scroll-mt-24 overflow-hidden`}>
      <header className="flex items-center gap-3 border-b border-slate-100 px-5 py-4 dark:border-slate-800">
        <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.amber}`}><Files className="h-4 w-4" /></span>
        <div className="min-w-0 flex-1"><h3 className="font-semibold text-slate-900 dark:text-white">{t('acct.docs')}</h3><p className="text-xs text-slate-500 dark:text-slate-400">{t('acct.docsSub', { n: verified, of: kinds.length })}</p></div>
      </header>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {kinds.map((k) => {
          const d = a.docs.find((x) => x.kind === k)
          const Icon = DOC_ICON[k]
          const UpIcon = d ? RefreshCw : Upload
          return (
            <li key={k} className="px-5 py-3">
              <div className="flex items-center gap-3">
                <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-lg ${d?.status === 'verified' ? TONES.emerald : 'bg-slate-100 text-slate-400 dark:bg-slate-800'}`}><Icon className="h-4 w-4" /></span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium text-slate-900 dark:text-white">{t(`acct.kinds.${k}`)}{!required(k, a) && <span className="text-xs font-normal text-slate-400"> {t('acct.optional')}</span>}</p>
                  <p className="truncate text-[11px] text-slate-500">{d ? `${d.fileName} · ${fmtDateTime(d.uploadedAt)}` : t('acct.notUploaded')}</p>
                </div>
                {d && <ReviewBadge r={d} />}
                {d && <IconButton icon={Eye} label={t('acct.view', { doc: t(`acct.kinds.${k}`) })} onClick={() => void view(k)} />}
                {!me.persona && (
                  <label className={`cursor-pointer rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-teal-700 dark:hover:bg-slate-800 ${busy === k ? 'pointer-events-none opacity-50' : ''}`} title={t(d ? 'acct.replace' : 'acct.upload')}>
                    <UpIcon className="h-4 w-4" />
                    <input type="file" className="sr-only" accept=".pdf,image/png,image/jpeg" aria-label={t('acct.uploadDoc', { doc: t(`acct.kinds.${k}`) })} disabled={!!busy}
                      onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void upload(k, f) }} />
                  </label>
                )}
              </div>
              {d?.status === 'rejected' && <p className="ml-12 mt-1 text-xs text-rose-600 dark:text-rose-400">{t('acct.rejectedWhy', { reason: d.reason })}</p>}
            </li>
          )
        })}
      </ul>
      <p className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">{t('acct.docsNote')}</p>
    </section>
  )
}
