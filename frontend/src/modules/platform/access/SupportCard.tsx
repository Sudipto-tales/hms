import { useQuery } from '@tanstack/react-query'
import { CircleX, ExternalLink, Send, ShieldCheck, ShieldOff, VenetianMask } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import type { Tenant } from '../tenants/tenants.ts'
import { useReloadAccess } from './access.ts'

type Admin = { id: string; name: string; email: string; status: string; support: boolean; supportUntil: string | null }

/** Hospital page → Users: who allows support access, and starting a session (demo: personaDialog). */
export function SupportCard({ tenant }: { tenant: Tenant }) {
  const { t } = useTranslation()
  const can = useCan('persona:start')
  const { data, isError, refetch } = useQuery({ queryKey: ['admins', tenant.id], queryFn: async () => (await platform.get<{ admins: Admin[] }>(`/tenants/${tenant.id}/admins`)).admins })
  const [acting, setActing] = useState<Admin | null>(null)
  const ask = useSubmit()
  if (!can) return null
  const active = data?.filter((a) => a.status === 'active') ?? []
  const askFor = (a: Admin) => void ask.run(async () => {
    await platform.post(`/tenants/${tenant.id}/admins/${a.id}/ask-consent`)
    toast(t('persona.asked'), t('persona.askedText', { name: a.name }), 'sky', Send)
  })
  return (
    <section className={CARD}>
      <CardHead title={t('persona.cardTitle')} sub={t('persona.cardSub')} />
      <div className="p-5">
        {!data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {active.map((a) => (
              <li key={a.id} className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium text-slate-900 dark:text-white">{a.name} <span className="font-normal text-slate-500">· {t('access.tenantAdmin')}</span></p>
                  <p className="mt-1">{a.support
                    ? <Badge tone="emerald" icon={ShieldCheck}>{a.supportUntil ? t('persona.allowedUntil', { date: fmtDateTime(a.supportUntil) }) : t('persona.allowed')}</Badge>
                    : <Badge tone="slate" icon={ShieldOff}>{t('persona.noConsent')}</Badge>}</p>
                </div>
                {a.support
                  ? <Button kind="primary" icon={VenetianMask} size="h-8 px-3" disabled={tenant.status === 'inactive'} onClick={() => setActing(a)}>{t('persona.start')}</Button>
                  : <Button icon={Send} size="h-8 px-2.5" disabled={ask.busy} onClick={() => askFor(a)}>{t('persona.ask')}</Button>}
              </li>
            ))}
            {!active.length && <li className="py-3 text-sm text-slate-500">{t('persona.nobody')}</li>}
          </ul>
        )}
        {ask.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{ask.error}</Note></div>}
      </div>
      {acting && <PersonaDialog tenant={tenant} admin={acting} onClose={() => setActing(null)} />}
    </section>
  )
}

/** demo/assets/platform.js: personaDialog. The code is asked by the re-auth dialog the server triggers. */
export function PersonaDialog({ tenant, admin, onClose }: { tenant: Tenant; admin: Admin; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadAccess()
  const [reason, setReason] = useState('')
  const [write, setWrite] = useState(false)
  const [link, setLink] = useState<{ url: string; ends: number } | null>(null)

  const send = () => {
    if (reason.trim().length < 3) return submit.fail({ reason: t('persona.reasonNeeded') })
    void submit.run(async () => {
      const r = await platform.post<{ url: string; seconds: number }>(`/tenants/${tenant.id}/personas`, { userId: admin.id, reason: reason.trim(), write })
      setLink({ url: r.url, ends: Date.now() + r.seconds * 1000 })
      reload()
    })
  }

  if (link) return <OpenLink tenant={tenant} admin={admin} link={link} write={write} onClose={onClose} />
  return (
    <Modal title={t('persona.startTitle')} icon={VenetianMask} tone="violet" size="max-w-md" sub={`${tenant.name} · ${tenant.slug}`} ok={t('persona.startOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="space-y-4">
        <p className="text-sm text-slate-700 dark:text-slate-300">{t('persona.actAs', { name: admin.name })}</p>
        <TextArea label={t('persona.reason')} rows={2} maxLength={300} required value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={write} onChange={(e) => setWrite(e.target.checked)} className="mt-0.5 h-4 w-4 rounded border-slate-300 text-teal-600" /> {t('persona.allowChanges')} <span className="text-xs text-slate-500">{t('persona.defaultRead')}</span></label>
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

function OpenLink({ tenant, admin, link, write, onClose }: { tenant: Tenant; admin: Admin; link: { url: string; ends: number }; write: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Date.now())
  const left = Math.max(0, Math.round((link.ends - now) / 1000))
  useEffect(() => {
    if (left <= 0) return
    const timer = setTimeout(() => setNow(Date.now()), 1000)
    return () => clearTimeout(timer)
  }, [left])
  return (
    <Modal title={t('persona.ready')} icon={VenetianMask} tone="violet" size="max-w-md" sub={`${tenant.name} · ${admin.name}`} onClose={onClose} foot={<Button onClick={onClose}>{t('common.close')}</Button>}>
      <div className="space-y-4">
        <Note tone="amber" icon={VenetianMask}>{t('persona.readyText', { mode: t(write ? 'access.write' : 'access.readOnly') })}</Note>
        {left > 0
          ? <a href={link.url} target="_blank" rel="noopener noreferrer" onClick={() => setTimeout(onClose, 0)} className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-violet-600 px-4 text-sm font-semibold text-white hover:bg-violet-700"><ExternalLink className="h-4 w-4" />{t('persona.open', { name: tenant.name, n: left })}</a>
          : <Note tone="rose" icon={CircleX}>{t('persona.linkGone')}</Note>}
      </div>
    </Modal>
  )
}
