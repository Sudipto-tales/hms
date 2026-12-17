import { CalendarCheck, Check, ChevronDown, ChevronsUpDown, FileText, FlaskRound, HeartPulse, House, IdCard, Info, LogOut, Receipt, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation } from 'react-router'
import { store } from '../../lib/store.ts'
import { AppShell } from '../../ui/AppShell.tsx'
import { Note } from '../../ui/display.tsx'
import { Menu, MenuItem } from '../../ui/Menu.tsx'
import { Failed, Loading } from '../../ui/states.tsx'
import { initials, TONES } from '../../ui/styles.ts'
import { useHospital } from '../hospital/session.ts'
import { PersonContext, useMe, useSession, type Module } from './portal.ts'

const NAV: { to: string; label: 'home' | 'visits' | 'rx' | 'card' | 'reports' | 'bills'; icon: LucideIcon; needs?: Module[] }[] = [
  { to: '/', label: 'home', icon: House },
  { to: '/appointments', label: 'visits', icon: CalendarCheck, needs: ['appointments'] },
  { to: '/prescriptions', label: 'rx', icon: FileText, needs: ['prescriptions'] },
  { to: '/card', label: 'card', icon: IdCard },
  { to: '/reports', label: 'reports', icon: FlaskRound, needs: ['lab', 'radiology'] },
  { to: '/bills', label: 'bills', icon: Receipt, needs: ['billing'] },
]
const LAST = 'hms-portal-person'

export function RequirePatient() {
  const { state, retry } = useSession()
  const { pathname, search } = useLocation()
  if (state.status === 'loading') return <Loading />
  if (state.status === 'failed') return <Failed onRetry={retry} />
  if (state.status === 'out') return <Navigate to="/login" replace state={{ from: pathname + search }} />
  return <Shell />
}

function Shell() {
  const { t } = useTranslation()
  const me = useMe()
  const { name, theme } = useHospital()
  const { signOut } = useSession()
  const [chosen, setChosen] = useState(() => store.get(LAST) ?? '')
  // A family member who was removed isn't there any more: back to the first person.
  const person = me.people.find((p) => p.id === chosen) ?? me.people[0]
  const choose = (id: string) => {
    store.set(LAST, id)
    setChosen(id)
  }
  const badge = `grid place-items-center rounded-lg font-bold ${TONES.teal}`

  const face = (
    <>
      <span className={`${badge} h-8 w-8 shrink-0 text-xs`}>{initials(person.name)}</span>
      <span className="sb-label min-w-0 flex-1 text-left">
        <span className="block truncate text-[13px] font-semibold text-slate-900 dark:text-white">{person.name}</span>
        <span className="block truncate text-[11px] text-slate-500 dark:text-slate-400">{person.mrn}</span>
      </span>
    </>
  )
  const place = me.people.length > 1 ? (
    <Menu label={t('portal.switchTo')} width="w-64" trigger={<>{face}<ChevronsUpDown className="sb-label h-4 w-4 text-slate-400" /></>}
      className="flex w-full items-center gap-2.5 rounded-xl border border-slate-200 p-2 text-left transition hover:border-teal-300 hover:bg-teal-50/40 dark:border-slate-700 dark:hover:border-teal-700 dark:hover:bg-teal-500/5">
      {(close) => me.people.map((p) => (
        <button key={p.id} type="button" role="menuitem" className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-[13px] hover:bg-slate-100 dark:hover:bg-slate-700" onClick={() => { close(); choose(p.id) }}>
          <span className={`${badge} h-7 w-7 text-[10px]`}>{initials(p.name)}</span>
          <span className="min-w-0 flex-1"><span className="block truncate font-medium">{p.name}</span><span className="block truncate text-[11px] text-slate-500">{p.relation ? t(`portal.relations.${p.relation}`) : t('portal.you')} · {p.mrn}</span></span>
          {p.id === person.id && <Check className="h-4 w-4 text-teal-600" />}
        </button>
      ))}
    </Menu>
  ) : <div className="flex w-full items-center gap-2.5 rounded-xl border border-slate-200 p-2 dark:border-slate-700">{face}</div>

  const account = (
    <Menu label={t('shell.account')} width="w-64" trigger={<><span className={`${badge} h-6 w-6 text-[10px]`}>{initials(person.name)}</span><span>{person.name.split(' ')[0]}</span><ChevronDown className="h-4 w-4 text-slate-400" /></>}
      className="mr-1 flex h-9 items-center gap-2 whitespace-nowrap rounded-xl border border-slate-200 bg-white pl-1.5 pr-2 text-[13px] font-semibold text-slate-800 shadow-sm transition hover:border-teal-300 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100">
      {(close) => (
        <>
          <p className="px-2.5 py-2 text-xs text-slate-500">{t('portal.signedInAs', { last: me.phone })}</p>
          <MenuItem icon={LogOut} danger onClick={() => { close(); void signOut() }}>{t('shell.signOut')}</MenuItem>
        </>
      )}
    </Menu>
  )

  const items = NAV.filter((n) => !n.needs || n.needs.some((m) => me.modules[m] !== '')).map((n) => ({ to: n.to, label: t(`portal.nav.${n.label}`), icon: n.icon }))
  return (
    <PersonContext value={{ person, choose }}>
      <AppShell brand={{ icon: HeartPulse, name: theme?.displayName ?? name, sub: t('portal.door.sub'), logo: theme?.logoUrl ?? undefined }} place={place} nav={[{ group: t('portal.nav.group'), items }]} account={account}>
        {me.readOnly && <div className="mb-5"><Note tone="amber" icon={Info}>{t('portal.readOnly')}</Note></div>}
        {/* A different person starts every page afresh: no dialog or choice carries over. */}
        <Outlet key={person.id} />
      </AppShell>
    </PersonContext>
  )
}
