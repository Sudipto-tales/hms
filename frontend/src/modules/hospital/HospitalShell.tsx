import { Building2, Check, Compass, FolderCog, FolderOpen, Search, ChevronDown, ChevronsUpDown, CircleX, HeartPulse, Hospital, LaptopMinimalCheck, LifeBuoy, LogOut, VenetianMask } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router'
import { ApiError, isSessionOver } from '../../lib/api.ts'
import { fmtDate } from '../../lib/date.ts'
import { AppShell } from '../../ui/AppShell.tsx'
import { Menu, MenuItem } from '../../ui/Menu.tsx'
import { Failed, Loading } from '../../ui/states.tsx'
import { initials, TONES } from '../../ui/styles.ts'
import { toast } from '../../ui/toast.ts'
import { hospital } from './api.ts'
import { ReauthDialog } from './auth/ReauthDialog.tsx'
import { TermsPage } from './auth/TermsPage.tsx'
import { OwnPasswordPage } from './auth/OwnPasswordPage.tsx'
import { branchId, setBranch } from './branch.ts'
import { MENU, OPEN_WHEN_ENDED, visible } from './menu.ts'
import { isLang, savedLang, setLang } from '../../i18n/index.ts'
import { Bell } from './personal/Bell.tsx'
import { Helper } from './personal/Helper.tsx'
import { LangMenu } from './personal/LangMenu.tsx'
import { Palette } from './personal/Palette.tsx'
import { usePrefs, useSavePrefs } from './personal/personal.ts'
import { StorageDialog } from './personal/StorageDialog.tsx'
import { Tour } from './personal/Tour.tsx'
import { hasEnded, useHospital, useMe, useSession, type Me } from './session.ts'
import { Banner, Ended } from './subscription/Ended.tsx'

export function RequireSession() {
  const { state, retry } = useSession()
  const { pathname, search } = useLocation()
  if (state.status === 'loading') return <Loading />
  if (state.status === 'failed') return <Failed onRetry={retry} />
  if (state.status === 'out') return <Navigate to="/login" replace state={{ from: pathname + search }} />
  if (state.me.user.mustChangePassword) return <OwnPasswordPage me={state.me} />
  if (state.me.terms) return <TermsPage me={state.me} />
  if (!state.me.branch && state.me.branches?.length) return <PickBranch me={state.me} />
  return <Shell />
}

/** Chooses the branch to work in (the last one used, else the first) and asks what it allows there. */
function PickBranch({ me }: { me: Me }) {
  const { signIn } = useSession()
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const ids = (me.branches ?? []).map((b) => b.id)
    setBranch(ids.includes(branchId()) ? branchId() : ids[0])
    hospital.get<Me>('/auth/me').then(signIn, (e) => { if (!isSessionOver(e)) setFailed(true) })
  }, [me, signIn])
  return failed ? <Failed onRetry={() => window.location.reload()} /> : <Loading />
}

function Shell() {
  const { t } = useTranslation()
  const me = useMe()
  const { name, theme } = useHospital()
  const { signIn, signOut } = useSession()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const role = t(me.user.admin ? 'hshell.admin' : 'hshell.staff')
  const badge = `grid place-items-center rounded-lg font-bold ${TONES.amber}`

  // A page asking after the subscription ended gets 402: ask who we are again, and show the right screen.
  useEffect(() => {
    hospital.hooks.onEnded = () => { void hospital.get<Me>('/auth/me').then(signIn, () => {}) }
    return () => { hospital.hooks.onEnded = () => {} }
  }, [signIn])
  const closed = hasEnded(me.subscription) && !(me.user.admin && OPEN_WHEN_ENDED.includes(pathname))

  const prefs = usePrefs(!me.persona && !closed)
  const save = useSavePrefs()
  const [finding, setFinding] = useState(false), [storing, setStoring] = useState(false), [touring, setTouring] = useState<boolean | null>(null)
  const p = prefs.data
  // The language kept with the login follows the person to another computer; a first login keeps what was picked on the sign-in page.
  useEffect(() => { if (p?.saved && isLang(p.lang) && p.lang !== (savedLang() ?? 'en')) void setLang(p.lang).catch(() => {}) }, [p?.saved, p?.lang])
  const keep = (change: Parameters<typeof save.mutate>[0]) => { if (!me.persona) save.mutate(change) } // lost only if offline: it is asked again
  useEffect(() => {
    const keys = (e: KeyboardEvent) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && !closed) { e.preventDefault(); setFinding((on) => !on) } }
    document.addEventListener('keydown', keys)
    return () => document.removeEventListener('keydown', keys)
  }, [closed])
  const tour = touring ?? (!!p && !p.toured && pathname === '/')
  const endTour = () => { setTouring(false); if (p && !p.toured) keep({ toured: true, ...(p.saved ? {} : { lang: isLang(savedLang()) ? savedLang() as 'hi' : 'en' }) }) }

  async function forget() {
    try {
      await hospital.post('/auth/device/forget')
      signIn({ ...me, trustedUntil: null })
      toast(t('hshell.forgotten'), t('hshell.forgottenText'))
    } catch (e) {
      if (!isSessionOver(e)) toast((e as ApiError).message, '', 'rose', CircleX)
    }
  }

  const account = (
    <Menu
      label={t('shell.account')}
      width="w-72"
      className="mr-1 flex h-9 items-center gap-2 whitespace-nowrap rounded-xl border border-slate-200 bg-white pl-1.5 pr-2 text-[13px] font-semibold text-slate-800 shadow-sm transition hover:border-teal-300 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
      trigger={(
        <>
          <span className={`${badge} h-6 w-6 text-[10px]`}>{initials(me.user.name)}</span>
          <span>{me.user.name.split(' ')[0]}<span className="hidden sm:inline"> · {role}</span></span>
          <ChevronDown className="h-4 w-4 text-slate-400" />
        </>
      )}
    >
      {(close) => (
        <>
          <div className="flex items-center gap-3 p-2.5">
            <span className={`${badge} h-8 w-8 shrink-0 text-xs`}>{initials(me.user.name)}</span>
            <span className="min-w-0 flex-1">
              <span className="block truncate text-[13px] font-semibold text-slate-900 dark:text-white">{me.user.name} <span className="font-normal text-slate-400">· {role}</span></span>
              <span className="block truncate text-[11px] text-slate-500">{me.user.email}</span>
              {me.trustedUntil && <span className="block truncate text-[11px] text-slate-500">{t('hshell.trusted', { date: fmtDate(me.trustedUntil) })}</span>}
            </span>
          </div>
          {me.trustedUntil && <MenuItem icon={LaptopMinimalCheck} onClick={() => { close(); void forget() }}>{t('hshell.forget')}</MenuItem>}
          {p && <MenuItem icon={FolderCog} onClick={() => { close(); setStoring(true) }}>{t('me.storage')}</MenuItem>}
          {p?.folder && p.storage !== 'device' && <MenuItem icon={FolderOpen} onClick={() => { close(); window.open(p.folder, '_blank', 'noopener,noreferrer') }}>{t('me.openFolder', { name: t(`me.${p.storage}`) })}</MenuItem>}
          {!closed && <MenuItem icon={Compass} onClick={() => { close(); void navigate('/'); setTouring(true) }}>{t('me.tour')}</MenuItem>}
          <MenuItem icon={LifeBuoy} onClick={() => { close(); void navigate('/support-access') }}>{t('support.title')}</MenuItem>
          <MenuItem icon={LogOut} danger onClick={() => { close(); void signOut() }}>{t(me.persona ? 'persona.end' : 'shell.signOut')}</MenuItem>
        </>
      )}
    </Menu>
  )

  const branches = me.branches ?? []
  const here = branches.find((b) => b.id === me.branch)
  const switchTo = (id: string) => {
    setBranch(id)
    hospital.get<Me>('/auth/me').then((next) => {
      signIn(next)
      toast(t('hshell.branchSwitched'), branches.find((b) => b.id === id)?.name ?? '', 'teal', Building2)
    }, (e) => { if (!isSessionOver(e)) toast((e as ApiError).message, '', 'rose', CircleX) })
  }
  const placeInner = (
    <>
      <span className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-slate-900 text-white dark:bg-white dark:text-slate-900"><Hospital className="h-4 w-4" /></span>
      <span className="sb-label min-w-0 flex-1 text-left">
        <span className="block truncate text-[13px] font-semibold text-slate-900 dark:text-white">{name}</span>
        <span className="block truncate text-[11px] text-slate-500 dark:text-slate-400">{here?.name ?? window.location.hostname}</span>
      </span>
    </>
  )
  const place = branches.length > 1 ? (
    <Menu
      label={t('hshell.branches', { name })}
      width="w-64"
      className="flex w-full items-center gap-2.5 rounded-xl border border-slate-200 p-2 text-left transition hover:border-teal-300 hover:bg-teal-50/40 dark:border-slate-700 dark:hover:border-teal-700 dark:hover:bg-teal-500/5"
      trigger={<>{placeInner}<ChevronsUpDown className="sb-label h-4 w-4 text-slate-400" /></>}
    >
      {(close) => (
        <>
          <p className="px-2.5 pb-1 pt-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">{t('hshell.branches', { name })}</p>
          {branches.map((b) => (
            <button key={b.id} type="button" role="menuitem" className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-[13px] hover:bg-slate-100 dark:hover:bg-slate-700" onClick={() => { close(); if (b.id !== me.branch) switchTo(b.id) }}>
              <Building2 className="h-4 w-4 text-slate-400" /><span className="flex-1">{b.name}</span>{b.id === me.branch && <Check className="h-4 w-4 text-teal-600" />}
            </button>
          ))}
        </>
      )}
    </Menu>
  ) : <div className="flex items-center gap-2.5 rounded-xl border border-slate-200 p-2 dark:border-slate-700">{placeInner}</div>

  return (
    <AppShell
      brand={{ icon: HeartPulse, name: theme?.displayName ?? t('brand.name'), sub: t('hlogin.sub'), logo: theme?.logoUrl }}
      place={place}
      nav={[{ group: t('hshell.overview'), items: visible(MENU, me).map((e) => ({ ...e, label: t(`hshell.${e.label}`) })) }]}
      account={account}
      tools={<>
        {!closed && <button type="button" data-tour="search" className="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-white" aria-label={t('me.search')} title={`${t('me.search')} (Ctrl K)`} aria-keyshortcuts="Control+K Meta+K" onClick={() => setFinding(true)}><Search className="h-5 w-5" /></button>}
        {!closed && !me.persona && <Bell />}
        <LangMenu onPick={(lang) => keep({ lang })} /></>}
      last={<button type="button" className="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-rose-600 dark:hover:bg-slate-800" aria-label={t('shell.signOut')} title={t('shell.signOut')} onClick={() => void signOut()}><LogOut className="h-5 w-5" /></button>}
    >
      {me.persona && <PersonaBar persona={me.persona} name={me.user.name} onEnd={() => void signOut()} />}
      {closed ? <Ended /> : <><Banner /><div data-tour={pathname === '/' ? 'page' : undefined}><Outlet /></div></>}
      <ReauthDialog />
      {!closed && pathname !== '/pharmacy' && <Helper />}
      {finding && <Palette onClose={() => setFinding(false)} />}
      {storing && p && <StorageDialog prefs={p} onClose={() => setStoring(false)} />}
      {tour && !closed && pathname === '/' && <Tour onEnd={endTour} />}
    </AppShell>
  )
}

/** demo/assets/persona-bar.js: on every screen while the HMS team views as this user. */
export function PersonaBar({ persona, name, onEnd }: { persona: NonNullable<Me['persona']>; name: string; onEnd: () => void }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Date.now())
  const left = Math.max(0, Math.round((new Date(persona.ends).getTime() - now) / 1000))
  useEffect(() => {
    if (left <= 0) return onEnd()
    const timer = setTimeout(() => setNow(Date.now()), 1000)
    return () => clearTimeout(timer)
  }, [left, onEnd])
  return (
    <div className="sticky top-0 z-[60] -mx-4 -mt-6 mb-6 flex flex-wrap items-center gap-3 bg-violet-600 px-4 py-2 text-sm text-white sm:-mx-6 sm:px-6 lg:-mx-8 lg:px-8" role="status">
      <VenetianMask className="h-4 w-4" />
      <span>{t('persona.bar', { by: persona.by, name, mode: t(persona.write ? 'support.write' : 'support.readOnly') })}</span>
      <span className="rounded-md bg-white/15 px-2 py-0.5 font-mono font-bold" role="timer">{Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')}</span>
      <span className="flex-1" />
      <button type="button" className="rounded-lg bg-white/15 px-3 py-1 text-xs font-semibold hover:bg-white/25" onClick={onEnd}>{t('persona.end')}</button>
    </div>
  )
}
