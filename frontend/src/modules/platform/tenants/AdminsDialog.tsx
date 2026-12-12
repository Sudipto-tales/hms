import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleX, Lock, MailCheck, Pencil, Plus, Send, TriangleAlert, UserRoundCog } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import type { Tenant } from './tenants.ts'

type Admin = { id: string; name: string; email: string; status: 'invited' | 'active' | 'disabled'; locked: boolean; lastLoginAt: string | null }
type Reply = { admin: Admin; emailSent: boolean }
type Props = { tenant: Tenant; manage: boolean; onClose: () => void }

/** A hospital's admins. No demo screen: the demo makes the admin in the new-hospital wizard (step 06). */
export function AdminsDialog({ tenant, manage, onClose }: Props) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const path = `/tenants/${tenant.id}/admins`
  const key = ['admins', tenant.id]
  const { data, isError, refetch } = useQuery({ queryKey: key, queryFn: async () => (await platform.get<{ admins: Admin[] }>(path)).admins })
  const [form, setForm] = useState<Admin | 'new' | null>(null)
  const resend = useSubmit()

  function saved({ admin, emailSent }: Reply) {
    if (emailSent) toast(t('admins.sent'), admin.email, 'teal', MailCheck)
    else toast(t('admins.notSent'), admin.email, 'amber', TriangleAlert)
    void queries.invalidateQueries({ queryKey: key })
    setForm(null)
  }

  if (form) return <AdminForm path={path} admin={form === 'new' ? undefined : form} onDone={saved} onClose={() => setForm(null)} />

  return (
    <Modal title={t('admins.title')} sub={t('admins.sub', { tenant: tenant.name })} icon={UserRoundCog} size="max-w-md" onClose={onClose} foot={manage && data ? <Button kind="primary" icon={Plus} size="h-10 px-4" onClick={() => setForm('new')}>{t('admins.add')}</Button> : false}>
      {!data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : (
        <>
          {!data.length && <Empty icon={UserRoundCog} tone="teal" title={t('admins.none')} text={manage ? t('admins.noneText') : undefined} />}
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {data.map((a) => (
              <li key={a.id} className="flex items-center gap-3 py-3 first:pt-0 last:pb-0">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium text-slate-900 dark:text-white">{a.name}</p>
                  <p className="truncate text-xs text-slate-500">{a.email}</p>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5">
                    <Badge tone={a.status === 'active' ? 'emerald' : a.status === 'invited' ? 'amber' : 'slate'}>{t(`admins.status.${a.status}`)}</Badge>
                    {a.locked && <Badge tone="rose" icon={Lock}>{t('admins.locked')}</Badge>}
                    {a.lastLoginAt && <span className="text-[11px] text-slate-500">{t('admins.lastLogin', { date: fmtDate(a.lastLoginAt) })}</span>}
                  </div>
                </div>
                {manage && a.status === 'invited' && (
                  <>
                    <IconButton icon={Pencil} label={`${t('admins.edit')}: ${a.name}`} onClick={() => setForm(a)} />
                    <IconButton icon={Send} label={`${t('admins.resend')}: ${a.name}`} disabled={resend.busy} onClick={() => void resend.run(async () => saved(await platform.post<Reply>(`${path}/${a.id}/invite`, {})))} />
                  </>
                )}
              </li>
            ))}
          </ul>
          {resend.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{resend.error}</Note></div>}
        </>
      )}
    </Modal>
  )
}

function AdminForm({ path, admin, onDone, onClose }: { path: string; admin?: Admin; onDone: (r: Reply) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const [name, setName] = useState(admin?.name ?? '')
  const [email, setEmail] = useState(admin?.email ?? '')

  const send = () => {
    const body = { name: name.trim(), email: email.trim() }
    const bad: Record<string, string> = {}
    if (!body.name) bad.name = t('common.required')
    if (!body.email) bad.email = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => onDone(await (admin ? platform.patch<Reply>(`${path}/${admin.id}`, body) : platform.post<Reply>(path, body))))
  }

  return (
    <Modal title={t(admin ? 'admins.edit' : 'admins.add')} icon={UserRoundCog} size="max-w-md" ok={t('admins.send')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <Field label={t('admins.name')} required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        <Field label={t('admins.email')} required type="email" maxLength={254} autoComplete="off" hint={t(admin ? 'admins.editHint' : 'admins.emailHint')} value={email} onChange={(e) => setEmail(e.target.value)} error={submit.fields.email} />
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}
