import { CalendarCheck, CalendarX, CircleX, UserCheck } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useReloadPayments as useReloadBilling } from './payments.ts'

const OFF = ['non_payment', 'cancel', 'migration', 'fraud', 'other'] as const
const ON = ['offline', 'goodwill', 'contract', 'other'] as const

const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

/** Turns a subscription off at once, or on again until a date (Doc 08 §6). */
export function SwitchDialog({ tenant, off, cycle, onClose }: { tenant: { id: string; name: string }; off: boolean; cycle: 'monthly' | 'yearly'; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadBilling()
  const [reason, setReason] = useState<(typeof OFF)[number] | (typeof ON)[number] | ''>('')
  const [note, setNote] = useState('')
  const [tomorrow] = useState(() => iso(new Date(Date.now() + 864e5)))
  const [until, setUntil] = useState(() => {
    const d = new Date()
    if (cycle === 'yearly') d.setFullYear(d.getFullYear() + 1)
    else d.setMonth(d.getMonth() + 1)
    return iso(d)
  })

  const send = () => {
    const bad: Record<string, string> = {}
    if (!reason) bad.reason = t('subs.chooseReason')
    if (reason === 'other' && !note.trim()) bad.note = t('subs.noteNeeded')
    if (Object.keys(bad).length) return submit.fail(bad)
    const text = [reason && t(`subs.reasons.${reason}`), note.trim()].filter(Boolean).join(': ').slice(0, 200)
    void submit.run(async () => {
      const r = await platform.post<{ approval?: boolean } | undefined>(`/tenants/${tenant.id}/subscription/${off ? 'off' : 'on'}`, off ? { reason: text } : { reason: text, renewsOn: until })
      if (off) toast(t('subs.offDone'), tenant.name, 'rose', CalendarX)
      else if (r?.approval) toast(t('pay.askedTitle'), t('pay.askedText', { name: tenant.name }), 'violet', UserCheck)
      else toast(t('subs.onDone'), tenant.name, 'emerald', CalendarCheck)
      reload()
      onClose()
    }, (e) => {
      if (e.code === 'already_done') reload()
    })
  }

  return (
    <Modal
      title={t(off ? 'subs.offTitle' : 'subs.onTitle')} icon={off ? CalendarX : CalendarCheck} tone={off ? 'rose' : 'emerald'} size="max-w-md" danger={off}
      sub={<><b>{tenant.name}</b> — {t(off ? 'subs.offText' : 'subs.onText')}</>}
      ok={t(off ? 'subs.offOk' : 'subs.onOk')} submit={submit} onSubmit={send} onClose={onClose}
    >
      <div className="space-y-4">
        <fieldset aria-describedby={submit.fields.reason ? `${id}-err` : undefined}>
          <legend className="mb-1.5 text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('subs.reason')} <span className="text-rose-500" aria-hidden>*</span></legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {(off ? OFF : ON).map((r) => (
              <label key={r} className="flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-[13px] has-[:checked]:border-teal-500 has-[:checked]:bg-teal-50/60 dark:border-slate-700 dark:has-[:checked]:bg-teal-500/10">
                <input type="radio" name="reason" value={r} checked={reason === r} onChange={() => setReason(r)} className="h-4 w-4 text-teal-600" />{t(`subs.reasons.${r}`)}
              </label>
            ))}
          </div>
          {submit.fields.reason && <span id={`${id}-err`} className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields.reason}</span>}
        </fieldset>
        <TextArea label={t('subs.note')} rows={2} maxLength={150} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} />
        {!off && <Field label={t('subs.renewsOn')} type="date" required min={tomorrow} value={until} onChange={(e) => setUntil(e.target.value)} error={submit.fields.renewsOn} />}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
