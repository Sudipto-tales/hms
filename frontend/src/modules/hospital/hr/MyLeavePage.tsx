import { CalendarDays, Plane, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { today } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Bar, CardHead } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD, TONES, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { useHospital } from '../session.ts'
import { LeaveDialog } from './dialogs.tsx'
import { STATUS_TONE, showDay, useAct, useMyLeave, type Leave } from './hr.ts'

const TINT: Tone[] = ['amber', 'rose', 'teal', 'violet', 'sky', 'emerald']

/** demo renderMyLeave */
export default function MyLeavePage() {
  const { t } = useTranslation()
  const { name } = useHospital()
  return <Page title={t('hshell.myLeave')} sub={t('hr.myLeaveSub')} crumbs={[[name, '/'], [t('hshell.myLeave')]]}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const { busy, act } = useAct()
  const [apply, setApply] = useState(false)
  const q = useMyLeave()
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const cancel = (l: Leave) => act(async () => { await hospital.post(`/me/leave/${l.id}/cancel`); toast(t('hr.requestCancelled'), '', 'slate') }, t('hr.notSaved'))
  return (
    <div className="fade-in space-y-5">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {q.data.balances.filter((b) => b.limited).map((b, i) => {
          const tone = TINT[i % TINT.length]!
          return (
            <div key={b.typeId} className={`${CARD} p-5`}>
              <div className="flex items-center justify-between"><p className="font-semibold">{t('hr.typeLeave', { type: b.name })}</p><span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES[tone]}`}><CalendarDays className="h-4 w-4" /></span></div>
              <p className="mt-3 text-3xl font-bold tabular-nums">{b.left}<span className="text-base font-medium text-slate-400"> / {b.total}</span></p>
              <p className="mb-2 text-xs text-slate-500">{t('hr.leftThisYear', { year: q.data.year })}{b.waiting > 0 && ` · ${t('hr.waitingDays', { n: b.waiting })}`}</p>
              <Bar pct={b.total > 0 ? (b.left / b.total) * 100 : 0} tone={tone} label={t('hr.typeLeave', { type: b.name })} />
            </div>
          )
        })}
      </div>
      <div className={CARD}>
        <CardHead title={t('hr.myRequests')} right={<Button kind="primary" icon={Plus} onClick={() => setApply(true)}>{t('hr.apply')}</Button>} />
        {q.data.requests.length === 0 ? <Empty icon={Plane} title={t('hr.noMine')} text={t('hr.noMineText')} /> : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {q.data.requests.map((l) => (
              <li key={l.id} className="flex flex-wrap items-center gap-4 px-5 py-3.5">
                <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.violet}`}><Plane className="h-5 w-5" /></span>
                <div className="min-w-[180px] flex-1 text-sm"><p className="font-medium">{l.type} · {showDay(l.from)}{l.to !== l.from && ` – ${showDay(l.to)}`} ({t('hr.days', { count: l.days })})</p>
                  <p className="text-xs text-slate-500">{l.reason}{l.note && ` · ${l.by}: ${l.note}`}</p></div>
                <Badge tone={STATUS_TONE[l.status]}>{t(`hr.status.${l.status}`)}</Badge>
                {(l.status === 'pending' || (l.status === 'approved' && l.from > today())) && <Button size="h-8 px-3" disabled={busy} onClick={() => void cancel(l)} aria-label={t('hr.cancelLeave', { day: showDay(l.from) })}>{t('common.cancel')}</Button>}
              </li>
            ))}
          </ul>
        )}
      </div>
      {apply && <LeaveDialog onClose={() => setApply(false)} />}
    </div>
  )
}
