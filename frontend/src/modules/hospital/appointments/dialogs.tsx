import { useQueryClient } from '@tanstack/react-query'
import { CalendarClock, CalendarPlus, CalendarX2, LogIn, Search, Send, UserPlus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Details } from '../../../ui/display.tsx'
import { Field, Segmented, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { usePatients } from '../patients/patients.ts'
import { can, useMe } from '../session.ts'
import { AST, fmt, pad, timeOf, useAppt, useSlots, type Appt, type Channel, type Day, type Visit } from './appointments.ts'

export type Picked = { id: string; name: string; mrn: string }

function SlotGrid({ doctor, date, value, onChange, keep, error }: { doctor: string; date: string; value: string; onChange: (s: string) => void; keep?: string; error?: string }) {
  const { t } = useTranslation()
  const q = useSlots(doctor, date)
  return (
    <div className="sm:col-span-2">
      <span className="mb-1.5 block text-sm font-medium">{t('appts.slot')} <span className="text-rose-500">*</span></span>
      {!doctor ? <p className="text-xs text-slate-500">{t('appts.err.doctor')}</p>
        : !q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <p className="text-xs text-slate-400">…</p>)
          : q.data.slots.length === 0 ? <p className="text-xs text-slate-500">{t('appts.noSlots')}</p>
            : (
              <div className="grid grid-cols-4 gap-2 sm:grid-cols-6" role="group" aria-label={t('appts.slot')}>
                {q.data.slots.map((s) => {
                  const taken = s.taken && s.start !== keep
                  return (
                    <button key={s.start} type="button" className={`slot ${s.start === value ? 'active' : ''}`} disabled={taken} title={taken ? t('appts.takenSlot') : undefined}
                      aria-pressed={s.start === value} onClick={() => onChange(s.start)}>{timeOf(s.start)}</button>
                  )
                })}
              </div>
            )}
      {error && <span className="mt-1 block text-xs text-rose-600">{error}</span>}
    </div>
  )
}

export function PatientPick({ value, onChange, error }: { value: Picked | null; onChange: (p: Picked | null) => void; error?: string }) {
  const { t } = useTranslation()
  const me = useMe()
  const [q, setQ] = useState('')
  const [needle, setNeedle] = useState('')
  useEffect(() => { const h = setTimeout(() => setNeedle(q.trim()), 250); return () => clearTimeout(h) }, [q])
  const found = usePatients(needle, 'all')
  if (value) {
    return (
      <div className="sm:col-span-2">
        <span className="mb-1.5 block text-sm font-medium">{t('appts.patient')} <span className="text-rose-500">*</span></span>
        <div className="flex items-center gap-3 rounded-xl border border-slate-200 p-2.5 dark:border-slate-700">
          <span className="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-teal-50 text-xs font-bold text-teal-700 dark:bg-teal-500/10 dark:text-teal-300">{initials(value.name)}</span>
          <span className="min-w-0 flex-1"><span className="block truncate text-sm font-semibold">{value.name}</span><span className="font-mono text-xs text-slate-500">{value.mrn}</span></span>
          <Button size="h-8 px-2.5" onClick={() => onChange(null)}>{t('appts.change')}</Button>
        </div>
      </div>
    )
  }
  if (!can(me, 'patient:read')) return <p className="text-xs text-slate-500 sm:col-span-2">{t('appts.noPatientRead')}</p>
  const rows = needle.length >= 2 ? (found.data?.patients ?? []).slice(0, 6) : []
  return (
    <div className="sm:col-span-2">
      <label className="relative block">
        <span className="mb-1.5 block text-sm font-medium">{t('appts.patient')} <span className="text-rose-500">*</span></span>
        <Search className="pointer-events-none absolute bottom-3 left-3 h-4 w-4 text-slate-400" />
        <input type="search" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" placeholder={t('appts.findPatient')} className={`field pl-9 ${error ? 'invalid' : ''}`} aria-invalid={!!error} />
      </label>
      {error && <span className="mt-1 block text-xs text-rose-600">{error}</span>}
      {rows.length > 0 && (
        <ul className="mt-2 divide-y divide-slate-100 rounded-xl border border-slate-200 dark:divide-slate-800 dark:border-slate-700">
          {rows.map((p) => (
            <li key={p.id}>
              <button type="button" onClick={() => onChange({ id: p.id, name: p.name, mrn: p.mrn })} className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-800/60">
                <span className="min-w-0 flex-1 truncate font-medium">{p.name}</span><span className="font-mono text-xs text-slate-500">{p.mrn}</span><span className="text-xs text-slate-400">••{p.phone}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {can(me, 'patient:create') && <Link to="/patients/new" className="mt-2 inline-flex items-center gap-1.5 text-xs font-semibold text-teal-700 hover:underline dark:text-teal-400"><UserPlus className="h-3.5 w-3.5" />{t('appts.registerNew')}</Link>}
    </div>
  )
}

/** demo dashboard.html #apptModal, booking against real slots. */
export function BookDialog({ day, patient, doctor: firstDoctor, onClose }: { day: Day; patient?: Picked | null; doctor?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState<Picked | null>(patient ?? null)
  const [doctor, setDoctor] = useState(firstDoctor && firstDoctor !== 'all' ? firstDoctor : '')
  const [date, setDate] = useState(day.today)
  const [visit, setVisit] = useState<Visit>('opd')
  const [channel, setChannel] = useState<Channel>('desk')
  const [slot, setSlot] = useState('')
  const [notes, setNotes] = useState('')
  const [notify, setNotify] = useState(true)
  const walkIn = channel === 'walk_in'
  const shownDate = walkIn ? day.today : date

  const save = () => {
    const e: Record<string, string> = {}
    if (!who) e.patientId = t('appts.err.patient')
    if (!doctor) e.doctorId = t('appts.err.doctor')
    if (!slot) e.startsAt = t('appts.err.slot')
    if (Object.keys(e).length) return submit.fail(e)
    void submit.run(async () => {
      const r = await hospital.post<{ id: string; token: number | null; notified: boolean }>('/appointments', { key, patientId: who!.id, doctorId: doctor, startsAt: slot, visit, channel, notes: notes.trim(), notify })
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      const d = day.doctors.find((x) => x.id === doctor)
      toast(t('appts.madeTitle'), r.token != null ? t('appts.walkInToken', { token: pad(r.token) }) : t('appts.madeText', { name: who!.name, time: timeOf(slot), doctor: d?.name ?? '' }), 'teal', CalendarPlus)
      if (r.notified) setTimeout(() => toast(t('appts.notified'), t('appts.notifiedText'), 'emerald', Send), 700)
      onClose()
    }, (err) => {
      if (err.code === 'slot_taken' || err.code === 'slot_unavailable') {
        setSlot('')
        void qc.invalidateQueries({ queryKey: ['appointments', 'slots'] })
        submit.fail({ startsAt: err.message })
        return true
      }
    })
  }

  return (
    <Modal title={t('appts.newTitle')} sub={t('appts.newSub')} icon={CalendarPlus} size="max-w-xl" onClose={onClose} onSubmit={save} submit={submit} ok={t('appts.bookBtn')}>
      <div className="grid gap-4 sm:grid-cols-2">
        <PatientPick value={who} onChange={setWho} error={submit.fields.patientId} />
        <Select label={t('appts.doctor')} required value={doctor} onChange={(e) => { setDoctor(e.target.value); setSlot('') }} error={submit.fields.doctorId}
          options={[['', t('appts.selectDoctor')], ...day.doctors.map((d): [string, string] => [d.id, `${d.name} — ${d.specialty}`])]} />
        <Field label={t('appts.date')} type="date" value={shownDate} min={day.today} disabled={walkIn} onChange={(e) => { setDate(e.target.value); setSlot('') }} />
        <div>
          <span className="mb-1.5 block text-sm font-medium">{t('appts.visitType')}</span>
          <Segmented label={t('appts.visitType')} value={visit} onChange={setVisit} options={[['opd', t('appts.visit.opd')], ['followup', t('appts.visit.followup')]]} />
        </div>
        <div>
          <span className="mb-1.5 block text-sm font-medium">{t('appts.how')}</span>
          <Segmented label={t('appts.how')} value={channel} onChange={(c) => { setChannel(c); setSlot('') }} options={[['desk', t('appts.channel.desk')], ['phone', t('appts.channel.phone')], ['walk_in', t('appts.channel.walk_in')]]} />
        </div>
        <SlotGrid doctor={doctor} date={shownDate} value={slot} onChange={setSlot} error={submit.fields.startsAt} />
        <TextArea label={t('appts.notes')} full rows={2} maxLength={300} placeholder={t('appts.notesHint')} value={notes} onChange={(e) => setNotes(e.target.value)} error={submit.fields.notes} />
        <label className="flex items-center gap-2.5 text-sm sm:col-span-2">
          <input type="checkbox" checked={notify} onChange={(e) => setNotify(e.target.checked)} className="h-4 w-4 rounded border-slate-300 accent-teal-600" />
          {t('appts.notify')}
        </label>
        {submit.error && <p className="text-sm text-rose-600 sm:col-span-2" role="alert">{submit.error}</p>}
      </div>
    </Modal>
  )
}

function Reschedule({ a, today, onClose }: { a: Appt; today: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [date, setDate] = useState(a.day < today ? today : a.day)
  const [slot, setSlot] = useState('')
  const save = () => {
    if (!slot) return submit.fail({ startsAt: t('appts.err.slot') })
    void submit.run(async () => {
      await hospital.put(`/appointments/${a.id}/time`, { startsAt: slot })
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      toast(t('appts.moved'), t('appts.movedText', { name: a.patient.name, date: fmt.short(date), time: timeOf(slot) }), 'teal', CalendarClock)
      onClose()
    }, (err) => {
      if (err.code !== 'slot_taken' && err.code !== 'slot_unavailable') return false
      setSlot('')
      void qc.invalidateQueries({ queryKey: ['appointments', 'slots'] })
      submit.fail({ startsAt: err.message })
      return true
    })
  }
  return (
    <Modal title={t('appts.rescheduleTitle')} sub={`${a.patient.name} · ${a.doctor}`} icon={CalendarClock} size="max-w-xl" onClose={onClose} onSubmit={save} submit={submit} ok={t('appts.moveBtn')}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('appts.date')} type="date" value={date} min={today} onChange={(e) => { setDate(e.target.value); setSlot('') }} />
        <SlotGrid doctor={a.doctorId} date={date} value={slot} onChange={setSlot} keep={a.startsAt} error={submit.fields.startsAt} />
        {submit.error && <p className="text-sm text-rose-600 sm:col-span-2" role="alert">{submit.error}</p>}
      </div>
    </Modal>
  )
}

function Cancel({ a, onClose }: { a: Appt; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const save = () => {
    if (!reason.trim()) return submit.fail({ reason: t('patients.err.required') })
    void submit.run(async () => {
      await hospital.post(`/appointments/${a.id}/cancel`, { reason: reason.trim() })
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      toast(t('appts.cancelled'), a.patient.name, 'rose', CalendarX2)
      onClose()
    })
  }
  return (
    <Modal title={t('appts.cancelTitle')} sub={t('appts.cancelText', { name: a.patient.name, doctor: a.doctor, time: `${fmt.short(a.day)} ${timeOf(a.startsAt)}` })} icon={CalendarX2} tone="rose"
      onClose={onClose} onSubmit={save} submit={submit} ok={t('appts.cancel')} danger>
      <Field label={t('appts.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} hint={t('appts.reasonHint')} />
      {submit.error && <p className="mt-3 text-sm text-rose-600" role="alert">{submit.error}</p>}
    </Modal>
  )
}

/** demo app.js openDetail, with the actions the status allows and the history. */
export function DetailDialog({ id, day, onClose }: { id: string; day: Pick<Day, 'today' | 'can' | 'branch' | 'doctors'>; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useAppt(id)
  const [step, setStep] = useState<'view' | 'move' | 'cancel'>('view')
  const busy = useRef(false)
  const a = q.data?.appointment
  if (!a) return <Modal title={t('appts.details')} onClose={onClose} foot={false}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
  if (step === 'move') return <Reschedule a={a} today={day.today} onClose={onClose} />
  if (step === 'cancel') return <Cancel a={a} onClose={onClose} />
  const checkIn = async () => {
    if (busy.current) return
    busy.current = true
    try {
      const r = await hospital.post<{ token: number }>(`/appointments/${a.id}/check-in`, undefined)
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      toast(t('appts.checkedIn'), t('appts.checkedInText', { name: a.patient.name, token: pad(r.token) }), 'sky', LogIn)
      onClose()
    } catch (e) {
      toast((e as Error).message, '', 'rose')
    } finally {
      busy.current = false
    }
  }
  const booked = a.status === 'booked'
  const foot = (
    <>
      <Button onClick={onClose}>{t('common.close')}</Button>
      {day.can.cancel && (booked || a.status === 'checked_in') && <Button icon={CalendarX2} onClick={() => setStep('cancel')}>{t('appts.cancel')}</Button>}
      {day.can.book && booked && <Button icon={CalendarClock} onClick={() => setStep('move')}>{t('appts.reschedule')}</Button>}
      {day.can.book && booked && a.day === day.today && <Button kind="primary" icon={LogIn} onClick={() => void checkIn()}>{t('appts.checkIn')}</Button>}
    </>
  )
  return (
    <Modal title={a.patient.name} sub={`${a.patient.mrn}${a.token != null ? ` · ${t('appts.token')} ${pad(a.token)}` : ''}`} icon={CalendarClock} onClose={onClose} foot={foot}>
      <Details items={[
        [t('appts.time'), `${timeOf(a.startsAt)}, ${a.day === day.today ? t('appts.today').toLowerCase() : fmt.short(a.day)}`],
        [t('appts.statusLabel'), <Badge key="s" tone={AST[a.status]}>{t(`appts.status.${a.status}`)}</Badge>],
        [t('appts.doctor'), a.doctor], [t('appts.specialty'), a.specialty],
        [t('appts.visitType'), t(`appts.visit.${a.visit}`)], [t('appts.branch'), day.branch.name],
        [t('appts.how'), t(`appts.channel.${a.channel}`)], [t('appts.room'), a.room || '—'],
      ]} />
      {a.notes && <p className="mt-4 rounded-xl bg-slate-50 p-3 text-sm dark:bg-slate-800/60">{a.notes}</p>}
      <h4 className="mb-2 mt-5 text-xs font-semibold uppercase tracking-wider text-slate-400">{t('appts.history')}</h4>
      <ol className="space-y-1.5 text-xs text-slate-600 dark:text-slate-300">
        {q.data!.events.map((e, i) => (
          <li key={i} className="flex flex-wrap items-center gap-2">
            <Badge tone={AST[e.status]}>{t(`appts.status.${e.status}`)}</Badge>
            <span>{fmtDateTime(e.at)}</span>
            <span className="text-slate-400">{e.by ? t('appts.by', { name: e.by }) : t('appts.system')}</span>
            {e.reason && <span className="w-full pl-1 text-slate-500">{e.reason}</span>}
          </li>
        ))}
      </ol>
    </Modal>
  )
}

