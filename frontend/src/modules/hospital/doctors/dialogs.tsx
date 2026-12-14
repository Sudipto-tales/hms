import { useQueryClient } from '@tanstack/react-query'
import { CalendarClock, CalendarOff, CircleX, Plane, Plus, Stethoscope, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { rupeesOf, toPaise } from '../../../lib/money.ts'
import { IconButton } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { WEEKDAYS, dayKey, sessionsOf, slotCount, weekOf, type Doctor, type Row, type Week } from './doctors.ts'

const refresh = (queries: ReturnType<typeof useQueryClient>) => void queries.invalidateQueries({ queryKey: ['doctors'] })

/** demo admin wizBody (doctor fields): specialty, registration no., fees. */
export function ProfileDialog({ d, specialties, onClose }: { d: Doctor; specialties: string[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const p = d.profile
  const [f, setF] = useState({
    specialty: p?.specialty ?? '', regNo: p?.regNo ?? '', council: p?.council ?? '', qualification: p?.qualification ?? '',
    fee: p ? rupeesOf(p.feePaise) : '', followup: p ? rupeesOf(p.followupPaise) : '0', followupDays: p ? String(p.followupDays) : '0', room: p?.room ?? '',
  })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const send = () => {
    const bad: Record<string, string> = {}
    const fee = toPaise(f.fee), followup = toPaise(f.followup), days = Number(f.followupDays)
    if (!f.specialty) bad.specialty = t('doctors.err.specialty')
    if (f.regNo.trim().length < 4) bad.regNo = t('doctors.err.regNo')
    if (Number.isNaN(fee)) bad.feePaise = t('doctors.err.fee')
    if (Number.isNaN(followup)) bad.followupPaise = t('doctors.err.fee')
    if (!Number.isInteger(days) || days < 0 || days > 90) bad.followupDays = t('doctors.err.days')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.put(`/doctors/${d.id}/profile`, { specialty: f.specialty, regNo: f.regNo, council: f.council, qualification: f.qualification,
        feePaise: fee, followupPaise: followup, followupDays: days, room: f.room })
      refresh(queries)
      toast(t('doctors.profileSaved'), d.name, 'teal', Stethoscope)
      onClose()
    }, (e) => {
      if (e.code === 'reg_taken') { submit.fail({ regNo: e.message }); return true }
    })
  }
  return (
    <Modal title={t('doctors.clinical')} sub={d.name} icon={Stethoscope} size="max-w-xl" ok={t('doctors.saveProfile')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('doctors.specialty')} required value={f.specialty} onChange={set('specialty')} error={submit.fields.specialty}
          options={[['', t('doctors.choose')], ...specialties.map((s): [string, string] => [s, s])]} />
        <Field label={t('doctors.regNo')} required mono maxLength={30} placeholder="WBMC-12345" value={f.regNo} onChange={set('regNo')} error={submit.fields.regNo} />
        <Field label={t('doctors.council')} maxLength={80} placeholder={t('doctors.councilPh')} value={f.council} onChange={set('council')} error={submit.fields.council} />
        <Field label={t('doctors.qualification')} maxLength={120} placeholder="MBBS, MD" value={f.qualification} onChange={set('qualification')} error={submit.fields.qualification} />
        <Field label={t('doctors.fee')} required inputMode="decimal" placeholder="800" value={f.fee} onChange={set('fee')} error={submit.fields.feePaise} />
        <Field label={t('doctors.room')} maxLength={40} placeholder="OPD 4" value={f.room} onChange={set('room')} error={submit.fields.room} />
        <Field label={t('doctors.followupFee')} inputMode="decimal" value={f.followup} onChange={set('followup')} error={submit.fields.followupPaise} />
        <Field label={t('doctors.followupDays')} type="number" min={0} max={90} hint={t('doctors.followupHint')} value={f.followupDays} onChange={set('followupDays')} error={submit.fields.followupDays} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-care sch-edit: the week at one branch. A day can have a second session. */
export function ScheduleDialog({ d, branch, branchName, slotLengths, onClose }: { d: Doctor; branch: string; branchName: string; slotLengths: number[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [w, setW] = useState<Week>(() => weekOf(d.sessions, branch))
  const setRow = (i: number, part: Partial<Row>) => setW({ ...w, rows: w.rows.map((r, j) => (j === i ? { ...r, ...part } : r)) })
  const addRow = (i: number) => setW({ ...w, rows: [...w.rows.slice(0, i + 1), { weekday: w.rows[i].weekday, on: true, starts: '17:00', ends: '20:00' }, ...w.rows.slice(i + 1)] })
  const dropRow = (i: number) => setW({ ...w, rows: w.rows.filter((_, j) => j !== i) })
  const send = () => {
    const { sessions, errors } = sessionsOf(w)
    if (Object.keys(errors).length) return submit.fail(Object.fromEntries(Object.entries(errors).map(([k, v]) => [k, t(v)])))
    void submit.run(async () => {
      await hospital.put(`/doctors/${d.id}/schedule/${branch}`, { sessions })
      refresh(queries)
      toast(t('doctors.scheduleSaved'), `${d.name} · ${branchName}`, 'teal', CalendarClock)
      onClose()
    }, (e) => {
      // Server field keys are sessions.<n>; ours are rows.<i>. The general message is enough there.
      if (e.code === 'invalid_input') { submit.fail({}, Object.values(e.fields)[0] ?? e.message); return true }
    })
  }
  const max = w.maxPatients.trim() === '' ? null : Number(w.maxPatients)
  const perDay = (r: Row) => (r.on ? slotCount(r.starts, r.ends, w.slotMinutes, max) : 0)
  return (
    <Modal title={t('doctors.scheduleOf', { name: d.name })} sub={branchName} icon={CalendarClock} size="max-w-2xl" ok={t('doctors.saveSchedule')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-2">
        {w.rows.map((r, i) => {
          const first = i === 0 || w.rows[i - 1].weekday !== r.weekday
          const day = t(dayKey(r.weekday))
          const e1 = submit.fields[`rows.${i}.starts`], e2 = submit.fields[`rows.${i}.ends`]
          return (
            <div key={i}>
              <div className="flex flex-wrap items-center gap-2 sm:gap-3">
                <label className="flex w-20 items-center gap-2 text-sm font-medium">
                  {first ? <><input type="checkbox" className="h-4 w-4 accent-teal-600" checked={r.on} onChange={(e) => setRow(i, { on: e.target.checked })} />{day}</> : <span className="pl-6 text-xs text-slate-500">{t('doctors.also')}</span>}
                </label>
                <input type="time" aria-label={t('doctors.startsOn', { day })} value={r.starts} disabled={!r.on} onChange={(e) => setRow(i, { starts: e.target.value })} className={`field !h-9 flex-1 ${e1 ? 'invalid' : ''}`} aria-invalid={!!e1} />
                <span className="text-slate-400">{t('doctors.to')}</span>
                <input type="time" aria-label={t('doctors.endsOn', { day })} value={r.ends} disabled={!r.on} onChange={(e) => setRow(i, { ends: e.target.value })} className={`field !h-9 flex-1 ${e2 ? 'invalid' : ''}`} aria-invalid={!!e2} />
                <span className="w-16 text-right text-xs tabular-nums text-slate-500">{r.on ? t('doctors.slotsN', { count: perDay(r) }) : ''}</span>
                {first
                  ? <IconButton icon={Plus} label={t('doctors.addSession', { day })} disabled={!r.on} onClick={() => addRow(i)} />
                  : <IconButton icon={Trash2} label={t('doctors.dropSession', { day })} onClick={() => dropRow(i)} />}
              </div>
              {(e1 || e2) && <p className="ml-[5.5rem] mt-1 text-xs font-medium text-rose-600 dark:text-rose-400">{e1 || e2}</p>}
            </div>
          )
        })}
      </div>
      <div className="mt-5 grid gap-4 sm:grid-cols-2">
        <Select label={t('doctors.slotLength')} value={String(w.slotMinutes)} onChange={(e) => setW({ ...w, slotMinutes: Number(e.target.value) })}
          options={slotLengths.map((n): [string, string] => [String(n), t('doctors.minutes', { count: n })])} />
        <Field label={t('doctors.maxPatients')} type="number" min={1} max={500} hint={t('doctors.maxHint')} value={w.maxPatients} onChange={(e) => setW({ ...w, maxPatients: e.target.value })} error={submit.fields.maxPatients} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function LeaveDialog({ d, today, onClose }: { d: Doctor; today: string; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [f, setF] = useState({ from: '', to: '', reason: '' })
  const send = () => {
    const bad: Record<string, string> = {}
    if (!f.from) bad.from = t('common.required')
    if (!f.to) bad.to = t('common.required')
    else if (f.from && f.to < f.from) bad.to = t('doctors.err.toAfter')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.post(`/doctors/${d.id}/leaves`, f)
      refresh(queries)
      toast(t('doctors.leaveAdded'), d.name, 'amber', Plane)
      onClose()
    }, (e) => {
      if (e.code === 'leave_overlap') { submit.fail({ from: e.message }); return true }
    })
  }
  return (
    <Modal title={t('doctors.addLeave')} sub={d.name} icon={Plane} tone="amber" size="max-w-md" ok={t('doctors.addLeave')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('doctors.from')} type="date" min={today} required value={f.from} onChange={(e) => setF({ ...f, from: e.target.value, to: f.to || e.target.value })} error={submit.fields.from} />
        <Field label={t('doctors.until')} type="date" min={f.from || today} required value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} error={submit.fields.to} />
        <TextArea label={t('doctors.reason')} full maxLength={200} value={f.reason} onChange={(e) => setF({ ...f, reason: e.target.value })} error={submit.fields.reason} />
      </div>
      <p className="mt-3 text-xs text-slate-500 dark:text-slate-400">{t('doctors.leaveHint')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function ExceptionDialog({ d, branches, slotLengths, today, onClose }: { d: Doctor; branches: [string, string][]; slotLengths: number[]; today: string; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [f, setF] = useState({ branchId: branches[0]?.[0] ?? '', day: '', kind: 'off' as 'off' | 'hours', starts: '10:00', ends: '13:00', slotMinutes: 15, maxPatients: '', note: '' })
  const send = () => {
    const bad: Record<string, string> = {}
    if (!f.day) bad.day = t('common.required')
    if (f.kind === 'hours' && !(f.ends > f.starts)) bad.ends = t('doctors.err.endAfter')
    if (Object.keys(bad).length) return submit.fail(bad)
    const max = f.maxPatients.trim() === '' ? null : Number(f.maxPatients)
    const body = f.kind === 'off' ? { branchId: f.branchId, day: f.day, kind: 'off', note: f.note }
      : { branchId: f.branchId, day: f.day, kind: 'hours', starts: f.starts, ends: f.ends, slotMinutes: f.slotMinutes, maxPatients: max, note: f.note }
    void submit.run(async () => {
      await hospital.post(`/doctors/${d.id}/exceptions`, body)
      refresh(queries)
      toast(t('doctors.exceptionAdded'), d.name, 'teal', CalendarOff)
      onClose()
    }, (e) => {
      if (e.code === 'exception_exists' || e.code === 'overlap') { submit.fail({ day: e.message }); return true }
    })
  }
  return (
    <Modal title={t('doctors.addException')} sub={d.name} icon={CalendarOff} size="max-w-lg" ok={t('doctors.addException')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        {branches.length > 1 && <Select label={t('doctors.branch')} full value={f.branchId} onChange={(e) => setF({ ...f, branchId: e.target.value })} options={branches} error={submit.fields.branchId} />}
        <Field label={t('doctors.day')} type="date" min={today} required value={f.day} onChange={(e) => setF({ ...f, day: e.target.value })} error={submit.fields.day} />
        <Select label={t('doctors.change')} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as 'off' | 'hours' })} options={[['off', t('doctors.kind.off')], ['hours', t('doctors.kind.hours')]]} error={submit.fields.kind} />
        {f.kind === 'hours' && <>
          <Field label={t('doctors.starts')} type="time" value={f.starts} onChange={(e) => setF({ ...f, starts: e.target.value })} error={submit.fields.starts} />
          <Field label={t('doctors.ends')} type="time" value={f.ends} onChange={(e) => setF({ ...f, ends: e.target.value })} error={submit.fields.ends} />
          <Select label={t('doctors.slotLength')} value={String(f.slotMinutes)} onChange={(e) => setF({ ...f, slotMinutes: Number(e.target.value) })} options={slotLengths.map((n): [string, string] => [String(n), t('doctors.minutes', { count: n })])} error={submit.fields.slotMinutes} />
          <Field label={t('doctors.maxPatients')} type="number" min={1} max={500} value={f.maxPatients} onChange={(e) => setF({ ...f, maxPatients: e.target.value })} error={submit.fields.maxPatients} />
        </>}
        <Field label={t('doctors.note')} full maxLength={200} value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} error={submit.fields.note} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** Weekday chips, Monday first, for the cards. */
export function DayChips({ days }: { days: Set<number> }) {
  const { t } = useTranslation()
  return (
    <span className="flex gap-1" aria-label={t('doctors.worksOn', { days: WEEKDAYS.filter((d) => days.has(d)).map((d) => t(dayKey(d))).join(', ') || '—' })}>
      {WEEKDAYS.map((d) => <span key={d} aria-hidden className={`grid h-6 w-6 place-items-center rounded-md text-[10px] font-semibold ${days.has(d) ? 'bg-teal-50 text-teal-700 dark:bg-teal-500/10 dark:text-teal-300' : 'bg-slate-100 text-slate-400 dark:bg-slate-800'}`}>{t(dayKey(d)).slice(0, 1)}</span>)}
    </span>
  )
}

