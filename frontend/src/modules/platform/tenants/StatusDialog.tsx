import { Ban, CircleX, Power } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { hostOf, OFF_REASONS, ON_REASONS, useReloadTenants, type Reason, type Tenant } from './tenants.ts'

/** Switches a hospital off, or back on. */
export function StatusDialog({ tenant, onClose }: { tenant: Tenant; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadTenants()
  const [reason, setReason] = useState<Reason | ''>('')
  const [note, setNote] = useState('')
  const [confirm, setConfirm] = useState('')
  const off = tenant.status !== 'inactive'
  const host = hostOf(tenant.slug)

  const send = () => {
    const bad: Record<string, string> = {}
    if (!reason) bad.reason = t('tenants.chooseReason')
    if ((reason === 'other' || reason === 'security') && !note.trim()) bad.note = t('tenants.noteNeeded')
    if (off && confirm.trim() !== tenant.slug) bad.confirm = t('tenants.confirmWrong', { slug: tenant.slug })
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await platform.post(`/tenants/${tenant.id}/status`, { status: off ? 'inactive' : 'active', reason, note, confirm: off ? confirm : '' })
      if (off) toast(t('tenants.offDone'), t('tenants.offDoneText', { host }), 'rose', Ban)
      else toast(t('tenants.onDone'), t('tenants.onDoneText', { host }), 'emerald', Power)
      reload()
      onClose()
    }, (e) => {
      if (e.code === 'already_done') reload()
    })
  }

  return (
    <Modal
      title={t(off ? 'tenants.offTitle' : 'tenants.onTitle')} icon={off ? Ban : Power} tone={off ? 'rose' : 'emerald'} size="max-w-md" danger={off}
      sub={<><b>{tenant.name}</b> · {t(off ? 'tenants.offText' : 'tenants.onText', { host })}</>}
      ok={t(off ? 'tenants.offOk' : 'tenants.onOk')} submit={submit} onSubmit={send} onClose={onClose}
    >
      <div className="space-y-4">
        <fieldset aria-describedby={submit.fields.reason ? `${id}-err` : undefined}>
          <legend className="mb-1.5 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('tenants.reason')} <span className="text-rose-500" aria-hidden>*</span></legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {(off ? OFF_REASONS : ON_REASONS).map((r) => (
              <label key={r} className="flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-[13px] has-[:checked]:border-teal-500 has-[:checked]:bg-teal-50/60 dark:border-slate-700 dark:has-[:checked]:bg-teal-500/10">
                <input type="radio" name="reason" value={r} checked={reason === r} onChange={() => setReason(r)} className="h-4 w-4 text-teal-600" />{t(`tenants.reasons.${r}`)}
              </label>
            ))}
          </div>
          {submit.fields.reason && <span id={`${id}-err`} className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields.reason}</span>}
        </fieldset>
        <TextArea label={t('tenants.note')} rows={2} maxLength={500} placeholder={t('tenants.notePlaceholder')} hint={t(off ? 'tenants.noteHint' : 'tenants.noteHintOn')} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} />
        {off && <Field label={t('tenants.confirm', { slug: tenant.slug })} required mono autoCapitalize="none" autoComplete="off" spellCheck={false} placeholder={tenant.slug} value={confirm} onChange={(e) => setConfirm(e.target.value)} error={submit.fields.confirm} />}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
