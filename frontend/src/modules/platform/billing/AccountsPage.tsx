import { CircleX, Landmark, Plus, QrCode, ShieldAlert, Star } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../../ui/Button.tsx'
import { Badge, Details, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { useAccounts, useReloadPayments, type Account } from './payments.ts'

export default function AccountsPage() {
  const { t } = useTranslation()
  const see = useCan('account:view')
  const manage = useCan('account:manage')
  const [adding, setAdding] = useState(false)
  return (
    <Page title={t('accounts.title')} sub={t('accounts.sub')} crumbs={[[t('shell.platform'), '/'], [t('pay.title'), '/payments'], [t('accounts.title')]]}
      actions={manage && <Button kind="primary" icon={Plus} size="h-10 px-4" onClick={() => setAdding(true)}>{t('accounts.add')}</Button>}>
      {see ? <Accounts manage={manage} /> : <div className={CARD}><NoAccess /></div>}
      {adding && <AddDialog onClose={() => setAdding(false)} />}
    </Page>
  )
}

function Accounts({ manage }: { manage: boolean }) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useAccounts()
  const reload = useReloadPayments()
  const work = useSubmit()
  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const makeDefault = (a: Account) => void work.run(async () => {
    await platform.post(`/accounts/${a.id}/default`)
    toast(t('accounts.defaultDone'), t('accounts.alerted'), 'amber', ShieldAlert)
    reload()
  }, (e) => { if (e.code === 'already_done') reload() })
  const toggle = (a: Account) => void work.run(async () => {
    await platform.post(`/accounts/${a.id}/active`, { active: !a.active })
    toast(t(a.active ? 'accounts.switchedOff' : 'accounts.switchedOn'), t('accounts.alerted'), 'amber', Landmark)
    reload()
  }, (e) => { if (e.code === 'already_done') reload() })

  return (
    <div className="space-y-5">
      <Note tone="amber" icon={ShieldAlert}>{t('accounts.warning')}</Note>
      {!manage && <Note tone="sky" icon={ShieldAlert}>{t('accounts.ownerOnly')}</Note>}
      {work.error && <Note tone="rose" icon={CircleX}>{work.error}</Note>}
      {!data.length ? <div className={CARD}><Empty icon={Landmark} tone="teal" title={t('accounts.none')} text={t('accounts.noneText')} /></div> : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {data.map((a) => (
            <article key={a.id} className={`${CARD} flex flex-col p-5 ${a.active ? '' : 'opacity-60'}`}>
              <div className="flex items-start gap-3">
                <span className={`grid h-11 w-11 place-items-center rounded-xl ${TONES[a.kind === 'upi' ? 'violet' : 'sky']}`}>{a.kind === 'upi' ? <QrCode className="h-5 w-5" /> : <Landmark className="h-5 w-5" />}</span>
                <div className="min-w-0 flex-1"><p className="font-semibold text-slate-900 dark:text-white">{a.label}</p><p className="truncate text-xs text-slate-500">{a.holder}</p></div>
                <div className="flex flex-col items-end gap-1">{a.isDefault && <Badge tone="teal" icon={Star}>{t('accounts.default')}</Badge>}{a.active ? <Badge tone="emerald">{t('accounts.active')}</Badge> : <Badge tone="slate">{t('accounts.inactive')}</Badge>}</div>
              </div>
              <div className="mt-4 flex-1 rounded-xl bg-slate-50 p-3 dark:bg-slate-800/60">
                {a.kind === 'upi'
                  ? <Details items={[[t('accounts.upiId'), <span key="v" className="font-mono">{a.vpa}</span>]]} />
                  : <Details items={[[t('accounts.bank'), a.bank ?? ''], [t('accounts.number'), <span key="n" className="font-mono">••••{a.last4}</span>], [t('accounts.ifsc'), <span key="i" className="font-mono">{a.ifsc}</span>], [t('accounts.branch'), a.branch || '—']]} />}
              </div>
              {manage && (
                <div className="mt-4 flex items-center gap-2">
                  {!a.isDefault && <Button icon={Star} size="h-8 px-2.5" disabled={!a.active || work.busy} onClick={() => makeDefault(a)}>{t('accounts.makeDefault')}</Button>}
                  <span className="flex-1" />
                  <label className="flex items-center gap-2 text-xs font-medium text-slate-500" title={a.isDefault ? t('accounts.firstDefault') : undefined}>{t('accounts.activeLabel')}
                    <Switch on={a.active} disabled={a.isDefault || work.busy} label={t('accounts.activeSwitch', { label: a.label })} onChange={() => toggle(a)} /></label>
                </div>
              )}
            </article>
          ))}
        </div>
      )}
    </div>
  )
}

function AddDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPayments()
  const [f, setF] = useState({ kind: 'bank' as 'bank' | 'upi', label: '', holder: '', number: '', ifsc: '', bank: '', branch: '', vpa: '' })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((v) => ({ ...v, [k]: e.target.value }))
  const upi = f.kind === 'upi'
  const send = () => {
    const bad: Record<string, string> = {}
    for (const k of ['label', 'holder'] as const) if (!f[k].trim()) bad[k] = t('common.required')
    if (upi && !/^[a-z0-9._-]{2,64}@[a-z]{2,32}$/i.test(f.vpa.trim())) bad.vpa = t('accounts.vpaHint')
    if (!upi) {
      if (!/^\d{9,18}$/.test(f.number.replace(/\s/g, ''))) bad.number = t('accounts.numberHint')
      if (!/^[A-Z]{4}0[A-Z0-9]{6}$/.test(f.ifsc.trim().toUpperCase())) bad.ifsc = t('accounts.ifscHint')
      if (!f.bank.trim()) bad.bank = t('common.required')
    }
    if (Object.keys(bad).length) return submit.fail(bad)
    const body = upi ? { kind: 'upi', label: f.label, holder: f.holder, vpa: f.vpa } : { kind: 'bank', label: f.label, holder: f.holder, number: f.number, ifsc: f.ifsc, bank: f.bank, branch: f.branch }
    void submit.run(async () => {
      await platform.post('/accounts', body)
      toast(t('accounts.added'), t('accounts.alerted'), 'amber', ShieldAlert)
      reload()
      onClose()
    })
  }
  return (
    <Modal title={t('accounts.addTitle')} icon={Landmark} size="max-w-md" ok={t('accounts.addOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('accounts.type')} value={f.kind} onChange={set('kind')} options={[['bank', t('accounts.types.bank')], ['upi', t('accounts.types.upi')]]} />
        <Field label={t('accounts.label')} required maxLength={60} placeholder={t('accounts.labelHint')} value={f.label} onChange={set('label')} error={submit.fields.label} />
        <Field label={t('accounts.holder')} required full maxLength={100} value={f.holder} onChange={set('holder')} error={submit.fields.holder} />
        {upi ? <Field label={t('accounts.vpa')} required full mono maxLength={100} placeholder="name@bank" value={f.vpa} onChange={set('vpa')} error={submit.fields.vpa} /> : <>
          <Field label={t('accounts.accountNo')} required full mono inputMode="numeric" maxLength={22} value={f.number} onChange={set('number')} error={submit.fields.number} />
          <Field label={t('accounts.ifsc')} required mono maxLength={11} placeholder="HDFC0001234" value={f.ifsc} onChange={set('ifsc')} error={submit.fields.ifsc} />
          <Field label={t('accounts.bankName')} required maxLength={80} value={f.bank} onChange={set('bank')} error={submit.fields.bank} />
          <Field label={t('accounts.branchName')} full maxLength={80} value={f.branch} onChange={set('branch')} error={submit.fields.branch} />
        </>}
      </div>
      <p className="mt-3 text-xs text-slate-500"><ShieldAlert className="inline h-3.5 w-3.5" /> {t('accounts.alertNote')}</p>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
