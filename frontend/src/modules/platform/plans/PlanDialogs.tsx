import { CircleX, Pencil, Rocket, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr } from '../../../lib/money.ts'
import { Details, Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useReloadPlans, type Module, type Plan, type Version } from './plans.ts'

type Props = { plan: Plan; onClose: () => void }

/** Shows what changes, then puts the draft on sale. */
export function PublishDialog({ plan, modules, onClose }: Props & { modules: Module[] }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const draft = plan.draft!
  const old = plan.current

  const price = (v: Version, p: 'priceMonth' | 'priceYear') => (v[p] === null ? t('plans.custom') : inr(v[p]))
  const limit = (v: Version, l: keyof Version['limits']) => v.limits[l]?.toLocaleString('en-IN') ?? t('plans.unlimited')
  const change = (show: (v: Version) => string) => (old && show(old) !== show(draft) ? <>{show(old)} → <b>{show(draft)}</b></> : show(draft))
  const names = (has: Version | null, not: Version | null) => modules.filter((m) => has?.modules.includes(m.key) && !not?.modules.includes(m.key)).map((m) => m.name).join(', ')
  const added = names(draft, old), removed = names(old, draft)

  const send = () => submit.run(async () => {
    await platform.post(`/plans/${plan.id}/publish`, { rev: draft.rev })
    toast(t('plans.published'), t('plans.publishedText', { name: plan.name, version: draft.version }))
    reload()
    onClose()
  }, (e) => { if (e.status === 404 || e.status === 409) reload() })

  return (
    <Modal title={t('plans.publishTitle', { name: plan.name, version: draft.version })} sub={t('plans.publishSub')} icon={Rocket} ok={t('plans.publish')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Details items={[
          [t('plans.priceMonth'), change((v) => price(v, 'priceMonth'))],
          [t('plans.priceYear'), change((v) => price(v, 'priceYear'))],
          [t('plans.limit.branches'), change((v) => limit(v, 'branches'))],
          [t('plans.limit.users'), change((v) => limit(v, 'users'))],
          [t('plans.limit.storageGb'), change((v) => limit(v, 'storageGb'))],
          [t('plans.modules'), String(draft.modules.length)],
        ]} />
        {old && added && <p className="text-[13px]"><b className="text-emerald-600">{t('plans.added')}</b> {added}</p>}
        {removed && <p className="text-[13px]"><b className="text-rose-600">{t('plans.removed')}</b> {removed}</p>}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

export function DiscardDialog({ plan, onClose }: Props) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const send = () => submit.run(async () => {
    await platform.del(`/plans/${plan.id}/draft`)
    toast(t('plans.discarded'), plan.name)
    reload()
    onClose()
  }, (e) => { if (e.status === 404) reload() })
  return (
    <Modal title={t('plans.discardTitle')} sub={plan.name} icon={Trash2} tone="rose" size="max-w-md" danger ok={t('plans.discard')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="text-sm">{t(plan.current ? 'plans.discardText' : 'plans.discardNew')}</p>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

export function SettingsDialog({ plan, onClose }: Props) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPlans()
  const [name, setName] = useState(plan.name)
  const [flags, setFlags] = useState({ popular: plan.popular, retired: plan.retired })
  const send = () => {
    if (!name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => {
      await platform.patch(`/plans/${plan.id}`, { name: name.trim(), ...flags })
      toast(t('plans.saved'), name.trim())
      reload()
      onClose()
    })
  }
  return (
    <Modal title={t('plans.settings')} sub={plan.name} icon={Pencil} size="max-w-md" submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Field label={t('plans.name')} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        {(['popular', 'retired'] as const).map((f) => (
          <label key={f} className="flex items-start gap-2 text-[13px]">
            <input type="checkbox" checked={flags[f]} onChange={(e) => setFlags({ ...flags, [f]: e.target.checked })} className="mt-0.5 h-4 w-4 rounded text-teal-600" />
            <span><b className="font-medium">{t(`plans.${f}`)}</b><span className="block text-xs text-slate-500">{t(`plans.${f}Hint`)}</span></span>
          </label>
        ))}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
