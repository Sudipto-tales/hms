import { useQueryClient } from '@tanstack/react-query'
import { Check, CircleCheck, ClipboardList, Info, ListOrdered, LogIn, Megaphone, Monitor, UserX } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { AST, COLUMNS, pad, streamPath, timeOf, useDay, useLive, doctorOptions, type Appt, type Day } from './appointments.ts'
import { DetailDialog } from './dialogs.tsx'

/** demo pages-care renderQueue. */
export default function QueuePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.appointments'), '/appointments'], [t('hshell.queue')]]
  if (!can(me, 'appointment:read')) return <Page title={t('hshell.queue')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.queue')} sub={t('appts.queueSub')} crumbs={crumbs}><Queue /></Page>
}

type Act = 'checkin' | 'noshow' | 'call' | 'done' | 'next'

function Queue() {
  const { t } = useTranslation()
  const me = useMe()
  const qc = useQueryClient()
  const q = useDay(null, 1)
  useLive(streamPath(), ['appointments'])
  const [pick, setPick] = useState<string | null>(null)
  const [flash, setFlash] = useState<string | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const busy = useRef(false)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const data = q.data
  if (data.doctors.length === 0) return <div className={CARD}><Empty icon={ListOrdered} title={t('appts.noDoctors')} text={t('appts.noDoctorsText')} /></div>
  const mine = data.doctors.find((d) => d.id === me.user.id)?.id
  const emr = can(me, 'encounter:write') && 'emr' in me.modules ? me.user.id : null
  const docSel = pick ?? mine ?? 'all'
  const list = data.appointments.filter((a) => docSel === 'all' || a.doctorId === docSel).sort((a, b) => a.startsAt.localeCompare(b.startsAt))
  const nowServing = list.find((a) => a.status === 'with_doctor')

  async function act(what: Act, a?: Appt) {
    if (busy.current) return
    let target = a
    if (what === 'next') {
      target = list.filter((x) => x.status === 'checked_in').sort((x, y) => (x.token ?? 0) - (y.token ?? 0))[0]
      if (!target) return toast(t('appts.queueEmpty'), t('appts.queueEmptyText'), 'slate', ListOrdered)
    }
    const x = target!
    busy.current = true
    try {
      const path = { checkin: 'check-in', noshow: 'no-show', call: 'call', done: 'complete' } as const
      const r = what === 'next'
        ? await hospital.post<{ id: string; token: number }>('/appointments/call-next', { doctorId: x.doctorId, branchId: data.branch.id })
        : await hospital.post<{ id: string; token: number | null }>(`/appointments/${x.id}/${path[what]}`, undefined)
      await qc.invalidateQueries({ queryKey: ['appointments'] })
      const called = what === 'next' ? list.find((y) => y.id === r.id) ?? x : x
      if (what === 'checkin') toast(t('appts.checkedIn'), t('appts.checkedInText', { name: x.patient.name, token: pad(r.token) }), 'sky', LogIn)
      if (what === 'noshow') toast(t('appts.markedNoShow'), x.patient.name, 'slate', UserX)
      if (what === 'call' || what === 'next') toast(t('appts.called', { token: pad(r.token) }), t('appts.calledText', { name: called.patient.name, doctor: called.doctor }), 'violet', Megaphone)
      if (what === 'done') toast(t('appts.completed'), x.patient.name, 'emerald', CircleCheck)
      setFlash(r.id)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'queue_empty') toast(t('appts.queueEmpty'), t('appts.queueEmptyText'), 'slate', ListOrdered)
      else toast(e instanceof Error ? e.message : String(e), '', 'rose')
      await qc.invalidateQueries({ queryKey: ['appointments'] })
    } finally {
      busy.current = false
    }
  }

  async function tv() {
    try {
      const r = await hospital.get<{ token: string }>(`/appointments/display-link?branch=${data.branch.id}`)
      window.open(`/display/${r.token}`, '_blank', 'noopener')
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), '', 'rose')
    }
  }

  return (
    <div className="fade-in space-y-5">
      <div className={`flex flex-wrap items-center gap-3 ${CARD} p-4`}>
        <span className="grid h-12 w-12 place-items-center rounded-2xl bg-violet-600 text-lg font-bold text-white">{nowServing ? pad(nowServing.token) : '—'}</span>
        <div className="min-w-0 flex-1">
          <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">{t('appts.nowServing')}</p>
          <p className="font-semibold">{nowServing ? `${nowServing.patient.name} → ${nowServing.doctor}` : t('appts.nobody')}</p>
        </div>
        <select className="adm-select" value={docSel} onChange={(e) => setPick(e.target.value)} aria-label={t('appts.doctor')}>
          {doctorOptions(t, data.doctors).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
        </select>
        {data.can.run && <Button icon={Monitor} onClick={() => void tv()}>{t('appts.tv')}</Button>}
        {data.can.run && <Button kind="primary" icon={Megaphone} onClick={() => void act('next')}>{t('appts.callNext')}</Button>}
      </div>
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        {COLUMNS.map((c) => {
          const items = list.filter((a) => c.has.includes(a.status))
          const Icon = c.icon
          return (
            <section key={c.key} className="rounded-2xl bg-slate-100/70 p-3 dark:bg-slate-800/40" aria-label={t(`appts.col.${c.key}`)}>
              <h3 className="mb-3 flex items-center gap-2 px-1 text-sm font-semibold">
                <span className={`grid h-7 w-7 place-items-center rounded-lg ${TONES[c.tone]}`}><Icon className="h-3.5 w-3.5" /></span>{t(`appts.col.${c.key}`)}
                <span className="ml-auto rounded-full bg-white px-2 text-xs dark:bg-slate-900">{items.length}</span>
              </h3>
              <ul className="space-y-2.5">
                {items.map((a) => <Card key={a.id} a={a} day={data} emr={emr} flash={flash === a.id} onAct={act} onOpen={setOpen} />)}
                {items.length === 0 && <li className="rounded-xl border border-dashed border-slate-300 p-4 text-center text-xs text-slate-400 dark:border-slate-700">{t('appts.empty')}</li>}
              </ul>
            </section>
          )
        })}
      </div>
      {open && <DetailDialog id={open} day={data} onClose={() => setOpen(null)} />}
    </div>
  )
}

function Card({ a, day, emr, flash, onAct, onOpen }: { a: Appt; day: Day; emr: string | null; flash: boolean; onAct: (w: Act, a: Appt) => void; onOpen: (id: string) => void }) {
  const { t } = useTranslation()
  const badge = <Badge tone={AST[a.status]}>{t(`appts.status.${a.status}`)}</Badge>
  const acts = a.status === 'booked'
    ? (day.can.book && a.day === day.today ? <><Button kind="soft" icon={LogIn} size="h-8 px-2.5" onClick={() => onAct('checkin', a)}>{t('appts.checkIn')}</Button><IconButton icon={UserX} label={t('appts.noShow')} onClick={() => onAct('noshow', a)} /></> : badge)
    : a.status === 'checked_in' ? (day.can.run ? <Button kind="primary" icon={Megaphone} size="h-8 px-2.5" onClick={() => onAct('call', a)}>{t('appts.callIn')}</Button> : badge)
      : a.status === 'with_doctor' ? <>{emr === a.doctorId && <Link to={`/consult?appt=${a.id}`} className="inline-flex h-8 items-center gap-1.5 rounded-xl px-2.5 text-sm font-semibold text-teal-700 hover:bg-teal-50 dark:text-teal-300 dark:hover:bg-teal-500/10"><ClipboardList className="h-4 w-4" />{t('appts.openEmr')}</Link>}{day.can.run ? <Button kind="primary" icon={Check} size="h-8 px-2.5" onClick={() => onAct('done', a)}>{t('appts.complete')}</Button> : badge}</>
        : badge
  return (
    <li className={`rounded-xl border border-slate-200 bg-white p-3 shadow-sm dark:border-slate-700 dark:bg-slate-900 ${flash ? 'row-flash' : ''}`}>
      <div className="flex items-start gap-3">
        <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-slate-900 text-sm font-bold text-white dark:bg-slate-700">{pad(a.token)}</span>
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-semibold">{a.patient.name}</p>
          <p className="truncate text-xs text-slate-500">{timeOf(a.startsAt)} · {t(`appts.visit.${a.visit}`)} · <span className="font-mono">{a.patient.mrn}</span></p>
          <p className="truncate text-xs text-slate-400">{a.doctor}</p>
        </div>
        <IconButton icon={Info} label={t('appts.details')} onClick={() => onOpen(a.id)} />
      </div>
      <div className="mt-2.5 flex items-center justify-end gap-1.5">{acts}</div>
    </li>
  )
}
