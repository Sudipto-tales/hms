import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, Ban, Blocks, ChartColumn, CircleX, Gem, GitBranch, Globe, History, KeyRound, LayoutDashboard, LoaderCircle, LogOut, NotebookPen, Palette, Pencil, Power, RefreshCw, Rocket, Save, Send, ShieldCheck, UserRoundCog, Users, Wrench, type LucideIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Bar, CardHead, Details, Note, Tile } from '../../../ui/display.tsx'
import { Switch, TextArea } from '../../../ui/form.tsx'
import { NotFound } from '../../../ui/NotFound.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { usePriceText, useTenantModules, type TenantPlan } from '../plans/plans.ts'
import { useCan } from '../session.ts'
import { AdminsDialog } from './AdminsDialog.tsx'
import { SupportCard } from '../access/SupportCard.tsx'
import { CategoryBadge, Logo, StateBadge } from './parts.tsx'
import { StatusDialog } from './StatusDialog.tsx'
import { TenantForm } from './TenantForm.tsx'
import { Channels } from './Channels.tsx'
import { KycTab } from './KycTab.tsx'
import { TenantBilling } from '../billing/TenantBilling.tsx'
import { TenantModules } from './TenantModules.tsx'
import { StorageMeter, UsageTab } from './Usage.tsx'
import { useUsage, type Storage } from './meters.ts'
import { hostOf, useReloadTenants, useTenant, type TenantDetails } from './tenants.ts'
import { readable, type Look, type PictureKind } from './theme.ts'
import { ThemeEditor } from './ThemeEditor.tsx'

const TABS = [['overview', LayoutDashboard], ['users', Users], ['modules', Blocks], ['usage', ChartColumn], ['theme', Palette], ['billing', Gem], ['kyc', BadgeCheck], ['channels', Send], ['security', ShieldCheck], ['activity', History], ['notes', NotebookPen]] as const satisfies [string, LucideIcon][]
type Tab = (typeof TABS)[number][0]
type Props = { tenant: TenantDetails; manage: boolean }

const isPast = (iso: string) => new Date(iso).getTime() < Date.now()
const fmtTime = (iso: string) => new Date(iso).toLocaleString('en-IN', { day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' })

export default function TenantPage() {
  const view = useCan('console:view')
  const { id = '', tab = 'overview' } = useParams()
  if (!view) return <div className={CARD}><NoAccess /></div>
  return TABS.some(([k]) => k === tab) ? <Loaded key={id} id={id} tab={tab as Tab} /> : <NotFound />
}

function Loaded({ id, tab }: { id: string; tab: Tab }) {
  const { t } = useTranslation()
  const manage = useCan('tenant:manage')
  const { data, isError, refetch } = useTenant(id)
  const [open, setOpen] = useState<'edit' | 'switch' | null>(null)

  return (
    <Page title={data?.name ?? t('tenants.tenant')} crumbs={[[t('tenants.title'), '/tenants'], [data?.name ?? t('tenants.tenant')]]}>
      {!data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div> : (
        <>
          <section className={`${CARD} mb-5 overflow-hidden`}>
            <div className="h-16 bg-gradient-to-r from-teal-600 to-cyan-700" style={data.theme ? { background: `linear-gradient(110deg, ${data.theme.primary}, ${data.theme.accent})` } : undefined} />
            <div className="-mt-8 flex flex-wrap items-end gap-4 px-5 pb-4">
              <span className="rounded-2xl ring-4 ring-white dark:ring-slate-900"><Logo tenant={data} size="h-16 w-16 text-lg" /></span>
              <div className="min-w-0 flex-1 pt-9">
                <div className="flex flex-wrap items-center gap-2"><p className="text-xl font-bold text-slate-900 dark:text-white">{data.name}</p><StateBadge tenant={data} /><CategoryBadge tenant={data} /></div>
                <p className="text-sm text-slate-500"><Globe className="inline h-3.5 w-3.5" /> <a href={`//${hostOf(data.slug)}`} target="_blank" rel="noopener noreferrer" className="hover:underline">{hostOf(data.slug)}</a>{data.city && ` · ${data.city}`} · {t('tenant.since', { date: fmtDate(data.createdAt) })}</p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <span className="mr-2 flex items-center gap-2 text-sm font-medium">{t('tenants.active')} <Switch on={data.status !== 'inactive'} disabled={!manage || data.status === 'provisioning'} label={t('tenants.switchLabel', { name: data.name })} onChange={() => setOpen('switch')} /></span>
                {manage && <Button icon={Pencil} onClick={() => setOpen('edit')}>{t('tenants.edit')}</Button>}
              </div>
            </div>
            <nav className="thin-scroll flex gap-5 overflow-x-auto border-t border-slate-100 px-5 pt-3 dark:border-slate-800" aria-label={t('tenant.tabs')}>
              {TABS.map(([k, Icon]) => <Link key={k} to={k === 'overview' ? `/tenants/${id}` : `/tenants/${id}/${k}`} aria-current={k === tab ? 'page' : undefined} className={`ptab ${k === tab ? 'active' : ''} inline-flex items-center gap-1.5`}><Icon className="h-3.5 w-3.5" />{t(`tenant.tab.${k}`)}</Link>)}
            </nav>
          </section>
          {data.status === 'provisioning' && <Provisioning id={id} manage={manage} />}
          {tab === 'overview' && <Overview tenant={data} manage={manage} onSwitch={() => setOpen('switch')} />}
          {tab === 'users' && <UsersTab tenant={data} manage={manage} />}
          {tab === 'usage' && <UsageTab id={data.id} />}
          {tab === 'modules' && <TenantModules id={id} />}
          {tab === 'theme' && <ThemeTab tenant={data} manage={manage} />}
          {tab === 'billing' && <TenantBilling tenant={data} />}
          {tab === 'kyc' && <KycTab id={id} />}
          {tab === 'channels' && <Channels id={id} />}
          {tab === 'security' && <Security tenant={data} manage={manage} />}
          {tab === 'activity' && <Activity id={id} />}
          {tab === 'notes' && <Notes id={id} />}
          {open === 'edit' && <TenantForm id={id} onClose={() => setOpen(null)} />}
          {open === 'switch' && <StatusDialog tenant={data} onClose={() => setOpen(null)} />}
        </>
      )}
    </Page>
  )
}

type Progress = { status: 'running' | 'failed' | 'done'; steps: { key: 'departments' | 'plan' | 'theme' | 'admin' | 'open'; done: boolean }[]; error: string }

/** A hospital being set up. Asks every second, but not for ever: each call restarts the 15-minute idle sign-out. */
function Provisioning({ id, manage }: { id: string; manage: boolean }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const reload = useReloadTenants()
  const submit = useSubmit()
  const key = ['provisioning', id]
  const [round, setRound] = useState(0)
  const [late, setLate] = useState(false)
  const { data, isError, refetch } = useQuery({ queryKey: key, queryFn: () => platform.get<Progress>(`/tenants/${id}/provisioning`), refetchInterval: (q) => (q.state.data?.status === 'running' && !late ? 1000 : false) })
  const status = data?.status

  useEffect(() => {
    if (status !== 'done') return
    reload()
    void queries.invalidateQueries({ queryKey: ['tenant-modules', id] })
    void queries.invalidateQueries({ queryKey: ['users', id] })
  }, [status, reload, queries, id])
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), 90_000)
    return () => clearTimeout(timer)
  }, [round])

  if (!data) return <div className={`${CARD} mb-5`}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const failed = status === 'failed'
  const stuck = failed || (late && status === 'running')
  const now = data.steps.findIndex((s) => !s.done)
  return (
    <section className={`${CARD} mb-5`} aria-live="polite">
      <CardHead title={t(failed ? 'provisioning.failed' : 'provisioning.title')} sub={t(failed ? 'provisioning.failedText' : 'provisioning.text')} right={stuck && manage && (
        <Button kind="primary" icon={RefreshCw} disabled={submit.busy} onClick={() => void submit.run(async () => {
          await platform.post(`/tenants/${id}/provisioning/retry`)
          setRound(round + 1)
          setLate(false)
          await queries.invalidateQueries({ queryKey: key })
        })}>{t('common.tryAgain')}</Button>
      )} />
      <ol className="divide-y divide-slate-100 dark:divide-slate-800">
        {data.steps.map((s, i) => {
          const Icon = s.done ? Rocket : i === now && failed ? CircleX : LoaderCircle
          const state = s.done ? 'done' : i !== now ? 'waiting' : failed ? 'failed' : 'running'
          return (
            <li key={s.key} className="flex items-center gap-3 px-5 py-3">
              <span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES[state === 'done' ? 'emerald' : state === 'failed' ? 'rose' : state === 'running' ? 'amber' : 'slate']}`}><Icon className={`h-4 w-4 ${state === 'running' ? 'animate-spin' : ''}`} /></span>
              <p className="flex-1 text-sm font-semibold">{t(`provisioning.steps.${s.key}`)}</p>
              <Badge tone={state === 'done' ? 'emerald' : state === 'failed' ? 'rose' : state === 'running' ? 'amber' : 'slate'}>{t(`provisioning.state.${state}`)}</Badge>
            </li>
          )
        })}
      </ol>
      {(data.error || submit.error) && <div className="p-5 pt-2"><Note tone="rose" icon={CircleX}>{submit.error || data.error}</Note></div>}
    </section>
  )
}

type Counts = { status: Record<'invited' | 'active' | 'disabled', number>; roles: { key: string; name: string; people: number }[] }
const useUsers = (id: string) => useQuery({ queryKey: ['users', id], queryFn: () => platform.get<Counts>(`/tenants/${id}/users`) })
const loginsOf = (c?: Counts) => (c ? c.status.active + c.status.invited : 0)

function Overview({ tenant, manage, onSwitch }: Props & { onSwitch: () => void }) {
  const { t } = useTranslation()
  const users = useUsers(tenant.id)
  const modules = useTenantModules(tenant.id)
  const usage = useUsage(tenant.id)
  const plan = modules.data?.plan
  const off = tenant.status === 'inactive'
  const none = '—'
  return (
    <div className="grid gap-5 xl:grid-cols-3">
      <div className="space-y-5 xl:col-span-2">
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-3">
          <Tile icon={Users} tone="teal" label={t('tenant.totalUsers')} value={users.data ? loginsOf(users.data) : none} />
          <Tile icon={GitBranch} tone="sky" label={t('tenant.branches')} value={tenant.branches} />
          <Tile icon={Blocks} tone="violet" label={t('tenant.modulesOn')} value={modules.data ? modules.data.modules.filter((m) => m.on).length : none} />
        </div>
        <section className={`${CARD} p-5`}>
          <h3 className="mb-4 font-semibold">{t('tenant.details')}</h3>
          <Details items={[[t('tenants.name'), tenant.name], [t('tenants.category'), t(`tenants.categories.${tenant.category}`)], [t('tenants.slug'), hostOf(tenant.slug)], [t('tenants.gstin'), <span key="g" className="font-mono">{tenant.gstin || none}</span>], [t('tenants.city'), tenant.city || none], [t('tenants.state'), tenant.state || none], [t('tenants.address'), tenant.address || none], [t('tenants.added'), fmtDate(tenant.createdAt)]]} />
        </section>
        {manage && tenant.status !== 'provisioning' && (
          <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-dashed border-rose-300 p-5 dark:border-rose-500/30">
            <div className="min-w-0 flex-1"><p className="font-semibold text-slate-900 dark:text-white">{t('tenant.danger')}</p><p className="text-sm text-slate-500">{t(off ? 'tenant.dangerOff' : 'tenant.dangerText')}</p></div>
            <Button kind={off ? 'primary' : 'dangerGhost'} icon={off ? Power : Ban} onClick={onSwitch}>{t(off ? 'tenants.onOk' : 'tenants.offTitle')}</Button>
          </div>
        )}
      </div>
      <div className="space-y-5">
        <section className={`${CARD} p-5`}>
          {plan ? <PlanCard plan={plan} logins={loginsOf(users.data)} branches={tenant.branches} storage={usage.data?.storage} /> : modules.data ? <p className="text-sm text-slate-500">{t('tenantModules.noPlan')}</p> : modules.isError ? <Failed onRetry={() => void modules.refetch()} /> : <Loading />}
        </section>
        {tenant.history.length > 0 && (
          <section className={`${CARD} p-5`}>
            <h3 className="mb-3 font-semibold">{t('tenant.history')}</h3>
            <ul className="space-y-3">
              {tenant.history.map((h) => {
                const Icon = h.to === 'inactive' ? Ban : Power
                return (
                  <li key={h.at} className="flex gap-3 text-sm">
                    <span className={`grid h-7 w-7 shrink-0 place-items-center rounded-lg ${TONES[h.to === 'inactive' ? 'rose' : 'emerald']}`}><Icon className="h-3.5 w-3.5" /></span>
                    <div><p><b>{t(h.to === 'inactive' ? 'tenants.deactivated' : 'tenant.reactivated')}</b> · {t(`tenants.reasons.${h.reason}`)}</p>{h.note && <p className="text-xs text-slate-500">{h.note}</p>}<p className="text-[11px] text-slate-400">{h.by} · {fmtTime(h.at)}</p></div>
                  </li>
                )
              })}
            </ul>
          </section>
        )}
      </div>
    </div>
  )
}

function PlanCard({ plan, logins, branches, storage }: { plan: TenantPlan; logins: number; branches: number; storage?: Storage }) {
  const { t } = useTranslation()
  const price = usePriceText()
  const ended = !!plan.trialEndsAt && isPast(plan.trialEndsAt)
  const meter = (Icon: LucideIcon, label: string, used: number, max: number | null) => {
    const pct = max === null ? 8 : (used / max) * 100
    return (
      <div>
        <div className="mb-1.5 flex items-center gap-2 text-sm"><Icon className="h-4 w-4 text-slate-400" /><span className="flex-1 text-slate-600 dark:text-slate-300">{label}</span><span className="font-semibold tabular-nums">{used.toLocaleString('en-IN')}</span><span className="text-xs text-slate-400">/ {max?.toLocaleString('en-IN') ?? t('plans.unlimited')}</span></div>
        <Bar pct={pct} tone={pct > 90 ? 'rose' : pct > 75 ? 'amber' : 'teal'} label={label} />
      </div>
    )
  }
  return (
    <>
      <div className="flex items-center gap-3"><span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.teal}`}><Gem className="h-4 w-4" /></span><div className="flex-1"><p className="font-semibold">{plan.name}</p><p className="text-xs text-slate-500">{price(plan)}</p></div></div>
      {plan.trialEndsAt && <p className="mt-4 flex justify-between rounded-xl bg-slate-50 p-3 text-sm dark:bg-slate-800/60"><span className="text-slate-500">{t(ended ? 'tenant.trialEnded' : 'tenant.trialEnds')}</span><b>{fmtDate(plan.trialEndsAt)}</b></p>}
      <div className="mt-4 space-y-4">{meter(KeyRound, t('tenant.logins'), logins, plan.limits.users)}{meter(GitBranch, t('tenant.branches'), branches, plan.limits.branches)}{storage && <StorageMeter storage={storage} />}</div>
    </>
  )
}

function UsersTab({ tenant, manage }: Props) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useUsers(tenant.id)
  const [admins, setAdmins] = useState(false)
  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const total = loginsOf(data)
  return (
    <div className="grid gap-5 xl:grid-cols-3">
      <section className={`${CARD} p-5`}>
        <h3 className="font-semibold">{t('tenant.byRole')}</h3><p className="mb-4 text-xs text-slate-500">{t('tenant.total', { n: total })}</p>
        <div className="space-y-3">
          {data.roles.map((r) => <div key={r.name}><div className="mb-1 flex justify-between text-sm"><span>{r.name}</span><b className="tabular-nums">{r.people}</b></div><Bar pct={total ? (r.people / total) * 100 : 0} label={r.name} /></div>)}
          {!data.roles.length && <p className="text-sm text-slate-500">{t('admins.none')}</p>}
        </div>
      </section>
      <section className={`${CARD} xl:col-span-2`}>
        <CardHead title={t('tenant.accounts')} sub={t('tenant.accountsText')} right={<Button icon={UserRoundCog} onClick={() => setAdmins(true)}>{t('admins.title')}</Button>} />
        <div className="grid grid-cols-3 gap-3 p-5">
          <Tile icon={Power} tone="emerald" label={t('admins.status.active')} value={data.status.active} /><Tile icon={Wrench} tone="amber" label={t('admins.status.invited')} value={data.status.invited} /><Tile icon={Ban} tone="slate" label={t('admins.status.disabled')} value={data.status.disabled} />
        </div>
      </section>
      <div className="xl:col-span-3"><SupportCard tenant={tenant} /></div>
      {admins && <AdminsDialog tenant={tenant} manage={manage} onClose={() => { setAdmins(false); void refetch() }} />}
    </div>
  )
}

function ThemeTab({ tenant, manage }: Props) {
  const { t } = useTranslation()
  const reload = useReloadTenants()
  const submit = useSubmit()
  const th = tenant.theme
  const [look, setLook] = useState<Look>({ displayName: th?.displayName ?? tenant.name, primary: th?.primary ?? '#0f766e', accent: th?.accent ?? '#f59e0b' })
  const [problem, setProblem] = useState('')
  const path = `/tenants/${tenant.id}/theme`

  const picture = (kind: PictureKind, file: File | null) => void submit.run(async () => {
    await (file ? platform.put(`${path}/${kind}`, file) : platform.del(`${path}/${kind}`))
    toast(t('theme.saved'), t('theme.savedText'), 'teal', Palette)
    reload()
  })
  const save = () => void submit.run(async () => {
    await platform.put(path, { ...look, displayName: look.displayName.trim() })
    toast(t('theme.saved'), t('theme.savedText'), 'teal', Palette)
    reload()
  })

  return (
    <section className={CARD}>
      <CardHead title={t('theme.title')} sub={t('theme.sub')} />
      <div className="p-5">
        {!manage ? <NoAccess /> : (
          <ThemeEditor look={look} onLook={(c) => setLook({ ...look, ...c })} pictures={{ logo: th?.logoUrl ?? '', background: th?.backgroundUrl ?? '', favicon: th?.faviconUrl ?? '' }} onPicture={picture} onProblem={setProblem} busy={submit.busy} errors={{ ...submit.fields, image: problem || submit.fields.image }}>
            {submit.error && <Note tone="rose" icon={CircleX}>{submit.fields.primary ?? submit.error}</Note>}
            <Button kind="primary" icon={Save} size="h-10 px-4" className="w-full" disabled={submit.busy || !readable(look)} onClick={save}>{t('theme.save')}</Button>
          </ThemeEditor>
        )}
      </div>
    </section>
  )
}

function Security({ tenant, manage }: Props) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [sure, setSure] = useState(false)
  const row = (label: string) => <div className="flex items-center justify-between rounded-xl border border-slate-200 p-3 dark:border-slate-700"><span>{label}</span><Badge tone="emerald" icon={ShieldCheck}>{t('tenant.on')}</Badge></div>
  return (
    <section className={`${CARD} max-w-xl p-5`}>
      <h3 className="mb-4 font-semibold">{t('tenant.access')}</h3>
      <div className="space-y-3 text-sm">{row(t('tenant.twoStep'))}{row(t('tenant.single'))}</div>
      {manage && (
        <div className="mt-4">
          {sure
            ? (
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="flex-1">{t('tenant.signOutSure')}</span>
                <Button onClick={() => setSure(false)}>{t('common.cancel')}</Button>
                <Button kind="danger" icon={LogOut} disabled={submit.busy} onClick={() => void submit.run(async () => {
                  await platform.post(`/tenants/${tenant.id}/sign-out`)
                  setSure(false)
                  toast(t('tenant.signedOut'), t('tenant.signedOutText'), 'amber', LogOut)
                })}>{t('tenant.signOutYes')}</Button>
              </div>
            )
            : <Button icon={LogOut} className="w-full" onClick={() => setSure(true)}>{t('tenant.signOut')}</Button>}
        </div>
      )}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </section>
  )
}

type Act = { at: string; by: string; action: string; details: Record<string, string> }

function Activity({ id }: { id: string }) {
  const { t, i18n } = useTranslation()
  const { data, isError, refetch } = useQuery({ queryKey: ['activity', id], queryFn: async () => (await platform.get<{ activity: Act[] }>(`/tenants/${id}/activity`)).activity, staleTime: 0 })
  const say = (a: Act) => {
    const key = `activity.${a.action.replace('platform.tenant.', '').replace(/[._](\w)/g, (_, c: string) => c.toUpperCase())}`
    // The keys are known only at run time; an action without text shows as it is.
    return i18n.exists(key) ? (t as unknown as (k: string, o: object) => string)(key, a.details) : a.action
  }
  return (
    <section className={CARD}>
      <CardHead title={t('tenant.tab.activity')} sub={t('tenant.activityText')} />
      {!data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : !data.length ? <Empty icon={History} title={t('tenant.noActivity')} /> : (
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {data.map((a, i) => <li key={i} className="flex items-start gap-3 px-5 py-3 text-sm"><span className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg ${TONES.slate}`}><History className="h-4 w-4" /></span><p className="min-w-0 flex-1 text-slate-600 dark:text-slate-300">{a.by && <b>{a.by}</b>} {say(a)}</p><span className="whitespace-nowrap text-xs text-slate-400">{fmtTime(a.at)}</span></li>)}
        </ul>
      )}
    </section>
  )
}

type NoteItem = { id: string; text: string; by: string; at: string }

function Notes({ id }: { id: string }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const add = useCan('note:write')
  const submit = useSubmit()
  const [text, setText] = useState('')
  const key = ['notes', id]
  const { data, isError, refetch } = useQuery({ queryKey: key, queryFn: async () => (await platform.get<{ notes: NoteItem[] }>(`/tenants/${id}/notes`)).notes })

  const send = () => {
    if (!text.trim()) return submit.fail({ text: t('common.required') })
    void submit.run(async () => {
      await platform.post(`/tenants/${id}/notes`, { text: text.trim() })
      setText('')
      await queries.invalidateQueries({ queryKey: key })
    })
  }

  return (
    <section className={CARD}>
      <CardHead title={t('tenant.notes')} sub={t('tenant.notesText')} />
      <div className="p-5">
        {add && (
          <form ref={submit.form} noValidate className="space-y-2" onSubmit={(e) => { e.preventDefault(); send() }}>
            <TextArea label={t('tenant.note')} rows={2} maxLength={1000} placeholder={t('tenant.notePlaceholder')} value={text} onChange={(e) => setText(e.target.value)} error={submit.fields.text ?? (submit.error || undefined)} />
            <Button type="submit" kind="primary" disabled={submit.busy}>{t('tenant.addNote')}</Button>
          </form>
        )}
        {!data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : (
          <ul className="mt-4 space-y-3">
            {data.map((n) => <li key={n.id} className="rounded-xl bg-slate-50 p-3 text-sm dark:bg-slate-800/60"><p className="whitespace-pre-line break-words">{n.text}</p><p className="mt-1 text-[11px] text-slate-400">{n.by} · {fmtTime(n.at)}</p></li>)}
            {!data.length && <li className="text-sm text-slate-500">{t('tenant.noNotes')}</li>}
          </ul>
        )}
      </div>
    </section>
  )
}
