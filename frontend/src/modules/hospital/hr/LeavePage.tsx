import { BookOpen, CalendarCheck, CalendarOff, Check, CircleCheck, Inbox, Plus, Scale, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { today } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { BalanceDialog, ClashText, LeaveDialog, NoteDialog, PolicyDialog } from './dialogs.tsx'
import { STATUS_TONE, showDay, useAct, useLeaves, type Leave, type Status } from './hr.ts'

type Show = Exclude<Status, 'cancelled'> | 'all'
type Dialog = { kind: 'apply' | 'policy' | 'balances' } | { kind: 'reject' | 'clash' | 'cancel'; leave: Leave }

/** demo renderLeave */
export default function LeavePage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.leave')]]
  if (!can(me, 'leave:approve')) return <Page title={t('hshell.leave')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.leave')} sub={t('hr.leaveSub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const q = useLeaves()
  const { busy, act } = useAct()
  const [show, setShow] = useState<Show>('pending')
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const close = () => setDialog(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const all = q.data.requests
  const of = (s: Status) => all.filter((l) => l.status === s)
  const list = show === 'all' ? all : of(show)
  const day = today()
  const approve = (l: Leave) => act(async () => {
    const { schedule } = await hospital.post<{ schedule: '' | 'blocked' | 'unchanged' }>(`/leave/${l.id}/decide`, { approve: true, note: '' })
    toast(t('hr.leaveApproved'), schedule ? t(`hr.schedule.${schedule}`) : l.name, 'emerald', CalendarCheck)
  }, t('hr.notSaved'))
  return (
    <div className="fade-in space-y-5">
      <div className="grid gap-3 sm:grid-cols-3">
        <Tile icon={Inbox} tone="amber" label={t('hr.tiles.waiting')} value={of('pending').length} />
        <Tile icon={CalendarOff} tone="violet" label={t('hr.tiles.away')} value={of('approved').filter((l) => l.from <= day && day <= l.to).length} />
        <Tile icon={CircleCheck} tone="emerald" label={t('hr.tiles.approved')} value={of('approved').filter((l) => l.from.slice(0, 7) === day.slice(0, 7)).length} />
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('hr.show')} value={show} onChange={setShow} options={[['pending', t('hr.status.pending'), of('pending').length], ['approved', t('hr.status.approved'), of('approved').length], ['rejected', t('hr.status.rejected'), of('rejected').length], ['all', t('hr.all')]]} />
          <span className="flex-1" />
          <Button icon={BookOpen} onClick={() => setDialog({ kind: 'policy' })}>{t('hr.policy')}</Button>
          {can(me, 'attendance:read') && <>
            <Button icon={Scale} onClick={() => setDialog({ kind: 'balances' })}>{t('hr.balances')}</Button>
            <Button icon={Plus} onClick={() => setDialog({ kind: 'apply' })}>{t('hr.applyFor')}</Button>
          </>}
        </div>
        {list.length === 0 ? <Empty icon={Inbox} title={t('hr.noLeave')} text={t(show === 'pending' ? 'hr.noLeavePending' : 'hr.noLeaveHere')} /> : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {list.map((l) => {
              const clash = l.shifts.length + l.away.length > 0
              return (
                <li key={l.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
                  <div className="min-w-[160px]"><p className="text-sm font-medium">{l.name}</p><p className="text-xs text-slate-500">{t('hr.typeLeave', { type: l.type })} · {t(`staff.jobs.${l.jobType}`)}</p></div>
                  <div className="min-w-[180px] flex-1 text-sm">
                    <p className="font-medium">{showDay(l.from)}{l.to !== l.from && ` – ${showDay(l.to)}`} <span className="font-normal text-slate-500">· {t('hr.days', { count: l.days })}</span></p>
                    <p className="text-xs text-slate-500">{l.reason}</p>
                    {l.status === 'pending' && clash && <ClashText leave={l} />}
                    {l.note && <p className="text-xs text-slate-500">{l.by}: {l.note}</p>}
                  </div>
                  {l.status === 'pending' ? <div className="flex gap-2">
                    <Button size="h-8 px-3" icon={X} disabled={busy} onClick={() => setDialog({ kind: 'reject', leave: l })} aria-label={t('hr.rejectOf', { name: l.name })}>{t('hr.reject')}</Button>
                    <Button kind="primary" size="h-8 px-3" icon={Check} disabled={busy} onClick={() => (clash ? setDialog({ kind: 'clash', leave: l }) : void approve(l))} aria-label={t('hr.approveOf', { name: l.name })}>{t('hr.approve')}</Button>
                  </div> : <div className="flex items-center gap-2"><Badge tone={STATUS_TONE[l.status]}>{t(`hr.status.${l.status}`)}</Badge>
                    {l.status === 'approved' && <Button size="h-8 px-3" onClick={() => setDialog({ kind: 'cancel', leave: l })} aria-label={t('hr.cancelOf', { name: l.name })}>{t('common.cancel')}</Button>}</div>}
                </li>
              )
            })}
          </ul>
        )}
      </div>
      {dialog?.kind === 'apply' && <LeaveDialog behalf onClose={close} />}
      {dialog?.kind === 'policy' && <PolicyDialog onClose={close} />}
      {dialog?.kind === 'balances' && <BalanceDialog onClose={close} />}
      {dialog?.kind === 'clash' && <NoteDialog title={t('hr.clashTitle')} text={<><ClashText leave={dialog.leave} /><p className="mt-2">{t('hr.clashText')}</p></>} label={t('hr.noteFor')} ok={t('hr.approve')} done={t('hr.leaveApproved')}
        path={`/leave/${dialog.leave.id}/decide`} body={(note) => ({ approve: true, note })} onClose={close} />}
      {dialog?.kind === 'reject' && <NoteDialog title={t('hr.rejectTitle', { name: dialog.leave.name })} label={t('hr.noteFor')} ok={t('hr.reject')} done={t('hr.leaveRejected')} danger
        path={`/leave/${dialog.leave.id}/decide`} body={(note) => ({ approve: false, note })} onClose={close} />}
      {dialog?.kind === 'cancel' && <NoteDialog title={t('hr.cancelTitle', { name: dialog.leave.name })} text={t('hr.cancelText')} label={t('hr.reason')} ok={t('hr.cancelOk')} done={t('hr.leaveCancelled')} danger required
        path={`/leave/${dialog.leave.id}/cancel`} body={(reason) => ({ reason })} onClose={close} />}
    </div>
  )
}
