import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleX, LifeBuoy, ShieldCheck, ShieldOff, VenetianMask } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note, Table } from '../../../ui/display.tsx'
import { Segmented, Switch } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useMe } from '../session.ts'

export type Visit = { by: string; reason: string; write: boolean; started: string; ended: string | null; expires: string }
export type Consent = { allowed: boolean; until: string | null; sessions: Visit[] }
const HOURS = ['24', '168', '0'] as const
type Hours = (typeof HOURS)[number]

/** No demo screen: built from the kit. Doc 06 §1 "Allow platform support to access my account". */
export default function SupportAccessPage() {
  const { t } = useTranslation()
  const { data, isError, refetch } = useQuery({ queryKey: ['support-access'], queryFn: () => hospital.get<Consent>('/account/support-access') })
  return (
    <Page title={t('support.title')} sub={t('support.sub')} crumbs={[[t('hshell.overview'), '/'], [t('support.title')]]}>
      {data ? <Loaded data={data} /> : <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>}
    </Page>
  )
}

function Loaded({ data }: { data: Consent }) {
  const { t } = useTranslation()
  const me = useMe()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [on, setOn] = useState(data.allowed)
  const [hours, setHours] = useState<Hours>('24')
  const changed = on !== data.allowed || on
  const save = () => void submit.run(async () => {
    const next = await hospital.put<Consent>('/account/support-access', on ? { allow: true, hours: Number(hours) } : { allow: false })
    queries.setQueryData(['support-access'], next)
    toast(t(on ? 'support.allowedToast' : 'support.offToast'), '', on ? 'teal' : 'slate', on ? ShieldCheck : ShieldOff)
  })
  const now = data.allowed ? (data.until ? t('support.allowedUntil', { date: fmtDateTime(data.until) }) : t('support.allowedForever')) : t('support.notAllowed')

  return (
    <div className="space-y-5">
      <section className={CARD}>
        <CardHead title={t('support.allow')} sub={now} right={<Badge tone={data.allowed ? 'emerald' : 'slate'} icon={data.allowed ? ShieldCheck : ShieldOff}>{t(data.allowed ? 'support.on' : 'support.off')}</Badge>} />
        <div className="space-y-4 p-5">
          <div className="flex items-center justify-between gap-4">
            <span className="text-sm text-slate-700 dark:text-slate-300">{t('support.allowLabel')}</span>
            <Switch on={on} onChange={setOn} label={t('support.allowLabel')} disabled={!!me.persona} />
          </div>
          {on && <Segmented label={t('support.for')} value={hours} onChange={setHours} options={HOURS.map((h) => [h, t(`support.hours.h${h}`)])} />}
          <Note tone="sky" icon={LifeBuoy}>{t('support.how')}</Note>
          {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
          {!me.persona && <div className="flex justify-end"><Button kind="primary" disabled={submit.busy || !changed} onClick={save}>{t('common.save')}</Button></div>}
        </div>
      </section>
      <section className={CARD}>
        <CardHead title={t('support.visits')} sub={t('support.visitsSub')} />
        <Table<Visit> rowKey={(v) => v.started} rows={data.sessions} minWidth="640px" empty={t('support.noVisits')} columns={[
          { head: t('support.col.by'), cell: (v) => <span className="inline-flex items-center gap-2 font-medium"><VenetianMask className="h-4 w-4 text-violet-500" />{v.by}</span> },
          { head: t('support.col.reason'), cell: (v) => v.reason },
          { head: t('support.col.mode'), cell: (v) => <Badge tone={v.write ? 'amber' : 'sky'}>{t(v.write ? 'support.write' : 'support.readOnly')}</Badge> },
          { head: t('support.col.when'), cell: (v) => fmtDateTime(v.started) },
          { head: t('support.col.ended'), cell: (v) => v.ended ? fmtDateTime(v.ended) : new Date(v.expires) > new Date() ? <Badge tone="violet">{t('support.live')}</Badge> : fmtDateTime(v.expires) },
        ]} />
      </section>
    </div>
  )
}
