import { Building2, CircleX } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { STATES } from '../../../lib/states.ts'
import { Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { hostOf, useReloadTenants, useTenant, type TenantDetails } from './tenants.ts'

const SLUG = /^(?=.{3,30}$)[a-z][a-z0-9]*(-[a-z0-9]+)*$/

/** Changes a hospital's particulars. */
export function TenantForm({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useTenant(id)
  if (data) return <Form tenant={data} onClose={onClose} />
  return <Modal title={t('tenants.editTitle')} icon={Building2} size="max-w-lg" foot={false} onClose={onClose}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</Modal>
}

function Form({ tenant, onClose }: { tenant: TenantDetails; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadTenants()
  const [d, setD] = useState(() => ({ name: tenant.name, slug: tenant.slug, city: tenant.city, state: tenant.state, gstin: tenant.gstin, address: tenant.address }))
  const field = (k: keyof typeof d) => ({ value: d[k], error: submit.fields[k], onChange: (e: { target: { value: string } }) => setD({ ...d, [k]: e.target.value }) })

  const send = () => {
    const body = { ...d, name: d.name.trim(), slug: d.slug.trim().toLowerCase() }
    const bad: Record<string, string> = {}
    if (!body.name) bad.name = t('common.required')
    if (!SLUG.test(body.slug)) bad.slug = body.slug ? t('tenants.slugRule') : t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await platform.patch(`/tenants/${tenant.id}`, body)
      toast(t('tenants.saved'), body.name)
      reload()
      onClose()
    })
  }

  return (
    <Modal title={t('tenants.editTitle')} icon={Building2} size="max-w-lg" submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('tenants.name')} required maxLength={100} {...field('name')} />
        <Field
          label={t('tenants.slug')} required mono maxLength={30} autoCapitalize="none" autoComplete="off" spellCheck={false}
          disabled={tenant.slugFixed} hint={tenant.slugFixed ? t('tenants.slugFixed') : t('tenants.slugHint', { host: hostOf(d.slug.trim().toLowerCase() || 'sun') })}
          {...field('slug')}
        />
        <Field label={t('tenants.city')} maxLength={100} {...field('city')} />
        <Select label={t('tenants.state')} options={[['', t('wizard.choose')], ...STATES.map((s): [string, string] => [s, s])]} {...field('state')} />
        <Field label={t('tenants.gstin')} mono maxLength={15} {...field('gstin')} />
        <TextArea label={t('tenants.address')} rows={2} maxLength={300} full {...field('address')} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
