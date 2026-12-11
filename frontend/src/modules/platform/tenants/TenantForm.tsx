import { Building2, CircleX } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { hostOf, useReloadTenants, type Tenant } from './tenants.ts'

const SLUG = /^(?=.{3,30}$)[a-z][a-z0-9]*(-[a-z0-9]+)*$/

export function TenantForm({ tenant, onClose }: { tenant?: Tenant; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadTenants()
  const [name, setName] = useState(tenant?.name ?? '')
  const [slug, setSlug] = useState(tenant?.slug ?? '')

  const send = () => {
    const body = { name: name.trim(), slug: slug.trim().toLowerCase() }
    const bad: Record<string, string> = {}
    if (!body.name) bad.name = t('common.required')
    if (!SLUG.test(body.slug)) bad.slug = body.slug ? t('tenants.slugRule') : t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await (tenant ? platform.patch(`/tenants/${tenant.id}`, body) : platform.post('/tenants', body))
      toast(t(tenant ? 'tenants.saved' : 'tenants.created'), body.name)
      reload()
      onClose()
    })
  }

  return (
    <Modal title={t(tenant ? 'tenants.editTitle' : 'tenants.addTitle')} icon={Building2} size="max-w-md" submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Field label={t('tenants.name')} required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        <Field
          label={t('tenants.slug')} required mono maxLength={30} autoCapitalize="none" autoComplete="off" spellCheck={false}
          disabled={tenant?.slugFixed} hint={tenant?.slugFixed ? t('tenants.slugFixed') : t('tenants.slugHint', { host: hostOf(slug.trim().toLowerCase() || 'sun') })}
          value={slug} onChange={(e) => setSlug(e.target.value)} error={submit.fields.slug}
        />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
