import { useQueryClient } from '@tanstack/react-query'
import { Building2, Check, CircleCheck, CircleDashed, CircleX, Clock, Gem, GitBranch, IndianRupee, Receipt, Shield, ShieldCheck, type LucideIcon } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { Badge, Note } from '../../../ui/display.tsx'
import { Button } from '../../../ui/Button.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useMe } from '../session.ts'
import { BillingTab } from './BillingTab.tsx'
import { BranchesTab } from './BranchesTab.tsx'
import { HoursTab } from './HoursTab.tsx'
import { PricesTab } from './PricesTab.tsx'
import { TABS, usePlan, useProfile, useSecurity, type Profile, type ProfileReply, type Security, type Tab } from './settings.ts'

const ICONS: Record<Tab, LucideIcon> = { profile: Building2, branches: GitBranch, billing: Receipt, prices: IndianRupee, hours: Clock, security: Shield, plan: Gem }

/** Demo pages-ops renderSettings. */
export default function SettingsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const [params, setParams] = useSearchParams()
  const tab: Tab = TABS.includes(params.get('tab') as Tab) ? (params.get('tab') as Tab) : 'profile'
  const crumbs: [string, string?][] = [[t('hshell.overview'), '/'], [t('hset.title')]]
  if (!can(me, 'settings:manage')) return <Page title={t('hset.title')} crumbs={crumbs}><NoAccess /></Page>
  const body: Record<Tab, ReactNode> = {
    profile: <ProfileTab />, branches: <BranchesTab />, billing: <BillingTab />, prices: <PricesTab />, hours: <HoursTab />, security: <SecurityTab />, plan: <PlanTab />,
  }
  return (
    <Page title={t('hset.title')} sub={t('hset.sub')} crumbs={crumbs}>
      <div className="fade-in grid gap-5 lg:grid-cols-[220px_minmax(0,1fr)]">
        <nav className={`${CARD} self-start p-2`} aria-label={t('hset.title')}>
          {TABS.map((k) => {
            const Icon = ICONS[k]
            return (
              <button key={k} type="button" aria-current={tab === k ? 'page' : undefined} onClick={() => setParams({ tab: k })}
                className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left text-sm font-medium transition ${tab === k ? 'bg-teal-50 text-teal-700 dark:bg-teal-500/10 dark:text-teal-300' : 'text-slate-600 hover:bg-slate-50 dark:text-slate-300 dark:hover:bg-slate-800'}`}>
                <Icon className="h-4 w-4" />{t(`hset.tabs.${k}`)}
              </button>
            )
          })}
        </nav>
        <section className={`${CARD} p-6`}>
          <h3 className="mb-5 text-lg font-semibold">{t(`hset.tabs.${tab}`)}</h3>
          {body[tab]}
        </section>
      </div>
    </Page>
  )
}

export function Loader<T>({ q, children }: { q: { data?: T; isError: boolean; refetch: () => unknown }; children: (d: T) => ReactNode }) {
  if (q.data) return <>{children(q.data)}</>
  return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
}

export function Saving({ submit, label, icon = Check }: { submit: ReturnType<typeof useSubmit>; label: string; icon?: LucideIcon }) {
  return (
    <>
      {submit.error && <div className="sm:col-span-2"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      <div className="sm:col-span-2"><Button kind="primary" type="submit" icon={icon} disabled={submit.busy}>{label}</Button></div>
    </>
  )
}

function ProfileTab() {
  const q = useProfile()
  return <Loader q={q}>{(d) => <ProfileForm data={d} />}</Loader>
}

function ProfileForm({ data }: { data: ProfileReply }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [v, setV] = useState<Profile>(data.profile)
  const set = (k: keyof Profile) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value })
  const send = (e: FormEvent) => {
    e.preventDefault()
    void submit.run(async () => {
      const r = await hospital.put<{ profile: Profile }>('/settings/profile', v)
      queries.setQueryData(['settings', 'profile'], { ...data, profile: r.profile })
      void queries.invalidateQueries({ queryKey: ['setup'] })
      toast(t('hset.profileSaved'), t('hset.profileSavedText'), 'teal', Check)
    })
  }
  const f = submit.fields
  return (
    <form ref={submit.form} onSubmit={send} noValidate className="grid gap-4 sm:grid-cols-2">
      <Field label={t('hset.legal')} value={v.legalName} onChange={set('legalName')} error={f.legalName} required maxLength={150} />
      <Field label={t('hset.reg')} value={v.regNo} onChange={set('regNo')} error={f.regNo} mono required maxLength={60} />
      <Field label={t('hset.gstin')} value={data.gstin} mono readOnly hint={t('hset.gstinHint')} />
      <Field label={t('hset.phone')} value={v.phone} onChange={set('phone')} error={f.phone} type="tel" autoComplete="tel" required />
      <Field label={t('hset.email')} value={v.email} onChange={set('email')} error={f.email} type="email" autoComplete="email" required />
      <div><span className="mb-1.5 block text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('hset.subdomain')}</span>
        <div className="flex items-center rounded-xl border border-slate-200 bg-slate-50 px-3 py-2.5 text-sm dark:border-slate-700 dark:bg-slate-800"><span className="font-mono">{data.slug}</span><span className="text-slate-400">.hms.com</span></div>
        <span className="mt-1 block text-[11px] text-slate-500 dark:text-slate-400">{t('hset.subdomainHint')}</span>
      </div>
      <Field label={t('hset.address')} value={v.address} onChange={set('address')} error={f.address} full required maxLength={300} />
      <Saving submit={submit} label={t('hset.saveProfile')} />
    </form>
  )
}

function SecurityTab() {
  const q = useSecurity()
  return <Loader q={q}>{(d) => <SecurityForm data={d} />}</Loader>
}

function Row({ label, sub, children }: { label: string; sub: string; children: ReactNode }) {
  return <div className="flex items-center gap-4 py-3"><div className="flex-1"><p className="text-sm font-medium">{label}</p><p className="text-xs text-slate-500">{sub}</p></div>{children}</div>
}

function SecurityForm({ data }: { data: Security }) {
  const { t } = useTranslation()
  const me = useMe()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [v, setV] = useState({ ...data, idle: String(data.idleMinutes), days: String(data.passwordDays ?? 90) })
  const send = (e: FormEvent) => {
    e.preventDefault()
    const idle = Number(v.idle)
    const days = Number(v.days)
    const bad: Record<string, string> = {}
    if (!Number.isInteger(idle) || idle < 5 || idle > 30) bad.idleMinutes = t('hset.idleRange')
    if (!Number.isInteger(days) || (days !== 0 && (days < 30 || days > 365))) bad.passwordDays = t('hset.daysRange')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const r = await hospital.put<Security>('/settings/security', { idleMinutes: idle, staffSecondCheck: v.staffSecondCheck, supportAccess: v.supportAccess, passwordDays: days })
      queries.setQueryData(['settings', 'security'], r)
      toast(t('hset.securitySaved'), t('hset.securitySavedText', { n: r.idleMinutes }), 'teal', ShieldCheck)
    })
  }
  return (
    <form ref={submit.form} onSubmit={send} noValidate>
      <div className="divide-y divide-slate-100 dark:divide-slate-800">
        <Row label={t('hset.single')} sub={t('hset.singleSub')}><Switch on label={t('hset.single')} onChange={() => undefined} disabled /></Row>
        <Row label={t('hset.staffCheck')} sub={t('hset.staffCheckSub')}><Switch on={v.staffSecondCheck} label={t('hset.staffCheck')} onChange={(on) => setV({ ...v, staffSecondCheck: on })} /></Row>
      </div>
      <div className="mt-4 grid gap-4 sm:grid-cols-3">
        <Field label={t('hset.idle')} type="number" min={5} max={30} inputMode="numeric" value={v.idle} onChange={(e) => setV({ ...v, idle: e.target.value })} error={submit.fields.idleMinutes} hint={t('hset.idleHint')} />
        <Field label={t('hset.days')} type="number" min={0} max={365} inputMode="numeric" value={v.days} onChange={(e) => setV({ ...v, days: e.target.value })} error={submit.fields.passwordDays} hint={t('hset.daysHint')} />
        <Select label={t('hset.support')} value={v.supportAccess} onChange={(e) => setV({ ...v, supportAccess: e.target.value as Security['supportAccess'] })} error={submit.fields.supportAccess}
          options={[['approval', t('hset.supportApproval')], ['never', t('hset.supportNever')]]} />
      </div>
      <div className="mt-4"><Note tone="sky" icon={ShieldCheck}>{t(v.supportAccess === 'never' ? 'hset.supportNeverNote' : 'hset.supportNote')}</Note></div>
      <p className="mt-3 text-xs text-slate-500">{t('hset.later')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      {!me.persona && <div className="mt-4"><Button kind="primary" type="submit" icon={Check} disabled={submit.busy}>{t('hset.saveSecurity')}</Button></div>}
    </form>
  )
}

function PlanTab() {
  const { t } = useTranslation()
  const q = usePlan()
  return (
    <Loader q={q}>{(d) => {
      const on = d.modules.filter((m) => m.status !== 'off').length
      return (
        <>
          <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-teal-200 bg-teal-50 p-5 dark:border-teal-500/20 dark:bg-teal-500/10">
            <span className="grid h-12 w-12 place-items-center rounded-xl bg-teal-600 text-white"><Gem className="h-5 w-5" /></span>
            <div className="flex-1"><p className="font-semibold">{d.plan}</p><p className="text-sm text-slate-600 dark:text-slate-300">{t('hset.modulesOn', { n: on, of: d.modules.length })}</p></div>
            <Link to="/subscription" className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-teal-600 px-3.5 text-sm font-semibold text-white hover:bg-teal-700">{t('hset.managePlan')}</Link>
          </div>
          <ul className="mt-4 grid gap-2 sm:grid-cols-2">
            {d.modules.map((m) => (
              <li key={m.key} className="flex items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-sm dark:border-slate-700">
                {m.status === 'off' ? <CircleDashed className="h-4 w-4 text-slate-400" /> : <CircleCheck className="h-4 w-4 text-emerald-600" />}
                <span className="flex-1">{m.name}</span>
                {m.status === 'paused' ? <Badge tone="amber">{t('hset.paused')}</Badge> : <span className="text-[11px] text-slate-400">{t(m.status === 'on' ? 'hset.on' : 'hset.off')}</span>}
              </li>
            ))}
          </ul>
        </>
      )
    }}</Loader>
  )
}
