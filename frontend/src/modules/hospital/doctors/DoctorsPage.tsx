import { useQueryClient } from '@tanstack/react-query'
import { CalendarClock, CalendarOff, CircleCheck, CircleX, EllipsisVertical, KeyRound, Pencil, Plane, Search, Stethoscope, Trash2, UserPlus, UserX } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Details, Note, Tile } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { can, useHospital, useMe, type Me } from '../session.ts'
import { hospital } from '../api.ts'
import { DayChips, ExceptionDialog, LeaveDialog, ProfileDialog, ScheduleDialog } from './dialogs.tsx'
import { branchNamer, dayKey, toneOf, useDoctor, useDoctors, useSlots, type Doctor, type ListReply, type OneReply } from './doctors.ts'

const DOT: Record<Doctor['today']['status'], string> = { working: 'bg-emerald-500', leave: 'bg-amber-500', holiday: 'bg-sky-500', off: 'bg-slate-300' }

/** demo admin renderEmployees({ doctors: true }) + renderEmpRows. */
export default function DoctorsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.doctors')]]
  if (!can(me, 'doctor:read')) return <Page title={t('hshell.doctors')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.doctors')} sub={t('doctors.sub')} crumbs={crumbs}><Loaded me={me} /></Page>
}

function Loaded({ me }: { me: Me }) {
  const { t } = useTranslation()
  const q = useDoctors()
  const [needle, setNeedle] = useState('')
  const [spec, setSpec] = useState('all')
  const [open, setOpen] = useState('')
  const all = useMemo(() => q.data?.doctors ?? [], [q.data])
  const rows = useMemo(() => {
    const n = needle.trim().toLowerCase()
    return all.filter((d) => (spec === 'all' || d.profile?.specialty === spec) && (!n || [d.name, d.code, d.profile?.regNo ?? '', d.profile?.specialty ?? ''].some((v) => v.toLowerCase().includes(n))))
  }, [all, needle, spec])
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const count = (f: (d: Doctor) => boolean) => all.filter(f).length
  const th = 'px-3 py-3 font-semibold'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Stethoscope} tone="teal" label={t('doctors.tiles.all')} value={all.length} />
        <Tile icon={CircleCheck} tone="emerald" label={t('doctors.tiles.today')} value={count((d) => d.today.status === 'working')} />
        <Tile icon={Plane} tone="amber" label={t('doctors.tiles.leave')} value={count((d) => d.today.status === 'leave')} />
        <Tile icon={UserX} tone="slate" label={t('doctors.tiles.noDetails')} value={count((d) => !d.profile || d.sessions.length === 0)} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('doctors.search')} className="adm-select w-full !pl-9" aria-label={t('doctors.searchLabel')} maxLength={100} />
          </div>
          <select className="adm-select" value={spec} onChange={(e) => setSpec(e.target.value)} aria-label={t('doctors.specialty')}>
            <option value="all">{t('doctors.allSpecialties')}</option>
            {q.data.specialties.map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <span className="flex-1" />
          {can(me, 'staff:create') && <Link to="/staff" className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-teal-600 px-3.5 text-sm font-semibold text-white shadow-sm hover:bg-teal-700"><UserPlus className="h-4 w-4" />{t('doctors.add')}</Link>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[860px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                <th className="px-5 py-3 font-semibold">{t('doctors.col.doctor')}</th>
                <th className={th}>{t('doctors.col.spec')}</th>
                <th className={th}>{t('doctors.col.fee')}</th>
                <th className={th}>{t('doctors.col.today')}</th>
                <th className={th}>{t('doctors.col.week')}</th>
                <th className={th}>{t('doctors.col.login')}</th>
                <th className="px-5 py-3"><span className="sr-only">{t('staff.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {rows.map((d) => (
                <tr key={d.id} className="cursor-pointer transition hover:bg-slate-50 dark:hover:bg-slate-800/40" onClick={() => setOpen(d.id)}>
                  <td className="px-5 py-3"><div className="flex items-center gap-3">
                    <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES[toneOf(d)]}`}>{initials(d.name)}</span>
                    <div className="min-w-0"><p className="truncate font-medium text-slate-900 dark:text-white">{d.name}</p><p className="text-xs text-slate-500 dark:text-slate-400">{d.code}</p></div></div></td>
                  <td className="px-3 py-3">{d.profile
                    ? <><p className="text-slate-700 dark:text-slate-200">{d.profile.specialty}</p><p className="font-mono text-[11px] text-slate-500">{d.profile.regNo}</p></>
                    : <Badge tone="amber" icon={Pencil}>{t('doctors.noDetails')}</Badge>}</td>
                  <td className="px-3 py-3 tabular-nums text-slate-700 dark:text-slate-200">{d.profile?.feePaise ? inr(d.profile.feePaise) : '—'}</td>
                  <td className="px-3 py-3"><span className="inline-flex items-center gap-1.5 text-[13px] text-slate-600 dark:text-slate-300"><span className={`h-2 w-2 rounded-full ${DOT[d.today.status]}`} />{d.today.status === 'working' ? d.today.hours.join(', ') : t(`doctors.today.${d.today.status}`)}</span></td>
                  <td className="px-3 py-3"><DayChips days={new Set(d.sessions.map((s) => s.weekday))} /></td>
                  <td className="px-3 py-3">{d.hasLogin ? <Badge tone="emerald" icon={CircleCheck}>{t('doctors.hasLogin')}</Badge> : <Badge tone="slate" icon={KeyRound}>{t('staff.login.none')}</Badge>}</td>
                  <td className="px-5 py-3 text-right"><button type="button" className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-white" aria-label={t('staff.actionsFor', { name: d.name })} onClick={(e) => { e.stopPropagation(); setOpen(d.id) }}><EllipsisVertical className="h-4 w-4" /></button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {rows.length === 0 && (all.length === 0
          ? <Empty icon={Stethoscope} tone="teal" title={t('doctors.none')} text={t('doctors.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('doctors.noMatch')}</div>)}
        <div className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">{t('staff.showing', { n: rows.length, total: all.length })}</div>
      </div>
      {open && <DoctorPanel id={open} me={me} list={q.data} onClose={() => setOpen('')} />}
    </div>
  )
}

type Dialog = { kind: 'profile' } | { kind: 'schedule'; branch: string } | { kind: 'leave' } | { kind: 'exception' } | null

/** No demo screen for a doctor's own page: the demo's employee profile (doctor rows) plus schedules, built from the kit. */
export function DoctorPanel({ id, me, list, onClose }: { id: string; me: Me; list: ListReply; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useDoctor(id)
  const [dialog, setDialog] = useState<Dialog>(null)
  const name = list.doctors.find((d) => d.id === id)?.name ?? ''
  if (dialog && q.data) {
    const d = q.data.doctor
    const close = () => setDialog(null)
    const branchName = branchNamer(me)
    switch (dialog.kind) {
      case 'profile': return <ProfileDialog d={d} specialties={q.data.specialties} onClose={close} />
      case 'schedule': return <ScheduleDialog d={d} branch={dialog.branch} branchName={branchName(dialog.branch)} slotLengths={q.data.slotLengths} onClose={close} />
      case 'leave': return <LeaveDialog d={d} today={q.data.today} onClose={close} />
      case 'exception': return <ExceptionDialog d={d} branches={d.canSchedule.map((b): [string, string] => [b, branchName(b)])} slotLengths={q.data.slotLengths} today={q.data.today} onClose={close} />
    }
  }
  return (
    <Modal title={name || t('hshell.doctors')} sub={q.data?.doctor.profile?.specialty} icon={Stethoscope} size="max-w-3xl" onClose={onClose} foot={false}>
      {!q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : <PanelBody data={q.data} me={me} onDialog={setDialog} />}
    </Modal>
  )
}

function PanelBody({ data, me, onDialog }: { data: OneReply; me: Me; onDialog: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const [busy, setBusy] = useState('')
  const d = data.doctor
  const branchName = branchNamer(me)
  const p = d.profile
  const scheduleBranches = [...new Set([...d.canSchedule, ...d.sessions.map((s) => s.branchId)])]
  const drop = async (path: string, what: string) => {
    if (busy) return
    setBusy(path)
    try {
      await hospital.del(path)
      toast(t('doctors.removed'), what, 'slate', Trash2)
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
      void queries.invalidateQueries({ queryKey: ['doctors'] })
    }
  }
  const h4 = 'mb-2 flex items-center justify-between gap-2 text-sm font-semibold text-slate-900 dark:text-white'
  return (
    <div className="space-y-6">
      <section>
        <h4 className={h4}>{t('doctors.clinical')}{d.canEdit && <Button icon={Pencil} size="h-8 px-3" onClick={() => onDialog({ kind: 'profile' })}>{t(p ? 'doctors.edit' : 'doctors.addDetails')}</Button>}</h4>
        {p ? <Details items={[
          [t('doctors.specialty'), p.specialty], [t('doctors.regNo'), <span key="r" className="font-mono">{p.regNo}</span>], [t('doctors.council'), p.council || '—'],
          [t('doctors.qualification'), p.qualification || '—'], [t('doctors.fee'), inr(p.feePaise)],
          [t('doctors.followupFee'), p.followupDays ? t('doctors.followupWithin', { fee: inr(p.followupPaise), count: p.followupDays }) : '—'],
          [t('doctors.room'), p.room || '—'], [t('doctors.homeBranch'), branchName(d.branchId)],
        ]} /> : <Note tone="amber" icon={Pencil}>{t('doctors.noDetailsText')}</Note>}
      </section>

      <section>
        <h4 className={h4}>{t('doctors.weekly')}</h4>
        {scheduleBranches.length === 0 && <p className="text-sm text-slate-500">{t('doctors.noHours')}</p>}
        <ul className="space-y-2">
          {scheduleBranches.map((b) => {
            const here = d.sessions.filter((s) => s.branchId === b)
            return (
              <li key={b} className="rounded-xl border border-slate-200 p-3 dark:border-slate-700">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-sm font-medium">{branchName(b)}</span>
                  {d.canSchedule.includes(b) && p && <Button icon={CalendarClock} size="h-8 px-3" onClick={() => onDialog({ kind: 'schedule', branch: b })}>{t('doctors.editHours')}</Button>}
                </div>
                {here.length === 0 ? <p className="mt-1 text-xs text-slate-500">{t('doctors.noHoursHere')}</p> : (
                  <p className="mt-1 text-xs text-slate-600 dark:text-slate-300">{here.map((s) => `${t(dayKey(s.weekday))} ${s.starts}–${s.ends}`).join(' · ')} · {t('doctors.minutes', { count: here[0].slotMinutes })}{here[0].maxPatients ? ` · ${t('doctors.maxN', { count: here[0].maxPatients })}` : ''}</p>
                )}
              </li>
            )
          })}
        </ul>
        {!p && d.canSchedule.length > 0 && <p className="mt-2 text-xs text-slate-500">{t('doctors.detailsFirst')}</p>}
      </section>

      <section>
        <h4 className={h4}>{t('doctors.leave')}{d.canLeave && p && <Button icon={Plane} size="h-8 px-3" onClick={() => onDialog({ kind: 'leave' })}>{t('doctors.addLeave')}</Button>}</h4>
        {data.leaves.length === 0 ? <p className="text-sm text-slate-500">{t('doctors.noLeave')}</p> : (
          <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
            {data.leaves.map((l) => (
              <li key={l.id} className="flex items-center gap-2 py-2">
                <Badge tone="amber" icon={Plane}>{l.from === l.to ? fmtDate(l.from) : `${fmtDate(l.from)} – ${fmtDate(l.to)}`}</Badge>
                <span className="flex-1 truncate text-slate-600 dark:text-slate-300">{l.reason}</span>
                {d.canLeave && <IconButton icon={Trash2} label={t('doctors.removeLeave')} disabled={!!busy} onClick={() => void drop(`/doctors/${d.id}/leaves/${l.id}`, fmtDate(l.from))} />}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section>
        <h4 className={h4}>{t('doctors.exceptions')}{d.canSchedule.length > 0 && p && <Button icon={CalendarOff} size="h-8 px-3" onClick={() => onDialog({ kind: 'exception' })}>{t('doctors.addException')}</Button>}</h4>
        {data.exceptions.length === 0 ? <p className="text-sm text-slate-500">{t('doctors.noExceptions')}</p> : (
          <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
            {data.exceptions.map((x) => (
              <li key={x.id} className="flex items-center gap-2 py-2">
                <span className="w-28 text-slate-700 dark:text-slate-200">{fmtDate(x.day)}</span>
                <span className="flex-1 truncate text-slate-600 dark:text-slate-300">{branchName(x.branchId)} · {x.kind === 'off' ? t('doctors.kind.off') : `${x.starts}–${x.ends}`}{x.note ? ` · ${x.note}` : ''}</span>
                {d.canSchedule.includes(x.branchId) && <IconButton icon={Trash2} label={t('doctors.removeException')} disabled={!!busy} onClick={() => void drop(`/doctors/${d.id}/exceptions/${x.id}`, fmtDate(x.day))} />}
              </li>
            ))}
          </ul>
        )}
      </section>

      <SlotPreview d={d} today={data.today} me={me} />
    </div>
  )
}

function SlotPreview({ d, today, me }: { d: Doctor; today: string; me: Me }) {
  const { t } = useTranslation()
  const [date, setDate] = useState(today)
  const branches = [...new Set(d.sessions.map((s) => s.branchId))]
  const [branch, setBranch] = useState('')
  const q = useSlots(d.id, date, branch)
  const branchName = branchNamer(me)
  return (
    <section>
      <h4 className="mb-2 text-sm font-semibold text-slate-900 dark:text-white">{t('doctors.slots')}</h4>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('doctors.day')} type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        {branches.length > 1 && <Select label={t('doctors.branch')} value={branch} onChange={(e) => setBranch(e.target.value)} options={[['', t('doctors.allBranches')], ...branches.map((b): [string, string] => [b, branchName(b)])]} />}
      </div>
      <div className="mt-3">
        {!q.data ? (q.isError ? <p className="text-sm text-rose-600">{q.error instanceof ApiError ? q.error.message : t('common.serverError')}</p> : <Loading />)
          : q.data.onLeave ? <Note tone="amber" icon={Plane}>{t('doctors.onLeaveThatDay')}</Note>
          : q.data.slots.length === 0 ? <p className="text-sm text-slate-500">{t('doctors.noSlots')}</p>
          : <div className="flex flex-wrap gap-1.5">{q.data.slots.map((s) => <span key={s.branchId + s.start} className="rounded-lg bg-teal-50 px-2 py-1 text-xs font-medium tabular-nums text-teal-700 dark:bg-teal-500/10 dark:text-teal-300" title={branchName(s.branchId)}>{s.start}</span>)}</div>}
      </div>
      <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">{t('doctors.slotsHint')}</p>
    </section>
  )
}

