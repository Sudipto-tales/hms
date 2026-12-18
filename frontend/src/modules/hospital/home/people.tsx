import { ArrowLeftRight, CalendarCheck, CalendarOff, Check, Clock, Plane, UserCheck, UserX, Users, Wallet } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { inr, today } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Bar } from '../../../ui/display.tsx'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { addDays, mondayOf, showDay, showMonth, useAct, useLeaves, useMyDays, useMyLeave, useMyShifts, useRegister, useRoster, type DayStatus, type Leave } from '../hr/hr.ts'
import { Punch as PunchCard } from '../hr/MyAttendancePage.tsx'
import { useMySlips } from '../payroll/payroll.ts'
import { Box, More, None, Num, Row, Rows } from './parts.tsx'

const IN: DayStatus[] = ['present', 'late', 'half']
const SEGMENTS: [DayStatus, string][] = [['present', 'bg-emerald-500'], ['late', 'bg-amber-400'], ['half', 'bg-sky-400'], ['leave', 'bg-violet-400'], ['absent', 'bg-rose-500'], ['waiting', 'bg-slate-300 dark:bg-slate-600']]

/** Today's register without the people who have the day off. */
function useDue() {
  const q = useRegister(today())
  const rows = (q.data?.rows ?? []).filter((r) => r.status && r.status !== 'off' && r.status !== 'holiday')
  return { q, rows, n: (...s: DayStatus[]) => rows.filter((r) => s.includes(r.status as DayStatus)).length }
}

export function InToday() {
  const { t } = useTranslation()
  const { q, rows, n } = useDue()
  return <Num q={q} icon={UserCheck} tone="emerald" label={t('home.inToday')} value={() => <>{n(...IN)}<span className="text-sm font-medium text-slate-400"> / {rows.length}</span></>} sub={() => (rows.length ? `${Math.round(n(...IN) / rows.length * 100)}%` : '')} to="/attendance" />
}
export function Away() {
  const { t } = useTranslation()
  const { q, n } = useDue()
  return <Num q={q} icon={CalendarOff} tone="amber" label={t('home.onLeave')} value={() => n('leave')} to="/attendance" />
}
export function NotIn() {
  const { t } = useTranslation()
  const { q, n } = useDue()
  return <Num q={q} icon={UserX} tone="rose" label={t('home.notIn')} value={() => n('waiting', 'absent')} to="/attendance" />
}
export function Employees() {
  const { t } = useTranslation()
  const q = useRegister(today())
  return <Num q={q} icon={Users} tone="violet" label={t('home.employees')} value={() => q.data!.rows.length} to="/attendance" />
}

export function Approvals() {
  const { t } = useTranslation()
  const q = useLeaves()
  const { busy, act } = useAct()
  const list = (q.data?.requests ?? []).filter((l) => l.status === 'pending')
  const approve = (l: Leave) => act(async () => {
    const { schedule } = await hospital.post<{ schedule: '' | 'blocked' | 'unchanged' }>(`/leave/${l.id}/decide`, { approve: true, note: '' })
    toast(t('hr.leaveApproved'), schedule ? t(`hr.schedule.${schedule}`) : l.name, 'emerald', CalendarCheck)
  }, t('hr.notSaved'))
  return (
    <Box q={q} title={t('home.approvals')} sub={() => t('home.approvalsSub', { count: list.length })} right={<More to="/leave">{t('hshell.leave')}</More>}>
      {() => list.length === 0 ? <None>{t('hr.noLeavePending')}</None> : <Rows>{list.slice(0, 6).map((l) => {
        const clash = l.shifts.length + l.away.length > 0
        return <Row key={l.id} name={l.name} tone="violet" title={`${l.name} · ${t('hr.typeLeave', { type: l.type })}`} sub={`${showDay(l.from)}${l.to === l.from ? '' : ` – ${showDay(l.to)}`} · ${t('hr.days', { count: l.days })} · ${l.reason}`}>
          {/* A clash needs the roster check on the leave page before it is approved. */}
          {clash ? <><Badge tone="amber">{t('home.clash')}</Badge><More to="/leave">{t('home.review')}</More></>
            : <Button kind="primary" size="h-8 px-3" icon={Check} disabled={busy} aria-label={t('hr.approveOf', { name: l.name })} onClick={() => void approve(l)}>{t('hr.approve')}</Button>}
        </Row>
      })}</Rows>}
    </Box>
  )
}

export function Turnout() {
  const { t } = useTranslation()
  const { q, rows } = useDue()
  const jobs = [...new Set(rows.map((r) => r.jobType))].map((j) => [j, rows.filter((r) => r.jobType === j)] as const).sort((a, b) => b[1].length - a[1].length)
  return (
    <Box q={q} title={t('home.turnout')} sub={() => t('home.turnoutSub')} right={<More to="/attendance">{t('hshell.attendance')}</More>}>
      {() => jobs.length === 0 ? <None>{t('home.nobodyDue')}</None> : <>
        <p className="flex flex-wrap gap-3 px-5 pt-4 text-[11px] text-slate-500">{SEGMENTS.map(([s, c]) => <span key={s} className="inline-flex items-center gap-1"><span className={`h-2 w-2 rounded-full ${c}`} />{t(`hr.day.${s}`)}</span>)}</p>
        <ul className="space-y-3 p-5">{jobs.map(([j, list]) => {
          const count = (s: DayStatus) => list.filter((r) => r.status === s).length
          const text = SEGMENTS.filter(([s]) => count(s)).map(([s]) => `${t(`hr.day.${s}`)} ${count(s)}`).join(', ')
          return <li key={j} className="grid grid-cols-[110px_minmax(0,1fr)_44px] items-center gap-3 text-sm"><span className="truncate">{t(`staff.jobs.${j}`)}</span>
            <span role="img" aria-label={text} title={text} className="flex h-3 gap-0.5 overflow-hidden rounded-full">{SEGMENTS.map(([s, c]) => count(s) > 0 && <span key={s} className={c} style={{ flexGrow: count(s) }} />)}</span>
            <span className="text-right text-xs tabular-nums text-slate-500">{IN.reduce((n, s) => n + count(s), 0)}/{list.length}</span></li>
        })}</ul></>}
    </Box>
  )
}

/** This week's shifts nobody has, among nurses: demo renderHR "Roster gaps". */
export function Gaps() {
  const { t } = useTranslation()
  const q = useRoster(mondayOf(today()))
  const nurses = (q.data?.rows ?? []).filter((r) => r.jobType === 'nurse')
  const used = (q.data?.shifts ?? []).filter((s) => s.active && nurses.some((n) => n.cells.some((c) => c.plan === s.id)))
  const gaps = Array.from({ length: 7 }, (_, i) => i).flatMap((i) => used.filter((s) => !nurses.some((n) => n.cells[i]?.plan === s.id)).map((s) => ({ i, s })))
  const swaps = (q.data?.swaps ?? []).filter((s) => s.status === 'agreed').length
  return (
    <Box q={q} title={t('home.gaps')} sub={() => t(gaps.length ? 'home.gapsSub' : 'home.noGaps')} right={<More to="/shifts">{t('home.roster')}</More>}>
      {() => <Rows>
        {swaps > 0 && <Row icon={ArrowLeftRight} tone="sky" title={t('home.swaps', { count: swaps })} sub={t('home.swapsSub')} />}
        {gaps.slice(0, 5).map(({ i, s }) => <Row key={`${i}${s.id}`} badge={s.code} tone="rose" title={`${showDay(addDays(q.data!.monday, i))} · ${s.name}`} sub={`${s.starts}–${s.ends}`} />)}
        {gaps.length > 5 && <li className="px-5 py-2 text-xs text-slate-500">{t('home.more', { n: gaps.length - 5 })}</li>}
        {gaps.length + swaps === 0 && <li><None>{t('home.noGaps')}</None></li>}
      </Rows>}
    </Box>
  )
}

// ---- my own ----

const month = () => today().slice(0, 7)

export function MyShiftToday() {
  const { t } = useTranslation()
  const q = useMyDays(month())
  const s = q.data?.today.shift
  return <Num q={q} icon={Clock} tone="sky" label={t('home.myShift')} value={() => s?.name ?? '—'} sub={() => (s ? `${s.starts}–${s.ends}` : '')} to="/me/attendance" />
}
export function MyWorked() {
  const { t } = useTranslation()
  const q = useMyDays(month())
  return <Num q={q} icon={CalendarCheck} tone="emerald" label={t('home.worked')} value={() => q.data!.days.filter((d) => IN.includes(d.status as DayStatus)).length} to="/me/attendance" />
}
export function MyLeaveLeft() {
  const { t } = useTranslation()
  const q = useMyLeave()
  return <Num q={q} icon={Plane} tone="violet" label={t('home.leaveLeft')} value={() => q.data!.balances.filter((b) => b.paid && b.limited).reduce((n, b) => n + b.left, 0)} to="/me/leave" />
}
export function MyPunch() {
  const { t } = useTranslation()
  const q = useMyDays(month())
  return q.data ? <PunchCard mine={q.data} /> : <Box q={q} title={t('hshell.myAttendance')}>{() => null}</Box>
}
export function MyWeek() {
  const { t } = useTranslation()
  const q = useMyShifts(true)
  const days = (q.data?.days ?? []).filter((d) => d.day >= today()).slice(0, 7)
  return (
    <Box q={q} title={t('home.myWeek')} sub={() => t('home.myWeekSub')} right={<More to="/me/attendance">{t('hshell.myAttendance')}</More>}>
      {() => days.length === 0 ? <None>{t('hr.noRoster')}</None> : <ul className="grid grid-cols-2 gap-2 p-5 sm:grid-cols-4 lg:grid-cols-7">{days.map((d) => (
        <li key={d.day} className={`rounded-xl bg-slate-50 p-2 text-center dark:bg-slate-800 ${d.day === today() ? 'ring-2 ring-teal-500' : ''}`}>
          <p className="text-[11px] font-semibold uppercase text-slate-500">{showDay(d.day, { weekday: 'short', day: 'numeric' })}</p>
          <p className="truncate text-sm font-semibold">{d.leave || d.shift?.name || t('hr.off')}</p><p className="text-[10px] text-slate-500">{!d.leave && d.shift ? `${d.shift.starts}–${d.shift.ends}` : ' '}</p></li>))}</ul>}
    </Box>
  )
}
export function MyBalances() {
  const { t } = useTranslation()
  const q = useMyLeave()
  return (
    <Box q={q} title={t('home.leave')} sub={() => t('home.leaveSub', { year: q.data!.year })} right={<More to="/me/leave">{t('home.apply')}</More>}>
      {() => <div className="space-y-3.5 p-5">{q.data!.balances.filter((b) => b.paid && b.limited && b.total > 0).map((b) => (
        <div key={b.typeId}><p className="mb-1 flex justify-between text-sm"><span>{b.name}</span><span className="tabular-nums text-slate-500">{t('hr.leftOf', { left: b.left, total: b.total })}</span></p><Bar pct={b.left / b.total * 100} tone="teal" label={b.name} /></div>))}</div>}
    </Box>
  )
}
export function MySlip() {
  const { t } = useTranslation()
  const q = useMySlips()
  const s = q.data?.slips[0]
  return (
    <Box q={q} title={t('home.payslip')} sub={() => s && showMonth(s.month)} right={<More to="/me/payslips">{t('hshell.myPayslips')}</More>}>
      {() => s ? <div className="flex items-center gap-3 p-5"><Wallet className="h-6 w-6 text-teal-600" /><p className="text-3xl font-bold tabular-nums">{inr(s.net)}</p></div> : <None>{t('payroll.noSlipsText')}</None>}
    </Box>
  )
}
