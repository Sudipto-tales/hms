import { useQueryClient } from '@tanstack/react-query'
import { Armchair, CalendarCheck, CalendarPlus, CircleCheck, CircleX, ClipboardList, Hourglass, LogIn, Megaphone, Search, UserPlus, Users } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { inr } from '../../../lib/money.ts'
import { Bars } from '../../../ui/Bars.tsx'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Bar } from '../../../ui/display.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { hospital } from '../api.ts'
import { addDays, AST, fmt, mondayOf, pad, timeOf, useDay, useSlots, type Appt } from '../appointments/appointments.ts'
import { stayDays, useAdmissions } from '../beds/ipd.ts'
import { useBills } from '../billing/billing.ts'
import { usePatients } from '../patients/patients.ts'
import { can, useMe } from '../session.ts'
import { isAhead, isLate } from './home.ts'
import { Box, More, None, Num, Row, Rows } from './parts.tsx'

const live = (a: Appt) => a.status !== 'cancelled' && a.status !== 'no_show'
const byTime = (a: Appt, b: Appt) => a.startsAt.localeCompare(b.startsAt)

/** A doctor's own list when they see patients here; otherwise the branch's. */
function useList(mine: boolean) {
  const id = useMe().user.id
  const q = useDay(null, 1)
  return { q, list: (q.data?.appointments ?? []).filter((a) => !mine || a.doctorId === id).sort(byTime) }
}

const link = 'inline-flex h-9 items-center gap-1.5 rounded-xl px-3.5 text-sm font-semibold'

function useAct() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const running = useRef(false), done = useRef('')
  return async (a: Appt, what: 'check-in' | 'call') => {
    // Not twice for one patient: a quick second click can land before the fresh list is drawn.
    if (running.current || done.current === a.id + what) return
    running.current = true
    try {
      const r = await hospital.post<{ token: number | null }>(`/appointments/${a.id}/${what}`, undefined)
      done.current = a.id + what
      if (what === 'call') toast(t('appts.called', { token: pad(r.token) }), t('appts.calledText', { name: a.patient.name, doctor: a.doctor }), 'violet', Megaphone)
      else toast(t('appts.checkedIn'), t('appts.checkedInText', { name: a.patient.name, token: pad(r.token) }), 'sky', LogIn)
    } catch (e) {
      toast(e instanceof Error ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      running.current = false
    }
  }
}

export function Today({ mine = false }: { mine?: boolean }) {
  const { t } = useTranslation()
  const { q, list } = useList(mine)
  return <Num q={q} icon={mine ? Users : CalendarCheck} tone="teal" label={t(mine ? 'home.patientsToday' : 'home.apptsToday')} value={() => list.filter(live).length} to="/appointments" />
}
export function Seen({ mine = false }: { mine?: boolean }) {
  const { t } = useTranslation()
  const { q, list } = useList(mine)
  const all = list.filter(live).length, n = list.filter((a) => a.status === 'completed').length
  return <Num q={q} icon={CircleCheck} tone="emerald" label={t('home.seen')} value={() => n} sub={() => (all ? `${Math.round(n / all * 100)}%` : '')} to="/appointments/queue" />
}
export function Waiting({ mine = false }: { mine?: boolean }) {
  const { t } = useTranslation()
  const { q, list } = useList(mine)
  return <Num q={q} icon={Armchair} tone="sky" label={t('home.waiting')} value={() => list.filter((a) => a.status === 'checked_in').length} to="/appointments/queue" />
}
export function ToArrive() {
  const { t } = useTranslation()
  const { q, list } = useList(false)
  const late = list.filter((a) => isLate(a)).length
  return <Num q={q} icon={Hourglass} tone={late ? 'rose' : 'amber'} label={t('home.toArrive')} value={() => list.filter((a) => a.status === 'booked').length} sub={() => (late ? t('home.late', { n: late }) : '')} to="/appointments/queue" />
}

/** demo renderDoctor: who is inside, or who comes next. */
export function NextPatient() {
  const { t } = useTranslation()
  const { q, list } = useList(true)
  const act = useAct()
  const inside = list.find((a) => a.status === 'with_doctor')
  const next = inside ?? list.filter((a) => a.status === 'checked_in').sort((a, b) => (a.token ?? 0) - (b.token ?? 0))[0] ?? list.find((a) => a.status === 'booked')
  if (!q.data || !next) return null
  return (
    <section aria-label={t(inside ? 'home.withYou' : 'home.next')} className={`${CARD} flex flex-wrap items-center gap-4 border-l-4 !border-l-emerald-500 p-5`}>
      <span className="grid h-14 w-14 shrink-0 place-items-center rounded-2xl bg-slate-900 text-lg font-black text-white dark:bg-slate-700">{pad(next.token)}</span>
      <div className="min-w-[180px] flex-1">
        <p className={`text-[11px] font-semibold uppercase tracking-wider ${inside ? 'text-violet-600 dark:text-violet-400' : 'text-emerald-600 dark:text-emerald-400'}`}>{t(inside ? 'home.withYou' : 'home.next')}</p>
        <p className="text-lg font-semibold">{next.patient.name} <span className="text-sm font-normal text-slate-500">{timeOf(next.startsAt)} · {t(`appts.visit.${next.visit}`)}</span></p>
        <p className="font-mono text-xs text-slate-500">{next.patient.mrn}</p>
      </div>
      {next.status === 'checked_in' && q.data.can.run && <Button icon={Megaphone} onClick={() => void act(next, 'call')}>{t('appts.callIn')}</Button>}
      {next.status !== 'booked' && <Link to={`/consult?appt=${next.id}`} className={`${link} bg-teal-600 text-white hover:bg-teal-700`}><ClipboardList className="h-4 w-4" />{t(inside ? 'home.continue' : 'home.start')}</Link>}
      {next.status === 'booked' && <Badge tone={AST.booked}>{t('home.notArrived')}</Badge>}
    </section>
  )
}

/** The day's list: a doctor's own, or the front desk's arrivals. */
export function DayList({ mine = false }: { mine?: boolean }) {
  const { t } = useTranslation()
  const { q, list } = useList(mine)
  const act = useAct()
  const all = list.filter(live), n = all.filter((a) => (mine ? a.status === 'completed' : a.status !== 'booked')).length
  const sub = t(mine ? 'home.doneOf' : 'home.arrivedOf', { n, all: all.length })
  return (
    <Box q={q} title={t(mine ? 'home.myOpd' : 'home.arrivals')} sub={() => sub} right={<More to="/appointments/queue">{t('hshell.queue')}</More>}>
      {() => list.length === 0 ? <None>{t('home.noAppts')}</None> : (
        <>
          <div className="px-5 pt-4"><Bar pct={all.length ? n / all.length * 100 : 0} tone="emerald" label={sub} /></div>
          <Rows>{list.map((a) => (
            <Row key={a.id} badge={a.token ? pad(a.token) : undefined} name={a.patient.name} tone={a.status === 'with_doctor' ? 'violet' : 'teal'}
              title={<><span className="mr-2 font-mono">{timeOf(a.startsAt)}</span>{a.patient.name}</>} sub={mine ? `${t(`appts.visit.${a.visit}`)} · ${a.patient.mrn}` : `${a.doctor} · ${t(`appts.visit.${a.visit}`)}`}>
              {isLate(a) && <Badge tone="rose">{t('home.lateOne')}</Badge>}
              <Badge tone={AST[a.status]}>{t(`appts.status.${a.status}`)}</Badge>
              {!mine && a.status === 'booked' && q.data?.can.book && <Button kind="primary" size="h-8 px-2.5" icon={LogIn} aria-label={t('home.checkInOf', { name: a.patient.name })} onClick={() => void act(a, 'check-in')}>{t('appts.checkIn')}</Button>}
              {mine && a.status === 'checked_in' && q.data?.can.run && <Button kind="soft" size="h-8 px-2.5" aria-label={t('home.callInOf', { name: a.patient.name })} onClick={() => void act(a, 'call')}>{t('appts.callIn')}</Button>}
            </Row>))}</Rows>
        </>
      )}
    </Box>
  )
}

export function MyWeekSeen() {
  const { t } = useTranslation()
  const id = useMe().user.id
  const today = useDay(null, 1).data?.today
  return today ? <WeekBars id={id} monday={mondayOf(today)} title={t('home.weekSeen')} /> : null
}
function WeekBars({ id, monday, title }: { id: string; monday: string; title: string }) {
  const { t } = useTranslation()
  const q = useDay(monday, 6)
  const seen = (d: string) => (q.data?.appointments ?? []).filter((a) => a.doctorId === id && a.day === d && a.status === 'completed').length
  return (
    <Box q={q} title={title} sub={() => t('home.weekSeenSub')}>
      {() => <Bars label={title} series={[{ name: t('home.patients'), color: 'sky' }]} show={String}
        groups={Array.from({ length: 6 }, (_, i) => addDays(monday, i)).map((d) => ({ label: fmt.weekday(d), full: fmt.long(d), values: [seen(d)] }))} />}
    </Box>
  )
}

export function MyInpatients() {
  const { t } = useTranslation()
  const id = useMe().user.id
  const q = useAdmissions()
  const list = (q.data?.admitted ?? []).filter((a) => a.doctorId === id)
  return (
    <Box q={q} title={t('home.inpatients')} sub={() => t('home.underCare', { count: list.length })} right={<More to="/beds">{t('home.bedBoard')}</More>}>
      {() => list.length === 0 ? <None>{t('home.noInpatients')}</None> : <Rows>{list.slice(0, 6).map((a) => (
        <Row key={a.id} name={a.patient.name} tone={a.status === 'advised' ? 'amber' : 'sky'} title={a.patient.name} sub={`${a.ward} · ${a.bed} · ${t('home.dayN', { n: stayDays(a.admittedAt, null) })}`}>
          {a.status === 'advised' && <Badge tone="amber">{t('home.dischargeDue')}</Badge>}
        </Row>))}</Rows>}
    </Box>
  )
}

/** demo renderReception: find, check in, open, book or register from one box. */
export function FindPatient() {
  const { t } = useTranslation()
  const me = useMe()
  const [text, setText] = useState('')
  const find = useDebounced(text.trim(), 250)
  return (
    <section className={`${CARD} p-4`} aria-label={t('home.find')}>
      <div className="relative"><Search className="pointer-events-none absolute left-4 top-1/2 h-5 w-5 -translate-y-1/2 text-slate-400" />
        <input type="search" maxLength={80} value={text} onChange={(e) => setText(e.target.value)} placeholder={t('home.findPh')} aria-label={t('home.find')}
          className="h-12 w-full rounded-xl border border-slate-200 bg-slate-50 pl-12 pr-4 text-base outline-none transition focus:border-teal-400 focus:bg-white focus:ring-4 focus:ring-teal-500/10 dark:border-slate-700 dark:bg-slate-800" /></div>
      {find.length >= 2 && <Found text={find} />}
      {!find && <div className="mt-3 flex flex-wrap gap-2">
        {can(me, 'patient:create') && <Link to="/patients/new" className={`${link} border border-slate-200 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800`}><UserPlus className="h-4 w-4" />{t('home.register')}</Link>}
        {me.modules.appointments === 'on' && can(me, 'appointment:create') && <Link to="/appointments" className={`${link} border border-slate-200 hover:bg-slate-50 dark:border-slate-700 dark:hover:bg-slate-800`}><CalendarPlus className="h-4 w-4" />{t('home.book')}</Link>}
      </div>}
    </section>
  )
}
function Found({ text }: { text: string }) {
  const { t } = useTranslation()
  const me = useMe()
  const q = usePatients(text, 'all')
  if (!q.data) return <p className="pt-3 text-sm text-slate-500" role="status">{t(q.isError ? 'common.failed' : 'common.loading')}</p>
  const rows = q.data.patients.slice(0, 5)
  return (
    <div className="mt-2">
      {rows.length === 0 ? <p className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm text-slate-500">{t('home.notFound', { text })}{can(me, 'patient:create') && <Link to="/patients/new" className="font-semibold text-teal-700 dark:text-teal-300">{t('home.register')}</Link>}</p>
        : <Rows>{rows.map((p) => (
          <Row key={p.id} name={p.name} title={p.name} sub={`${p.mrn} · ${p.phone}`}>
            <More to={`/patients?open=${p.id}`}>{t('home.open')}</More>
            {me.modules.appointments === 'on' && can(me, 'appointment:create') && <More to={`/appointments?book=${p.id}`}>{t('home.bookShort')}</More>}
          </Row>))}</Rows>}
    </div>
  )
}

export function DoctorsNow() {
  const { t } = useTranslation()
  const { q, list } = useList(false)
  return (
    <Box q={q} title={t('home.doctorsNow')} sub={() => t('home.doctorsNowSub')}>
      {() => q.data!.doctors.length === 0 ? <None>{t('appts.noDoctors')}</None> : <Rows>{q.data!.doctors.map((d) => {
        const mine = list.filter((a) => a.doctorId === d.id), w = mine.filter((a) => a.status === 'checked_in').length, inside = mine.some((a) => a.status === 'with_doctor')
        return <Row key={d.id} name={d.name} title={d.name} sub={[d.specialty, d.room].filter(Boolean).join(' · ')}>
          <div className="text-right"><Badge tone={inside ? 'violet' : 'slate'}>{t(inside ? 'home.withPatient' : 'home.free')}</Badge><p className="mt-1 text-[11px] text-slate-500">{w ? t('home.nWaiting', { n: w }) : t('home.noWait')}</p></div>
        </Row>
      })}</Rows>}
    </Box>
  )
}

export function OpenSlots() {
  const { t } = useTranslation()
  const day = useDay(null, 1)
  const [pick, setPick] = useState('')
  const doctors = day.data?.doctors ?? []
  const doctor = pick || doctors[0]?.id || ''
  const q = useSlots(doctor, day.data?.today ?? '')
  const free = (q.data?.slots ?? []).filter((s) => !s.taken && s.branchId === day.data?.branch.id && isAhead(s.start)).slice(0, 8)
  if (!doctors.length) return null
  return (
    <Box q={q} title={t('home.slots')} sub={() => t('home.slotsSub')} right={<select className="adm-select" aria-label={t('appts.doctor')} value={doctor} onChange={(e) => setPick(e.target.value)}>{doctors.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</select>}>
      {() => free.length === 0 ? <None>{t('home.noSlots')}</None> : <div className="flex flex-wrap gap-2 p-5">{free.map((s) => <Link key={s.start} to="/appointments" className="rounded-lg border border-sky-200 bg-sky-50 px-3 py-1.5 font-mono text-sm font-semibold text-sky-700 hover:bg-sky-100 dark:border-sky-500/30 dark:bg-sky-500/10 dark:text-sky-300">{timeOf(s.start)}</Link>)}</div>}
    </Box>
  )
}

export function Unpaid() {
  const { t } = useTranslation()
  const q = useBills()
  const due = (q.data?.bills ?? []).filter((b) => b.duePaise > 0).sort((a, b) => b.duePaise - a.duePaise)
  return (
    <Box q={q} title={t('home.unpaid')} sub={() => t('home.unpaidSub', { amount: inr(due.reduce((s, b) => s + b.duePaise, 0)) })} right={<More to="/billing">{t('hshell.billing')}</More>}>
      {() => due.length === 0 ? <None>{t('home.nothingDue')}</None> : <Rows>{due.slice(0, 5).map((b) => (
        <Row key={b.id} name={b.header.patient.name} tone="amber" title={b.header.patient.name} sub={b.number}><span className="text-sm font-semibold tabular-nums text-rose-600 dark:text-rose-400">{inr(b.duePaise)}</span></Row>))}</Rows>}
    </Box>
  )
}
