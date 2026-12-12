import { Activity, BadgeIndianRupee, Bell as BellIcon, Building2, ChevronDown, Gem, Globe, KeyRound, Landmark, Layers, LayoutDashboard, LogOut, Rocket, ScrollText, Settings, ShieldHalf, UsersRound, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router'
import { AppShell, type NavGroup } from '../../ui/AppShell.tsx'
import { Menu, MenuItem } from '../../ui/Menu.tsx'
import { Failed, Loading } from '../../ui/states.tsx'
import { initials, TONES } from '../../ui/styles.ts'
import { ROLE_TONE } from './roles.ts'
import { ReauthDialog } from './ReauthDialog.tsx'
import { useBoard } from './board.ts'
import { useMe, useSession } from './session.ts'


export function RequireSession() {
  const { state, retry } = useSession()
  const { pathname, search } = useLocation()
  if (state.status === 'loading') return <Loading />
  if (state.status === 'failed') return <Failed onRetry={retry} />
  if (state.status === 'out') return <Navigate to="/login" replace state={{ from: pathname + search }} />
  return <Shell />
}

type Entry = { to: string; label: string; icon: LucideIcon; needs?: string }

function Shell() {
  const { t } = useTranslation()
  const me = useMe()
  const { signOut } = useSession()
  const role = t(`roles.${me.user.role}`)
  const badge = `grid place-items-center rounded-lg font-bold ${TONES[ROLE_TONE[me.user.role]]}`

  // Each step adds its own pages here.
  const all: { group: string; items: Entry[] }[] = [
    { group: t('shell.overview'), items: [{ to: '/', label: t('shell.dashboard'), icon: LayoutDashboard }] },
    { group: t('shell.tenants'), items: [{ to: '/tenants', label: t('shell.allTenants'), icon: Building2, needs: 'console:view' }] },
    { group: t('shell.billing'), items: [{ to: '/subscriptions', label: t('subs.title'), icon: Gem, needs: 'console:view' }, { to: '/payments', label: t('shell.payments'), icon: BadgeIndianRupee, needs: 'account:view' }, { to: '/accounts', label: t('shell.accounts'), icon: Landmark, needs: 'account:view' }, { to: '/plans', label: t('plans.title'), icon: Layers, needs: 'module:view' }] },
    { group: t('shell.support'), items: [{ to: '/requests', label: t('access.title'), icon: KeyRound, needs: 'reset:approve' }, { to: '/team', label: t('team.title'), icon: UsersRound, needs: 'team:manage' }, { to: '/audit', label: t('audit.title'), icon: ScrollText, needs: 'console:view' }] },
    { group: t('shell.system'), items: [{ to: '/system', label: t('sys.title'), icon: Activity, needs: 'health:view' }, { to: '/deployments', label: t('deploys.title'), icon: Rocket, needs: 'deployment:view' }, { to: '/settings', label: t('invoicing.title'), icon: Settings, needs: 'console:view' }] },
  ]
  const nav: NavGroup[] = all
    .map((g) => ({ ...g, items: g.items.filter((i) => !i.needs || me.permissions.includes(i.needs)) }))
    .filter((g) => g.items.length)

  const account = (
    <Menu
      label={t('shell.account')}
      width="w-72"
      className="mr-1 flex h-9 items-center gap-2 whitespace-nowrap rounded-xl border border-slate-200 bg-white pl-1.5 pr-2 text-[13px] font-semibold text-slate-800 shadow-sm transition hover:border-teal-300 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
      trigger={(
        <>
          <span className={`${badge} h-6 w-6 text-[10px]`}>{initials(me.user.name)}</span>
          <span className="hidden font-normal text-slate-500 sm:inline dark:text-slate-400">{t('shell.signedInAs')}</span>
          <span>{me.user.name.split(' ')[0]} · {role}</span>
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
            </span>
          </div>
          <MenuItem icon={LogOut} danger onClick={() => { close(); void signOut() }}>{t('shell.signOut')}</MenuItem>
        </>
      )}
    </Menu>
  )

  const place = (
    <div className="flex items-center gap-2.5 rounded-xl border border-slate-200 p-2 dark:border-slate-700">
      <span className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-slate-900 text-white dark:bg-white dark:text-slate-900"><Globe className="h-4 w-4" /></span>
      <span className="sb-label min-w-0 flex-1">
        <span className="block truncate text-[13px] font-semibold text-slate-900 dark:text-white">{window.location.hostname}</span>
        <span className="block truncate text-[11px] text-slate-500 dark:text-slate-400">{t('shell.teamOnly')}</span>
      </span>
    </div>
  )

  return (
    <AppShell
      brand={{ icon: ShieldHalf, name: t('brand.name'), sub: t('brand.console') }}
      place={place}
      nav={nav}
      account={account}
      tools={<><Bell /><button type="button" className="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-rose-600 dark:hover:bg-slate-800" aria-label={t('shell.signOut')} title={t('shell.signOut')} onClick={() => void signOut()}><LogOut className="h-5 w-5" /></button></>}
    >
      <Outlet />
      <ReauthDialog />
    </AppShell>
  )
}

// The demo's bell: open alerts and waiting requests, a click opens the dashboard.
function Bell() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { data } = useBoard()
  const n = (data?.tiles.alerts ?? 0) + (data?.tiles.requests ?? 0)
  return (
    <button type="button" className="relative rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-white" aria-label={n ? `${t('dashboard.bell')} (${n})` : t('dashboard.bell')} title={t('dashboard.bell')} onClick={() => void navigate('/')}>
      <BellIcon className="h-5 w-5" />
      {n > 0 && <span className="absolute -right-0.5 -top-0.5 grid h-[18px] min-w-[18px] place-items-center rounded-full bg-rose-500 px-1 text-[10px] font-bold text-white ring-2 ring-white dark:ring-slate-900">{n}</span>}
    </button>
  )
}
