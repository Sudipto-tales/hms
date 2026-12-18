import { ArrowLeftRight, ChevronLeft, ChevronRight, CircleCheck, Clock, Fingerprint, LogOut, Pencil } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Tile } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { useHospital, useMe } from '../session.ts'
import { AskCorrectionDialog, SwapDialog } from './dialogs.tsx'
import { DAY_TONE, STATUS_TONE, SWAP_TONE, addMonths, nowTime, showDay, showMonth, useAct, useMyDays, useMyShifts, weekday, type DayStatus, type MyDays, type MyShift, type Swap } from './hr.ts'

/** demo renderMyAttendance, with the person's published shifts and swaps. */
export default function MyAttendancePage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  return <Page title={t('hshell.myAttendance')} sub={t('hr.mySub')} crumbs={[[name, '/'], [t('hshell.myAttendance')]]}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const shifts = 'shifts' in useMe().modules
  const [month, setMonth] = useState(() => today().slice(0, 7))
  const [ask, setAsk] = useState<{ day?: string } | null>(null)
  const q = useMyDays(month)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const d = q.data
  const n = (s: DayStatus) => d.days.filter((x) => x.status === s).length
  return (
    <div className="fade-in grid gap-5 lg:grid-cols-[340px_minmax(0,1fr)]">
      <div className="space-y-5">
        <Punch mine={d} />
        <div className="grid grid-cols-2 gap-3"><Tile icon={CircleCheck} tone="emerald" label={t('hr.day.present')} value={n('present')} /><Tile icon={Clock} tone="amber" label={t('hr.day.late')} value={n('late')} /></div>
      </div>
      <div className="space-y-5">
        <div className={CARD}>
          <CardHead title={showMonth(month)} sub={t('hr.monthSub', { worked: n('present') + n('late') + n('half'), leave: n('leave'), absent: n('absent') })} right={<>
            <IconButton icon={ChevronLeft} label={t('hr.prevMonth')} onClick={() => setMonth(addMonths(month, -1))} />
            <IconButton icon={ChevronRight} label={t('hr.nextMonth')} disabled={month >= today().slice(0, 7)} onClick={() => setMonth(addMonths(month, 1))} />
            <Button size="h-8 px-3" icon={Pencil} onClick={() => setAsk({})}>{t('hr.askCorrection')}</Button></>} />
          <Calendar days={d.days} onPick={(day) => setAsk({ day })} />
        </div>
        {d.corrections.length > 0 && <MyCorrections mine={d} />}
        {shifts && <MyShifts />}
      </div>
      {ask && <AskCorrectionDialog day={ask.day} onClose={() => setAsk(null)} />}
    </div>
  )
}

export function Punch({ mine }: { mine: MyDays }) {
  const { t } = useTranslation()
  const { busy, act } = useAct()
  const [now, setNow] = useState(nowTime)
  useEffect(() => {
    const id = setInterval(() => setNow(nowTime()), 10_000)
    return () => clearInterval(id)
  }, [])
  const { today: day, open } = mine
  const done = !open && (!!day.out || !!day.mark)
  const punch = () => act(async () => {
    await hospital.post('/me/attendance', { action: open ? 'out' : 'in' })
    toast(t(open ? 'hr.checkedOut' : 'hr.checkedIn'), nowTime(), open ? 'slate' : 'teal', open ? LogOut : Fingerprint)
  }, t('hr.notSaved'))
  return (
    <div className={`${CARD} p-6 text-center`}>
      <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">{showDay(day.day, { weekday: 'long', day: 'numeric', month: 'long' })}</p>
      <p className="mt-2 font-mono text-4xl font-bold tabular-nums">{now}</p>
      <p className="text-sm text-slate-500">{day.leave ? t('hr.onLeave', { type: day.leave }) : day.shift ? t('hr.shiftLine', { name: day.shift.name, from: day.shift.starts, to: day.shift.ends }) : day.status === 'off' || day.status === 'holiday' ? t(`hr.day.${day.status}`) : t('hr.noShift')}</p>
      <button type="button" disabled={busy || done} onClick={() => void punch()}
        className={`mx-auto mt-5 grid h-32 w-32 place-items-center rounded-full text-white shadow-lg transition enabled:hover:scale-105 ${done ? 'bg-slate-400' : open ? 'bg-rose-600 hover:bg-rose-700' : 'bg-teal-600 hover:bg-teal-700'}`}>
        <span><Fingerprint className="mx-auto h-10 w-10" /><span className="mt-1 block text-sm font-bold">{t(done ? 'hr.done' : open ? 'hr.checkOut' : 'hr.checkIn')}</span></span>
      </button>
      <div className="mt-5 grid grid-cols-2 gap-3 text-sm">
        {([['hr.inShort', day.in], ['hr.outShort', day.out]] as const).map(([k, v]) => <div key={k} className="rounded-xl bg-slate-50 p-3 dark:bg-slate-800/50"><p className="text-xs text-slate-500">{t(k)}</p><p className="font-mono font-semibold">{v || '—'}</p></div>)}
      </div>
    </div>
  )
}

function Calendar({ days, onPick }: { days: MyDays['days']; onPick: (day: string) => void }) {
  const { t } = useTranslation()
  const now = today()
  return (
    <div className="p-5">
      <div className="grid grid-cols-7 gap-1.5 text-center text-[11px] font-semibold uppercase text-slate-400">{([1, 2, 3, 4, 5, 6, 0] as const).map((d) => <span key={d}>{t(`hr.weekdays.${d}`)}</span>)}</div>
      <div className="mt-2 grid grid-cols-7 gap-1.5">
        {days[0] && Array.from({ length: weekday(days[0].day) }, (_, i) => <span key={i} />)}
        {days.map((d) => {
          const text = d.status ? t(`hr.day.${d.status}`) : t('hr.noRecord')
          const colour = d.status && d.status !== 'off' && d.status !== 'waiting' ? TONES[DAY_TONE[d.status]] : 'text-slate-400'
          return (
            <button key={d.day} type="button" disabled={d.day > now} onClick={() => onPick(d.day)} title={`${text}${d.in ? ` · ${d.in} – ${d.out || '—'}` : ''}`} aria-label={`${showDay(d.day)}: ${text}`}
              className={`relative grid aspect-square place-items-center rounded-xl text-sm font-semibold ${colour} ${d.day === now ? 'ring-2 ring-teal-500' : ''}`}>
              {Number(d.day.slice(8))}{d.noOut && <span className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full bg-amber-500" />}
            </button>
          )
        })}
      </div>
      <div className="mt-4 flex flex-wrap gap-2">{(['present', 'late', 'half', 'absent', 'leave', 'holiday'] as const).map((s) => <Badge key={s} tone={DAY_TONE[s]}>{t(`hr.day.${s}`)}</Badge>)}</div>
      <p className="mt-3 text-xs text-slate-500">{t('hr.calendarFoot')}</p>
    </div>
  )
}

function MyCorrections({ mine }: { mine: MyDays }) {
  const { t } = useTranslation()
  const { busy, act } = useAct()
  const cancel = (id: string) => act(async () => { await hospital.post(`/me/corrections/${id}/cancel`); toast(t('hr.requestCancelled'), '', 'slate') }, t('hr.notSaved'))
  return (
    <div className={CARD}>
      <CardHead title={t('hr.myCorrections')} />
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {mine.corrections.map((c) => (
          <li key={c.id} className="flex flex-wrap items-center gap-3 px-5 py-3 text-sm">
            <div className="min-w-[180px] flex-1"><p className="font-medium">{showDay(c.day)} · {c.in || '—'} – {c.out || '—'}</p><p className="text-xs text-slate-500">{c.reason}{c.note && ` · ${c.by}: ${c.note}`}</p></div>
            <Badge tone={STATUS_TONE[c.status]}>{t(`hr.status.${c.status}`)}</Badge>
            {c.status === 'pending' && <Button size="h-8 px-3" disabled={busy} onClick={() => void cancel(c.id)} aria-label={t('hr.cancelCorrection', { day: showDay(c.day) })}>{t('common.cancel')}</Button>}
          </li>
        ))}
      </ul>
    </div>
  )
}

function MyShifts() {
  const { t } = useTranslation()
  const { busy, act } = useAct()
  const [swap, setSwap] = useState<MyShift | null>(null)
  const q = useMyShifts(true)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const live = (s: Swap) => s.status === 'asked' || s.status === 'agreed'
  const send = (s: Swap, path: string, body: unknown, done: string) => act(async () => { await hospital.post(`/me/swaps/${s.id}/${path}`, body); toast(done, '', 'violet', ArrowLeftRight) }, t('hr.notSaved'))
  return (
    <div className={CARD}>
      <CardHead title={t('hr.myShifts')} sub={t('hr.myShiftsSub')} />
      {q.data.swaps.length > 0 && <ul className="divide-y divide-slate-100 border-b border-slate-100 dark:divide-slate-800 dark:border-slate-800" aria-label={t('hr.swaps')}>
        {q.data.swaps.map((s) => (
          <li key={s.id} className="flex flex-wrap items-center gap-3 px-5 py-3 text-sm">
            <p className="min-w-[200px] flex-1">{t('hr.swapLine', { from: s.from, to: s.to, day: showDay(s.day), a: s.fromShift || t('hr.off'), b: s.toShift || t('hr.off') })}</p>
            <Badge tone={SWAP_TONE[s.status]}>{t(`hr.swapStatus.${s.status}`)}</Badge>
            {s.mine && live(s) && <Button size="h-8 px-3" disabled={busy} onClick={() => void send(s, 'cancel', undefined, t('hr.requestCancelled'))} aria-label={t('hr.cancelSwap')}>{t('common.cancel')}</Button>}
            {!s.mine && s.status === 'asked' && <>
              <Button size="h-8 px-3" disabled={busy} onClick={() => void send(s, 'answer', { agree: false }, t('hr.swapDeclined'))}>{t('hr.decline')}</Button>
              <Button kind="primary" size="h-8 px-3" disabled={busy} onClick={() => void send(s, 'answer', { agree: true }, t('hr.swapAgreed'))}>{t('hr.agree')}</Button></>}
          </li>
        ))}
      </ul>}
      {q.data.days.length === 0 ? <p className="px-5 py-8 text-center text-sm text-slate-500">{t('hr.noRoster')}</p> : (
        <ul className="grid gap-2 p-4 sm:grid-cols-2">
          {q.data.days.map((d) => (
            <li key={d.day} className="flex items-center gap-3 rounded-xl border border-slate-200 px-3 py-2 text-sm dark:border-slate-700">
              <Badge tone={d.leave ? 'violet' : d.shift?.tone ?? 'slate'}>{d.leave || (d.shift?.code ?? t('hr.offCode'))}</Badge>
              <span className="flex-1"><span className="block font-medium">{showDay(d.day)}</span><span className="text-xs text-slate-500">{d.shift ? `${d.shift.name} · ${d.shift.starts}–${d.shift.ends}` : t('hr.off')}</span></span>
              {d.day > today() && !d.leave && <IconButton icon={ArrowLeftRight} label={t('hr.swapOf', { day: showDay(d.day) })} onClick={() => setSwap(d)} />}
            </li>
          ))}
        </ul>
      )}
      {swap && <SwapDialog day={swap} onClose={() => setSwap(null)} />}
    </div>
  )
}
