import { useQuery } from '@tanstack/react-query'
import { ArrowLeftRight, BookOpen, CalendarCheck, CalendarX, CircleX, Clock, Info, Pencil, Plane, Plus, Scale, Settings2, TriangleAlert, UserCheck } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { today } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { hospital } from '../api.ts'
import { JOBS, type JobType } from '../staff/staff.ts'
import { SHIFT_TONES, addDays, nowTime, showDay, useBalances, useLeaveTypes, useRegister, useRules, useSave, type Leave, type LeaveType, type MyShift, type Row, type Rules, type Shift, type ShiftTone } from './hr.ts'

type Close = { onClose: () => void }
const grid = 'grid gap-4 sm:grid-cols-2'
const Problem = ({ text }: { text: string }) => (text ? <div className="mt-4"><Note tone="rose" icon={CircleX}>{text}</Note></div> : null)
const short = (s: string) => s.trim().length < 3

/** A decision or cancellation with a note. required: the note has to be there. */
export function NoteDialog({ title, text, label, ok, done, path, body, required, danger, onClose }: Close & {
  title: string; text?: ReactNode; label: string; ok: string; done: string; path: string; body: (note: string) => unknown; required?: boolean; danger?: boolean
}) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [note, setNote] = useState('')
  const send = () => {
    if (required && short(note)) return submit.fail({ note: t('hr.err.reason') })
    save(async () => { await hospital.post(path, body(note.trim())); return [done] }, danger ? CalendarX : CalendarCheck, danger ? 'rose' : 'emerald')
  }
  return (
    <Modal title={title} icon={danger ? CalendarX : TriangleAlert} tone={danger ? 'rose' : 'amber'} danger={danger} ok={ok} submit={submit} onSubmit={send} onClose={onClose}>
      {text && <div className="mb-4 text-sm text-slate-600 dark:text-slate-300">{text}</div>}
      <Field label={label} required={required} maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note ?? submit.fields.reason} />
      <Problem text={submit.error} />
    </Modal>
  )
}

/** demo at-fix: HR sets a day itself. */
export function FixDialog({ row, onClose }: Close & { row: Row }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [f, setF] = useState({ status: row.mark || 'auto', in: row.in, out: row.out, reason: '' })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const send = () => {
    const bad: Record<string, string> = {}
    if (f.status === 'auto' && !f.in) bad.in = t('hr.err.in')
    if (short(f.reason)) bad.reason = t('hr.err.reason')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => { await hospital.put('/attendance/day', { userId: row.userId, day: row.day, ...f, reason: f.reason.trim() }); return [t('hr.fixed'), row.name] }, UserCheck, 'violet')
  }
  return (
    <Modal title={t('hr.fixTitle', { name: row.name })} sub={showDay(row.day)} icon={UserCheck} tone="violet" ok={t('hr.fixOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Select label={t('hr.statusLabel')} full value={f.status} onChange={set('status')} error={submit.fields.status}
          options={[['auto', t('hr.auto')], ['present', t('hr.day.present')], ['half', t('hr.day.half')], ['absent', t('hr.day.absent')]]} />
        <Field type="time" label={t('hr.in')} value={f.in} onChange={set('in')} error={submit.fields.in} />
        <Field type="time" label={t('hr.out')} value={f.out} onChange={set('out')} error={submit.fields.out} hint={t('hr.nextDay')} />
        <Field label={t('hr.reason')} full required maxLength={200} value={f.reason} onChange={set('reason')} error={submit.fields.reason} />
      </div>
      <Problem text={submit.error || submit.fields.day || ''} />
    </Modal>
  )
}

/** demo at-mark: for people who don't check in themselves. */
export function MarkDialog({ day, rows, onClose }: Close & { day: string; rows: Row[] }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [at, setAt] = useState(nowTime)
  const [picked, setPicked] = useState<string[]>([])
  const toggle = (id: string) => setPicked(picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id])
  const send = () => {
    if (!picked.length) return submit.fail({ people: t('hr.err.people') })
    if (!at) return submit.fail({ in: t('hr.err.in') })
    save(async () => {
      const { marked } = await hospital.post<{ marked: number }>('/attendance/mark', { day, in: at, people: picked })
      return [t('hr.marked'), t('hr.markedText', { count: marked })]
    }, UserCheck, 'emerald')
  }
  return (
    <Modal title={t('hr.mark')} sub={t('hr.markSub', { day: showDay(day) })} icon={UserCheck} ok={t('hr.markOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <Field type="time" label={t('hr.in')} required value={at} onChange={(e) => setAt(e.target.value)} error={submit.fields.in} />
      <ul className="mt-4 space-y-2" aria-label={t('hr.people')}>
        {rows.map((r) => (
          <li key={r.userId}><label className="flex cursor-pointer items-center gap-3 rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
            <input type="checkbox" className="h-4 w-4 accent-teal-600" checked={picked.includes(r.userId)} onChange={() => toggle(r.userId)} />
            <span className="flex-1 font-medium">{r.name}</span><span className="text-xs text-slate-500">{t(`staff.jobs.${r.jobType}`)}</span></label></li>
        ))}
      </ul>
      <Problem text={submit.error || submit.fields.people || submit.fields.day || ''} />
    </Modal>
  )
}

export function RulesDialog({ onClose }: Close) {
  const { t } = useTranslation()
  const q = useRules()
  if (q.data) return <RulesForm rules={q.data} canEdit={q.data.canEdit} onClose={onClose} />
  return <Modal title={t('hr.rules')} icon={Settings2} foot={false} onClose={onClose}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</Modal>
}

const WEEK = [1, 2, 3, 4, 5, 6, 0] as const

function RulesForm({ rules, canEdit, onClose }: Close & { rules: Rules; canEdit: boolean }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [f, setF] = useState({ ...rules, graceMinutes: String(rules.graceMinutes), halfDayMinutes: String(rules.halfDayMinutes) })
  const flip = <T,>(xs: T[], x: T) => (xs.includes(x) ? xs.filter((y) => y !== x) : [...xs, x])
  const send = () => {
    const bad: Record<string, string> = {}
    for (const k of ['graceMinutes', 'halfDayMinutes'] as const) if (!/^\d{1,3}$/.test(f[k].trim())) bad[k] = t('hr.err.minutes')
    if (!f.startsOn) bad.startsOn = t('hr.err.day')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => {
      await hospital.put('/attendance/rules', { graceMinutes: Number(f.graceMinutes), halfDayMinutes: Number(f.halfDayMinutes), starts: f.starts, ends: f.ends, weekOff: f.weekOff, exemptJobs: f.exemptJobs, startsOn: f.startsOn })
      return [t('hr.rulesSaved')]
    })
  }
  const box = (key: string, label: string, on: boolean, change: () => void) => (
    <label key={key} className="inline-flex items-center gap-2 text-sm"><input type="checkbox" className="h-4 w-4 accent-teal-600" checked={on} disabled={!canEdit} onChange={change} />{label}</label>
  )
  return (
    <Modal title={t('hr.rules')} sub={t('hr.rulesSub')} icon={Settings2} size="max-w-2xl" ok={t('common.save')} submit={submit} {...(canEdit ? { onSubmit: send } : { foot: false as const })} onClose={onClose}>
      {!canEdit && <div className="mb-4"><Note icon={Info}>{t('hr.everyBranch')}</Note></div>}
      <fieldset disabled={!canEdit} className={grid}>
        <Field type="time" label={t('hr.starts')} required value={f.starts} onChange={(e) => setF({ ...f, starts: e.target.value })} error={submit.fields.starts} hint={t('hr.startsHint')} />
        <Field type="time" label={t('hr.ends')} required value={f.ends} onChange={(e) => setF({ ...f, ends: e.target.value })} error={submit.fields.ends} />
        <Field inputMode="numeric" label={t('hr.grace')} required maxLength={3} value={f.graceMinutes} onChange={(e) => setF({ ...f, graceMinutes: e.target.value })} error={submit.fields.graceMinutes} hint={t('hr.graceHint')} />
        <Field inputMode="numeric" label={t('hr.halfDay')} required maxLength={3} value={f.halfDayMinutes} onChange={(e) => setF({ ...f, halfDayMinutes: e.target.value })} error={submit.fields.halfDayMinutes} hint={t('hr.halfDayHint')} />
        <Field type="date" label={t('hr.startsOn')} full required value={f.startsOn} onChange={(e) => setF({ ...f, startsOn: e.target.value })} error={submit.fields.startsOn} hint={t('hr.startsOnHint')} />
        <div className="sm:col-span-2" role="group" aria-label={t('hr.weekOff')}>
          <p className="mb-1.5 text-[13px] font-medium">{t('hr.weekOff')}</p>
          <div className="flex flex-wrap gap-x-4 gap-y-2">{WEEK.map((d) => box(`d${d}`, t(`hr.weekdays.${d}`), f.weekOff.includes(d), () => setF({ ...f, weekOff: flip(f.weekOff, d) })))}</div>
          {submit.fields.weekOff && <p className="mt-1 text-xs text-rose-600">{submit.fields.weekOff}</p>}
        </div>
        <div className="sm:col-span-2" role="group" aria-label={t('hr.exempt')}>
          <p className="mb-1.5 text-[13px] font-medium">{t('hr.exempt')}</p>
          <div className="flex flex-wrap gap-x-4 gap-y-2">{JOBS.map((j) => box(j.key, t(`staff.jobs.${j.key}`), f.exemptJobs.includes(j.key), () => setF({ ...f, exemptJobs: flip<JobType>(f.exemptJobs, j.key) })))}</div>
          <p className="mt-1 text-[11px] text-slate-500">{t('hr.exemptHint')}</p>
          {submit.fields.exemptJobs && <p className="mt-1 text-xs text-rose-600">{submit.fields.exemptJobs}</p>}
        </div>
      </fieldset>
      <Problem text={submit.error} />
    </Modal>
  )
}

/** demo me-corr */
export function AskCorrectionDialog({ day, onClose }: Close & { day?: string }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [f, setF] = useState({ day: day ?? addDays(today(), -1), in: '', out: '', reason: '' })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const send = () => {
    const bad: Record<string, string> = {}
    if (!f.day || f.day > today()) bad.day = t('hr.err.day')
    if (!f.in) bad.in = t('hr.err.in')
    if (short(f.reason)) bad.reason = t('hr.err.reason')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => { await hospital.post('/me/corrections', { ...f, reason: f.reason.trim() }); return [t('hr.asked'), t('hr.askedText')] }, Pencil, 'violet')
  }
  return (
    <Modal title={t('hr.askCorrection')} icon={Pencil} tone="violet" ok={t('hr.sendHr')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Field type="date" label={t('hr.date')} full required max={today()} value={f.day} onChange={set('day')} error={submit.fields.day} />
        <Field type="time" label={t('hr.realIn')} required value={f.in} onChange={set('in')} error={submit.fields.in} />
        <Field type="time" label={t('hr.realOut')} value={f.out} onChange={set('out')} error={submit.fields.out} hint={t('hr.nextDay')} />
        <Field label={t('hr.reason')} full required maxLength={200} placeholder={t('hr.reasonPh')} value={f.reason} onChange={set('reason')} error={submit.fields.reason} />
      </div>
      <Problem text={submit.error} />
    </Modal>
  )
}

/** demo me-apply. behalf: HR enters it for someone else. */
export function LeaveDialog({ behalf, onClose }: Close & { behalf?: boolean }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const types = useLeaveTypes()
  const team = useRegister(today(), !!behalf)
  // One key per open form, so a repeated send can't make a second request.
  const [key] = useState(() => crypto.randomUUID())
  const [f, setF] = useState({ userId: '', typeId: '', from: '', to: '', reason: '' })
  const [half, setHalf] = useState(false)
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const to = half ? f.from : f.to
  const send = () => {
    const bad: Record<string, string> = {}
    if (behalf && !f.userId) bad.userId = t('hr.err.person')
    if (!f.typeId) bad.typeId = t('hr.err.type')
    if (!f.from) bad.from = t('hr.err.day')
    if (!half && (!to || to < f.from)) bad.to = t('hr.err.to')
    if (short(f.reason)) bad.reason = t('hr.err.reason')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => {
      const b = { key, typeId: f.typeId, from: f.from, to, half, reason: f.reason.trim() }
      const { days } = await hospital.post<{ days: number }>(behalf ? '/leave' : '/me/leave', behalf ? { ...b, userId: f.userId } : b)
      return [t('hr.leaveAsked'), t('hr.days', { count: days })]
    }, Plane, 'violet')
  }
  if (!types.data || (behalf && !team.data)) {
    const retry = () => { void types.refetch(); if (behalf) void team.refetch() }
    return <Modal title={t('hr.apply')} icon={Plane} tone="violet" foot={false} onClose={onClose}>{types.isError || team.isError ? <Failed onRetry={retry} /> : <Loading />}</Modal>
  }
  return (
    <Modal title={t(behalf ? 'hr.applyFor' : 'hr.apply')} icon={Plane} tone="violet" ok={t('hr.applyOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        {behalf && <Select label={t('hr.employee')} full required value={f.userId} onChange={set('userId')} error={submit.fields.userId}
          options={[['', t('hr.choose')], ...team.data!.rows.map((r): [string, string] => [r.userId, `${r.name} · ${r.code}`])]} />}
        <Select label={t('hr.leaveType')} full required value={f.typeId} onChange={set('typeId')} error={submit.fields.typeId}
          options={[['', t('hr.choose')], ...types.data.types.filter((x) => x.active).map((x): [string, string] => [x.id, x.paid ? x.name : `${x.name} (${t('hr.unpaid')})`])]} />
        <Field type="date" label={t('hr.from')} required value={f.from} onChange={set('from')} error={submit.fields.from} />
        <Field type="date" label={t('hr.to')} required disabled={half} min={f.from} value={to} onChange={set('to')} error={submit.fields.to} />
        <label className="flex items-center gap-3 text-sm sm:col-span-2"><Switch on={half} onChange={setHalf} label={t('hr.half')} />{t('hr.half')}</label>
        <Field label={t('hr.reason')} full required maxLength={200} value={f.reason} onChange={set('reason')} error={submit.fields.reason} />
      </div>
      <div className="mt-4"><Note icon={Info}>{t('hr.applyNote')}</Note></div>
      <Problem text={submit.error || submit.fields.key || ''} />
    </Modal>
  )
}

export function ClashText({ leave }: { leave: Leave }) {
  const { t } = useTranslation()
  const line = (xs: Leave['shifts']) => xs.map((x) => `${x.name} (${showDay(x.day)})`).join(', ')
  return (
    <div className="mt-1 space-y-0.5 text-xs font-medium text-amber-700 dark:text-amber-300">
      {leave.shifts.length > 0 && <p><TriangleAlert className="mr-1 inline h-3.5 w-3.5" />{t('hr.clashShifts', { list: line(leave.shifts) })}</p>}
      {leave.away.length > 0 && <p><TriangleAlert className="mr-1 inline h-3.5 w-3.5" />{t('hr.clashAway', { list: line(leave.away) })}</p>}
    </div>
  )
}

/** demo lv-policy, editable by whoever approves leave at every branch. */
export function PolicyDialog({ onClose }: Close) {
  const { t } = useTranslation()
  const q = useLeaveTypes()
  const [edit, setEdit] = useState<LeaveType | 'new' | null>(null)
  if (edit) return <TypeForm type={edit === 'new' ? null : edit} onClose={() => setEdit(null)} />
  return (
    <Modal title={t('hr.policy')} sub={t('hr.policySub')} icon={BookOpen} tone="violet" size="max-w-2xl" foot={false} onClose={onClose}>
      {!q.data ? q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading /> : <>
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {q.data.types.map((x) => (
            <li key={x.id} className={`flex flex-wrap items-center gap-3 py-3 ${x.active ? '' : 'opacity-60'}`}>
              <div className="min-w-[200px] flex-1 text-sm">
                <p className="flex items-center gap-2 font-medium">{x.name}{!x.paid && <Badge tone="amber">{t('hr.unpaid')}</Badge>}{!x.active && <Badge>{t('hr.inactive')}</Badge>}</p>
                <p className="text-xs text-slate-500">{[x.yearlyDays == null ? t('hr.noLimit') : t('hr.perYear', { n: x.yearlyDays }), x.carryDays > 0 && t('hr.carry', { n: x.carryDays }), x.maxDays && t('hr.maxRow', { n: x.maxDays }),
                  x.noticeDays > 0 && t('hr.notice', { n: x.noticeDays }), x.everyDay && t('hr.everyDay'), x.note].filter(Boolean).join(' · ')}</p>
              </div>
              {q.data.canEdit && <Button size="h-8 px-3" onClick={() => setEdit(x)} aria-label={t('hr.editOf', { name: x.name })}>{t('hr.edit')}</Button>}
            </li>
          ))}
        </ul>
        {q.data.canEdit && <div className="mt-4"><Button icon={Plus} onClick={() => setEdit('new')}>{t('hr.addType')}</Button></div>}
      </>}
    </Modal>
  )
}

const halfSteps = /^\d{1,3}(\.5)?$/
const whole = /^\d{1,3}$/

function TypeForm({ type, onClose }: Close & { type: LeaveType | null }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const text = (n: number | null | undefined) => (n == null ? '' : String(n))
  const [f, setF] = useState({ name: type?.name ?? '', yearlyDays: text(type?.yearlyDays), carryDays: text(type?.carryDays ?? 0), maxDays: text(type?.maxDays), noticeDays: text(type?.noticeDays ?? 0), note: type?.note ?? '' })
  const [on, setOn] = useState({ paid: type?.paid ?? true, everyDay: type?.everyDay ?? false, active: type?.active ?? true })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const send = () => {
    const bad: Record<string, string> = {}
    if (f.name.trim().length < 2) bad.name = t('hr.err.name')
    if (f.yearlyDays && !halfSteps.test(f.yearlyDays)) bad.yearlyDays = t('hr.err.days')
    if (!halfSteps.test(f.carryDays)) bad.carryDays = t('hr.err.days')
    if (f.maxDays && !whole.test(f.maxDays)) bad.maxDays = t('hr.err.whole')
    if (!whole.test(f.noticeDays)) bad.noticeDays = t('hr.err.whole')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => {
      const b = { name: f.name.trim(), yearlyDays: f.yearlyDays ? Number(f.yearlyDays) : null, carryDays: Number(f.carryDays), maxDays: f.maxDays ? Number(f.maxDays) : null, noticeDays: Number(f.noticeDays), note: f.note.trim(), ...on }
      await (type ? hospital.put(`/leave/types/${type.id}`, b) : hospital.post('/leave/types', b))
      return [t('hr.typeSaved'), b.name]
    })
  }
  const toggle = (k: keyof typeof on) => <label key={k} className="flex items-center gap-3 text-sm"><Switch on={on[k]} onChange={(v) => setOn({ ...on, [k]: v })} label={t(`hr.typeOn.${k}`)} />{t(`hr.typeOn.${k}`)}</label>
  return (
    <Modal title={type ? t('hr.editOf', { name: type.name }) : t('hr.addType')} icon={BookOpen} tone="violet" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Field label={t('hr.name')} full required maxLength={40} value={f.name} onChange={set('name')} error={submit.fields.name} />
        <Field inputMode="decimal" label={t('hr.yearly')} value={f.yearlyDays} onChange={set('yearlyDays')} error={submit.fields.yearlyDays} hint={t('hr.yearlyHint')} />
        <Field inputMode="decimal" label={t('hr.carryLabel')} required value={f.carryDays} onChange={set('carryDays')} error={submit.fields.carryDays} />
        <Field inputMode="numeric" label={t('hr.maxLabel')} value={f.maxDays} onChange={set('maxDays')} error={submit.fields.maxDays} hint={t('hr.yearlyHint')} />
        <Field inputMode="numeric" label={t('hr.noticeLabel')} required value={f.noticeDays} onChange={set('noticeDays')} error={submit.fields.noticeDays} />
        <Field label={t('hr.note')} full maxLength={120} value={f.note} onChange={set('note')} error={submit.fields.note} />
        <div className="space-y-3 sm:col-span-2">{toggle('paid')}{toggle('everyDay')}{type && toggle('active')}</div>
      </div>
      <Problem text={submit.error} />
    </Modal>
  )
}

/** Someone's days this year, and HR's adjustment to them. */
export function BalanceDialog({ onClose }: Close) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const team = useRegister(today())
  const [f, setF] = useState({ userId: '', typeId: '', days: '', reason: '' })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const q = useBalances(f.userId)
  const limited = q.data?.balances.filter((b) => b.limited) ?? []
  const send = () => {
    const bad: Record<string, string> = {}
    if (!f.userId) bad.userId = t('hr.err.person')
    if (!f.typeId) bad.typeId = t('hr.err.type')
    if (!/^[+-]?\d{1,3}(\.5)?$/.test(f.days.trim())) bad.days = t('hr.err.days')
    if (short(f.reason)) bad.reason = t('hr.err.reason')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => { await hospital.put(`/leave/balances/${f.userId}`, { typeId: f.typeId, days: Number(f.days), reason: f.reason.trim() }); return [t('hr.adjusted')] }, Scale)
  }
  return (
    <Modal title={t('hr.balances')} sub={t('hr.balancesSub')} icon={Scale} ok={t('hr.adjustOk')} submit={submit} onSubmit={send} onClose={onClose}>
      {!team.data ? team.isError ? <Failed onRetry={() => void team.refetch()} /> : <Loading /> : (
        <div className={grid}>
          <Select label={t('hr.employee')} full required value={f.userId} onChange={(e) => setF({ ...f, userId: e.target.value, typeId: '', days: '' })} error={submit.fields.userId}
            options={[['', t('hr.choose')], ...team.data.rows.map((r): [string, string] => [r.userId, `${r.name} · ${r.code}`])]} />
          {f.userId && (!q.data ? q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading /> : <>
            <ul className="rounded-xl bg-slate-50 p-3 text-sm dark:bg-slate-800/50 sm:col-span-2">
              {q.data.balances.map((b) => <li key={b.typeId} className="flex justify-between py-0.5"><span>{b.name}</span><span className="tabular-nums">{b.limited ? t('hr.leftOf', { left: b.left, total: b.total }) : t('hr.taken', { n: b.taken })}</span></li>)}
            </ul>
            <Select label={t('hr.leaveType')} required value={f.typeId} error={submit.fields.typeId} options={[['', t('hr.choose')], ...limited.map((b): [string, string] => [b.typeId, b.name])]}
              onChange={(e) => setF({ ...f, typeId: e.target.value, days: String(limited.find((b) => b.typeId === e.target.value)?.adjusted ?? '') })} />
            <Field label={t('hr.adjust')} required maxLength={6} value={f.days} onChange={set('days')} error={submit.fields.days} hint={t('hr.adjustHint')} />
            <Field label={t('hr.reason')} full required maxLength={200} value={f.reason} onChange={set('reason')} error={submit.fields.reason} />
          </>)}
        </div>
      )}
      <Problem text={submit.error} />
    </Modal>
  )
}

export function ShiftsDialog({ shifts, onClose }: Close & { shifts: Shift[] }) {
  const { t } = useTranslation()
  const [edit, setEdit] = useState<Shift | 'new' | null>(null)
  if (edit) return <ShiftForm shift={edit === 'new' ? null : edit} onClose={() => setEdit(null)} />
  return (
    <Modal title={t('hr.shiftTypes')} icon={Clock} tone="sky" foot={false} onClose={onClose}>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {shifts.map((s) => (
          <li key={s.id} className={`flex items-center gap-3 py-3 ${s.active ? '' : 'opacity-60'}`}>
            <Badge tone={s.tone}>{s.code}</Badge><span className="flex-1 text-sm font-medium">{s.name}<span className="block text-xs font-normal text-slate-500">{s.starts} – {s.ends}</span></span>
            {!s.active && <Badge>{t('hr.inactive')}</Badge>}
            <Button size="h-8 px-3" onClick={() => setEdit(s)} aria-label={t('hr.editOf', { name: s.name })}>{t('hr.edit')}</Button>
          </li>
        ))}
      </ul>
      <div className="mt-4"><Button icon={Plus} onClick={() => setEdit('new')}>{t('hr.addShift')}</Button></div>
    </Modal>
  )
}

function ShiftForm({ shift, onClose }: Close & { shift: Shift | null }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [f, setF] = useState({ code: shift?.code ?? '', name: shift?.name ?? '', starts: shift?.starts ?? '', ends: shift?.ends ?? '', tone: shift?.tone ?? 'sky' })
  const [active, setActive] = useState(shift?.active ?? true)
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const send = () => {
    const bad: Record<string, string> = {}
    if (!/^[A-Z0-9]{1,3}$/i.test(f.code.trim())) bad.code = t('hr.err.code')
    if (f.name.trim().length < 2) bad.name = t('hr.err.name')
    if (!f.starts) bad.starts = t('hr.err.time')
    if (!f.ends || f.ends === f.starts) bad.ends = t('hr.err.time')
    if (Object.keys(bad).length) return submit.fail(bad)
    save(async () => {
      const b = { ...f, tone: f.tone as ShiftTone, code: f.code.trim().toUpperCase(), name: f.name.trim(), active }
      await (shift ? hospital.put(`/shifts/${shift.id}`, b) : hospital.post('/shifts', b))
      return [t('hr.shiftSaved'), b.name]
    }, Clock)
  }
  return (
    <Modal title={shift ? t('hr.editOf', { name: shift.name }) : t('hr.addShift')} icon={Clock} tone="sky" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className={grid}>
        <Field label={t('hr.code')} required maxLength={3} value={f.code} onChange={set('code')} error={submit.fields.code} />
        <Field label={t('hr.name')} required maxLength={40} value={f.name} onChange={set('name')} error={submit.fields.name} />
        <Field type="time" label={t('hr.starts')} required value={f.starts} onChange={set('starts')} error={submit.fields.starts} />
        <Field type="time" label={t('hr.ends')} required value={f.ends} onChange={set('ends')} error={submit.fields.ends} hint={t('hr.nextDay')} />
        <Select label={t('hr.colour')} value={f.tone} onChange={set('tone')} error={submit.fields.tone} options={SHIFT_TONES.map((x): [string, string] => [x, t(`hr.tones.${x}`)])} />
        {shift && <label className="flex items-center gap-3 self-end pb-2 text-sm"><Switch on={active} onChange={setActive} label={t('hr.typeOn.active')} />{t('hr.typeOn.active')}</label>}
      </div>
      <Problem text={submit.error} />
    </Modal>
  )
}

export function SwapDialog({ day, onClose }: Close & { day: MyShift }) {
  const { t } = useTranslation()
  const { submit, save } = useSave(onClose)
  const [key] = useState(() => crypto.randomUUID())
  const [who, setWho] = useState('')
  const [reason, setReason] = useState('')
  const q = useQuery({ queryKey: ['hr', 'swap-options', day.day], queryFn: () => hospital.get<{ people: { id: string; name: string; shift: string }[] }>(`/me/swaps/options?day=${day.day}`) })
  const send = () => {
    if (!who) return submit.fail({ with: t('hr.err.person') })
    save(async () => { await hospital.post('/me/swaps', { key, day: day.day, with: who, reason: reason.trim() }); return [t('hr.swapAsked'), t('hr.swapAskedText')] }, ArrowLeftRight, 'violet')
  }
  const none = q.data?.people.length === 0
  return (
    <Modal title={t('hr.swapTitle')} sub={`${showDay(day.day)} · ${day.shift?.name ?? t('hr.off')}`} icon={ArrowLeftRight} tone="violet" ok={t('hr.swapOk')} submit={submit} {...(q.data && !none ? { onSubmit: send } : {})} onClose={onClose}>
      {!q.data ? q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading /> : none ? <p className="text-sm text-slate-500">{t('hr.swapNobody')}</p> : (
        <div className="space-y-4">
          <Select label={t('hr.swapWith')} required value={who} onChange={(e) => setWho(e.target.value)} error={submit.fields.with ?? submit.fields.day}
            options={[['', t('hr.choose')], ...q.data.people.map((p): [string, string] => [p.id, `${p.name} · ${p.shift || t('hr.off')}`])]} />
          <Field label={t('hr.reasonOptional')} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        </div>
      )}
      <Problem text={submit.error || submit.fields.key || ''} />
    </Modal>
  )
}
