import { CalendarDays, ChevronLeft, ChevronRight, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, type Tone } from '../../../ui/styles.ts'
import { usePatient } from '../patients/patients.ts'
import { can, useHospital, useMe } from '../session.ts'
import { addDays, doctorTone, fmt, hourOf, mondayOf, streamPath, timeOf, useDay, useLive, doctorOptions, type Appt } from './appointments.ts'
import { BookDialog, DetailDialog } from './dialogs.tsx'

const BORDER: Record<Tone, string> = { teal: 'border-teal-500', sky: 'border-sky-500', emerald: 'border-emerald-500', amber: 'border-amber-500', violet: 'border-violet-500', rose: 'border-rose-500', slate: 'border-slate-500' }
const DOT: Record<Tone, string> = { teal: 'bg-teal-500', sky: 'bg-sky-500', emerald: 'bg-emerald-500', amber: 'bg-amber-500', violet: 'bg-violet-500', rose: 'bg-rose-500', slate: 'bg-slate-500' }

/** demo pages-care renderCalendar. */
export default function CalendarPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.appointments')]]
  if (!can(me, 'appointment:read')) return <Page title={t('hshell.appointments')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.appointments')} sub={t('appts.sub')} crumbs={crumbs}><Calendar /></Page>
}

function Calendar() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const [view, setView] = useState<'day' | 'week'>('week')
  const [doc, setDoc] = useState('all')
  const [off, setOff] = useState(0)
  const [open, setOpen] = useState<string | null>(null)
  const [booking, setBooking] = useState(false)
  const anchor = useDay(null, 1)
  const today = anchor.data?.today ?? null
  const from = today == null ? null : view === 'week' ? addDays(mondayOf(today), off * 7) : addDays(today, off)
  const q = useDay(from, view === 'week' ? 6 : 1)
  useLive(streamPath(), ['appointments'], !!today)
  const bookFor = params.get('book')
  const pre = usePatient(bookFor ?? undefined)

  if (!q.data || !from || !today) return <div className={CARD}>{q.isError || anchor.isError ? <Failed onRetry={() => { void anchor.refetch(); void q.refetch() }} /> : <Loading />}</div>
  const data = q.data
  const days = Array.from({ length: view === 'week' ? 6 : 1 }, (_, i) => addDays(from, i))
  const shown = data.appointments.filter((a) => doc === 'all' || a.doctorId === doc)
  const col = (d: string) => shown.filter((a) => a.day === d)
  const hours = [...new Set([9, 10, 11, 12, 13, 14, 15, 16, 17, 18, ...shown.map((a) => hourOf(a.startsAt))])].sort((a, b) => a - b)
  const range = view === 'week' ? `${fmt.short(days[0])} – ${fmt.full(days[5])}` : fmt.long(days[0])
  const closeBook = () => { setBooking(false); if (bookFor) setParams({}, { replace: true }) }
  const showBook = booking || (!!bookFor && !!pre.data)

  if (data.doctors.length === 0) return <div className={CARD}><Empty icon={CalendarDays} title={t('appts.noDoctors')} text={t('appts.noDoctorsText')} /></div>
  return (
    <div className={`fade-in ${CARD}`}>
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        <div className="flex items-center gap-1">
          <IconButton icon={ChevronLeft} label={t('appts.prev')} onClick={() => setOff(off - 1)} />
          <Button size="h-8 px-3" onClick={() => setOff(0)}>{t('appts.today')}</Button>
          <IconButton icon={ChevronRight} label={t('appts.next')} onClick={() => setOff(off + 1)} />
        </div>
        <p className="font-semibold">{range}</p><span className="flex-1" />
        <select className="adm-select" value={doc} onChange={(e) => setDoc(e.target.value)} aria-label={t('appts.doctor')}>
          {doctorOptions(t, data.doctors).map(([v, l]) => <option key={v} value={v}>{v === 'all' ? l : l.split(' · ')[0]}</option>)}
        </select>
        <Segmented label={t('appts.week')} value={view} onChange={(v) => { setView(v); setOff(0) }} options={[['day', t('appts.day')], ['week', t('appts.week')]]} />
        {data.can.book && <Button kind="primary" icon={Plus} onClick={() => setBooking(true)}>{t('appts.new')}</Button>}
      </div>
      <div className="thin-scroll overflow-x-auto">
        <div className="grid" style={{ minWidth: view === 'week' ? 860 : 420, gridTemplateColumns: `56px repeat(${days.length},minmax(0,1fr))` }}>
          <div />
          {days.map((d) => {
            const isT = d === today
            return (
              <div key={d} className="border-b border-l border-slate-100 px-2 py-2.5 text-center dark:border-slate-800">
                <p className={`text-[11px] font-semibold uppercase tracking-wider ${isT ? 'text-teal-600' : 'text-slate-400'}`}>{fmt.weekday(d)}</p>
                <p className={`mx-auto mt-0.5 grid h-7 w-7 place-items-center rounded-full text-sm font-bold ${isT ? 'bg-teal-600 text-white' : ''}`}>{fmt.dayNum(d)}</p>
                <p className="text-[11px] text-slate-400">{t('appts.booked', { n: col(d).filter((a) => a.status !== 'cancelled').length })}</p>
              </div>
            )
          })}
          {hours.map((h) => (
            <Row key={h} h={h} days={days} col={col} tone={(a) => doctorTone(data.doctors, a.doctorId)} onOpen={setOpen} />
          ))}
        </div>
      </div>
      <div className="flex flex-wrap gap-3 border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">
        {data.doctors.map((d) => <span key={d.id} className="inline-flex items-center gap-1.5"><span className={`h-2.5 w-2.5 rounded-full ${DOT[doctorTone(data.doctors, d.id)]}`} />{d.name}</span>)}
        <span className="flex-1" /><span>{t('appts.clickHint')}</span>
      </div>
      {showBook && <BookDialog day={data} doctor={doc} patient={bookFor && pre.data ? { id: pre.data.id, name: pre.data.name, mrn: pre.data.mrn } : null} onClose={closeBook} />}
      {open && <DetailDialog id={open} day={data} onClose={() => setOpen(null)} />}
    </div>
  )
}

function Row({ h, days, col, tone, onOpen }: { h: number; days: string[]; col: (d: string) => Appt[]; tone: (a: Appt) => Tone; onOpen: (id: string) => void }) {
  const { t } = useTranslation()
  return (
    <>
      <div className="border-b border-slate-100 pr-2 pt-1 text-right text-[11px] text-slate-400 dark:border-slate-800">{h}:00</div>
      {days.map((d) => {
        const items = col(d).filter((a) => hourOf(a.startsAt) === h)
        return (
          <div key={d} className="min-h-[64px] space-y-1 border-b border-l border-slate-100 p-1 dark:border-slate-800">
            {items.map((a) => {
              const tn = tone(a)
              return (
                <button key={a.id} type="button" onClick={() => onOpen(a.id)}
                  className={`block w-full rounded-lg border-l-4 px-2 py-1 text-left text-xs transition hover:brightness-95 ${a.status === 'cancelled' ? 'border-rose-400 bg-rose-50 text-rose-700 line-through opacity-70 dark:bg-rose-500/10 dark:text-rose-300' : `${BORDER[tn]} ${TONES[tn]}`}`}>
                  <span className="font-semibold">{timeOf(a.startsAt)}</span> {a.patient.name}<span className="block truncate opacity-75">{a.doctor.replace('Dr. ', 'Dr ')} · {t(`appts.visit.${a.visit}`)}</span>
                </button>
              )
            })}
          </div>
        )
      })}
    </>
  )
}
