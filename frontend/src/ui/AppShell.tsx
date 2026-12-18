import { Moon, PanelLeft, Sun, X, type LucideIcon } from 'lucide-react'
import { Suspense, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { NavLink, useLocation } from 'react-router'
import { flipTheme } from '../lib/theme.ts'
import { store } from '../lib/store.ts'
import { ErrorBoundary } from './ErrorBoundary.tsx'
import { Loading } from './states.tsx'

export type NavGroup = { group: string; items: { to: string; label: string; icon: LucideIcon; count?: number }[] }
type Props = { brand: { icon: LucideIcon; name: string; sub: string; logo?: string }; place?: ReactNode; nav: NavGroup[]; account: ReactNode; tools?: ReactNode; last?: ReactNode; children: ReactNode }

const tool = 'rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-white'

export function ThemeButton({ className = tool }: { className?: string }) {
  const { t } = useTranslation()
  const [dark, setDark] = useState(() => document.documentElement.classList.contains('dark'))
  const Icon = dark ? Sun : Moon
  const toggle = () => {
    setDark(flipTheme())
  }
  return <button type="button" className={className} aria-label={t('shell.theme')} title={t('shell.theme')} onClick={toggle}><Icon className="h-5 w-5" /></button>
}

export function AppShell({ brand, place, nav, account, tools, last, children }: Props) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const [collapsed, setCollapsed] = useState(() => store.get('hms-sb') === '1')
  const [openAt, setOpenAt] = useState<string | null>(null)
  const mobileOpen = openAt === pathname // going to another page closes it
  const close = () => setOpenAt(null)

  useEffect(() => {
    if (!mobileOpen) return
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') close() }
    document.addEventListener('keydown', esc)
    return () => document.removeEventListener('keydown', esc)
  }, [mobileOpen])

  function toggle() {
    if (window.innerWidth < 1024) return setOpenAt(pathname)
    store.set('hms-sb', collapsed ? '0' : '1')
    setCollapsed(!collapsed)
  }

  return (
    <div className={`${collapsed ? 'sb-collapsed' : ''} ${mobileOpen ? 'sb-mobile-open' : ''}`}>
      <aside id="sidebar" className="fixed inset-y-0 left-0 z-40 flex flex-col border-r border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900">
        <div className="flex h-16 shrink-0 items-center gap-3 border-b border-slate-200 px-5 dark:border-slate-800">
          {brand.logo
            ? <img src={brand.logo} alt="" className="h-9 w-9 shrink-0 rounded-xl bg-white object-contain" />
            : <div className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-gradient-to-br from-slate-700 to-teal-700 text-white shadow-sm"><brand.icon className="h-5 w-5" /></div>}
          <div className="sb-label min-w-0 leading-tight">
            <p className="truncate text-[15px] font-bold tracking-tight text-slate-900 dark:text-white">{brand.name}</p>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">{brand.sub}</p>
          </div>
          <button type="button" className="ml-auto rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 lg:hidden dark:hover:bg-slate-800" aria-label={t('shell.closeMenu')} onClick={close}><X className="h-5 w-5" /></button>
        </div>
        {place && <div className="px-3 pt-3" data-tour="place">{place}</div>}
        <nav data-tour="menu" className="thin-scroll flex-1 overflow-y-auto overflow-x-hidden px-3 py-4" aria-label={t('shell.menu')}>
          {nav.map((g) => (
            <div key={g.group} className="mb-5">
              <p className="sb-group-title mb-2 px-3 text-[11px] font-semibold uppercase tracking-[.12em] text-slate-400 dark:text-slate-500">{g.group}</p>
              <ul className="space-y-0.5">
                {g.items.map(({ to, label, icon: Icon, count }) => (
                  <li key={to}>
                    <NavLink to={to} end={to === '/'} title={label} className="nav-link relative">
                      <Icon className="h-[18px] w-[18px] shrink-0" />
                      <span className="sb-label flex-1 text-left">{label}</span>
                      {!!count && (
                        <>
                          <span className="sb-badge-text sb-label ml-auto grid h-5 min-w-5 place-items-center rounded-full bg-rose-100 px-1.5 text-[11px] font-bold text-rose-600 dark:bg-rose-500/15 dark:text-rose-400">{count}</span>
                          <span className="sb-dot absolute right-2 top-2 h-2 w-2 rounded-full bg-rose-500" />
                        </>
                      )}
                    </NavLink>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </nav>
      </aside>
      {mobileOpen && <div className="overlay-blur fixed inset-0 z-30 bg-slate-900/40 lg:hidden" onClick={close} />}

      <div id="main" className="min-h-screen">
        <header className="sticky top-0 z-20 flex h-16 items-center gap-3 border-b border-slate-200 bg-white/85 px-4 backdrop-blur sm:px-6 dark:border-slate-800 dark:bg-slate-900/85">
          <button type="button" className={tool} aria-label={t('shell.openMenu')} onClick={toggle}><PanelLeft className="h-5 w-5" /></button>
          <div className="ml-auto flex items-center gap-1 sm:gap-1.5">
            {account}
            {tools}
            <ThemeButton />
            {last}
          </div>
        </header>
        <main className="px-4 py-6 sm:px-6 lg:px-8">
          <ErrorBoundary key={pathname}><Suspense fallback={<Loading />}>{children}</Suspense></ErrorBoundary>
        </main>
      </div>
    </div>
  )
}
