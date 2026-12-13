import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, CircleAlert, CircleX, Eye, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { KINDS, type Account, type Kind, type Review } from '../../hospital/settings/account.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'

type Target = { what: Kind | 'bank'; seen: string; label: string; verdict: 'verified' | 'rejected' }

/** No demo screen: built from src/ui. G30: KYC is checked by hand; it blocks nothing. */
export function KycTab({ id }: { id: string }) {
  const { t } = useTranslation()
  const can = useCan('kyc:verify')
  const q = useQuery({ queryKey: ['tenant', id, 'account'], queryFn: () => platform.get<Account>(`/tenants/${id}/account`), enabled: can })
  const [target, setTarget] = useState<Target | null>(null)
  if (!can) return <div className={CARD}><NoAccess /></div>
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const a = q.data
  const open = async (k: Kind) => {
    try {
      const { url } = await platform.get<{ url: string }>(`/tenants/${id}/kyc/${k}/file`)
      window.open(url, '_blank', 'noopener')
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    }
  }
  const buttons = (what: Kind | 'bank', seen: string, label: string, r: Review) => r.status === 'pending' && (
    <span className="flex gap-1.5">
      <Button icon={BadgeCheck} size="h-8 px-3" onClick={() => setTarget({ what, seen, label, verdict: 'verified' })}>{t('kyc.verify')}</Button>
      <Button icon={CircleX} size="h-8 px-3" onClick={() => setTarget({ what, seen, label, verdict: 'rejected' })}>{t('kyc.reject')}</Button>
    </span>
  )
  return (
    <div className="grid gap-5 xl:grid-cols-2">
      <section className={CARD}>
        <CardHead title={t('kyc.bank')} sub={t('kyc.bankSub')} />
        <div className="p-5">
          {!a.bank ? <p className="text-sm text-slate-500">{t('kyc.noBank')}</p> : (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-2">
                <p className="flex-1 font-mono text-sm text-slate-900 dark:text-white">•••• {a.bank.last4} · {a.bank.ifsc} · {t(`acct.${a.bank.type}`)}</p>
                <Status r={a.bank} />
              </div>
              <p className="text-sm text-slate-600 dark:text-slate-300">{a.bank.holder}</p>
              <p className="text-xs text-slate-500">{t('kyc.changed', { at: fmtDateTime(a.bank.changedAt) })}</p>
              <Checked r={a.bank} />
              {buttons('bank', a.bank.changedAt, t('kyc.bank'), a.bank)}
              <Note tone="sky" icon={ShieldCheck}>{t('kyc.bankHow')}</Note>
            </div>
          )}
        </div>
      </section>
      <section className={CARD}>
        <CardHead title={t('acct.docs')} sub={t('kyc.docsSub', { pan: a.org.pan || '—', gstin: a.org.gstin || '—' })} />
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {KINDS.map((k) => {
            const d = a.docs.find((x) => x.kind === k)
            return (
              <li key={k} className="space-y-2 px-5 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-medium text-slate-900 dark:text-white">{t(`acct.kinds.${k}`)}</p>
                    <p className="truncate text-[11px] text-slate-500">{d ? `${d.fileName} · ${fmtDateTime(d.uploadedAt)}` : t('acct.notUploaded')}</p>
                  </div>
                  {d && <Status r={d} />}
                  {d && <Button icon={Eye} size="h-8 px-3" onClick={() => void open(k)}>{t('kyc.open')}</Button>}
                </div>
                {d && <Checked r={d} />}
                {d && buttons(k, d.uploadedAt, t(`acct.kinds.${k}`), d)}
              </li>
            )
          })}
        </ul>
      </section>
      {target && <ReviewDialog id={id} target={target} onClose={() => setTarget(null)} />}
    </div>
  )
}

function Status({ r }: { r: Review }) {
  const { t } = useTranslation()
  if (r.status === 'verified') return <Badge tone="emerald" icon={BadgeCheck}>{t('acct.st.verified')}</Badge>
  if (r.status === 'rejected') return <Badge tone="rose" icon={CircleX}>{t('acct.st.rejected')}</Badge>
  return <Badge tone="amber" icon={CircleAlert}>{t('acct.st.pending')}</Badge>
}

function Checked({ r }: { r: Review }) {
  const { t } = useTranslation()
  if (!r.reviewedAt) return null
  return <p className="text-xs text-slate-500">{t('kyc.by', { name: r.reviewedBy || '—', date: fmtDate(r.reviewedAt) })}{r.reason && ` — ${r.reason}`}</p>
}

function ReviewDialog({ id, target, onClose }: { id: string; target: Target; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const reject = target.verdict === 'rejected'
  const send = () => {
    if (reject && !reason.trim()) return submit.fail({ reason: t('kyc.reasonNeeded') })
    const path = target.what === 'bank' ? `/tenants/${id}/bank/review` : `/tenants/${id}/kyc/${target.what}/review`
    void submit.run(async () => {
      await platform.post(path, { status: target.verdict, reason: reject ? reason : '', seen: target.seen })
      toast(t(reject ? 'kyc.rejected' : 'kyc.verified'), target.label, reject ? 'rose' : 'teal', reject ? CircleX : BadgeCheck)
      onClose()
    }, (e) => {
      if (e.code === 'changed') void queries.invalidateQueries({ queryKey: ['tenant', id, 'account'] })
      return false
    }).finally(() => void queries.invalidateQueries({ queryKey: ['tenant', id, 'account'] }))
  }
  return (
    <Modal title={t(reject ? 'kyc.rejectTitle' : 'kyc.verifyTitle', { what: target.label })} sub={t(reject ? 'kyc.rejectSub' : 'kyc.verifySub')} icon={reject ? CircleX : BadgeCheck} tone={reject ? 'rose' : 'teal'} danger={reject}
      ok={t(reject ? 'kyc.reject' : 'kyc.verify')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        {reject && <TextArea label={t('kyc.reason')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} maxLength={300} required hint={t('kyc.reasonHint')} />}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
