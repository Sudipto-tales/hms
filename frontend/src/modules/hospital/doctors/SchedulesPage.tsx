import { CalendarClock, Info, Pencil, Plane } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { branchId } from '../branch.ts'
import { can, useHospital, useMe, type Me } from '../session.ts'
import { ScheduleDialog } from './dialogs.tsx'
import { WEEKDAYS, branchNamer, dayKey, toneOf, useDoctors, weeklyHours, type Doctor } from './doctors.ts'

/** demo pages-care renderSchedules + sch-edit: the week at the current branch. */
export default function SchedulesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.doctors'), '/doctors'], [t('hshell.schedules')]]
  if (!can(me, 'doctor:read')) return <Page title={t('hshell.schedules')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.schedules')} sub={t('doctors.schedulesSub')} crumbs={crumbs}><Loaded me={me} /></Page>
}

function Loaded({ me }: { me: Me }) {
  const { t } = useTranslation()
  const q = useDoctors()
  const [editing, setEditing] = useState<Doctor | null>(null)
  const branch = branchId() || me.branches?.find((b) => b.main)?.id || me.branches?.[0]?.id || ''
  const branchName = branchNamer(me)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const docs = q.data.doctors
  return (
    <div className="fade-in space-y-5">
      <Note tone="sky" icon={Info}>{t('doctors.schedulesNote')}</Note>
      <div className={CARD}>
        <CardHead title={t('doctors.weeklyAvailability')} sub={t('doctors.nDoctorsAt', { count: docs.length, branch: branchName(branch) })} />
        {docs.length === 0 ? <Empty icon={CalendarClock} tone="teal" title={t('doctors.none')} text={t('doctors.noneText')} /> : (
          <div className="overflow-x-auto thin-scroll">
            <table className="w-full min-w-[900px] text-sm">
              <thead className="text-[11px] uppercase tracking-wider text-slate-500">
                <tr className="border-b border-slate-100 dark:border-slate-800">
                  <th className="px-5 py-3 text-left font-semibold">{t('doctors.col.doctor')}</th>
                  {WEEKDAYS.map((d) => <th key={d} className="px-2 py-3 font-semibold">{t(dayKey(d))}</th>)}
                  <th className="px-3 py-3 text-left font-semibold">{t('doctors.slotMax')}</th>
                  <th className="px-5"><span className="sr-only">{t('staff.col.actions')}</span></th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {docs.map((doc) => {
                  const here = doc.sessions.filter((s) => s.branchId === branch)
                  const tone = toneOf(doc)
                  return (
                    <tr key={doc.id}>
                      <td className="py-3 pl-5 pr-3 align-middle"><div className="flex items-center gap-3">
                        <span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES[tone]}`}>{initials(doc.name)}</span>
                        <div className="min-w-0"><p className="truncate font-medium text-slate-900 dark:text-white">{doc.name}</p><p className="truncate text-xs text-slate-500 dark:text-slate-400">{doc.profile?.specialty ?? t('doctors.noDetails')}{doc.profile?.room ? ` · ${doc.profile.room}` : ''}</p></div></div></td>
                      {WEEKDAYS.map((k) => {
                        const day = here.filter((s) => s.weekday === k)
                        return (
                          <td key={k} className="px-1.5 py-2 text-center">{day.length ? day.map((x) => (
                            <span key={x.starts} className={`mb-1 block rounded-lg ${TONES[tone]} px-1 py-1.5 text-[11px] font-semibold last:mb-0`}>{x.starts}–{x.ends}<span className="block font-normal opacity-70">{t('doctors.hoursN', { count: Math.round(weeklyHours([x]) * 10) / 10 })}</span></span>
                          )) : <span className="block rounded-lg border border-dashed border-slate-200 py-2.5 text-[11px] text-slate-400 dark:border-slate-700">{t('doctors.off')}</span>}</td>
                        )
                      })}
                      <td className="px-3 py-3 align-middle">{here.length ? `${t('doctors.minutes', { count: here[0].slotMinutes })} · ${here[0].maxPatients ?? t('doctors.noMax')}` : '—'}
                        {doc.today.status === 'leave' && <span className="mt-1 block"><Badge tone="amber" icon={Plane}>{t('doctors.today.leave')} · {fmtDate(q.data.today)}</Badge></span>}</td>
                      <td className="px-5 text-right">{doc.canSchedule.includes(branch) && doc.profile && <Button kind="ghost" icon={Pencil} size="h-8 px-3" onClick={() => setEditing(doc)}>{t('doctors.edit')}</Button>}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {editing && <ScheduleDialog d={editing} branch={branch} branchName={branchName(branch)} slotLengths={q.data.slotLengths} onClose={() => setEditing(null)} />}
    </div>
  )
}
