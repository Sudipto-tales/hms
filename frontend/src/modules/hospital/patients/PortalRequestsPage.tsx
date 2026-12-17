import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, CircleX, Inbox, ShieldCheck, TriangleAlert, Users, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Card, Note } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import type { Relation } from '../../portal/portal.ts'
import { hospital } from '../api.ts'
import { can, useMe } from '../session.ts'

type List = 'pending' | 'approved' | 'rejected' | 'removed'
type Someone = { name: string; mrn: string; age: number | null; sex: string; phone: string }
export type Request = {
  id: string; mrn: string; relation: Relation; status: List; reason: string; phone: string; askers: Someone[]; patient: Someone | null; at: string; decidedBy: string; decidedAt: string | null
}
type Asked = { kind: 'approve' | 'reject' | 'remove'; r: Request }

/** No demo screen: the desk checks who may see a family member's records on the patient portal. */
export default function PortalRequestsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const allowed = can(me, 'portal:approve')
  const [list, setList] = useState<List>('pending')
  const [dialog, setDialog] = useState<Asked | null>(null)
  const q = useQuery({ queryKey: ['portal-requests', list], queryFn: () => hospital.get<{ requests: Request[] }>(`/portal/requests?status=${list}`), enabled: allowed })
  const line = (p: Someone) => `${p.name} · ${p.mrn}${p.age != null ? ` · ${p.age}${p.sex}` : ''}`
  return (
    <Page title={t('hshell.portal')} sub={t('portal.req.sub')} crumbs={[[t('hshell.dashboard'), '/'], [t('hshell.portal')]]}>
      {!allowed ? <Card><NoAccess /></Card> : (
        <Card>
          <div className="border-b border-slate-100 px-5 py-4 dark:border-slate-800">
            <Segmented label={t('portal.req.show')} value={list} onChange={setList} options={(['pending', 'approved', 'rejected', 'removed'] as const).map((s) => [s, t(`portal.req.lists.${s}`)])} />
          </div>
          {!q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />)
            : q.data.requests.length === 0 ? <Empty icon={Inbox} title={t('portal.req.none')} text={t(list === 'pending' ? 'portal.req.nonePending' : 'portal.req.noneOther')} /> : (
              <ul className="divide-y divide-slate-100 dark:divide-slate-800">
                {q.data.requests.map((r) => {
                  const name = r.patient?.name ?? r.mrn
                  return (
                    <li key={r.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
                      <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES.teal}`}><Users className="h-4 w-4" /></span>
                      <div className="min-w-[220px] flex-1 text-sm">
                        <p className="text-xs text-slate-500">{t('portal.req.asker')} · {t('portal.req.phone', { last: r.phone })}</p>
                        {r.askers.length ? r.askers.map((a) => <p key={a.mrn} className="font-medium">{line(a)}</p>) : <p className="text-amber-700 dark:text-amber-300">{t('portal.req.askerNone')}</p>}
                        <p className="text-xs text-slate-500">{fmtDateTime(r.at)}</p>
                      </div>
                      <div className="min-w-[220px] flex-1 text-sm">
                        <p className="text-xs text-slate-500">{t('portal.req.wants')} {t('portal.req.as', { relation: t(`portal.relations.${r.relation}`).toLowerCase() })}</p>
                        {r.patient ? <p className="font-medium">{line(r.patient)} <span className="font-normal text-slate-500">· {t('portal.req.phone', { last: r.patient.phone })}</span></p> : <p className="text-rose-600">{t('portal.req.noPatient', { mrn: r.mrn })}</p>}
                        {r.decidedAt && <p className="text-xs text-slate-500">{t('portal.req.decided', { by: r.decidedBy || t('portal.req.byPatient'), at: fmtDateTime(r.decidedAt) })}{r.reason && ` · ${r.reason}`}</p>}
                      </div>
                      {r.status === 'pending' && <div className="flex gap-2">
                        <Button size="h-8 px-3" icon={X} aria-label={t('portal.req.rejectOf', { name })} onClick={() => setDialog({ kind: 'reject', r })}>{t('portal.req.reject')}</Button>
                        <Button kind="primary" size="h-8 px-3" icon={Check} disabled={!r.patient || !r.askers.length} aria-label={t('portal.req.approveOf', { name })} onClick={() => setDialog({ kind: 'approve', r })}>{t('portal.req.approve')}</Button>
                      </div>}
                      {r.status === 'approved' && <Button kind="dangerGhost" size="h-8 px-3" aria-label={t('portal.req.removeOf', { name })} onClick={() => setDialog({ kind: 'remove', r })}>{t('portal.req.remove')}</Button>}
                    </li>
                  )
                })}
              </ul>
            )}
        </Card>
      )}
      {dialog && <DecideDialog {...dialog} onClose={() => setDialog(null)} />}
    </Page>
  )
}

function DecideDialog({ kind, r, onClose }: Asked & { onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const name = r.patient?.name ?? r.mrn
  const yes = kind === 'approve'
  const done = { approve: 'portal.req.approved', reject: 'portal.req.rejected', remove: 'portal.req.removed' } as const
  const send = () => {
    if (!yes && !reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.post(`/portal/requests/${r.id}/${kind}`, yes ? undefined : { reason: reason.trim() })
      void qc.invalidateQueries({ queryKey: ['portal-requests'] })
      toast(t(done[kind]), name)
      onClose()
    }, (e) => { if (e.code === 'already_decided') void qc.invalidateQueries({ queryKey: ['portal-requests'] }) })
  }
  return (
    <Modal title={t(`portal.req.${kind}Title`, { name })} icon={yes ? ShieldCheck : X} tone={yes ? 'teal' : 'rose'} danger={!yes} ok={t(`portal.req.${kind}`)} submit={submit} onSubmit={send} onClose={onClose}>
      {yes ? <Note tone="amber" icon={TriangleAlert}>{t('portal.req.approveText', { last: r.phone, name })}</Note>
        : <Field label={t('portal.req.reason')} required maxLength={200} hint={t('portal.req.reasonHint')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
