import { Briefcase, Calculator, ConciergeBell, FlaskRound, HeartPulse, LayoutDashboard, Pill, ScanLine, Stethoscope, User, Warehouse, type LucideIcon } from 'lucide-react'
import { lazy, Suspense, type ComponentType, type LazyExoticComponent } from 'react'
import { useTranslation } from 'react-i18next'
import { Card } from '../../ui/display.tsx'
import { ErrorBoundary } from '../../ui/ErrorBoundary.tsx'
import { Page } from '../../ui/Page.tsx'
import { Empty, Loading } from '../../ui/states.tsx'
import { CARD } from '../../ui/styles.ts'
import { streamPath, useLive } from './appointments/appointments.ts'
import { kindOf, longToday, partOfDay, shows, type Kind, type Widget } from './home/home.ts'
import { SetupCard } from './settings/SetupCard.tsx'
import { can, useHospital, useMe } from './session.ts'

const visits = () => import('./home/visits.tsx')
const money = () => import('./home/money.tsx')
const people = () => import('./home/people.tsx')
const work = () => import('./home/work.tsx')

type View = LazyExoticComponent<ComponentType<{ mine?: boolean }>>
/** Each area loads by itself, so one that breaks or is slow leaves the rest of the page alone. */
const from = <M, K extends keyof M>(load: () => Promise<M>, name: K) => lazy(async () => ({ default: (await load())[name] as ComponentType<{ mine?: boolean }> }))
const w = (View: View, module: string, perm = '', mine = false): Widget & { View: View; mine: boolean } => ({ View, module, perm, mine })

const today = from(visits, 'Today'), seen = from(visits, 'Seen'), waiting = from(visits, 'Waiting'), dayList = from(visits, 'DayList')
/** What can stand on a home page: the module and permission are the ones its route asks for. */
const WIDGETS = {
  today: w(today, 'appointments', 'appointment:read'), seen: w(seen, 'appointments', 'appointment:read'), waiting: w(waiting, 'appointments', 'appointment:read'),
  myToday: w(today, 'appointments', 'appointment:read', true), mySeen: w(seen, 'appointments', 'appointment:read', true), myWaiting: w(waiting, 'appointments', 'appointment:read', true),
  toArrive: w(from(visits, 'ToArrive'), 'appointments', 'appointment:read'),
  next: w(from(visits, 'NextPatient'), 'appointments', 'appointment:read'), myDay: w(dayList, 'appointments', 'appointment:read', true), arrivals: w(dayList, 'appointments', 'appointment:read'),
  weekSeen: w(from(visits, 'MyWeekSeen'), 'appointments', 'appointment:read'), inpatients: w(from(visits, 'MyInpatients'), 'ipd', 'bed:manage'),
  find: w(from(visits, 'FindPatient'), 'patients', 'patient:read'), doctorsNow: w(from(visits, 'DoctorsNow'), 'appointments', 'appointment:read'),
  slots: w(from(visits, 'OpenSlots'), 'appointments', 'appointment:create'), unpaid: w(from(visits, 'Unpaid'), 'billing', 'invoice:create'),
  collected: w(from(money, 'Collected'), 'billing', 'report:finance'), billed: w(from(money, 'Billed'), 'billing', 'report:finance'),
  outstanding: w(from(money, 'Outstanding'), 'billing', 'report:finance'), unbilled: w(from(money, 'Unbilled'), 'billing', 'report:finance'),
  trend: w(from(money, 'TwoWeeks'), 'billing', 'report:finance'), dues: w(from(money, 'Dues'), 'billing', 'report:finance'), modes: w(from(money, 'Modes'), 'billing', 'report:finance'),
  dayClose: w(from(money, 'DayClose'), 'billing', 'report:finance'), payRun: w(from(money, 'PayRun'), 'payroll', 'payroll:read'),
  inToday: w(from(people, 'InToday'), 'attendance', 'attendance:read'), away: w(from(people, 'Away'), 'attendance', 'attendance:read'), notIn: w(from(people, 'NotIn'), 'attendance', 'attendance:read'),
  employees: w(from(people, 'Employees'), 'attendance', 'attendance:read'), approvals: w(from(people, 'Approvals'), 'attendance', 'leave:approve'),
  turnout: w(from(people, 'Turnout'), 'attendance', 'attendance:read'), gaps: w(from(people, 'Gaps'), 'shifts', 'shift:manage'),
  myShift: w(from(people, 'MyShiftToday'), 'attendance'), worked: w(from(people, 'MyWorked'), 'attendance'), leaveLeft: w(from(people, 'MyLeaveLeft'), 'attendance'),
  punch: w(from(people, 'MyPunch'), 'attendance'), myWeek: w(from(people, 'MyWeek'), 'shifts'), balances: w(from(people, 'MyBalances'), 'attendance'), slip: w(from(people, 'MySlip'), 'payroll'),
  beds: w(from(work, 'Beds'), 'ipd', 'bed:manage'), bedsFree: w(from(work, 'BedsFree'), 'ipd', 'bed:manage'), wards: w(from(work, 'Wards'), 'ipd', 'bed:manage'),
  er: w(from(work, 'ERNow'), 'emergency', 'emergency:manage'), erList: w(from(work, 'ERList'), 'emergency', 'emergency:manage'),
  toCollect: w(from(work, 'LabToCollect'), 'lab', 'lab:read'), inProcess: w(from(work, 'LabInProcess'), 'lab', 'lab:read'), toVerify: w(from(work, 'LabToVerify'), 'lab', 'lab:read'),
  labList: w(from(work, 'LabList'), 'lab', 'lab:read'), labCritical: w(from(work, 'LabCritical'), 'lab', 'lab:read'),
  toScan: w(from(work, 'RadToScan'), 'radiology', 'rad:read'), toReport: w(from(work, 'RadToReport'), 'radiology', 'rad:read'), radList: w(from(work, 'RadList'), 'radiology', 'rad:read'),
  radCritical: w(from(work, 'RadCritical'), 'radiology', 'rad:read'),
  rxWaiting: w(from(work, 'RxWaiting'), 'dispense', 'pharmacy:manage'), sold: w(from(work, 'SoldToday'), 'dispense', 'pharmacy:manage'), rxList: w(from(work, 'RxList'), 'dispense', 'pharmacy:manage'),
  low: w(from(work, 'LowStock'), 'inventory', 'stock:view'), expired: w(from(work, 'Expired'), 'inventory', 'stock:view'), stockList: w(from(work, 'StockList'), 'inventory', 'stock:view'),
  pos: w(from(work, 'POsOpen'), 'inventory', 'stock:view'),
}
type Name = keyof typeof WIDGETS

const HOMES: Record<Kind, { icon: LucideIcon; tiles: Name[]; main: Name[]; side: Name[] }> = {
  overview: { icon: LayoutDashboard, tiles: ['today', 'beds', 'collected', 'inToday'], main: ['trend', 'arrivals'], side: ['labCritical', 'radCritical', 'doctorsNow', 'wards', 'approvals'] },
  doctor: { icon: Stethoscope, tiles: ['myToday', 'mySeen', 'myWaiting', 'er'], main: ['next', 'myDay', 'weekSeen'], side: ['labCritical', 'radCritical', 'inpatients'] },
  desk: { icon: ConciergeBell, tiles: ['today', 'toArrive', 'waiting', 'seen'], main: ['find', 'arrivals'], side: ['doctorsNow', 'slots', 'unpaid'] },
  finance: { icon: Calculator, tiles: ['collected', 'billed', 'outstanding', 'unbilled'], main: ['trend', 'dues'], side: ['dayClose', 'modes', 'payRun'] },
  hr: { icon: Briefcase, tiles: ['employees', 'inToday', 'away', 'notIn'], main: ['approvals', 'turnout'], side: ['payRun', 'gaps'] },
  pharmacy: { icon: Pill, tiles: ['rxWaiting', 'sold', 'low', 'expired'], main: ['rxList'], side: ['stockList'] },
  lab: { icon: FlaskRound, tiles: ['toCollect', 'inProcess', 'toVerify'], main: ['labList'], side: ['labCritical'] },
  imaging: { icon: ScanLine, tiles: ['toScan', 'toReport'], main: ['radList'], side: ['radCritical'] },
  store: { icon: Warehouse, tiles: ['low', 'expired', 'pos'], main: ['stockList'], side: [] },
  ward: { icon: HeartPulse, tiles: ['beds', 'bedsFree', 'er', 'today'], main: ['erList', 'arrivals'], side: ['wards'] },
  mine: { icon: User, tiles: ['myShift', 'worked', 'leaveLeft'], main: ['myWeek', 'balances'], side: ['punch', 'slip'] },
}

export default function HomePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const own = kindOf(me)
  const pick = (kind: Kind) => {
    const on = (names: Name[]) => names.filter((n) => shows(WIDGETS[n], me))
    const h = HOMES[kind]
    return { kind, icon: h.icon, tiles: on(h.tiles), main: on(h.main), side: on(h.side) }
  }
  const any = (h: ReturnType<typeof pick>) => h.tiles.length + h.main.length + h.side.length > 0
  // With every module of the role off, what everyone has is still there.
  const home = any(pick(own)) ? pick(own) : { ...pick('mine'), kind: own, icon: HOMES[own].icon }
  useLive(streamPath(), ['appointments'], shows(WIDGETS.today, me) && [...home.tiles, ...home.main].some((n) => WIDGETS[n].module === 'appointments'))
  const one = home.main.length === 0 || home.side.length === 0
  const Icon = home.icon
  return (
    <Page title={t(`home.kind.${own}`)} sub={t(`home.sub.${own}`)} crumbs={[[name, '/'], [t(`home.kind.${own}`)]]}>
      {can(me, 'settings:manage') && <SetupCard />}
      <div className="fade-in space-y-5">
        <div className="flex items-center gap-4 rounded-2xl bg-gradient-to-r from-teal-700 to-teal-600 p-5 text-white shadow-card">
          <span className="grid h-12 w-12 shrink-0 place-items-center rounded-2xl bg-white/15"><Icon className="h-6 w-6" /></span>
          <div className="min-w-0"><p className="text-lg font-bold">{t(`home.hello.${partOfDay()}`, { name: me.user.name })}</p>
            <p className="text-sm text-white/90">{longToday()}</p></div>
        </div>
        {!any(home) && <Card><Empty icon={LayoutDashboard} tone="teal" title={t('hshell.emptyTitle')} text={t('home.empty')} /></Card>}
        {home.tiles.length > 0 && <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">{home.tiles.map((n) => <Slot key={n} name={n} small />)}</div>}
        <div className={`grid gap-5 ${one ? '' : 'xl:grid-cols-3'}`}>
          {home.main.length > 0 && <div className={`min-w-0 space-y-5 ${one ? '' : 'xl:col-span-2'}`}>{home.main.map((n) => <Slot key={n} name={n} />)}</div>}
          {home.side.length > 0 && <div className="min-w-0 space-y-5">{home.side.map((n) => <Slot key={n} name={n} />)}</div>}
        </div>
      </div>
    </Page>
  )
}

function Slot({ name, small }: { name: Name; small?: boolean }) {
  const { View, mine } = WIDGETS[name]
  return <ErrorBoundary><Suspense fallback={<div className={`${CARD} ${small ? 'h-[74px]' : ''}`}>{!small && <Loading />}</div>}><View mine={mine} /></Suspense></ErrorBoundary>
}
