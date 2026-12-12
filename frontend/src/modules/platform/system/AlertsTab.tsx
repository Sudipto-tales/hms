import { useQueryClient } from '@tanstack/react-query'
import { BellRing, Check, CircleCheck, Eye, PartyPopper, Siren, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { platform } from '../api.ts'
import { useAlerts, type Alert, type Show } from './alerts.ts'

export function AlertsTab() {
  const { t } = useTranslation()
  const [show, setShow] = useState<Show>('open')
  const open = useAlerts('open')
  const { data, isError, refetch } = useAlerts(show)
  return (
    <div className="space-y-3">
      <div><Segmented label={t('sys.alerts.filter')} value={show} onChange={setShow} options={[['open', t('sys.alerts.open'), open.data?.length], ['resolved', t('sys.alerts.resolved')], ['all', t('sys.alerts.all')]]} /></div>
      {!data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
        : data.length ? data.map((a) => <AlertCard key={a.id} a={a} />)
          : <div className={`${CARD} p-10 text-center text-sm text-slate-500`}><PartyPopper className="mx-auto mb-2 h-6 w-6 text-emerald-500" />{t('sys.alerts.none')}</div>}
    </div>
  )
}

function AlertCard({ a }: { a: Alert }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const running = useRef(false)
  const [busy, setBusy] = useState(false)
  const critical = a.severity === 'critical'
  const resolved = a.status === 'resolved'

  async function act(what: 'ack' | 'resolve') {
    if (running.current) return
    running.current = true
    setBusy(true)
    try {
      await platform.post(`/alerts/${a.id}/${what}`)
      toast(what === 'ack' ? t('sys.alerts.acked') : t('sys.alerts.done'), a.name)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.failed'), '', 'rose', TriangleAlert)
    } finally {
      running.current = false
      setBusy(false)
      void queries.invalidateQueries({ queryKey: ['alerts'] })
      void queries.invalidateQueries({ queryKey: ['dashboard'] })
    }
  }

  return (
    <article className={`${CARD} p-4 ${resolved ? 'opacity-70' : ''}`} aria-label={a.name}>
      <div className="flex flex-wrap items-start gap-3">
        <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${TONES[resolved ? 'emerald' : critical ? 'rose' : 'amber']}`}>{resolved ? <CircleCheck className="h-5 w-5" /> : <Siren className="h-5 w-5" />}</span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={critical ? 'rose' : 'amber'}>{critical ? t('sys.alerts.critical') : t('sys.alerts.warning')}</Badge>
            {a.status === 'ack' ? <Badge tone="violet" icon={Eye}>{t('sys.alerts.ackedBy', { name: a.ackedBy })}</Badge>
              : resolved ? <Badge tone="emerald">{a.resolvedBy ? t('sys.alerts.resolvedBy', { name: a.resolvedBy }) : t('sys.alerts.resolvedItself')}</Badge>
                : <Badge tone="rose" icon={BellRing}>{t('sys.alerts.openBadge')}</Badge>}
          </div>
          <p className="mt-1 font-semibold text-slate-900 dark:text-white">{a.message}</p>
          <p className="text-xs text-slate-500">{t('sys.alerts.since', { name: a.name, at: fmtDateTime(a.openedAt) })}{a.resolvedAt && ` · ${t('sys.alerts.closed', { at: fmtDateTime(a.resolvedAt) })}`}</p>
        </div>
        {!resolved && (
          <div className="flex flex-wrap gap-2">
            {a.status === 'open' && <Button icon={Eye} size="h-8 px-3" disabled={busy} onClick={() => void act('ack')}>{t('sys.alerts.ack')}</Button>}
            <Button kind="primary" icon={Check} size="h-8 px-3" disabled={busy} onClick={() => void act('resolve')}>{t('sys.alerts.resolve')}</Button>
          </div>
        )}
      </div>
    </article>
  )
}
