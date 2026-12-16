import { ArrowLeftRight, ChevronLeft, ChevronRight, Copy, Send, Settings2, Users } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { ShiftsDialog } from './dialogs.tsx'
import { addDays, hoursOf, mondayOf, showDay, useAct, useRoster, type Roster, type Swap } from './hr.ts'

/** demo renderShifts */
export default function ShiftsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.shifts')]]
  if (!can(me, 'shift:manage')) return <Page title={t('hshell.shifts')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.shifts')} sub={t('hr.shiftsSub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const [week, setWeek] = useState(() => mondayOf(today()))
  const [job, setJob] = useState('')
  const [types, setTypes] = useState(false)
  const { busy, act } = useAct()
  const q = useRoster(week)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const r = q.data
  // The last week stays on screen while the next one loads; it must not take clicks meant for that one.
  const stale = r.monday !== week
  const off = busy || stale
  const jobs = [...new Set(r.rows.map((x) => x.jobType))]
  const decide = (s: Swap, approve: boolean) => act(async () => {
    await hospital.post(`/roster/swaps/${s.id}/decide`, { approve, note: '' })
    toast(t(approve ? 'hr.swapApproved' : 'hr.swapRejected'), `${s.from} ↔ ${s.to}`, approve ? 'emerald' : 'rose', ArrowLeftRight)
  }, t('hr.notSaved'))
  const copy = () => act(async () => {
    const { filled } = await hospital.post<{ filled: number }>('/roster/copy', { week })
    toast(t('hr.copied'), t('hr.copiedText', { count: filled }), 'teal', Copy)
  }, t('hr.notSaved'))
  const publish = () => act(async () => {
    const { people } = await hospital.post<{ people: number }>('/roster/publish', { week })
    toast(t('hr.published'), t('hr.publishedText', { count: people }), 'teal', Send)
  }, t('hr.notSaved'))
  const plan = (userId: string, day: string, to: string) => act(async () => { await hospital.put('/roster/cell', { userId, day, plan: to }) }, t('hr.notSaved'))
  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-2">
        {r.shifts.filter((s) => s.active).map((s) => <span key={s.id} className={`inline-flex items-center gap-2 rounded-xl ${TONES[s.tone]} px-3 py-1.5 text-xs font-semibold`}><b>{s.code}</b>{s.name} · {s.starts}–{s.ends}</span>)}
        <span className={`inline-flex items-center gap-2 rounded-xl ${TONES.slate} px-3 py-1.5 text-xs font-semibold`}><b>{t('hr.offCode')}</b>{t('hr.off')}</span>
        <span className="flex-1" />
        {r.canShifts && <Button icon={Settings2} onClick={() => setTypes(true)}>{t('hr.shiftTypes')}</Button>}
      </div>
      {r.swaps.map((s) => (
        <Note key={s.id} tone="amber" icon={ArrowLeftRight}>
          {t('hr.swapLine', { from: s.from, to: s.to, day: showDay(s.day), a: s.fromShift || t('hr.off'), b: s.toShift || t('hr.off') })}{s.reason && ` “${s.reason}”`}
          <span className="ml-2 inline-flex gap-3">
            <button type="button" className="font-semibold underline" disabled={busy} onClick={() => void decide(s, true)} aria-label={t('hr.approveOf', { name: s.from })}>{t('hr.approve')}</button>
            <button type="button" className="font-semibold underline" disabled={busy} onClick={() => void decide(s, false)} aria-label={t('hr.rejectOf', { name: s.from })}>{t('hr.reject')}</button>
          </span>
        </Note>
      ))}
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <IconButton icon={ChevronLeft} label={t('hr.prevWeek')} onClick={() => setWeek(addDays(week, -7))} />
          <p className="px-1 text-sm font-semibold">{showDay(week, { day: 'numeric', month: 'short' })} – {showDay(addDays(week, 6), { day: 'numeric', month: 'short', year: 'numeric' })}</p>
          <IconButton icon={ChevronRight} label={t('hr.nextWeek')} onClick={() => setWeek(addDays(week, 7))} />
          <select className="adm-select" aria-label={t('hr.job')} value={job} onChange={(e) => setJob(e.target.value)}><option value="">{t('hr.allJobs')}</option>{jobs.map((j) => <option key={j} value={j}>{t(`staff.jobs.${j}`)}</option>)}</select>
          <span className="flex-1" />
          <span className="text-xs text-slate-500" role="status">{stale ? t('common.loading') : r.changed ? t('hr.changes', { count: r.changed }) : t('hr.upToDate')}</span>
          <Button icon={Copy} disabled={off} onClick={() => void copy()}>{t('hr.copy')}</Button>
          <Button kind="primary" icon={Send} disabled={off || r.changed === 0} onClick={() => void publish()}>{t('hr.publish')}</Button>
        </div>
        {r.rows.length === 0 ? <Empty icon={Users} title={t('hr.noStaff')} text={t('hr.noStaffText')} /> : <Grid roster={r} job={job} off={off} plan={(u, d, to) => void plan(u, d, to)} />}
      </div>
      {types && <ShiftsDialog shifts={r.shifts} onClose={() => setTypes(false)} />}
    </div>
  )
}

function Grid({ roster, job, off, plan }: { roster: Roster; job: string; off: boolean; plan: (userId: string, day: string, to: string) => void }) {
  const { t } = useTranslation()
  const days = Array.from({ length: 7 }, (_, i) => addDays(roster.monday, i))
  const byId = new Map(roster.shifts.map((s) => [s.id, s]))
  const active = roster.shifts.filter((s) => s.active)
  const rows = roster.rows.filter((r) => !job || r.jobType === job)
  const nurses = roster.rows.filter((r) => r.jobType === 'nurse')
  const now = today()
  return (
    <div className="thin-scroll overflow-x-auto">
      <table className="w-full min-w-[920px] text-sm">
        <thead className="text-[11px] uppercase tracking-wider text-slate-500"><tr className="border-b border-slate-100 dark:border-slate-800">
          <th scope="col" className="px-5 py-3 text-left font-semibold">{t('hr.employee')}</th>
          {days.map((d) => <th key={d} scope="col" className={`px-1 py-3 text-center font-semibold ${d === now ? 'text-teal-600' : ''}`}>{showDay(d, { weekday: 'short', day: 'numeric' })}{roster.holidays.includes(d) && <span className="block text-[10px] normal-case text-teal-600">{t('hr.day.holiday')}</span>}</th>)}
          <th scope="col" className="px-3 py-3 font-semibold">{t('hr.hours')}</th>
        </tr></thead>
        <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
          {rows.map((r) => (
            <tr key={r.userId}>
              <th scope="row" className="px-5 py-2 text-left font-medium">{r.name}<span className="block text-xs font-normal text-slate-500">{t(`staff.jobs.${r.jobType}`)}</span></th>
              {r.cells.map((c, i) => {
                const s = byId.get(c.plan), day = days[i]!
                return (
                  <td key={day} className="px-1 py-2 text-center">
                    <select disabled={off} value={c.plan} onChange={(e) => plan(r.userId, day, e.target.value)} aria-label={t('hr.cell', { name: r.name, day: showDay(day) })}
                      className={`h-9 w-full min-w-[64px] rounded-lg text-center text-xs font-bold outline-none focus:ring-2 focus:ring-teal-400 ${s ? TONES[s.tone] : c.plan === 'off' ? TONES.slate : 'border border-dashed border-slate-200 bg-transparent text-slate-400 dark:border-slate-700'} ${c.plan !== c.told ? 'ring-2 ring-amber-400' : ''}`}>
                      <option value="">–</option>
                      {active.map((x) => <option key={x.id} value={x.id}>{x.code}</option>)}
                      {s && !s.active && <option value={s.id}>{s.code}</option>}
                      <option value="off">{t('hr.offCode')}</option>
                    </select>
                    {c.leave && <span className="block text-[10px] font-semibold text-violet-600 dark:text-violet-300">{c.leave}</span>}
                  </td>
                )
              })}
              <td className="px-3 text-center tabular-nums">{r.cells.reduce((n, c) => n + (byId.has(c.plan) ? hoursOf(byId.get(c.plan)!) : 0), 0)}h</td>
            </tr>
          ))}
          {nurses.length > 0 && <tr className="bg-slate-50/70 dark:bg-slate-800/30">
            <th scope="row" className="px-5 py-2.5 text-left text-xs font-semibold text-slate-500">{t('hr.cover', { list: active.map((s) => s.code).join(' / ') })}</th>
            {days.map((d, i) => <td key={d} className="px-1 text-center text-[11px] font-semibold text-slate-500">{active.map((s) => nurses.filter((n) => n.cells[i]!.plan === s.id && !n.cells[i]!.leave).length).join(' / ')}</td>)}<td />
          </tr>}
        </tbody>
      </table>
    </div>
  )
}
