import { useQueryClient } from '@tanstack/react-query'
import { Calendar, CalendarPlus, CalendarX, CircleX, FileText } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { Button } from '../../ui/Button.tsx'
import { Badge, Card, CardHead, Note } from '../../ui/display.tsx'
import { Modal } from '../../ui/Modal.tsx'
import { Empty } from '../../ui/states.tsx'
import { toast } from '../../ui/toast.ts'
import { useSubmit } from '../../ui/useSubmit.ts'
import { BookDialog } from './BookDialog.tsx'
import { Loaded, PortalPage } from './parts.tsx'
import { dayOf, monthOf, portal, shortDay, splitVisits, timeOf, useHas, useMe, usePerson, useVisits, type Visit } from './portal.ts'

const TONE = { booked: 'sky', checked_in: 'teal', with_doctor: 'violet', completed: 'emerald', no_show: 'amber', cancelled: 'slate' } as const

/** demo pages-people renderMyAppts. */
export default function VisitsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const q = useVisits()
  const go = useNavigate()
  const rxOn = useHas('prescriptions')
  const [dialog, setDialog] = useState<{ kind: 'book' } | { kind: 'move' | 'cancel'; visit: Visit } | null>(null)
  const close = () => setDialog(null)
  const row = (v: Visit, upcoming: boolean) => (
    <li key={v.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
      <div className="w-14 rounded-xl bg-slate-50 py-1.5 text-center dark:bg-slate-800"><p className="text-[11px] font-semibold uppercase text-slate-400">{monthOf(v.startsAt)}</p><p className="text-lg font-bold">{dayOf(v.startsAt)}</p></div>
      <div className="min-w-[160px] flex-1"><p className="font-semibold">{v.doctor}</p><p className="text-xs text-slate-500">{[timeOf(v.startsAt), v.branch, v.specialty, v.token != null && t('portal.token', { n: v.token })].filter(Boolean).join(' · ')}</p></div>
      {(!upcoming || v.status !== 'booked') && <Badge tone={TONE[v.status]}>{t(`portal.visitStatus.${v.status}`)}</Badge>}
      {upcoming && v.canChange && !me.readOnly && <>
        <Button size="h-8 px-3" aria-label={t('portal.rescheduleOf', { doctor: v.doctor })} onClick={() => setDialog({ kind: 'move', visit: v })}>{t('portal.reschedule')}</Button>
        <Button size="h-8 px-3" aria-label={t('portal.cancelOf', { doctor: v.doctor })} onClick={() => setDialog({ kind: 'cancel', visit: v })}>{t('portal.cancel')}</Button>
      </>}
      {v.status === 'completed' && rxOn && <Button size="h-8 px-3" icon={FileText} onClick={() => void go('/prescriptions')}>{t('portal.prescription')}</Button>}
    </li>
  )
  return (
    <PortalPage title={t('portal.nav.visits')} sub={t('portal.visitsSub')}>
      <Loaded q={q}>{(d) => {
        const { upcoming, past } = splitVisits(d.appointments)
        return (
          <div className="space-y-5">
            {!me.readOnly && <div className="flex justify-end"><Button kind="primary" icon={CalendarPlus} onClick={() => setDialog({ kind: 'book' })}>{t('portal.hero.book')}</Button></div>}
            <Card><CardHead title={t('portal.upcoming')} />
              {upcoming.length ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{upcoming.map((v) => row(v, true))}</ul> : <Empty icon={Calendar} title={t('portal.noUpcoming')} text={t('portal.noUpcomingText')} />}
            </Card>
            <Card><CardHead title={t('portal.past')} />
              {past.length ? <ul className="divide-y divide-slate-100 dark:divide-slate-800">{past.map((v) => row(v, false))}</ul> : <p className="px-5 py-8 text-center text-sm text-slate-500">{t('portal.noPast')}</p>}
            </Card>
          </div>
        )
      }}</Loaded>
      {dialog?.kind === 'book' && <BookDialog onClose={close} />}
      {dialog?.kind === 'move' && <BookDialog visit={dialog.visit} onClose={close} />}
      {dialog?.kind === 'cancel' && <CancelDialog visit={dialog.visit} onClose={close} />}
    </PortalPage>
  )
}

function CancelDialog({ visit, onClose }: { visit: Visit; onClose: () => void }) {
  const { t } = useTranslation()
  const { person } = usePerson()
  const qc = useQueryClient()
  const submit = useSubmit()
  const send = () => void submit.run(async () => {
    await portal.post(`/p/${person.id}/appointments/${visit.id}/cancel`)
    void qc.invalidateQueries({ queryKey: ['p', person.id, 'appointments'] })
    toast(t('portal.cancelled'), '', 'rose', CalendarX)
    onClose()
  })
  return (
    <Modal title={t('portal.cancelTitle')} sub={`${visit.doctor} · ${shortDay(visit.startsAt)}, ${timeOf(visit.startsAt)}`} icon={CalendarX} tone="rose" danger ok={t('portal.cancelOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('portal.cancelText')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
