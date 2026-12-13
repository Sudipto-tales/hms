import { useQueryClient } from '@tanstack/react-query'
import { ClipboardCopy, Copy, KeyRound, Mail, Printer, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../../ui/Button.tsx'
import { Note } from '../../../ui/display.tsx'
import { Field } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { signInPage, useSlip } from './actions.ts'
import { makeUsername, type Issued, type Staff } from './staff.ts'

async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); return true } catch { return false }
}

/** demo credCardHTML */
export function CredCard({ username, password }: { username: string; password: string }) {
  const { t } = useTranslation()
  const rows: [string, string, boolean][] = [[t('staff.cred.page'), signInPage(), false], [t('staff.cred.username'), username, false], [t('staff.cred.password'), password, true]]
  const all = `${t('staff.cred.page')}: ${window.location.origin}\n${t('staff.cred.username')}: ${username}\n${t('staff.cred.password')}: ${password}`
  const copied = async (text: string, label: string) => { if (await copy(text)) toast(t('staff.cred.copied'), label, 'teal', Copy) }
  return (
    <div>
      <div className="divide-y divide-slate-200 overflow-hidden rounded-2xl border border-slate-200 bg-slate-50 dark:divide-slate-700 dark:border-slate-700 dark:bg-slate-800/50">
        {rows.map(([label, value, secret]) => (
          <div key={label} className="flex items-center gap-3 px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="text-[11px] uppercase tracking-wider text-slate-400">{label}</p>
              <p className={`truncate font-mono text-sm font-semibold ${secret ? 'text-teal-700 dark:text-teal-300' : 'text-slate-900 dark:text-white'}`}>{value}</p>
            </div>
            <button type="button" className="rounded-lg p-2 text-slate-400 hover:bg-white hover:text-teal-700 dark:hover:bg-slate-700" aria-label={t('staff.cred.copy', { what: label })} onClick={() => void copied(value, label)}><Copy className="h-4 w-4" /></button>
          </div>
        ))}
      </div>
      <button type="button" className="mt-2 inline-flex items-center gap-1.5 text-xs font-semibold text-teal-700 hover:underline dark:text-teal-400" onClick={() => void copied(all, t('staff.cred.all'))}><ClipboardCopy className="h-3.5 w-3.5" />{t('staff.cred.copyAll')}</button>
    </div>
  )
}

export function OnceNote() {
  const { t } = useTranslation()
  return <Note tone="amber" icon={TriangleAlert}>{t('staff.cred.once')}</Note>
}

/** demo showCredentials: once, after a login is made or started over. */
export function Credentials({ person: e, issued, mode, onClose }: { person: Staff; issued: Issued; mode: 'create' | 'reset'; onClose: () => void }) {
  const { t } = useTranslation()
  const slip = useSlip()
  const linked = !issued.password
  return (
    <Modal title={t(linked ? 'staff.cred.linkTitle' : mode === 'create' ? 'staff.cred.created' : 'staff.cred.reset')} sub={e.name} icon={KeyRound} onClose={onClose}
      foot={<>
        {!linked && <Button icon={Printer} size="h-10 px-4" onClick={() => slip({ ...e, job: t(`staff.jobs.${e.jobType}`) }, issued.username ?? '', issued.password ?? '')}>{t('staff.slip.print')}</Button>}
        <Button kind="primary" size="h-10 px-5" onClick={onClose}>{t('staff.cred.done')}</Button>
      </>}>
      <div className="space-y-4">
        {linked
          ? issued.emailed
            ? <Note tone="emerald" icon={Mail}>{t('staff.cred.emailed', { email: issued.emailed })}</Note>
            : <Note tone="rose" icon={TriangleAlert}>{t('staff.cred.notEmailed')}</Note>
          : <><CredCard username={issued.username ?? ''} password={issued.password ?? ''} /><OnceNote /></>}
      </div>
    </Modal>
  )
}

/** Create a login, or start one over: a new link by email, or a new slip. */
export function LoginDialog({ person: e, onIssued, onClose }: { person: Staff; onIssued: (i: Issued) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [mode, setMode] = useState<'link' | 'slip'>(e.email ? 'link' : 'slip')
  const [username, setUsername] = useState(e.username || makeUsername(e.name))
  const fresh = e.login === 'none'
  return (
    <Modal title={t(fresh ? 'staff.do.createLogin' : e.login === 'invited' ? 'staff.do.resend' : 'staff.do.reset')} sub={e.name} icon={KeyRound} ok={t(mode === 'link' ? 'staff.login.sendLink' : 'staff.login.makeSlip')} submit={submit} onClose={onClose}
      onSubmit={() => void submit.run(async () => {
        const r = await hospital.post<{ login: Issued }>(`/staff/${e.id}/login`, { login: { mode, username: mode === 'slip' || username ? username : '' } })
        void queries.invalidateQueries({ queryKey: ['staff'] })
        onIssued(r.login)
      })}>
      <div className="space-y-4">
        <HowToSend mode={mode} setMode={setMode} email={e.email} error={submit.fields['login.mode']} />
        <Field label={t('staff.cred.username')} mono required={mode === 'slip'} maxLength={40} value={username} onChange={(x) => setUsername(x.target.value.toLowerCase())} error={submit.fields['login.username']} hint={t('staff.login.usernameHint', { page: signInPage() })} />
        {!fresh && <Note tone="amber" icon={TriangleAlert}>{t('staff.login.startsOver')}</Note>}
        {submit.error && <Note tone="rose" icon={TriangleAlert}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

/** Link (needs an email) or printed slip: the user's choice for 04b. */
export function HowToSend({ mode, setMode, email, error }: { mode: 'link' | 'slip'; setMode: (m: 'link' | 'slip') => void; email: string; error?: string }) {
  const { t } = useTranslation()
  const choice = (k: 'link' | 'slip', Icon: typeof Mail, sub: string, disabled: boolean) => (
    <button type="button" disabled={disabled} aria-pressed={mode === k && !disabled} onClick={() => setMode(k)}
      className={`flex items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left transition disabled:cursor-not-allowed disabled:opacity-40 ${mode === k && !disabled ? 'border-teal-500 bg-teal-50/60 dark:bg-teal-500/10' : 'border-slate-200 dark:border-slate-700'}`}>
      <Icon className={`h-4 w-4 ${mode === k && !disabled ? 'text-teal-600' : 'text-slate-400'}`} />
      <span><span className="block text-[13px] font-semibold">{t(`staff.login.${k}`)}</span><span className="block text-[11px] text-slate-500">{sub}</span></span>
    </button>
  )
  return (
    <div>
      <p className="mb-2 text-sm font-medium">{t('staff.login.how')}</p>
      <div className="grid gap-2 sm:grid-cols-2">
        {choice('link', Mail, email || t('staff.login.noEmail'), !email)}
        {choice('slip', Printer, t('staff.login.slipSub'), false)}
      </div>
      {error && <span className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{error}</span>}
    </div>
  )
}
