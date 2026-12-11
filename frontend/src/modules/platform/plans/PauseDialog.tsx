import { CircleX, Pause, Play } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useHospitals, useReloadPlans, type CatalogueModule, type Pause as PauseRow } from './plans.ts'

type Props = { module: CatalogueModule; all: CatalogueModule[]; onClose: () => void }

/** The kill switch: off for everyone or one hospital, whatever the plan says. */
export function PauseDialog({ module, all, onClose }: Props) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const { data: hospitals = [], isError } = useHospitals()
  const [scope, setScope] = useState<'everyone' | 'hospital' | ''>('')
  const [tenantId, setTenantId] = useState('')
  const [reason, setReason] = useState('')

  // What stops with it, however many steps away.
  const stops = new Set([module.key])
  for (let before = 0; before !== stops.size;) {
    before = stops.size
    for (const m of all) if (m.needs.some((n) => stops.has(n))) stops.add(m.key)
  }
  const others = all.filter((m) => stops.has(m.key) && m !== module).map((m) => m.name).join(', ')

  const send = () => {
    const bad: Record<string, string> = {}
    if (!scope) bad.scope = t('pause.chooseScope')
    if (scope === 'hospital' && !tenantId) bad.tenantId = t('pause.chooseHospital')
    if (!reason.trim()) bad.reason = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await platform.post(`/modules/${module.key}/pause`, { scope, tenantId: scope === 'hospital' ? tenantId : '', reason: reason.trim() })
      toast(t('pause.paused'), module.name, 'rose', Pause)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_done') reload() })
  }

  return (
    <Modal title={t('pause.title')} sub={<><b>{module.name}</b> · {t('pause.sub')}</>} icon={Pause} tone="rose" size="max-w-md" danger ok={t('pause.ok')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Select label={t('pause.scope')} required value={scope} onChange={(e) => setScope(e.target.value as typeof scope)} error={submit.fields.scope} options={[['', t('pause.choose')], ['hospital', t('pause.one')], ['everyone', t('pause.everyone')]]} />
        {scope === 'hospital' && <Select label={t('pause.hospital')} required value={tenantId} onChange={(e) => setTenantId(e.target.value)} error={submit.fields.tenantId ?? (isError ? t('common.failed') : undefined)} options={[['', t('pause.choose')], ...hospitals.map((h): [string, string] => [h.id, `${h.name} (${h.slug})`])]} />}
        <Field label={t('pause.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        {others && <Note tone="amber" icon={Pause}>{t('pause.also', { others })}</Note>}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

export function ResumeDialog({ module, pause, onClose }: { module: CatalogueModule; pause: PauseRow; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await platform.post(`/modules/${module.key}/resume`, { scope: pause.hospital ? 'hospital' : 'everyone', tenantId: pause.hospital?.id ?? '', reason: reason.trim() })
      toast(t('pause.resumed'), module.name, 'emerald', Play)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_done') reload() })
  }
  return (
    <Modal title={t('pause.resumeTitle')} sub={<><b>{module.name}</b> · {pause.hospital?.name ?? t('pause.everyone')}</>} icon={Play} tone="emerald" size="max-w-md" ok={t('pause.resume')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <p className="text-[13px] text-slate-500">{t('pause.since', { by: pause.by, reason: pause.reason })}</p>
        <Field label={t('pause.resumeReason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
